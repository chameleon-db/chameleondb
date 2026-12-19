use super::errors::TypeCheckError;
use crate::ast::{BackendAnnotation, DefaultValue, FieldType, Schema};

/// Validates primary key constraints
pub fn check_primary_keys(schema: &Schema) -> Vec<TypeCheckError> {
    let mut errors = Vec::new();

    for entity in &schema.entities {
        let primary_keys: Vec<String> = entity
            .sorted_fields()
            .into_iter()
            .filter(|field| field.primary_key)
            .map(|field| field.name.clone())
            .collect();

        let primary = &entity.storage.primary;
        if entity.storage.keyless && (!primary.is_empty() || !primary_keys.is_empty()) {
            errors.push(TypeCheckError::InvalidDeclaration {
                path: format!("{}.#keyless", entity.name),
                reason: "keyless cannot be combined with a primary key".into(),
            });
        }
        if !primary.is_empty() {
            if !primary_keys.is_empty() {
                errors.push(TypeCheckError::InvalidDeclaration {
                    path: format!("{}.#primary", entity.name),
                    reason: format!(
                        "entity primary key conflicts with field primary '{}.{}'",
                        entity.name,
                        primary_keys.join(", ")
                    ),
                });
            }
            validate_key(entity, primary, "#primary", &mut errors);
        } else {
            match primary_keys.len() {
                0 if entity.storage.keyless => {}
                0 => errors.push(TypeCheckError::MissingPrimaryKey {
                    entity: entity.name.clone(),
                }),
                1 => {} // Ok
                _ => errors.push(TypeCheckError::MultiplePrimaryKeys {
                    entity: entity.name.clone(),
                    fields: primary_keys,
                }),
            }
        }
        for (i, key) in entity.storage.unique.iter().enumerate() {
            validate_key(entity, key, &format!("#unique{}", i + 1), &mut errors);
        }
    }

    errors
}

fn validate_key(
    entity: &crate::ast::Entity,
    key: &[String],
    item: &str,
    errors: &mut Vec<TypeCheckError>,
) {
    let mut seen = std::collections::BTreeSet::new();
    let mut invalid = |reason| {
        errors.push(TypeCheckError::InvalidDeclaration {
            path: format!("{}.{item}", entity.name),
            reason,
        })
    };
    if key.len() < 2 {
        invalid("expected at least two fields".into());
    }
    for name in key {
        if !entity.fields.contains_key(name) {
            invalid(format!("unknown field '{}.{name}'", entity.name));
        } else if !seen.insert(name) {
            invalid(format!("duplicate field '{}.{name}'", entity.name));
        }
    }
}

/// Validates modifier combinations that make no sense together
pub fn check_field_modifiers(schema: &Schema) -> Vec<TypeCheckError> {
    let mut errors = Vec::new();

    for entity in &schema.entities {
        for field in entity.sorted_fields() {
            // A primary key is always NOT NULL in PostgreSQL
            if (field.primary_key || entity.storage.primary.contains(&field.name)) && field.nullable
            {
                errors.push(TypeCheckError::NullablePrimaryKey {
                    entity: entity.name.clone(),
                    field: field.name.clone(),
                });
            }

            if has_zero_dimension_vector(&field.field_type) {
                errors.push(TypeCheckError::InvalidVectorDimension {
                    entity: entity.name.clone(),
                    field: field.name.clone(),
                });
            }
        }
    }

    errors
}

fn has_zero_dimension_vector(field_type: &FieldType) -> bool {
    match field_type {
        FieldType::Vector(0) => true,
        FieldType::Array(inner) => has_zero_dimension_vector(inner),
        _ => false,
    }
}

/// Validates backend annotation consistency
pub fn check_annotations(schema: &Schema) -> Vec<TypeCheckError> {
    let mut errors = Vec::new();

    for entity in &schema.entities {
        for field in entity.sorted_fields() {
            if let Some(annotation) = &field.backend {
                // 1. @vector solo con tipo vector(N)
                if *annotation == BackendAnnotation::Vector
                    && !matches!(field.field_type, FieldType::Vector(_))
                {
                    errors.push(TypeCheckError::InvalidVectorAnnotation {
                        entity: entity.name.clone(),
                        field: field.name.clone(),
                        actual_type: format!("{:?}", field.field_type),
                    });
                }

                // 2. Primary keys no pueden tener annotations
                if field.primary_key || entity.storage.primary.contains(&field.name) {
                    errors.push(TypeCheckError::AnnotationOnConstrainedField {
                        entity: entity.name.clone(),
                        field: field.name.clone(),
                        constraint: "primary".to_string(),
                        annotation: format!("{:?}", annotation).to_lowercase(),
                    });
                }

                // 3. Unique fields no pueden tener annotations
                if field.unique
                    || entity
                        .storage
                        .unique
                        .iter()
                        .any(|key| key.contains(&field.name))
                {
                    errors.push(TypeCheckError::AnnotationOnConstrainedField {
                        entity: entity.name.clone(),
                        field: field.name.clone(),
                        constraint: "unique".to_string(),
                        annotation: format!("{:?}", annotation).to_lowercase(),
                    });
                }
            }
        }
    }

    errors
}

/// Validates default value compatibility with field types.
pub fn check_defaults(schema: &Schema) -> Vec<TypeCheckError> {
    let mut errors = Vec::new();

    for entity in &schema.entities {
        for field in entity.sorted_fields() {
            let Some(default) = &field.default else {
                continue;
            };

            match (&field.field_type, default) {
                (FieldType::Timestamp, DefaultValue::Now) => {}
                (FieldType::UUID, DefaultValue::UUIDv4) => {}
                (FieldType::String, DefaultValue::StringLiteral(_)) => {}
                (FieldType::Bool, DefaultValue::BoolLiteral(_)) => {}
                (FieldType::Int, DefaultValue::IntLiteral(_)) => {}
                (FieldType::Decimal, DefaultValue::FloatLiteral(_)) => {}
                (FieldType::Decimal, DefaultValue::IntLiteral(_)) => {}
                (FieldType::Float, DefaultValue::FloatLiteral(_)) => {}
                (FieldType::Float, DefaultValue::IntLiteral(_)) => {}
                (_, DefaultValue::Now) => errors.push(TypeCheckError::UnsupportedDefaultFunction {
                    entity: entity.name.clone(),
                    field: field.name.clone(),
                    field_type: format!("{:?}", field.field_type),
                    function: "now()".to_string(),
                }),
                (_, DefaultValue::UUIDv4) => {
                    errors.push(TypeCheckError::UnsupportedDefaultFunction {
                        entity: entity.name.clone(),
                        field: field.name.clone(),
                        field_type: format!("{:?}", field.field_type),
                        function: "uuid()".to_string(),
                    })
                }
                _ => errors.push(TypeCheckError::InvalidDefaultValue {
                    entity: entity.name.clone(),
                    field: field.name.clone(),
                    field_type: format!("{:?}", field.field_type),
                    default: format!("{:?}", default),
                }),
            }
        }
    }

    errors
}
