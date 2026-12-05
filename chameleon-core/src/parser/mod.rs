use crate::ast::Schema;
use crate::error::{ChameleonError, ParseErrorDetail};

// Incluir el módulo parser generado por lalrpop
#[allow(clippy::all)]
pub mod schema {
    include!(concat!(env!("OUT_DIR"), "/parser/schema.rs"));
}

pub fn parse_schema(input: &str) -> Result<Schema, ChameleonError> {
    match schema::SchemaParser::new().parse(input) {
        Ok(schema) => Ok(schema),
        Err(e) => {
            let err: ChameleonError = e.into();
            Err(enhance_parse_error(err, input))
        }
    }
}

/// Convert byte offset to (line, column) in source text
fn offset_to_position(source: &str, offset: usize) -> (usize, usize) {
    let mut line = 1;
    let mut column = 1;
    
    for (i, ch) in source.chars().enumerate() {
        if i >= offset {
            break;
        }
        if ch == '\n' {
            line += 1;
            column = 1;
        } else {
            column += 1;
        }
    }
    
    (line, column)
}

/// Extract a snippet of source code around a position
fn extract_snippet(source: &str, line: usize, column: usize) -> String {
    let lines: Vec<&str> = source.lines().collect();
    
    if line == 0 || line > lines.len() {
        return String::new();
    }
    
    let target_line = lines[line - 1];
    let mut snippet = String::new();
    
    // Line number with proper padding
    let line_num_width = format!("{}", line).len().max(3);
    
    // Show the line with the error
    snippet.push_str(&format!("{:>width$} │ {}\n", line, target_line, width = line_num_width));
    
    // Show the error pointer
    snippet.push_str(&format!("{:>width$} │ ", "", width = line_num_width));
    for _ in 0..(column - 1) {
        snippet.push(' ');
    }
    
    // Calculate how many characters to underline
    let token_len = target_line[column - 1..]
        .chars()
        .take_while(|c| !c.is_whitespace() && *c != ',' && *c != '{' && *c != '}')
        .count()
        .max(1);
    
    for _ in 0..token_len {
        snippet.push('^');
    }
    
    snippet
}

/// Enhance parse error with source context
fn enhance_parse_error(
    err: ChameleonError, 
    source: &str
) -> ChameleonError {
    match err {
        ChameleonError::ParseError(mut detail) => {
            // If we have a column but line is 1, we need to recalculate
            if detail.line == 1 && detail.column > 1 {
                let (line, col) = offset_to_position(source, detail.column - 1);
                detail.line = line;
                detail.column = col;
            }
            
            // Add snippet
            let snippet = extract_snippet(source, detail.line, detail.column);
            detail.snippet = Some(snippet);
            
            // Add suggestions based on common mistakes
            detail = add_suggestions(detail);
            
            ChameleonError::ParseError(detail)
        }
        other => other,
    }
}

/// Add helpful suggestions based on error patterns
fn add_suggestions(mut detail: ParseErrorDetail) -> ParseErrorDetail {
    // Check for common typos in keywords
    if let Some(token) = &detail.token {
        let token_clean = token.replace("Token(", "").replace(")", "").replace("\"", "");
        let token_lower = token_clean.to_lowercase();
        
        // Typos in 'entity'
        // The token prints as `Token(<id>, "<text>")`; compare the text.
        let token_text = token_lower.rsplit(", ").next().unwrap_or(&token_lower).trim();
        if token_text == "entity" {
            // The keyword itself, spelled right: no typo to suggest.
        } else if token_lower.contains("entiy") 
            || token_lower.contains("enity")
            || token_lower.contains("entit")
            || token_lower == "entiy" {
            detail.suggestion = Some("Did you mean 'entity'?".to_string());
        }
        // Typos in 'primary'
        else if token_lower.contains("primry") 
            || token_lower.contains("pirmary")
            || token_lower.contains("primari") {
            detail.suggestion = Some("Did you mean 'primary'?".to_string());
        }
        // Typos in 'unique'
        else if token_lower.contains("uniqu") && !token_lower.contains("unique") {
            detail.suggestion = Some("Did you mean 'unique'?".to_string());
        }
        // Typos in 'nullable'
        else if token_lower.contains("nullabe") || token_lower.contains("nulable") {
            detail.suggestion = Some("Did you mean 'nullable'?".to_string());
        }
    }
    
    // Check for common syntax mistakes based on message
    if detail.message.contains("expected one of") && detail.message.contains("\":\"") {
        if detail.suggestion.is_none() {
            detail.suggestion = Some(
                "Fields must have a type after the colon.\nExample: name: string".to_string()
            );
        }
    } 
    else if detail.message.contains("expected one of") && detail.message.contains("\"{\"") {
        if detail.suggestion.is_none() {
            detail.suggestion = Some(
                "Entity definitions must have an opening brace.\nExample: entity User {".to_string()
            );
        }
    }
    else if detail.message.contains("expected one of") && detail.message.contains("\"}\"") {
        if detail.suggestion.is_none() {
            detail.suggestion = Some(
                "Missing closing brace. Check that all entities are properly closed.".to_string()
            );
        }
    }
    else if detail.message.contains("Unexpected end of file") {
        if detail.suggestion.is_none() {
            detail.suggestion = Some(
                "The file ended unexpectedly. You may be missing a closing brace }".to_string()
            );
        }
    }
    
    detail
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::ast::{BackendAnnotation, DefaultValue, FieldType, RelationKind};
    use pretty_assertions::assert_eq;

    #[test]
    fn test_simple_entity() {
        let input = r#"
            entity User {
                id: uuid primary,
                email: string unique,
                age: int,
            }
        "#;
        
        let schema = parse_schema(input).unwrap();
        assert_eq!(schema.entities.len(), 1);
        
        let user = schema.get_entity("User").unwrap();
        assert_eq!(user.fields.len(), 3);
        assert!(user.fields.get("id").unwrap().primary_key);
        assert!(user.fields.get("email").unwrap().unique);
    }

    #[test]
    fn test_with_relations() {
        let input = r#"
            entity User {
                id: uuid primary,
                email: string,
                orders: [Order] via user_id,
            }
            
            entity Order {
                id: uuid primary,
                total: decimal,
                user: User,
            }
        "#;
        
        let schema = parse_schema(input).unwrap();
        assert_eq!(schema.entities.len(), 2);
        
        let user = schema.get_entity("User").unwrap();
        assert_eq!(user.relations.len(), 1);
        
        let orders_rel = user.relations.get("orders").unwrap();
        assert_eq!(orders_rel.target_entity, "Order");
    }

    #[test]
fn test_backend_annotations() {
    let input = r#"
        entity User {
            id: uuid primary,
            email: string unique,
            session_token: string @cache,
            monthly_spent: decimal @olap,
        }
    "#;
    
    let schema = parse_schema(input).unwrap();
    let user = schema.get_entity("User").unwrap();
    
    // Fields sin anotación son OLTP implícito
    let id = user.fields.get("id").unwrap();
    assert!(id.backend.is_none());  // None = OLTP implícito
    
    // @cache
    let session = user.fields.get("session_token").unwrap();
    assert_eq!(session.backend, Some(BackendAnnotation::Cache));
    
    // @olap
    let spent = user.fields.get("monthly_spent").unwrap();
    assert_eq!(spent.backend, Some(BackendAnnotation::OLAP));
}

#[test]
fn test_vector_type() {
    let input = r#"
        entity Product {
            id: uuid primary,
            embedding: vector(1536) @vector,
        }
    "#;
    
    let schema = parse_schema(input).unwrap();
    let product = schema.get_entity("Product").unwrap();
    
    let embedding = product.fields.get("embedding").unwrap();
    assert_eq!(embedding.field_type, FieldType::Vector(1536));
    assert_eq!(embedding.backend, Some(BackendAnnotation::Vector));
}

#[test]
fn test_typed_defaults() {
    let input = r#"
        entity User {
            id: uuid primary default uuid_v4(),
            active: bool default true,
            retries: int default 3,
            score: float default 4.2,
            created_at: timestamp default now(),
            nickname: string default "new-user",
        }
    "#;

    let schema = parse_schema(input).unwrap();
    let user = schema.get_entity("User").unwrap();

    assert_eq!(user.fields.get("id").unwrap().default, Some(DefaultValue::UUIDv4));
    assert_eq!(user.fields.get("active").unwrap().default, Some(DefaultValue::BoolLiteral(true)));
    assert_eq!(user.fields.get("retries").unwrap().default, Some(DefaultValue::IntLiteral(3)));
    assert_eq!(user.fields.get("score").unwrap().default, Some(DefaultValue::FloatLiteral(4.2)));
    assert_eq!(user.fields.get("created_at").unwrap().default, Some(DefaultValue::Now));
    assert_eq!(user.fields.get("nickname").unwrap().default, Some(DefaultValue::StringLiteral("new-user".to_string())));
}

#[test]
fn test_prisma_style_default_parentheses() {
    let input = r#"
        entity FeatureFlag {
            id: uuid primary default(uuid()),
            enabled: bool default(true),
            max_uses: int default(10),
            title: string default("beta"),
            created_at: timestamp default(now()),
        }
    "#;

    let schema = parse_schema(input).unwrap();
    let flag = schema.get_entity("FeatureFlag").unwrap();

    assert_eq!(flag.fields.get("id").unwrap().default, Some(DefaultValue::UUIDv4));
    assert_eq!(flag.fields.get("enabled").unwrap().default, Some(DefaultValue::BoolLiteral(true)));
    assert_eq!(flag.fields.get("max_uses").unwrap().default, Some(DefaultValue::IntLiteral(10)));
    assert_eq!(flag.fields.get("title").unwrap().default, Some(DefaultValue::StringLiteral("beta".to_string())));
    assert_eq!(flag.fields.get("created_at").unwrap().default, Some(DefaultValue::Now));
}

#[test]
fn test_array_types() {
    let input = r#"
        entity UserAnalytics {
            id: uuid primary,
            tags: [string],
            scores: [decimal],
        }
    "#;
    
    let schema = parse_schema(input).unwrap();
    let analytics = schema.get_entity("UserAnalytics").unwrap();
    
    let tags = analytics.fields.get("tags").unwrap();
    assert_eq!(tags.field_type, FieldType::Array(Box::new(FieldType::String)));
    
    let scores = analytics.fields.get("scores").unwrap();
    assert_eq!(scores.field_type, FieldType::Array(Box::new(FieldType::Decimal)));
}

#[test]
fn test_complex_multi_backend_schema() {
    let input = r#"
        entity Product {
            id: uuid primary,
            name: string,
            price: decimal,
            views_today: int @cache,
            monthly_sales: decimal @olap,
            embedding: vector(384) @vector,
            tags: [string],
        }
    "#;
    
    let schema = parse_schema(input).unwrap();
    let product = schema.get_entity("Product").unwrap();
    
    // Verify field count
    assert_eq!(product.fields.len(), 7);
    
    // Verify mixed backends
    assert!(product.fields.get("id").unwrap().backend.is_none());           // OLTP implicit
    assert_eq!(product.fields.get("views_today").unwrap().backend, Some(BackendAnnotation::Cache));
    assert_eq!(product.fields.get("monthly_sales").unwrap().backend, Some(BackendAnnotation::OLAP));
    assert_eq!(product.fields.get("embedding").unwrap().backend, Some(BackendAnnotation::Vector));
    
    // Verify types
    assert_eq!(product.fields.get("embedding").unwrap().field_type, FieldType::Vector(384));
    assert_eq!(product.fields.get("tags").unwrap().field_type, FieldType::Array(Box::new(FieldType::String)));
}

// ─── ADR-0016 phase 1 ───

#[test]
fn test_parse_date_and_json_types() {
    let schema = parse_schema(
        "entity E { id: uuid primary, d: date, j: json nullable, ds: [date], js: [json], }",
    )
    .unwrap();
    let e = &schema.entities[0];
    assert_eq!(e.fields["d"].field_type, FieldType::Date);
    assert_eq!(e.fields["j"].field_type, FieldType::Json);
    assert!(e.fields["j"].nullable);
    assert_eq!(e.fields["ds"].field_type, FieldType::Array(Box::new(FieldType::Date)));
    assert_eq!(e.fields["js"].field_type, FieldType::Array(Box::new(FieldType::Json)));
}

#[test]
fn test_type_keywords_are_valid_field_names() {
    // Decision 9: a type keyword is a type only after the ":" of a field.
    for kw in [
        "uuid", "string", "int", "decimal", "bool", "timestamp", "float", "date", "json", "vector",
    ] {
        let src = format!("entity E {{ id: uuid primary, {}: string, }}", kw);
        let schema = parse_schema(&src).unwrap_or_else(|e| panic!("{}: {:?}", kw, e));
        assert_eq!(schema.entities[0].fields[kw].field_type, FieldType::String, "{}", kw);
    }
    let schema = parse_schema("entity E { id: uuid primary, date: date, json: json, vector: vector(2), }").unwrap();
    let e = &schema.entities[0];
    assert_eq!(e.fields["date"].field_type, FieldType::Date);
    assert_eq!(e.fields["json"].field_type, FieldType::Json);
    assert_eq!(e.fields["vector"].field_type, FieldType::Vector(2));
}

#[test]
fn test_type_keywords_are_valid_relation_names_and_foreign_keys() {
    let schema = parse_schema(
        "entity Owner { id: uuid primary, date: [Item] via json, }\n\
         entity Item { id: uuid primary, json: uuid, timestamp: Owner, }",
    )
    .unwrap();
    let owner = &schema.entities[0];
    assert_eq!(owner.relations["date"].kind, RelationKind::HasMany);
    assert_eq!(owner.relations["date"].foreign_key.as_deref(), Some("json"));
    let item = &schema.entities[1];
    assert_eq!(item.relations["timestamp"].kind, RelationKind::BelongsTo);
    assert_eq!(item.relations["timestamp"].target_entity, "Owner");
    assert!(crate::type_check(&schema).is_valid(), "{}", crate::type_check(&schema).error_report());
}

#[test]
fn test_lowercase_type_after_colon_is_a_type_not_a_relation() {
    // `x: date,` is a field of type date; `x: Date,` a relation to `Date`.
    let schema = parse_schema("entity Date { id: uuid primary, }\nentity E { id: uuid primary, a: date, b: Date, }").unwrap();
    let e = &schema.entities[1];
    assert_eq!(e.fields["a"].field_type, FieldType::Date);
    assert_eq!(e.relations["b"].target_entity, "Date");
}

#[test]
fn test_int_literals_cover_the_64_bit_range() {
    for (lit, value) in [
        ("9223372036854775807", i64::MAX),
        ("-9223372036854775808", i64::MIN),
        ("0", 0),
        ("-1", -1),
    ] {
        let src = format!("entity E {{ id: uuid primary, n: int default {}, }}", lit);
        let schema = parse_schema(&src).unwrap();
        assert_eq!(schema.entities[0].fields["n"].default, Some(DefaultValue::IntLiteral(value)), "{}", lit);
    }
}

#[test]
fn test_out_of_range_literals_are_parse_errors_not_panics() {
    let cases = [
        ("n: int default 9223372036854775808", "Integer literal out of range"),
        ("n: int default -9223372036854775809", "Integer literal out of range"),
        ("n: int default 99999999999999999999999999", "Integer literal out of range"),
        ("n: vector(99999999999999999999999999)", "Number out of range"),
    ];
    for (field, message) in cases {
        let src = format!("entity E {{\n    id: uuid primary,\n    {},\n}}", field);
        let result = std::panic::catch_unwind(|| parse_schema(&src));
        let err = result.unwrap_or_else(|_| panic!("parser panicked on {}", field)).unwrap_err();
        match err {
            ChameleonError::ParseError(detail) => {
                assert!(detail.message.contains(message), "{}: {}", field, detail.message);
                assert_eq!(detail.line, 3, "{}: {:?}", field, detail);
            }
            other => panic!("{}: expected a parse error, got {:?}", field, other),
        }
    }
    let huge = format!("entity E {{ id: uuid primary, f: float default {}.0, }}", "9".repeat(400));
    let err = parse_schema(&huge).unwrap_err();
    assert!(err.to_string().contains("not a finite 64-bit float"), "{}", err);
}

#[test]
fn test_expected_list_does_not_repeat_type_keywords_where_a_name_fits() {
    let err = parse_schema("entity A {\n    id: uuid primary,\n\nentity B {\n    id: uuid primary,\n}\n").unwrap_err();
    let ChameleonError::ParseError(detail) = err else { panic!("expected a parse error") };
    assert!(detail.message.contains("expected one of: \"}\""), "{}", detail.message);
    assert!(!detail.message.contains("\"timestamp\""), "{}", detail.message);
    // `entity` is spelled right: no "Did you mean 'entity'?" hint.
    assert_ne!(detail.suggestion.as_deref(), Some("Did you mean 'entity'?"));

    // After ":" a type is expected, and the keywords are listed.
    let err = parse_schema("entity A { id: , }").unwrap_err();
    assert!(err.to_string().contains("\"timestamp\"") || format!("{:?}", err).contains("timestamp"), "{:?}", err);
}
}
