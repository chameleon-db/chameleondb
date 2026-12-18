//! The one place where DSL names, types and defaults become canonical values.
//!
//! Canonical types name the *meaning* of a DSL type (ADR-0016), not its
//! keyword: `int` is `int64`, `timestamp` is `instant`. If a DSL type ever
//! changes meaning, only this file changes, and so do the digests of the
//! schemas that use it.
//!
//! The canonical vocabulary is wider than the DSL (ADR-0016, decision 3):
//! `int32`, `int16`, `local_datetime`, `time` and `bytes` are reserved for a
//! catalog front-end that reports database columns the DSL cannot declare.
//! See [`CATALOG_ONLY_TYPES`].

use crate::ast::{DefaultValue, FieldType};
use crate::ast::{Entity, Naming};
use crate::sql::naming::{entity_to_table, pascal_to_snake};

use super::model::CanonicalDefault;

/// Explicit identifiers retain their spelling. Implicit column names
/// preserve the pre-chm2 folding rule.
pub fn table_name(entity: &Entity, naming: Naming) -> String {
    entity
        .storage
        .table
        .clone()
        .unwrap_or_else(|| match naming {
            Naming::Plural => entity_to_table(&entity.name),
            Naming::Exact => pascal_to_snake(&entity.name),
        })
}

pub fn column_name(entity: &Entity, field: &str) -> String {
    entity
        .storage
        .columns
        .get(field)
        .cloned()
        .unwrap_or_else(|| field.to_ascii_lowercase())
}

pub fn is_storable(name: &str) -> bool {
    !name.is_empty() && name.len() <= 63 && !name.contains(['\0', '"'])
}

/// Engine-neutral name of a field type, matching what the type means today.
pub fn canonical_type(field_type: &FieldType) -> String {
    match field_type {
        FieldType::UUID => "uuid".to_string(),
        // Unbounded text (VARCHAR without length).
        FieldType::String => "string".to_string(),
        // Signed 64-bit integer (ADR-0016).
        FieldType::Int => "int64".to_string(),
        // Arbitrary precision, no declared scale (NUMERIC).
        FieldType::Decimal => "decimal".to_string(),
        FieldType::Bool => "bool".to_string(),
        // An instant on the UTC timeline (ADR-0016).
        FieldType::Timestamp => "instant".to_string(),
        // A calendar date, no time of day, no zone.
        FieldType::Date => "date".to_string(),
        // A JSON value, compared as JSON.
        FieldType::Json => "json".to_string(),
        // IEEE 754 double (DOUBLE PRECISION).
        FieldType::Float => "float64".to_string(),
        FieldType::Vector(dim) => format!("vector({})", dim),
        FieldType::Array(inner) => format!("array<{}>", canonical_type(inner)),
    }
}

/// Canonical type names that no DSL type produces today. They describe
/// database columns for a future catalog front-end (E2-02); a DSL type must
/// never map to one of them without a new ADR. Only tests read it until the
/// catalog front-end exists.
#[allow(dead_code)]
pub const CATALOG_ONLY_TYPES: &[&str] = &["int16", "int32", "local_datetime", "time", "bytes"];

/// Canonical form of a default value.
///
/// Spellings with the same meaning converge: `uuid()` and `uuid_v4()`,
/// parenthesised forms, `1` and `1.0` on a float column.
pub fn canonical_default(default: &DefaultValue) -> CanonicalDefault {
    let (kind, value) = match default {
        DefaultValue::Now => ("function", "now".to_string()),
        DefaultValue::UUIDv4 => ("function", "uuid_v4".to_string()),
        // The parser has already decoded the escapes, so this is the value the
        // database stores.
        DefaultValue::StringLiteral(s) => ("string", s.clone()),
        DefaultValue::BoolLiteral(b) => ("bool", b.to_string()),
        DefaultValue::IntLiteral(n) => ("number", n.to_string()),
        DefaultValue::FloatLiteral(f) => ("number", canonical_number(*f)),
    };
    CanonicalDefault {
        kind: kind.to_string(),
        value,
    }
}

/// Shortest decimal text that reads back as the same `f64`, without exponent;
/// integral values print without a fraction and `-0` prints as `0`.
fn canonical_number(f: f64) -> String {
    if f == 0.0 {
        return "0".to_string();
    }
    // `Display` for f64 is the shortest round-trip form and never uses an
    // exponent, so `1.0` -> "1", `0.5` -> "0.5", `1e21` -> "1000...0".
    f.to_string()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn types_are_engine_neutral_and_explicit() {
        assert_eq!(canonical_type(&FieldType::Int), "int64");
        assert_eq!(canonical_type(&FieldType::Timestamp), "instant");
        assert_eq!(canonical_type(&FieldType::Date), "date");
        assert_eq!(canonical_type(&FieldType::Json), "json");
        assert_eq!(canonical_type(&FieldType::Float), "float64");
        assert_eq!(canonical_type(&FieldType::String), "string");
        assert_eq!(canonical_type(&FieldType::Decimal), "decimal");
        assert_eq!(canonical_type(&FieldType::Bool), "bool");
        assert_eq!(canonical_type(&FieldType::UUID), "uuid");
        assert_eq!(canonical_type(&FieldType::Vector(3)), "vector(3)");
        assert_eq!(
            canonical_type(&FieldType::Array(Box::new(FieldType::Array(Box::new(
                FieldType::Int
            ))))),
            "array<array<int64>>"
        );
    }

    #[test]
    fn catalog_only_types_are_not_produced_by_the_dsl() {
        let dsl = [
            FieldType::UUID,
            FieldType::String,
            FieldType::Int,
            FieldType::Decimal,
            FieldType::Bool,
            FieldType::Timestamp,
            FieldType::Float,
            FieldType::Date,
            FieldType::Json,
        ];
        for t in dsl {
            let name = canonical_type(&t);
            assert!(
                !CATALOG_ONLY_TYPES.contains(&name.as_str()),
                "{:?} -> {}",
                t,
                name
            );
        }
    }

    #[test]
    fn numbers_have_one_spelling() {
        assert_eq!(canonical_number(1.0), "1");
        assert_eq!(canonical_number(-0.0), "0");
        assert_eq!(canonical_number(0.5), "0.5");
        assert_eq!(canonical_number(-2.25), "-2.25");
        assert_eq!(canonical_number(0.1 + 0.2), "0.30000000000000004");
        assert_eq!(canonical_number(1e21), "1000000000000000000000");
        assert_eq!(
            canonical_default(&DefaultValue::IntLiteral(1)),
            canonical_default(&DefaultValue::FloatLiteral(1.0))
        );
    }

    #[test]
    fn default_function_aliases_converge() {
        let d = canonical_default(&DefaultValue::UUIDv4);
        assert_eq!((d.kind.as_str(), d.value.as_str()), ("function", "uuid_v4"));
        let d = canonical_default(&DefaultValue::Now);
        assert_eq!((d.kind.as_str(), d.value.as_str()), ("function", "now"));
    }

    #[test]
    fn string_and_number_defaults_never_collide() {
        assert_ne!(
            canonical_default(&DefaultValue::StringLiteral("1".into())),
            canonical_default(&DefaultValue::IntLiteral(1))
        );
        assert_ne!(
            canonical_default(&DefaultValue::StringLiteral("true".into())),
            canonical_default(&DefaultValue::BoolLiteral(true))
        );
    }

    #[test]
    fn names_follow_the_storage_rules() {
        let entity = Entity::new("OrderItem".into());
        assert_eq!(table_name(&entity, Naming::Plural), "order_items");
        assert_eq!(column_name(&entity, "displayName"), "displayname");
        assert!(is_storable("users"));
        assert!(!is_storable(&"a".repeat(64)));
    }
}
