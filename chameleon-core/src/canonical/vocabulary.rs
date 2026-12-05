//! The one place where DSL names, types and defaults become canonical values.
//!
//! The type vocabulary is provisional: E1-19 may change what `int` and
//! `timestamp` mean. Canonical types name the *meaning* (`int32`,
//! `local_datetime`), not the DSL keyword, so such a change alters the digest
//! of affected schemas, as it should, and only this file needs editing.

use crate::ast::{DefaultValue, FieldType};
use crate::sql::naming::{entity_to_table, quote_ident};

use super::model::CanonicalDefault;

/// Storage name of an entity's table, under the current naming rule
/// (`OrderItem` -> `order_items`).
pub fn table_name(entity: &str) -> String {
    entity_to_table(entity)
}

/// Storage name of a field's column. The migration generator emits names
/// unquoted, and unquoted names are folded to lower case by the database, so
/// the canonical name is the ASCII lower-case form.
pub fn column_name(field: &str) -> String {
    field.to_ascii_lowercase()
}

/// True when `name` can be stored as it is: the same rule that
/// `quote_ident` enforces (ASCII, starts with a letter or `_`, at most 63
/// bytes). A longer name would be truncated by PostgreSQL.
pub fn is_storable(name: &str) -> bool {
    quote_ident(name).is_some()
}

/// Engine-neutral name of a field type, matching what the type means today.
pub fn canonical_type(field_type: &FieldType) -> String {
    match field_type {
        FieldType::UUID => "uuid".to_string(),
        // Unbounded text (VARCHAR without length).
        FieldType::String => "string".to_string(),
        // 32-bit today (INTEGER). E1-19 may move `int` to 64-bit.
        FieldType::Int => "int32".to_string(),
        // Arbitrary precision, no declared scale (NUMERIC).
        FieldType::Decimal => "decimal".to_string(),
        FieldType::Bool => "bool".to_string(),
        // Date and time without a zone (TIMESTAMP WITHOUT TIME ZONE).
        FieldType::Timestamp => "local_datetime".to_string(),
        // IEEE 754 double (DOUBLE PRECISION).
        FieldType::Float => "float64".to_string(),
        FieldType::Vector(dim) => format!("vector({})", dim),
        FieldType::Array(inner) => format!("array<{}>", canonical_type(inner)),
    }
}

/// Canonical form of a default value.
///
/// Spellings with the same meaning converge: `uuid()` and `uuid_v4()`,
/// parenthesised forms, `1` and `1.0` on a float column.
pub fn canonical_default(default: &DefaultValue) -> CanonicalDefault {
    let (kind, value) = match default {
        DefaultValue::Now => ("function", "now".to_string()),
        DefaultValue::UUIDv4 => ("function", "uuid_v4".to_string()),
        // The DSL keeps the characters between the quotes as written, and the
        // migration stores them as written too, so no unescaping happens here.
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
        assert_eq!(canonical_type(&FieldType::Int), "int32");
        assert_eq!(canonical_type(&FieldType::Timestamp), "local_datetime");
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
            "array<array<int32>>"
        );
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
        assert_eq!(table_name("OrderItem"), "order_items");
        assert_eq!(column_name("displayName"), "displayname");
        assert!(is_storable("users"));
        assert!(!is_storable(&"a".repeat(64)));
    }
}
