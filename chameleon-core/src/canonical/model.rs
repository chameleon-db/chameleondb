//! Data types of the canonical schema model, format `chm2`.
//!
//! Every struct declares its fields in alphabetical order of their serialized
//! names, and every collection is kept sorted by the builder. The encoder
//! sorts object keys anyway; declaring them in order keeps the output correct
//! even if `serde_json` is ever built with `preserve_order`.

use serde::Serialize;

/// Canonical form of a schema. Build it with [`super::canonicalize`].
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct CanonicalSchema {
    /// Format identifier, also hashed, so documents of different formats never
    /// share a digest.
    pub format: String,
    /// Names and navigation that exist only in ChameleonDB, not in a database.
    pub logical: Logical,
    /// What a database created from the schema contains, for the subset.
    pub storage: Storage,
    /// Constructs of the input that the subset does not cover. They are part
    /// of the digest, so two schemas that differ only here still differ.
    pub unsupported: Vec<Unsupported>,
}

/// Storage section: tables as a database holds them.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct Storage {
    /// Sorted by name.
    pub tables: Vec<Table>,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct Table {
    /// Sorted by name. Column order is not semantic in `chm2`.
    pub columns: Vec<Column>,
    /// Sorted, without duplicates.
    pub foreign_keys: Vec<ForeignKey>,
    /// Storage name of the table.
    pub name: String,
    /// Columns of the primary key, in key order. Empty when there is none.
    pub primary_key: Vec<String>,
    /// Unique constraints, each a list of columns in key order; sorted.
    pub unique: Vec<Vec<String>>,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct Column {
    pub default: Option<CanonicalDefault>,
    pub name: String,
    pub nullable: bool,
    /// Engine-neutral type name, see `vocabulary::canonical_type`.
    #[serde(rename = "type")]
    pub column_type: String,
}

/// A default value. `value` is always a string so that the encoded document
/// never contains floating-point numbers.
#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize)]
pub struct CanonicalDefault {
    /// `function`, `string`, `number` or `bool`.
    pub kind: String,
    pub value: String,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize)]
pub struct ForeignKey {
    /// Referencing columns, paired by position with `referenced_columns`.
    pub columns: Vec<String>,
    pub on_delete: Option<Action>,
    pub on_update: Option<Action>,
    pub referenced_columns: Vec<String>,
    pub referenced_table: String,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Serialize)]
#[serde(rename_all = "lowercase")]
pub enum Action {
    Cascade,
    Restrict,
    #[serde(rename = "set null")]
    SetNull,
    #[serde(rename = "set default")]
    SetDefault,
    #[serde(rename = "no action")]
    NoAction,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
#[serde(rename_all = "lowercase")]
pub enum Naming {
    Plural,
    Exact,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct LogicalField {
    pub column: String,
    pub entity: String,
    pub name: String,
}

/// Logical section: entity and relation names used by the runtime API.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct Logical {
    /// Sorted by entity name.
    pub entities: Vec<EntityName>,
    /// Sorted by (entity, name).
    pub fields: Vec<LogicalField>,
    pub naming: Naming,
    /// Sorted by (entity, name).
    pub relations: Vec<LogicalRelation>,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize)]
pub struct EntityName {
    pub name: String,
    pub table: String,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize)]
pub struct LogicalRelation {
    pub entity: String,
    /// `has_many` or `belongs_to`.
    pub kind: String,
    pub name: String,
    pub source_columns: Option<Vec<String>>,
    pub target: String,
    pub target_columns: Option<Vec<String>>,
}

/// A construct the subset does not represent. Listed, never dropped.
#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize)]
pub struct Unsupported {
    pub construct: String,
    pub detail: String,
    /// `Entity`, `Entity.field` or `Entity.relation`.
    pub path: String,
}
