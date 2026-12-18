use super::type_map::{to_postgres_default, to_postgres_type};
use crate::ast::{Entity, Schema};
use crate::canonical::CanonicalSchema;
use crate::canonical::Table;
use std::collections::{BTreeMap, BTreeSet};

/// Create-only migration output
#[derive(Debug, Clone, PartialEq)]
pub struct Migration {
    /// Complete DDL script ready to execute
    pub sql: String,
    /// Ordered list of (entity_name, CREATE TABLE statement)
    pub statements: Vec<(String, String)>,
}

/// Generate a create-only migration from a validated schema.
///
/// The script contains one `CREATE TABLE IF NOT EXISTS` per entity, in
/// dependency order, and nothing else. It never emits `DROP`, `TRUNCATE` or
/// `ALTER`: running it against a database that already has the tables is a
/// no-op for those tables. Output is deterministic (stable column order).
pub fn generate_migration(schema: &Schema) -> Result<Migration, MigrationError> {
    // Foreign keys are read from the canonical model, so the migration and
    // the schema digest derive them in one place.
    let canonical = crate::typechecker::checked_model(schema).map_err(|errors| {
        MigrationError::InvalidSchema(
            errors
                .iter()
                .map(ToString::to_string)
                .collect::<Vec<_>>()
                .join(", "),
        )
    })?;

    let order = resolve_creation_order(&canonical)?;
    // Until S3, never pass explicit storage names through the legacy renderer.
    for entity in &schema.entities {
        if entity.storage.table.is_some()
            || !entity.storage.columns.is_empty()
            || schema.naming == crate::ast::Naming::Exact
        {
            return Err(MigrationError::NotYetSupported {
                construct: "schema-aware naming",
                path: entity.name.clone(),
            });
        }
    }
    let names: BTreeMap<_, _> = canonical
        .logical
        .entities
        .iter()
        .map(|e| (&e.table, &e.name))
        .collect();
    let mut statements = Vec::new();
    for table in order {
        let entity = names
            .get(&table.name)
            .and_then(|name| schema.get_entity(name))
            .ok_or_else(|| MigrationError::UnknownEntity(table.name.clone()))?;
        statements.push((entity.name.clone(), generate_create_table(entity, table)));
    }

    // 3. Build the script. It is create-only: it never drops, truncates or
    //    alters anything. Tables that already exist are left untouched.
    let sql = statements
        .iter()
        .map(|(_, stmt)| stmt.as_str())
        .collect::<Vec<_>>()
        .join("\n\n");

    Ok(Migration { sql, statements })
}

/// Generate a single CREATE TABLE statement
fn generate_create_table(entity: &Entity, table: &Table) -> String {
    let table_name = &table.name;
    let mut columns = Vec::new();
    let mut constraints = Vec::new();

    // Columns (skip relation-only fields, keep actual data fields).
    // `fields` is a HashMap: use the documented order (primary key first,
    // then alphabetical by name).
    for field in entity.sorted_fields() {
        let pg_type = to_postgres_type(&field.field_type);

        let mut col = format!("    {} {}", field.name, pg_type);

        // PRIMARY KEY
        if field.primary_key {
            col.push_str(" PRIMARY KEY");
        }

        // NOT NULL (skip if nullable or primary key already implies NOT NULL)
        if !field.nullable && !field.primary_key {
            col.push_str(" NOT NULL");
        }

        // UNIQUE
        if field.unique {
            col.push_str(" UNIQUE");
        }

        // DEFAULT
        if let Some(default) = &field.default {
            col.push_str(&format!(" DEFAULT {}", to_postgres_default(default)));
        }

        columns.push(col);
    }

    for fk in &table.foreign_keys {
        constraints.push(format!(
            "    FOREIGN KEY ({}) REFERENCES {}({})",
            fk.columns.join(", "),
            fk.referenced_table,
            fk.referenced_columns.join(", ")
        ));
    }

    constraints.sort();

    // Build CREATE TABLE
    let mut all_parts = columns;
    all_parts.extend(constraints);

    format!(
        "CREATE TABLE IF NOT EXISTS {} (\n{}\n);",
        table_name,
        all_parts.join(",\n")
    )
}

// PostgreSQL 16 pg_get_keywords() categories R and T cannot serve as
// unquoted column or table names. Remove this guard with S3 quoting.
const NEEDS_QUOTES: &str = "all analyse analyze and any array as asc asymmetric authorization binary both
case cast check collate collation column concurrently constraint create cross current_catalog current_date
current_role current_schema current_time current_timestamp current_user default deferrable desc distinct do
else end except false fetch for foreign freeze from full grant group having ilike in initially inner intersect
into is isnull join lateral leading left like limit localtime localtimestamp natural not notnull null offset
on only or order outer overlaps placing primary references returning right select session_user similar some
symmetric system_user table tablesample then to trailing true union unique user using variadic verbose when where window with";

fn check_ddl(table: &Table) -> Result<(), MigrationError> {
    let reject = |construct| MigrationError::NotYetSupported {
        construct,
        path: table.name.clone(),
    };
    if table.primary_key.len() > 1 {
        return Err(reject("composite primary key"));
    }
    if table.unique.iter().any(|key| key.len() > 1) {
        return Err(reject("composite unique"));
    }
    if table
        .foreign_keys
        .iter()
        .any(|fk| fk.on_delete.is_some() || fk.on_update.is_some())
    {
        return Err(reject("referential action"));
    }
    for name in std::iter::once(&table.name).chain(table.columns.iter().map(|c| &c.name)) {
        if NEEDS_QUOTES
            .split_whitespace()
            .any(|keyword| keyword == name)
            || crate::sql::naming::quote_ident(name).is_none()
            || name.to_ascii_lowercase() != *name
        {
            return Err(MigrationError::NotYetSupported {
                construct: "quoted identifier",
                path: if name == &table.name {
                    name.clone()
                } else {
                    format!("{}.{}", table.name, name)
                },
            });
        }
    }
    Ok(())
}

/// Kahn's algorithm with a sorted ready set. Count each referencing edge
/// once, including multiple constraints pointing to the same table.
fn resolve_creation_order(schema: &CanonicalSchema) -> Result<Vec<&Table>, MigrationError> {
    let mut ready = BTreeSet::new();
    let mut pending = BTreeMap::new();
    let mut children: BTreeMap<&str, Vec<&str>> = BTreeMap::new();
    for table in &schema.storage.tables {
        check_ddl(table)?;
        let name = table.name.as_str();
        pending.insert(name, (table, table.foreign_keys.len()));
        if table.foreign_keys.is_empty() {
            ready.insert(name);
        }
        for fk in &table.foreign_keys {
            if fk.referenced_table == name {
                return Err(MigrationError::NotYetSupported {
                    construct: "self-reference",
                    path: name.into(),
                });
            }
            children.entry(&fk.referenced_table).or_default().push(name);
        }
    }
    let mut order = Vec::new();
    while let Some(name) = ready.pop_first() {
        if let Some((table, _)) = pending.remove(name) {
            order.push(table);
        }
        for child in children.remove(name).unwrap_or_default() {
            if let Some((_, count)) = pending.get_mut(child) {
                *count -= 1;
                if *count == 0 {
                    ready.insert(child);
                }
            }
        }
    }
    if let Some((name, _)) = pending.first_key_value() {
        return Err(MigrationError::NotYetSupported {
            construct: "foreign key cycle",
            path: name.to_string(),
        });
    }
    Ok(order)
}

/// Migration errors
#[derive(Debug, Clone, PartialEq)]
pub enum MigrationError {
    NotYetSupported {
        construct: &'static str,
        path: String,
    },
    UnknownEntity(String),
    /// The schema has no canonical form (for example, a has-many relation
    /// on an entity without a primary key).
    InvalidSchema(String),
}

impl std::fmt::Display for MigrationError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            MigrationError::NotYetSupported { construct, path } => {
                write!(
                    f,
                    "ChameleonDB cannot yet generate DDL for {construct} at '{path}'. \
                     Support is planned for a later v1.5 stage."
                )
            }
            MigrationError::UnknownEntity(name) => write!(f, "Unknown entity: '{}'", name),
            MigrationError::InvalidSchema(reason) => write!(f, "Invalid schema: {}", reason),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::canonical::{canonicalize_source, Action};
    use crate::parse_schema;

    fn assert_limitation(error: MigrationError, expected: &'static str, path: &str) {
        assert_eq!(
            error,
            MigrationError::NotYetSupported {
                construct: expected,
                path: path.into()
            }
        );
        let message = error.to_string();
        println!("{message}");
        let expected_message = format!(
            "ChameleonDB cannot yet generate DDL for {expected} at '{path}'. \
             Support is planned for a later v1.5 stage."
        );
        assert_eq!(message, expected_message);
    }

    #[test]
    fn guard_incomplete_ddl_before_rendering() {
        let mut c = canonicalize_source(include_str!(
            "../../tests/data/canonical/vectors/009-belongs-to.cham"
        ))
        .unwrap();
        let child = &mut c.storage.tables[0];
        child.unique.push(vec!["writer_id".into(), "id".into()]);
        assert_limitation(
            check_ddl(child).unwrap_err(),
            "composite unique",
            "articles",
        );
        child.unique.clear();
        child.primary_key.push("writer_id".into());
        assert_limitation(
            check_ddl(child).unwrap_err(),
            "composite primary key",
            "articles",
        );
        child.primary_key.pop();
        child.foreign_keys[0].on_update = Some(Action::Cascade);
        assert_limitation(
            check_ddl(child).unwrap_err(),
            "referential action",
            "articles",
        );

        for (source, construct, path) in [
            ("entity A { id: uuid primary, }", "quoted identifier", "as"),
            (
                include_str!("../../tests/data/canonical/vectors/010-self-reference.cham"),
                "self-reference",
                "categories",
            ),
            (
                include_str!("../../tests/data/canonical/vectors/011-cycle.cham"),
                "foreign key cycle",
                "members",
            ),
        ] {
            let schema = parse_schema(source).unwrap();
            assert_limitation(generate_migration(&schema).unwrap_err(), construct, path);
        }
    }

    #[test]
    fn dependencies_precede_children_with_stable_ties() {
        let source = include_str!("../../tests/data/canonical/vectors/009-belongs-to.cham");
        let extra = "entity Book { id: uuid primary, }";
        for input in [format!("{source}\n{extra}"), format!("{extra}\n{source}")] {
            let ddl = generate_migration(&parse_schema(&input).unwrap()).unwrap();
            assert_eq!(
                ddl.statements
                    .iter()
                    .map(|(name, _)| name.as_str())
                    .collect::<Vec<_>>(),
                ["Book", "Writer", "Article"]
            );
            assert!(ddl
                .sql
                .contains("FOREIGN KEY (writer_id) REFERENCES writers(id)"));
        }
    }
}
