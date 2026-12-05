//! Front-end from the parsed DSL (`ast::Schema`) to the canonical model.

use std::collections::{BTreeMap, BTreeSet};

use crate::ast::{BackendAnnotation, Entity, RelationKind, Schema};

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
        let table = table_name(&entity.name);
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

    // Foreign keys come from has-many relations, as in the migration
    // generator: `Owner.items: [Item] via owner_id` puts a key on Item's
    // table that references Owner's primary key.
    let mut relations = Vec::new();
    for entity in &schema.entities {
        for relation in entity.sorted_relations() {
            let path = format!("{}.{}", entity.name, relation.name);
            let target = schema.get_entity(&relation.target_entity).ok_or_else(|| {
                CanonicalError::UnknownEntity {
                    path: path.clone(),
                    entity: relation.target_entity.clone(),
                }
            })?;

            if relation.through.is_some() {
                unsupported.push(Unsupported {
                    construct: "relation_through".to_string(),
                    detail: format!(
                        "through {}",
                        relation.through.as_deref().unwrap_or_default()
                    ),
                    path: path.clone(),
                });
            }

            let kind = match relation.kind {
                RelationKind::HasMany => "has_many",
                RelationKind::BelongsTo => "belongs_to",
                RelationKind::HasOne | RelationKind::ManyToMany => {
                    unsupported.push(Unsupported {
                        construct: "relation_kind".to_string(),
                        detail: match relation.kind {
                            RelationKind::HasOne => "has_one",
                            _ => "many_to_many",
                        }
                        .to_string(),
                        path,
                    });
                    continue;
                }
            };

            let key = match relation.kind {
                RelationKind::HasMany => relation.foreign_key.clone(),
                // Unresolved (missing or ambiguous) keys stay `null`.
                _ => schema.belongs_to_key(entity, relation).ok(),
            };

            if relation.kind == RelationKind::HasMany {
                if let Some(fk) = &relation.foreign_key {
                    let owner_table = table_name(&entity.name);
                    let owner_pk = tables
                        .get(&owner_table)
                        .map(|t| t.primary_key.clone())
                        .unwrap_or_default();
                    if owner_pk.is_empty() {
                        return Err(CanonicalError::MissingPrimaryKey {
                            path: path.clone(),
                            entity: entity.name.clone(),
                        });
                    }
                    let child = tables.get_mut(&table_name(&target.name)).ok_or_else(|| {
                        CanonicalError::UnknownEntity {
                            path: path.clone(),
                            entity: target.name.clone(),
                        }
                    })?;
                    child.foreign_keys.push(ForeignKey {
                        columns: vec![column_name(fk)],
                        referenced_columns: owner_pk,
                        referenced_table: owner_table,
                    });
                }
            }

            relations.push(LogicalRelation {
                entity: entity.name.clone(),
                key: key.map(|k| column_name(&k)),
                kind: kind.to_string(),
                name: relation.name.clone(),
                target: target.name.clone(),
            });
        }
    }

    for table in tables.values_mut() {
        table.foreign_keys.sort();
        table.foreign_keys.dedup();
    }

    let mut entities: Vec<EntityName> = by_table
        .iter()
        .map(|(table, entity)| EntityName {
            name: entity.name.clone(),
            table: table.clone(),
        })
        .collect();
    entities.sort();
    relations.sort();
    unsupported.sort();
    unsupported.dedup();

    Ok(CanonicalSchema {
        format: FORMAT.to_string(),
        logical: Logical {
            entities,
            relations,
        },
        storage: Storage {
            tables: tables.into_values().collect(),
        },
        unsupported,
    })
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
        let name = column_name(&field.name);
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
        // The DSL has no syntax for a composite key and the AST keeps no
        // declaration order, so the key order would be invented.
        unsupported.push(Unsupported {
            construct: "composite_primary_key".to_string(),
            detail: primary_key.iter().cloned().collect::<Vec<_>>().join(","),
            path: entity.name.clone(),
        });
    }

    unique.sort();
    unique.dedup();

    Ok(Table {
        columns: columns.into_values().collect(),
        foreign_keys: Vec::new(),
        name: table.to_string(),
        primary_key: primary_key.into_iter().collect(),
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
