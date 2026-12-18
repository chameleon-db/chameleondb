//! Sorted structural differences. Declared comparisons include logical metadata.
//! Observed comparisons use storage and PostgreSQL's effective actions only.

use std::collections::BTreeMap;
use std::fmt;

use super::model::{Action, CanonicalDefault, CanonicalSchema, Column, ForeignKey, Table};

/// One difference between an expected and an actual schema.
#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
pub struct Difference {
    /// `table`, `table.column`, `table.column.type`, `table.primary_key`, ...
    pub path: String,
    pub expected: String,
    pub actual: String,
}

impl fmt::Display for Difference {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(
            f,
            "{}: expected {}, found {}",
            self.path, self.expected, self.actual
        )?;
        if (self.path.ends_with(".on_delete") || self.path.ends_with(".on_update"))
            && matches!(
                (self.expected.as_str(), self.actual.as_str()),
                (ABSENT, "no action") | ("no action", ABSENT)
            )
        {
            write!(f, " (same behavior in PostgreSQL)")?;
        }
        Ok(())
    }
}

const ABSENT: &str = "absent";
const PRESENT: &str = "present";

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum DiffMode {
    Declared,
    Observed,
}

/// Storage only, preserving differences between declarations.
pub fn diff_storage(expected: &CanonicalSchema, actual: &CanonicalSchema) -> Vec<Difference> {
    compare_storage(expected, actual, DiffMode::Declared)
}

/// Observed comparisons ignore logical metadata and normalize PostgreSQL defaults.
pub fn diff_schema(
    expected: &CanonicalSchema,
    actual: &CanonicalSchema,
    mode: DiffMode,
) -> Vec<Difference> {
    let mut out = compare_storage(expected, actual, mode);
    if mode == DiffMode::Declared {
        let e = &expected.logical;
        let a = &actual.logical;
        if e.naming != a.naming {
            out.push(diff(
                "logical.naming".into(),
                &word(e.naming),
                &word(a.naming),
            ));
        }
        diff_entries(
            &e.entities,
            &a.entities,
            |v| format!("logical.entities.{}", v.name),
            &mut out,
        );
        diff_entries(
            &e.fields,
            &a.fields,
            |v| format!("logical.fields.{}.{}", v.entity, v.name),
            &mut out,
        );
        diff_entries(
            &e.relations,
            &a.relations,
            |v| format!("logical.relations.{}.{}", v.entity, v.name),
            &mut out,
        );
        if expected.unsupported != actual.unsupported {
            out.push(diff(
                "unsupported".into(),
                &json_text(&expected.unsupported),
                &json_text(&actual.unsupported),
            ));
        }
        out.sort();
    }
    out
}

fn json_text(value: &impl serde::Serialize) -> String {
    serde_json::to_string(value).unwrap_or_else(|_| "unrepresentable".into())
}

fn diff_entries<T: serde::Serialize + PartialEq>(
    expected: &[T],
    actual: &[T],
    path: impl Fn(&T) -> String,
    out: &mut Vec<Difference>,
) {
    let mut remaining: BTreeMap<_, _> = actual.iter().map(|v| (path(v), v)).collect();
    for item in expected {
        let key = path(item);
        match remaining.remove(&key) {
            None => out.push(diff(key, &json_text(item), ABSENT)),
            Some(other) if other != item => {
                out.push(diff(key, &json_text(item), &json_text(other)))
            }
            _ => {}
        }
    }
    for (key, item) in remaining {
        out.push(diff(key, ABSENT, &json_text(item)));
    }
}

fn word(value: impl serde::Serialize) -> String {
    serde_json::to_value(value)
        .ok()
        .and_then(|v| v.as_str().map(String::from))
        .unwrap_or_else(|| ABSENT.into())
}

fn compare_storage(
    expected: &CanonicalSchema,
    actual: &CanonicalSchema,
    mode: DiffMode,
) -> Vec<Difference> {
    let mut out = Vec::new();
    let exp = by_name(&expected.storage.tables, |t| &t.name);
    let act = by_name(&actual.storage.tables, |t| &t.name);

    for (name, e) in &exp {
        match act.get(name) {
            None => out.push(diff(name.to_string(), PRESENT, ABSENT)),
            Some(a) => diff_table(e, a, mode, &mut out),
        }
    }
    for name in act.keys().filter(|n| !exp.contains_key(*n)) {
        out.push(diff(name.to_string(), ABSENT, PRESENT));
    }
    out.sort();
    out
}

fn diff_table(e: &Table, a: &Table, mode: DiffMode, out: &mut Vec<Difference>) {
    let exp = by_name(&e.columns, |c| &c.name);
    let act = by_name(&a.columns, |c| &c.name);
    for (name, ec) in &exp {
        let path = format!("{}.{}", e.name, name);
        match act.get(name) {
            None => out.push(diff(path, PRESENT, ABSENT)),
            Some(ac) => diff_column(&path, ec, ac, out),
        }
    }
    for name in act.keys().filter(|n| !exp.contains_key(*n)) {
        out.push(diff(format!("{}.{}", e.name, name), ABSENT, PRESENT));
    }

    if e.primary_key != a.primary_key {
        out.push(diff(
            format!("{}.primary_key", e.name),
            &list(&e.primary_key),
            &list(&a.primary_key),
        ));
    }
    for u in e.unique.iter().filter(|u| !a.unique.contains(u)) {
        out.push(diff(
            format!("{}.unique({})", e.name, list(u)),
            PRESENT,
            ABSENT,
        ));
    }
    for u in a.unique.iter().filter(|u| !e.unique.contains(u)) {
        out.push(diff(
            format!("{}.unique({})", e.name, list(u)),
            ABSENT,
            PRESENT,
        ));
    }
    for fk in &e.foreign_keys {
        let path = fk_path(&e.name, fk);
        let Some(other) = a
            .foreign_keys
            .iter()
            .find(|other| other.columns == fk.columns)
        else {
            out.push(diff(path, &fk_target(fk), ABSENT));
            continue;
        };
        if fk.referenced_table != other.referenced_table
            || fk.referenced_columns != other.referenced_columns
        {
            out.push(diff(path.clone(), &fk_target(fk), &fk_target(other)));
        }
        for (name, old, new) in [
            ("on_delete", fk.on_delete, other.on_delete),
            ("on_update", fk.on_update, other.on_update),
        ] {
            if old == new
                || mode == DiffMode::Observed
                    && old.unwrap_or(Action::NoAction) == new.unwrap_or(Action::NoAction)
            {
                continue;
            }
            out.push(diff(format!("{path}.{name}"), &word(old), &word(new)));
        }
    }
    for fk in &a.foreign_keys {
        if !e.foreign_keys.iter().any(|old| old.columns == fk.columns) {
            out.push(diff(fk_path(&e.name, fk), ABSENT, &fk_target(fk)));
        }
    }
}

fn diff_column(path: &str, e: &Column, a: &Column, out: &mut Vec<Difference>) {
    if e.column_type != a.column_type {
        out.push(diff(
            format!("{}.type", path),
            &e.column_type,
            &a.column_type,
        ));
    }
    if e.nullable != a.nullable {
        out.push(diff(
            format!("{}.nullable", path),
            &e.nullable.to_string(),
            &a.nullable.to_string(),
        ));
    }
    if e.default != a.default {
        out.push(diff(
            format!("{}.default", path),
            &default_text(&e.default),
            &default_text(&a.default),
        ));
    }
}

fn by_name<T>(items: &[T], key: impl Fn(&T) -> &String) -> BTreeMap<&str, &T> {
    items.iter().map(|i| (key(i).as_str(), i)).collect()
}

fn diff(path: String, expected: &str, actual: &str) -> Difference {
    Difference {
        path,
        expected: expected.to_string(),
        actual: actual.to_string(),
    }
}

fn list(items: &[String]) -> String {
    items.join(",")
}

fn fk_path(table: &str, fk: &ForeignKey) -> String {
    format!("{}.foreign_key({})", table, list(&fk.columns))
}

fn fk_target(fk: &ForeignKey) -> String {
    format!("{}({})", fk.referenced_table, list(&fk.referenced_columns))
}

fn default_text(d: &Option<CanonicalDefault>) -> String {
    match d {
        None => "no default".to_string(),
        Some(d) => format!("{}:{}", d.kind, d.value),
    }
}
