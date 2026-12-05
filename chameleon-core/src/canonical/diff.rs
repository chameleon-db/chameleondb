//! Structural comparison of the storage sections of two canonical schemas.
//!
//! A database can only be compared on what it can hold, so this compares
//! `storage` and ignores `logical` and `unsupported`. The result is sorted.

use std::collections::BTreeMap;
use std::fmt;

use super::model::{CanonicalDefault, CanonicalSchema, Column, ForeignKey, Table};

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
        )
    }
}

const ABSENT: &str = "absent";
const PRESENT: &str = "present";

/// Differences in the storage section, `expected` against `actual`.
pub fn diff_storage(expected: &CanonicalSchema, actual: &CanonicalSchema) -> Vec<Difference> {
    let mut out = Vec::new();
    let exp = by_name(&expected.storage.tables, |t| &t.name);
    let act = by_name(&actual.storage.tables, |t| &t.name);

    for (name, e) in &exp {
        match act.get(name) {
            None => out.push(diff(name.to_string(), PRESENT, ABSENT)),
            Some(a) => diff_table(e, a, &mut out),
        }
    }
    for name in act.keys().filter(|n| !exp.contains_key(*n)) {
        out.push(diff(name.to_string(), ABSENT, PRESENT));
    }
    out.sort();
    out
}

fn diff_table(e: &Table, a: &Table, out: &mut Vec<Difference>) {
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
    for fk in e
        .foreign_keys
        .iter()
        .filter(|fk| !a.foreign_keys.contains(fk))
    {
        out.push(diff(fk_path(&e.name, fk), &fk_target(fk), ABSENT));
    }
    for fk in a
        .foreign_keys
        .iter()
        .filter(|fk| !e.foreign_keys.contains(fk))
    {
        out.push(diff(fk_path(&e.name, fk), ABSENT, &fk_target(fk)));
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
