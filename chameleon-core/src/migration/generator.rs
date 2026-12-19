use super::type_map::{to_postgres_default, to_postgres_type};
use crate::ast::{Entity, Schema};
use crate::canonical::{vocabulary::column_name, Action, ForeignKey, Table};
use crate::sql::naming::quote_ident;
use std::collections::{BTreeMap, BTreeSet};

/// Only the complete script includes the guards and deferred constraints.
#[derive(Debug, Clone, PartialEq)]
pub struct Migration {
    pub sql: String,
    /// One (logical entity name, CREATE statement) pair per entity, in creation order.
    pub statements: Vec<(String, String)>,
}

#[derive(Debug, Clone, PartialEq, thiserror::Error)]
pub enum MigrationError {
    #[error("Unknown entity: '{0}'")]
    UnknownEntity(String),
    #[error("Invalid schema: {0}")]
    InvalidSchema(String),
}

pub(super) type Result<T> = std::result::Result<T, MigrationError>;

pub(super) fn ident(name: &str) -> Result<String> {
    quote_ident(name)
        .ok_or_else(|| MigrationError::InvalidSchema("invalid storage identifier".into()))
}

fn columns(key: &[String]) -> Result<String> {
    Ok(key
        .iter()
        .map(|s| ident(s))
        .collect::<Result<Vec<_>>>()?
        .join(", "))
}

fn action(value: Action) -> &'static str {
    match value {
        Action::Cascade => "CASCADE",
        Action::Restrict => "RESTRICT",
        Action::NoAction => "NO ACTION",
        Action::SetNull => "SET NULL",
        Action::SetDefault => "SET DEFAULT",
    }
}

pub(super) fn reference(key: &ForeignKey) -> Result<String> {
    let mut clause = format!(
        "FOREIGN KEY ({}) REFERENCES {}({})",
        columns(&key.columns)?,
        ident(&key.referenced_table)?,
        columns(&key.referenced_columns)?
    );
    for (event, value) in [("DELETE", key.on_delete), ("UPDATE", key.on_update)] {
        if let Some(value) = value {
            clause.push_str(&format!(" ON {event} {}", action(value)));
        }
    }
    Ok(clause)
}

/// Canonical table and key order make the choice of cycle-closing edges stable.
/// Only references to other tables impose creation dependencies.
#[derive(Default)]
struct Dependencies<'a> {
    parents: BTreeMap<&'a str, BTreeSet<&'a str>>,
    deferred: BTreeMap<&'a str, Vec<&'a ForeignKey>>,
}

impl<'a> Dependencies<'a> {
    fn reaches(&self, start: &str, end: &str) -> bool {
        let mut stack = vec![start];
        let mut seen = BTreeSet::new();
        while let Some(name) = stack.pop() {
            if name == end {
                return true;
            }
            if seen.insert(name) {
                if let Some(next) = self.parents.get(name) {
                    stack.extend(next.iter().copied());
                }
            }
        }
        false
    }

    fn plan(tables: &'a [Table]) -> Self {
        let mut graph = Self::default();
        for table in tables {
            let name = table.name.as_str();
            graph.parents.entry(name).or_default();
            for key in &table.foreign_keys {
                // PostgreSQL resolves self-references inside CREATE TABLE.
                if key.referenced_table == name {
                    continue;
                }
                if graph.reaches(&key.referenced_table, name) {
                    graph.deferred.entry(name).or_default().push(key);
                } else {
                    graph
                        .parents
                        .entry(name)
                        .or_default()
                        .insert(&key.referenced_table);
                }
            }
        }
        graph
    }

    /// Kahn's algorithm with a sorted ready set. Parallel keys share a dependency.
    fn order(&self) -> Result<Vec<&'a str>> {
        let mut ready = BTreeSet::new();
        let mut pending = BTreeMap::new();
        let mut children: BTreeMap<&str, Vec<&str>> = BTreeMap::new();
        for (&name, parents) in &self.parents {
            pending.insert(name, parents.len());
            if parents.is_empty() {
                ready.insert(name);
            }
            for parent in parents {
                children.entry(parent).or_default().push(name);
            }
        }
        let mut order = Vec::new();
        while let Some(name) = ready.pop_first() {
            order.push(name);
            for child in children.remove(name).unwrap_or_default() {
                if let Some(count) = pending.get_mut(child) {
                    *count -= 1;
                    if *count == 0 {
                        ready.insert(child);
                    }
                }
            }
        }
        if order.len() != pending.len() {
            return Err(MigrationError::InvalidSchema(
                "unresolved table dependency".into(),
            ));
        }
        Ok(order)
    }
}

fn create_table(
    entity: &Entity,
    table: &Table,
    deferred: &[&ForeignKey],
    used: &mut BTreeSet<String>,
) -> Result<String> {
    let mut parts = Vec::new();
    for field in entity.sorted_fields() {
        let name = column_name(entity, &field.name);
        let mut col = format!("{} {}", ident(&name)?, to_postgres_type(&field.field_type));
        if table.primary_key.len() == 1 && table.primary_key[0] == name {
            col.push_str(" PRIMARY KEY");
        } else if !field.nullable {
            col.push_str(" NOT NULL");
        }
        if field.unique {
            col.push_str(" UNIQUE");
        }
        if let Some(default) = &field.default {
            col.push_str(&format!(" DEFAULT {}", to_postgres_default(default)));
        }
        parts.push(col);
    }
    if table.primary_key.len() > 1 {
        parts.push(format!("PRIMARY KEY ({})", columns(&table.primary_key)?));
    }
    for key in &table.unique {
        if key.len() > 1 {
            parts.push(format!("UNIQUE ({})", columns(key)?));
        }
    }
    for key in &table.foreign_keys {
        if !deferred.contains(&key) {
            let name = super::deferred::constraint_name(&table.name, &key.columns, used);
            parts.push(format!("CONSTRAINT {} {}", ident(&name)?, reference(key)?));
        }
    }
    // A concurrent CREATE must fail rather than letting a later ALTER touch
    // another transaction's table. The block checks existence before entry.
    let guard = if deferred.is_empty() {
        " IF NOT EXISTS"
    } else {
        ""
    };
    Ok(format!(
        "CREATE TABLE{guard} {} (\n    {}\n);",
        ident(&table.name)?,
        parts.join(",\n    ")
    ))
}

/// Generate the complete create-only migration from checked storage.
pub fn generate_migration(schema: &Schema) -> Result<Migration> {
    let model = crate::typechecker::checked_model(schema).map_err(|issues| {
        MigrationError::InvalidSchema(
            issues
                .iter()
                .map(ToString::to_string)
                .collect::<Vec<_>>()
                .join(", "),
        )
    })?;
    let graph = Dependencies::plan(&model.storage.tables);
    let names: BTreeMap<_, _> = model
        .logical
        .entities
        .iter()
        .map(|e| (e.table.as_str(), e.name.as_str()))
        .collect();
    let tables: BTreeMap<_, _> = model
        .storage
        .tables
        .iter()
        .map(|t| (t.name.as_str(), t))
        .collect();
    let mut statements = Vec::new();
    let mut block = super::deferred::Block::default();
    for name in graph.order()? {
        let entity = names
            .get(name)
            .and_then(|n| schema.get_entity(n))
            .ok_or_else(|| MigrationError::UnknownEntity(name.into()))?;
        let keys = graph
            .deferred
            .get(name)
            .map(Vec::as_slice)
            .unwrap_or_default();
        let mut used = BTreeSet::new();
        let create = create_table(entity, tables[name], keys, &mut used)?;
        block.add(name, &create, keys, used)?;
        statements.push((entity.name.clone(), create));
    }
    Ok(Migration {
        sql: block.finish(),
        statements,
    })
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::parse_schema;

    #[test]
    fn self_reference_is_inline_without_a_block() {
        let source = include_str!("../../tests/data/canonical/vectors/010-self-reference.cham");
        let sql = generate_migration(&parse_schema(source).unwrap())
            .unwrap()
            .sql;
        assert!(sql.starts_with("CREATE TABLE IF NOT EXISTS"));
        assert!(sql.contains(r#"FOREIGN KEY ("parent_id") REFERENCES "categories"("id")"#));
        assert!(!sql.contains("DO ") && !sql.contains("ALTER "));
    }

    #[test]
    fn only_inter_table_cycles_require_guarded_constraints() {
        let cycle = include_str!("../../tests/data/ddl/cycle.cham");
        for source in [
            include_str!("../../tests/data/canonical/vectors/011-cycle.cham"),
            cycle,
        ] {
            let ddl = generate_migration(&parse_schema(source).unwrap())
                .unwrap()
                .sql;
            assert!(ddl.starts_with("DO $"));
            assert!(ddl.contains("IF NOT EXISTS (SELECT 1 FROM pg_catalog.pg_constraint"));
            assert!(ddl.rfind("CREATE TABLE").unwrap() < ddl.find("ALTER TABLE").unwrap());
            assert_eq!(ddl.matches("ALTER TABLE").count(), 1);
            assert_eq!(ddl.matches("ADD CONSTRAINT").count(), 1);
            assert!(!ddl.contains("DROP ") && !ddl.contains("TRUNCATE"));
        }
    }

    #[test]
    fn a_deferred_owner_keeps_its_self_reference_inline() {
        let source = include_str!("../../tests/data/ddl/cycle.cham").replace(
            "alpha_id: int,",
            "parent_id: int nullable, parent: Beta via parent_id, alpha_id: int,",
        );
        let sql = generate_migration(&parse_schema(&source).unwrap())
            .unwrap()
            .sql;
        let (creates, _) = sql.split_once("ALTER TABLE").unwrap();
        assert!(creates.contains(r#"FOREIGN KEY ("parent_id") REFERENCES "beta"("id")"#));
        assert!(sql.contains(r#"ALTER TABLE "beta" ADD CONSTRAINT "beta_alpha_id_fkey""#));
        assert_eq!(sql.matches("ALTER TABLE").count(), 1);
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
            let creates = ddl
                .statements
                .iter()
                .map(|(_, sql)| {
                    assert!(sql.starts_with("CREATE TABLE IF NOT EXISTS "));
                    assert!(sql.ends_with(");"));
                    sql.as_str()
                })
                .collect::<Vec<_>>();
            assert_eq!(ddl.sql, creates.join("\n\n"));
            assert!(!ddl.sql.contains("DO ") && !ddl.sql.contains("ALTER "));
            assert!(ddl
                .sql
                .contains("FOREIGN KEY (\"writer_id\") REFERENCES \"writers\"(\"id\")"));
        }
    }
}
