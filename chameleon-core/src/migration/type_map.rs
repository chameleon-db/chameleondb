use crate::ast::{DefaultValue, FieldType};

/// Maps ChameleonDB field types to PostgreSQL column types.
///
/// This is the PostgreSQL side of the type contracts of ADR-0016 and the
/// only place where a PostgreSQL type name appears. `docs/types.md` lists the
/// same mapping; `docs_type_table_matches_the_generator` compares them.
pub fn to_postgres_type(field_type: &FieldType) -> String {
    match field_type {
        FieldType::UUID => "UUID".to_string(),
        FieldType::String => "VARCHAR".to_string(),
        // Signed 64-bit integer.
        FieldType::Int => "BIGINT".to_string(),
        FieldType::Decimal => "NUMERIC".to_string(),
        FieldType::Bool => "BOOLEAN".to_string(),
        // An instant; PostgreSQL stores it in UTC, microsecond precision.
        FieldType::Timestamp => "TIMESTAMPTZ".to_string(),
        FieldType::Float => "DOUBLE PRECISION".to_string(),
        FieldType::Date => "DATE".to_string(),
        // Key order, duplicate keys and whitespace are not preserved.
        FieldType::Json => "JSONB".to_string(),
        FieldType::Vector(dim) => format!("VECTOR({})", dim),
        FieldType::Array(inner) => format!("{}[]", to_postgres_type(inner)),
    }
}

/// Maps ChameleonDB default values to PostgreSQL expressions
pub fn to_postgres_default(default: &DefaultValue) -> String {
    match default {
        DefaultValue::Now => "NOW()".to_string(),
        DefaultValue::UUIDv4 => "gen_random_uuid()".to_string(),
        DefaultValue::StringLiteral(s) => format!("'{}'", s.replace('\'', "''")),
        DefaultValue::BoolLiteral(v) => v.to_string(),
        DefaultValue::IntLiteral(v) => v.to_string(),
        DefaultValue::FloatLiteral(v) => v.to_string(),
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::ast::FieldType;

    #[test]
    fn test_basic_types() {
        assert_eq!(to_postgres_type(&FieldType::UUID), "UUID");
        assert_eq!(to_postgres_type(&FieldType::String), "VARCHAR");
        assert_eq!(to_postgres_type(&FieldType::Int), "BIGINT");
        assert_eq!(to_postgres_type(&FieldType::Decimal), "NUMERIC");
        assert_eq!(to_postgres_type(&FieldType::Bool), "BOOLEAN");
        assert_eq!(to_postgres_type(&FieldType::Timestamp), "TIMESTAMPTZ");
        assert_eq!(to_postgres_type(&FieldType::Date), "DATE");
        assert_eq!(to_postgres_type(&FieldType::Json), "JSONB");
        assert_eq!(to_postgres_type(&FieldType::Float), "DOUBLE PRECISION");
    }

    #[test]
    fn test_vector_type() {
        assert_eq!(to_postgres_type(&FieldType::Vector(384)), "VECTOR(384)");
        assert_eq!(to_postgres_type(&FieldType::Vector(1536)), "VECTOR(1536)");
    }

    #[test]
    fn test_array_type() {
        assert_eq!(
            to_postgres_type(&FieldType::Array(Box::new(FieldType::String))),
            "VARCHAR[]"
        );
        assert_eq!(
            to_postgres_type(&FieldType::Array(Box::new(FieldType::Int))),
            "BIGINT[]"
        );
        assert_eq!(
            to_postgres_type(&FieldType::Array(Box::new(FieldType::Date))),
            "DATE[]"
        );
        assert_eq!(
            to_postgres_type(&FieldType::Array(Box::new(FieldType::Json))),
            "JSONB[]"
        );
    }

    #[test]
    fn test_defaults() {
        assert_eq!(to_postgres_default(&DefaultValue::Now), "NOW()");
        assert_eq!(
            to_postgres_default(&DefaultValue::UUIDv4),
            "gen_random_uuid()"
        );
        assert_eq!(
            to_postgres_default(&DefaultValue::StringLiteral("hello".to_string())),
            "'hello'"
        );
        assert_eq!(
            to_postgres_default(&DefaultValue::BoolLiteral(true)),
            "true"
        );
        assert_eq!(to_postgres_default(&DefaultValue::IntLiteral(42)), "42");
        assert_eq!(to_postgres_default(&DefaultValue::FloatLiteral(3.5)), "3.5");
    }

    /// The value comes decoded from the parser; only `'` is doubled, because
    /// PostgreSQL (with `standard_conforming_strings`, the default since 9.1)
    /// reads a backslash in a plain string literal as itself.
    #[test]
    fn string_defaults_are_written_as_their_decoded_value() {
        let schema = crate::parser::parse_schema(
            r#"entity E { id: uuid primary, s: string default "it's \"q\" C:\\t", }"#,
        )
        .unwrap();
        let default = schema.get_entity("E").unwrap().fields["s"]
            .default
            .clone()
            .unwrap();
        assert_eq!(to_postgres_default(&default), r#"'it''s "q" C:\t'"#);
    }

    /// `docs/types.md` documents every scalar DSL type with its PostgreSQL
    /// mapping and canonical name. The table between the `type-table`
    /// markers must match the generator and `canonical::vocabulary`.
    #[test]
    fn docs_type_table_matches_the_generator() {
        let path = std::path::Path::new(env!("CARGO_MANIFEST_DIR")).join("../docs/types.md");
        let doc = std::fs::read_to_string(&path).expect("docs/types.md");
        let table = doc
            .split("<!-- type-table:start -->")
            .nth(1)
            .and_then(|rest| rest.split("<!-- type-table:end -->").next())
            .expect("type-table markers in docs/types.md");

        let unquote = |cell: &str| cell.trim().trim_matches('`').to_string();
        let mut documented = Vec::new();
        for line in table
            .lines()
            .map(str::trim)
            .filter(|l| l.starts_with("| `"))
        {
            let cells: Vec<&str> = line.trim_matches('|').split('|').collect();
            assert_eq!(cells.len(), 4, "row must have 4 cells: {}", line);
            documented.push((unquote(cells[0]), unquote(cells[2]), unquote(cells[3])));
        }

        let dsl = [
            ("uuid", FieldType::UUID),
            ("string", FieldType::String),
            ("int", FieldType::Int),
            ("decimal", FieldType::Decimal),
            ("float", FieldType::Float),
            ("bool", FieldType::Bool),
            ("timestamp", FieldType::Timestamp),
            ("date", FieldType::Date),
            ("json", FieldType::Json),
        ];
        let expected: Vec<(String, String, String)> = dsl
            .iter()
            .map(|(name, t)| {
                (
                    name.to_string(),
                    to_postgres_type(t),
                    crate::canonical::vocabulary::canonical_type(t),
                )
            })
            .collect();
        assert_eq!(
            documented, expected,
            "docs/types.md and the generator disagree"
        );

        // Every keyword of the grammar is in the list above.
        let source = crate::parse_schema(
            "entity E { id: uuid primary, a: string, b: int, c: decimal, d: float, e: bool, f: timestamp, g: date, h: json, }",
        )
        .unwrap();
        assert_eq!(source.entities[0].fields.len(), dsl.len());
    }
}
