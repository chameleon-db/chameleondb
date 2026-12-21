//! Front-end from the parsed DSL (`ast::Schema`) to the canonical model.

use std::collections::{btree_map::Entry, BTreeMap, BTreeSet};

use crate::ast::{Action, BackendAnnotation, Entity, Relation, RelationKind, Schema};

use super::model::*;
use super::vocabulary::{canonical_default, canonical_type, column_name, is_storable, table_name};
use super::{CanonicalError, FORMAT};

/// Build the canonical form of a schema that has passed `type_check`.
///
/// Fails when the schema cannot be represented faithfully: two entities or
/// two fields that map to the same storage name, a storage name the database
/// would change, or a relation whose target does not exist.
pub fn canonicalize(schema: &Schema) -> Result<CanonicalSchema, CanonicalError> {
    let mut unsupported = Vec::new();

    // Entities, keyed by table name so that collisions are detected.
    let mut by_table: BTreeMap<String, &Entity> = BTreeMap::new();
    for entity in &schema.entities {
        let table = table_name(entity, schema.naming);
        if !is_storable(&table) {
            return Err(CanonicalError::InvalidStorageName {
                path: entity.name.clone(),
                name: table,
            });
        }
        if let Some(previous) = by_table.insert(table.clone(), entity) {
            return Err(CanonicalError::NameCollision {
                name: table,
                first: previous.name.clone(),
                second: entity.name.clone(),
            });
        }
    }

    let mut tables: BTreeMap<String, Table> = BTreeMap::new();
    for (table, entity) in &by_table {
        tables.insert(table.clone(), build_table(table, entity, &mut unsupported)?);
    }

    let mut fields = Vec::new();
    let mut relations = Vec::new();
    // A referencing table and its ordered columns identify one constraint.
    let mut keys = BTreeMap::new();
    for entity in by_table.values() {
        for field in entity.sorted_fields() {
            fields.push(LogicalField {
                column: column_name(entity, &field.name),
                entity: entity.name.clone(),
                name: field.name.clone(),
            });
        }
        for relation in entity.sorted_relations() {
            relations.push(build_relation(
                schema,
                entity,
                relation,
                &mut keys,
                &mut unsupported,
            )?);
        }
    }
    for ((child, _), (fk, path)) in keys {
        let table = tables
            .get_mut(&child)
            .ok_or(CanonicalError::UnknownEntity {
                path,
                entity: child,
            })?;
        table.foreign_keys.push(fk);
    }

    let mut entities: Vec<EntityName> = by_table
        .iter()
        .map(|(table, entity)| EntityName {
            name: entity.name.clone(),
            table: table.clone(),
        })
        .collect();
    entities.sort();
    fields.sort_by(|a, b| (&a.entity, &a.name).cmp(&(&b.entity, &b.name)));
    relations.sort_by(|a, b| (&a.entity, &a.name).cmp(&(&b.entity, &b.name)));
    unsupported.sort();
    unsupported.dedup();

    Ok(CanonicalSchema {
        format: FORMAT.to_string(),
        logical: Logical {
            entities,
            fields,
            naming: schema.naming,
            relations,
        },
        storage: Storage {
            tables: tables.into_values().collect(),
        },
        unsupported,
    })
}

// (referencing table, ordered columns) -> (constraint, first declaration path).
type KeyDeclarations = BTreeMap<(String, Vec<String>), (ForeignKey, String)>;

fn build_relation(
    schema: &Schema,
    entity: &Entity,
    relation: &Relation,
    keys: &mut KeyDeclarations,
    unsupported: &mut Vec<Unsupported>,
) -> Result<LogicalRelation, CanonicalError> {
    let path = format!("{}.{}", entity.name, relation.name);
    let target = schema.get_entity(&relation.target_entity).ok_or_else(|| {
        CanonicalError::UnknownEntity {
            path: path.clone(),
            entity: relation.target_entity.clone(),
        }
    })?;
    let kind = match relation.kind {
        RelationKind::HasMany => "has_many",
        RelationKind::BelongsTo => "belongs_to",
        RelationKind::HasOne => "has_one",
        RelationKind::ManyToMany => "many_to_many",
    };
    let mut logical = LogicalRelation {
        entity: entity.name.clone(),
        kind: kind.into(),
        name: relation.name.clone(),
        source_columns: None,
        target: target.name.clone(),
        target_columns: None,
    };
    let many = relation.kind == RelationKind::HasMany;
    if let Some(through) = &relation.through {
        unsupported.push(Unsupported {
            construct: "relation_through".into(),
            detail: format!("through {through}"),
            path,
        });
    } else if !many && relation.kind != RelationKind::BelongsTo {
        unsupported.push(Unsupported {
            construct: "relation_kind".into(),
            detail: kind.into(),
            path,
        });
    } else if let Ok(key) = schema.relation_key(entity, relation) {
        let (owner, child) = if many {
            (entity, target)
        } else {
            (target, entity)
        };
        let referenced_table = table_name(owner, schema.naming);
        let referenced_columns: Vec<_> = relation
            .referenced_fields(owner)
            .iter()
            .map(|field| column_name(owner, field))
            .collect();
        if referenced_columns.is_empty() {
            return Err(CanonicalError::MissingPrimaryKey {
                path,
                entity: owner.name.clone(),
            });
        }
        let columns: Vec<_> = key.iter().map(|field| column_name(child, field)).collect();
        let (source, destination) = if many {
            (&referenced_columns, &columns)
        } else {
            (&columns, &referenced_columns)
        };
        logical.source_columns = Some(source.clone());
        logical.target_columns = Some(destination.clone());
        let identity = (table_name(child, schema.naming), columns.clone());
        let fk = ForeignKey {
            columns,
            on_delete: relation.options.on_delete,
            on_update: relation.options.on_update,
            referenced_columns,
            referenced_table,
        };
        match keys.entry(identity) {
            Entry::Vacant(entry) => {
                entry.insert((fk, path));
            }
            Entry::Occupied(entry) => {
                let (previous, first) = entry.get();
                if previous != &fk {
                    return Err(CanonicalError::ConflictingKeys {
                        difference: describe_difference(previous, &fk, first, &path),
                        first: first.clone(),
                        second: path,
                    });
                }
            }
        }
    } else {
        unsupported.push(Unsupported {
            construct: "unresolved_relation".into(),
            detail: kind.into(),
            path,
        });
    }
    Ok(logical)
}

fn action_name(action: Option<Action>) -> &'static str {
    match action {
        None => "not declared",
        Some(Action::Cascade) => "cascade",
        Some(Action::Restrict) => "restrict",
        Some(Action::SetNull) => "set null",
        Some(Action::SetDefault) => "set default",
        Some(Action::NoAction) => "no action",
    }
}

/// Say what two declarations of one foreign key disagree on, so the message
/// tells the author which option to align.
fn describe_difference(a: &ForeignKey, b: &ForeignKey, first: &str, second: &str) -> String {
    let mut parts = Vec::new();
    if a.on_delete != b.on_delete {
        parts.push(format!(
            "`on delete` is {} at {first} but {} at {second}",
            action_name(a.on_delete),
            action_name(b.on_delete)
        ));
    }
    if a.on_update != b.on_update {
        parts.push(format!(
            "`on update` is {} at {first} but {} at {second}",
            action_name(a.on_update),
            action_name(b.on_update)
        ));
    }
    if parts.is_empty() {
        parts.push("they point at different columns or tables".to_string());
        return parts.remove(0);
    }
    format!(
        "{}; declare the same actions on both sides",
        parts.join("; ")
    )
}

fn build_table(
    table: &str,
    entity: &Entity,
    unsupported: &mut Vec<Unsupported>,
) -> Result<Table, CanonicalError> {
    let mut columns: BTreeMap<String, Column> = BTreeMap::new();
    // Storage name -> field name, to report collisions.
    let mut origin: BTreeMap<String, String> = BTreeMap::new();
    let mut primary_key = BTreeSet::new();
    let mut unique = Vec::new();

    for field in entity.sorted_fields() {
        let path = format!("{}.{}", entity.name, field.name);
        let name = column_name(entity, &field.name);
        if !is_storable(&name) {
            return Err(CanonicalError::InvalidStorageName { path, name });
        }
        // `sorted_fields` is alphabetical, so the report is deterministic.
        if let Some(first) = origin.insert(name.clone(), field.name.clone()) {
            return Err(CanonicalError::NameCollision {
                name: format!("{}.{}", table, name),
                first: format!("{}.{}", entity.name, first),
                second: path,
            });
        }

        if let Some(backend) = &field.backend {
            unsupported.push(Unsupported {
                construct: "backend_annotation".to_string(),
                detail: annotation_name(backend).to_string(),
                path: path.clone(),
            });
        }

        if field.primary_key {
            primary_key.insert(name.clone());
        }
        if field.unique {
            unique.push(vec![name.clone()]);
        }

        columns.insert(
            name.clone(),
            Column {
                default: field.default.as_ref().map(canonical_default),
                name,
                // A primary key column is never null, whatever the input says.
                nullable: field.nullable && !field.primary_key,
                column_type: canonical_type(&field.field_type),
            },
        );
    }

    if primary_key.len() > 1 {
        // An unchecked AST with multiple field-level primary flags has
        // no key order. Only an entity-level declaration specifies it.
        unsupported.push(Unsupported {
            construct: "composite_primary_key".to_string(),
            detail: primary_key.iter().cloned().collect::<Vec<_>>().join(","),
            path: entity.name.clone(),
        });
    }

    let storage_key = |key: &Vec<String>| {
        key.iter()
            .map(|field| column_name(entity, field))
            .collect::<Vec<_>>()
    };
    unique.extend(entity.storage.unique.iter().map(storage_key));
    let primary_key = if entity.storage.primary.is_empty() {
        primary_key.into_iter().collect()
    } else {
        storage_key(&entity.storage.primary)
    };
    unique.sort();
    unique.dedup();

    Ok(Table {
        columns: columns.into_values().collect(),
        foreign_keys: Vec::new(),
        name: table.to_string(),
        primary_key,
        unique,
    })
}

/// DSL spelling of a backend annotation. Written out, not `Debug`, so the
/// canonical text cannot change when a Rust identifier is renamed.
fn annotation_name(annotation: &BackendAnnotation) -> &'static str {
    match annotation {
        BackendAnnotation::OLTP => "@oltp",
        BackendAnnotation::Cache => "@cache",
        BackendAnnotation::OLAP => "@olap",
        BackendAnnotation::Vector => "@vector",
        BackendAnnotation::ML => "@ml",
    }
}
