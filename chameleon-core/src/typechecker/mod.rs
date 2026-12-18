mod constraints;
pub mod errors;
mod relations;

use crate::ast::Schema;
use errors::TypeCheckError;
use std::collections::{BTreeMap, HashMap};

/// Result of type checking a schema
#[derive(Debug, Clone)]
pub struct TypeCheckResult {
    pub errors: Vec<TypeCheckError>,
}

impl TypeCheckResult {
    /// Returns true if the schema passed all checks
    pub fn is_valid(&self) -> bool {
        self.errors.is_empty()
    }

    /// Returns a formatted error report
    pub fn error_report(&self) -> String {
        if self.is_valid() {
            return "✅ Schema is valid".to_string();
        }

        let mut report = format!("❌ Found {} error(s):\n\n", self.errors.len());
        for (i, error) in self.errors.iter().enumerate() {
            report.push_str(&format!("  {}. {}\n", i + 1, error));
        }
        report
    }
}

/// Run all type checks on a schema
pub fn type_check(schema: &Schema) -> TypeCheckResult {
    TypeCheckResult {
        errors: checked_model(schema).err().unwrap_or_default(),
    }
}

/// Resolve cross-declaration conflicts once for all validated consumers.
pub(crate) fn checked_model(
    schema: &Schema,
) -> Result<crate::canonical::CanonicalSchema, Vec<TypeCheckError>> {
    let mut errors: Vec<TypeCheckError> = Vec::new();
    let mut entity_names: HashMap<String, Vec<usize>> = HashMap::new();

    // ===== ENTITIES =====
    // Rastrear índices de aparición
    for (i, entity) in schema.entities.iter().enumerate() {
        entity_names.entry(entity.name.clone()).or_default().push(i);
    }

    // Detectar duplicados
    let mut duplicated: Vec<(&String, &Vec<usize>)> = entity_names.iter().collect();
    duplicated.sort_by(|a, b| a.1[0].cmp(&b.1[0]).then_with(|| a.0.cmp(b.0)));
    for (entity_name, indices) in duplicated {
        if indices.len() > 1 {
            // Hay duplicados
            for (pos, &idx) in indices.iter().enumerate() {
                if pos > 0 {
                    // Solo reportar a partir del segundo
                    errors.push(TypeCheckError::DuplicateEntity {
                        entity: entity_name.clone(),
                        first: indices[0] + 1,
                        second: idx + 1,
                    });
                }
            }
        }
    }

    // ===== FIELDS =====
    for entity in &schema.entities {
        let mut field_names: HashMap<String, Vec<usize>> = HashMap::new();

        for (i, field) in entity.sorted_fields().into_iter().enumerate() {
            field_names.entry(field.name.clone()).or_default().push(i);
        }

        let mut named: Vec<(&String, &Vec<usize>)> = field_names.iter().collect();
        named.sort_by(|a, b| a.0.cmp(b.0));
        for (field_name, indices) in named {
            if indices.len() > 1 {
                errors.push(TypeCheckError::DuplicateField {
                    entity: entity.name.clone(),
                    field: field_name.clone(),
                });
            }
        }
    }

    // Storage names (E1-17): what the migration would create must be a
    // valid, distinct identifier. PostgreSQL truncates names longer than 63
    // bytes and folds unquoted names to lower case.
    errors.extend(check_storage_names(schema));

    // Relations
    errors.extend(relations::check_relations(schema));
    errors.extend(relations::check_circular_dependencies(schema));

    // Constraints
    errors.extend(constraints::check_primary_keys(schema));
    errors.extend(constraints::check_field_modifiers(schema));
    errors.extend(constraints::check_annotations(schema));
    errors.extend(constraints::check_defaults(schema));

    if !errors.is_empty() {
        return Err(errors);
    }
    crate::canonical::canonicalize(schema).map_err(|err| {
        let path = match &err {
            crate::canonical::CanonicalError::ConflictingKeys { second, .. } => second.clone(),
            _ => "schema".into(),
        };
        vec![TypeCheckError::InvalidDeclaration {
            path,
            reason: err.to_string(),
        }]
    })
}

/// Reject entities whose table names collide or cannot be stored, and fields
/// whose column names collide after case folding or cannot be stored.
/// Exact duplicates are reported by the duplicate checks above, not here.
fn check_storage_names(schema: &Schema) -> Vec<TypeCheckError> {
    use crate::canonical::vocabulary::{column_name, is_storable, table_name};

    let mut errors = Vec::new();
    let mut tables: BTreeMap<String, &str> = BTreeMap::new();
    for entity in &schema.entities {
        let table = table_name(entity, schema.naming);
        if !is_storable(&table) {
            errors.push(TypeCheckError::InvalidTableName {
                entity: entity.name.clone(),
                len: table.len(),
                table,
            });
            continue;
        }
        match tables.get(&table) {
            Some(first) if *first != entity.name => {
                errors.push(TypeCheckError::TableNameCollision {
                    first: (*first).to_string(),
                    second: entity.name.clone(),
                    table,
                });
            }
            Some(_) => {}
            None => {
                tables.insert(table, &entity.name);
            }
        }
    }

    for entity in &schema.entities {
        let mut columns: BTreeMap<String, &str> = BTreeMap::new();
        for field in entity.sorted_fields() {
            let column = column_name(entity, &field.name);
            if !is_storable(&column) {
                errors.push(TypeCheckError::InvalidColumnName {
                    entity: entity.name.clone(),
                    field: field.name.clone(),
                    len: column.len(),
                });
                continue;
            }
            match columns.get(&column) {
                Some(first) if *first != field.name => {
                    errors.push(TypeCheckError::ColumnNameCollision {
                        entity: entity.name.clone(),
                        first: (*first).to_string(),
                        second: field.name.clone(),
                        column,
                    });
                }
                Some(_) => {}
                None => {
                    columns.insert(column, &field.name);
                }
            }
        }
    }

    errors
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::ast::*;

    // Test helper types: (name, primary, unique, annotation) of a field, etc.
    type FieldSpec<'a> = (&'a str, FieldType, bool, bool, Option<BackendAnnotation>);
    type RelationSpec<'a> = (&'a str, RelationKind, &'a str, Option<&'a str>);
    type EntitySpec<'a> = (&'a str, Vec<FieldSpec<'a>>, Vec<RelationSpec<'a>>);

    // Helper para construir schemas en tests
    fn build_schema(entities: Vec<EntitySpec<'_>>) -> Schema {
        let mut schema = Schema::new();

        for (name, fields, relations) in entities {
            let mut entity = Entity::new(name.to_string());

            for (fname, ftype, primary, unique, annotation) in fields {
                entity.add_field(Field {
                    name: fname.to_string(),
                    field_type: ftype,
                    nullable: false,
                    unique,
                    primary_key: primary,
                    default: None,
                    backend: annotation,
                });
            }

            for (rname, kind, target, fk) in relations {
                entity.add_relation(Relation {
                    name: rname.to_string(),
                    kind,
                    target_entity: target.to_string(),
                    foreign_key: fk.map(|s| s.to_string()),
                    options: Default::default(),
                    through: None,
                });
            }

            schema.add_entity(entity);
        }

        schema
    }

    // ─── VALID SCHEMAS ───

    #[test]
    fn test_valid_simple_schema() {
        let schema = build_schema(vec![(
            "User",
            vec![
                ("id", FieldType::UUID, true, false, None),
                ("email", FieldType::String, false, true, None),
            ],
            vec![],
        )]);

        let result = type_check(&schema);
        assert!(result.is_valid(), "{}", result.error_report());
    }

    #[test]
    fn test_valid_schema_with_relations() {
        let schema = build_schema(vec![
            (
                "User",
                vec![
                    ("id", FieldType::UUID, true, false, None),
                    ("email", FieldType::String, false, true, None),
                ],
                vec![("orders", RelationKind::HasMany, "Order", Some("user_id"))],
            ),
            (
                "Order",
                vec![
                    ("id", FieldType::UUID, true, false, None),
                    ("user_id", FieldType::UUID, false, false, None),
                    ("total", FieldType::Decimal, false, false, None),
                ],
                vec![("user", RelationKind::BelongsTo, "User", None)],
            ),
        ]);

        let result = type_check(&schema);
        assert!(result.is_valid(), "{}", result.error_report());
    }

    #[test]
    fn test_belongs_to_without_a_resolvable_key_is_rejected() {
        let schema = build_schema(vec![
            (
                "User",
                vec![("id", FieldType::UUID, true, false, None)],
                vec![],
            ),
            (
                "Post",
                vec![("id", FieldType::UUID, true, false, None)],
                vec![("author", RelationKind::BelongsTo, "User", None)],
            ),
        ]);

        let result = type_check(&schema);
        assert!(
            result
                .errors
                .iter()
                .any(|e| matches!(e, TypeCheckError::InvalidBelongsTo { .. })),
            "{}",
            result.error_report()
        );
    }

    #[test]
    fn test_belongs_to_key_type_must_match_target_primary_key() {
        let schema = build_schema(vec![
            (
                "User",
                vec![("id", FieldType::UUID, true, false, None)],
                vec![],
            ),
            (
                "Post",
                vec![
                    ("id", FieldType::UUID, true, false, None),
                    ("author_id", FieldType::Int, false, false, None),
                ],
                vec![("author", RelationKind::BelongsTo, "User", None)],
            ),
        ]);

        let result = type_check(&schema);
        assert!(
            result
                .errors
                .iter()
                .any(|e| matches!(e, TypeCheckError::InvalidBelongsTo { .. })),
            "{}",
            result.error_report()
        );
    }

    #[test]
    fn test_belongs_to_key_by_naming_convention_is_accepted() {
        let schema = build_schema(vec![
            (
                "User",
                vec![("id", FieldType::UUID, true, false, None)],
                vec![],
            ),
            (
                "Post",
                vec![
                    ("id", FieldType::UUID, true, false, None),
                    ("author_id", FieldType::UUID, false, false, None),
                ],
                vec![("author", RelationKind::BelongsTo, "User", None)],
            ),
        ]);

        let result = type_check(&schema);
        assert!(result.is_valid(), "{}", result.error_report());
    }

    #[test]
    fn test_valid_annotations() {
        let schema = build_schema(vec![(
            "Product",
            vec![
                ("id", FieldType::UUID, true, false, None),
                (
                    "views",
                    FieldType::Int,
                    false,
                    false,
                    Some(BackendAnnotation::Cache),
                ),
                (
                    "sales",
                    FieldType::Decimal,
                    false,
                    false,
                    Some(BackendAnnotation::OLAP),
                ),
                (
                    "embedding",
                    FieldType::Vector(384),
                    false,
                    false,
                    Some(BackendAnnotation::Vector),
                ),
            ],
            vec![],
        )]);

        let result = type_check(&schema);
        assert!(result.is_valid(), "{}", result.error_report());
    }

    // ─── RELATION ERRORS ───

    #[test]
    fn test_unknown_relation_target() {
        let schema = build_schema(vec![(
            "User",
            vec![("id", FieldType::UUID, true, false, None)],
            vec![(
                "orders",
                RelationKind::HasMany,
                "NonExistent",
                Some("user_id"),
            )],
        )]);

        let result = type_check(&schema);
        assert!(!result.is_valid());
        assert!(result
            .errors
            .iter()
            .any(|e| matches!(e, TypeCheckError::UnknownRelationTarget { .. })));
    }

    #[test]
    fn test_invalid_foreign_key() {
        let schema = build_schema(vec![
            (
                "User",
                vec![("id", FieldType::UUID, true, false, None)],
                vec![("orders", RelationKind::HasMany, "Order", Some("wrong_fk"))],
            ),
            (
                "Order",
                vec![
                    ("id", FieldType::UUID, true, false, None),
                    ("user_id", FieldType::UUID, false, false, None),
                ],
                vec![],
            ),
        ]);

        let result = type_check(&schema);
        assert!(!result.is_valid());
        assert!(result
            .errors
            .iter()
            .any(|e| matches!(e, TypeCheckError::InvalidForeignKey { .. })));
    }

    #[test]
    fn test_has_many_missing_foreign_key() {
        let schema = build_schema(vec![
            (
                "User",
                vec![("id", FieldType::UUID, true, false, None)],
                vec![("orders", RelationKind::HasMany, "Order", None)],
            ),
            (
                "Order",
                vec![("id", FieldType::UUID, true, false, None)],
                vec![],
            ),
        ]);

        let result = type_check(&schema);
        assert!(!result.is_valid());
        assert!(result
            .errors
            .iter()
            .any(|e| matches!(e, TypeCheckError::MissingForeignKey { .. })));
    }

    // ─── PRIMARY KEY ERRORS ───

    #[test]
    fn test_missing_primary_key() {
        let schema = build_schema(vec![(
            "User",
            vec![
                ("id", FieldType::UUID, false, false, None),
                ("email", FieldType::String, false, true, None),
            ],
            vec![],
        )]);

        let result = type_check(&schema);
        assert!(!result.is_valid());
        assert!(result
            .errors
            .iter()
            .any(|e| matches!(e, TypeCheckError::MissingPrimaryKey { .. })));
    }

    #[test]
    fn test_multiple_primary_keys() {
        let schema = build_schema(vec![(
            "User",
            vec![
                ("id", FieldType::UUID, true, false, None),
                ("email", FieldType::String, true, false, None),
            ],
            vec![],
        )]);

        let result = type_check(&schema);
        assert!(!result.is_valid());
        assert!(result
            .errors
            .iter()
            .any(|e| matches!(e, TypeCheckError::MultiplePrimaryKeys { .. })));
    }

    #[test]
    fn test_valid_default_values() {
        let mut schema = Schema::new();
        let mut entity = Entity::new("User".to_string());

        entity.add_field(Field {
            name: "id".to_string(),
            field_type: FieldType::UUID,
            nullable: false,
            unique: false,
            primary_key: true,
            default: Some(DefaultValue::UUIDv4),
            backend: None,
        });

        entity.add_field(Field {
            name: "verified".to_string(),
            field_type: FieldType::Bool,
            nullable: false,
            unique: false,
            primary_key: false,
            default: Some(DefaultValue::BoolLiteral(false)),
            backend: None,
        });

        entity.add_field(Field {
            name: "created_at".to_string(),
            field_type: FieldType::Timestamp,
            nullable: false,
            unique: false,
            primary_key: false,
            default: Some(DefaultValue::Now),
            backend: None,
        });

        schema.add_entity(entity);

        let result = type_check(&schema);
        assert!(result.is_valid(), "{}", result.error_report());
    }

    #[test]
    fn test_invalid_default_value_type_mismatch() {
        let mut schema = Schema::new();
        let mut entity = Entity::new("User".to_string());

        entity.add_field(Field {
            name: "id".to_string(),
            field_type: FieldType::UUID,
            nullable: false,
            unique: false,
            primary_key: true,
            default: None,
            backend: None,
        });

        entity.add_field(Field {
            name: "verified".to_string(),
            field_type: FieldType::Bool,
            nullable: false,
            unique: false,
            primary_key: false,
            default: Some(DefaultValue::StringLiteral("yes".to_string())),
            backend: None,
        });

        schema.add_entity(entity);

        let result = type_check(&schema);
        assert!(!result.is_valid());
        assert!(result
            .errors
            .iter()
            .any(|e| matches!(e, TypeCheckError::InvalidDefaultValue { .. })));
    }

    #[test]
    fn test_invalid_default_function_for_field_type() {
        let mut schema = Schema::new();
        let mut entity = Entity::new("User".to_string());

        entity.add_field(Field {
            name: "id".to_string(),
            field_type: FieldType::UUID,
            nullable: false,
            unique: false,
            primary_key: true,
            default: None,
            backend: None,
        });

        entity.add_field(Field {
            name: "is_active".to_string(),
            field_type: FieldType::Bool,
            nullable: false,
            unique: false,
            primary_key: false,
            default: Some(DefaultValue::Now),
            backend: None,
        });

        schema.add_entity(entity);

        let result = type_check(&schema);
        assert!(!result.is_valid());
        assert!(result
            .errors
            .iter()
            .any(|e| matches!(e, TypeCheckError::UnsupportedDefaultFunction { .. })));
    }

    // ─── ANNOTATION ERRORS ───

    #[test]
    fn test_vector_annotation_on_wrong_type() {
        let schema = build_schema(vec![(
            "Product",
            vec![
                ("id", FieldType::UUID, true, false, None),
                (
                    "embedding",
                    FieldType::String,
                    false,
                    false,
                    Some(BackendAnnotation::Vector),
                ),
            ],
            vec![],
        )]);

        let result = type_check(&schema);
        assert!(!result.is_valid());
        assert!(result
            .errors
            .iter()
            .any(|e| matches!(e, TypeCheckError::InvalidVectorAnnotation { .. })));
    }

    #[test]
    fn test_annotation_on_primary_key() {
        let schema = build_schema(vec![(
            "User",
            vec![(
                "id",
                FieldType::UUID,
                true,
                false,
                Some(BackendAnnotation::Cache),
            )],
            vec![],
        )]);

        let result = type_check(&schema);
        assert!(!result.is_valid());
        assert!(result
            .errors
            .iter()
            .any(|e| matches!(e, TypeCheckError::AnnotationOnConstrainedField { .. })));
    }

    #[test]
    fn test_annotation_on_unique_field() {
        let schema = build_schema(vec![(
            "User",
            vec![
                ("id", FieldType::UUID, true, false, None),
                (
                    "email",
                    FieldType::String,
                    false,
                    true,
                    Some(BackendAnnotation::Cache),
                ),
            ],
            vec![],
        )]);

        let result = type_check(&schema);
        assert!(!result.is_valid());
        assert!(result
            .errors
            .iter()
            .any(|e| matches!(e, TypeCheckError::AnnotationOnConstrainedField { .. })));
    }

    // ─── CIRCULAR DEPENDENCY ───

    #[test]
    fn test_circular_dependency() {
        let schema = build_schema(vec![
            (
                "A",
                vec![("id", FieldType::UUID, true, false, None)],
                vec![("b", RelationKind::HasOne, "B", None)],
            ),
            (
                "B",
                vec![("id", FieldType::UUID, true, false, None)],
                vec![("c", RelationKind::HasOne, "C", None)],
            ),
            (
                "C",
                vec![("id", FieldType::UUID, true, false, None)],
                vec![("a", RelationKind::HasOne, "A", None)],
            ),
        ]);

        let result = type_check(&schema);
        assert!(!result.is_valid());
        assert!(result
            .errors
            .iter()
            .any(|e| matches!(e, TypeCheckError::CircularDependency { .. })));
    }

    // ─── ERROR REPORT ───

    #[test]
    fn test_error_report_format() {
        let schema = build_schema(vec![
            (
                "User",
                vec![("email", FieldType::String, false, false, None)], // No primary key
                vec![(
                    "orders",
                    RelationKind::HasMany,
                    "NonExistent",
                    Some("user_id"),
                )],
            ), // Unknown target
        ]);

        let result = type_check(&schema);
        let report = result.error_report();

        assert!(report.contains("❌"));
        assert!(report.contains("2")); // 2 errors
        println!("{}", report);
    }

    // ─── SCHEMA CHECKS FROM PARSED SOURCE ───

    fn check_source(src: &str) -> Vec<TypeCheckError> {
        let schema = crate::parse_schema(src).expect("schema should parse");
        type_check(&schema).errors
    }

    #[test]
    fn test_primary_key_cannot_be_nullable() {
        let errors = check_source("entity U {\n    id: uuid primary nullable,\n}\n");
        assert!(errors
            .iter()
            .any(|e| matches!(e, TypeCheckError::NullablePrimaryKey { .. })));
    }

    #[test]
    fn test_vector_dimension_zero_is_rejected() {
        let errors = check_source(
            "entity U {\n    id: uuid primary,\n    e: vector(0),\n    f: [vector(0)],\n}\n",
        );
        let count = errors
            .iter()
            .filter(|e| matches!(e, TypeCheckError::InvalidVectorDimension { .. }))
            .count();
        assert_eq!(count, 2);
    }

    #[test]
    fn test_vector_dimension_positive_is_accepted() {
        let errors =
            check_source("entity U {\n    id: uuid primary,\n    e: vector(384) @vector,\n}\n");
        assert!(errors.is_empty(), "{:?}", errors);
    }

    #[test]
    fn test_foreign_key_type_mismatch() {
        let errors = check_source(
            "entity U {\n    id: uuid primary,\n    os: [O] via u_id,\n}\nentity O {\n    id: uuid primary,\n    u_id: string,\n}\n",
        );
        assert!(
            errors
                .iter()
                .any(|e| matches!(e, TypeCheckError::ForeignKeyTypeMismatch { .. })),
            "{:?}",
            errors
        );
    }

    #[test]
    fn test_foreign_key_matching_type_is_accepted() {
        let errors = check_source(
            "entity U {\n    id: uuid primary,\n    os: [O] via u_id,\n}\nentity O {\n    id: uuid primary,\n    u_id: uuid,\n}\n",
        );
        assert!(errors.is_empty(), "{:?}", errors);
    }

    #[test]
    fn test_has_many_references_named_primary_key() {
        let model = crate::canonical::canonicalize_source(
            "entity C { code: string primary, os: [O] via c_code, }
             entity O { id: uuid primary, c_code: string, }",
        )
        .unwrap();
        assert_eq!(
            model.storage.tables[1].foreign_keys[0].referenced_columns,
            ["code"]
        );
    }

    #[test]
    fn test_non_id_primary_key_without_has_many_is_accepted() {
        let errors = check_source("entity C {\n    code: string primary,\n}\n");
        assert!(errors.is_empty(), "{:?}", errors);
    }

    #[test]
    fn test_self_referential_has_many_is_accepted() {
        let src = "entity Category {\n    id: uuid primary,\n    parent_id: uuid nullable,\n    parent: Category,\n    children: [Category] via parent_id,\n}\n";
        let errors = check_source(src);
        assert!(errors.is_empty(), "{:?}", errors);

        let schema = crate::parse_schema(src).unwrap();
        // S1 keeps the relation but defers DDL support until guarded constraints in S3.
        let canonical = crate::canonical::canonicalize(&schema).unwrap();
        let keys = &canonical.storage.tables[0].foreign_keys;
        assert_eq!(keys.len(), 1);
        assert_eq!(keys[0].columns, ["parent_id"]);
        assert_eq!(keys[0].referenced_table, "categories");
        assert_eq!(keys[0].referenced_columns, ["id"]);
        assert!(matches!(
            crate::generate_migration(&schema),
            Err(crate::migration::MigrationError::NotYetSupported {
                construct: "self-reference",
                ..
            })
        ));
    }

    #[test]
    fn test_mutual_has_many_retains_both_constraints() {
        let model = crate::canonical::canonicalize_source(
            "entity A { id: uuid primary, bs: [B] via a_id, b_id: uuid, }
             entity B { id: uuid primary, a_id: uuid, as_: [A] via b_id, }",
        )
        .unwrap();
        assert_eq!(model.storage.tables.len(), 2);
        assert!(model
            .storage
            .tables
            .iter()
            .all(|table| table.foreign_keys.len() == 1));
    }

    #[test]
    fn test_uuid_default_on_non_uuid_field_names_the_function() {
        let errors =
            check_source("entity U {\n    id: uuid primary,\n    r: string default uuid(),\n}\n");
        let message = errors
            .iter()
            .map(|e| e.to_string())
            .collect::<Vec<_>>()
            .join(" | ");
        assert!(
            message.contains("unsupported default function 'uuid()'"),
            "{}",
            message
        );
    }

    #[test]
    fn test_defaults_accepted_for_each_scalar_type() {
        let errors = check_source(
            "entity U {\n    id: uuid primary default uuid(),\n    t: uuid default uuid_v4(),\n    s: string default \"x\",\n    i: int default -3,\n    d: decimal default 0.5,\n    f: float default 1,\n    b: bool default true,\n    c: timestamp default now(),\n}\n",
        );
        assert!(errors.is_empty(), "{:?}", errors);
    }

    #[test]
    fn test_entities_whose_tables_collide_are_rejected() {
        // Case folding: User and USER would both create `users`.
        let errors = check_source(
            "entity User {\n    id: uuid primary,\n}\nentity USER {\n    id: uuid primary,\n}\n",
        );
        let message = errors
            .iter()
            .map(|e| e.to_string())
            .collect::<Vec<_>>()
            .join(" | ");
        assert!(
            errors.iter().any(|e| matches!(e, TypeCheckError::TableNameCollision { table, .. } if table == "users")),
            "{}",
            message
        );
        assert!(
            message.contains("'User' and 'USER' both map to table 'users'"),
            "{}",
            message
        );

        // Pluralisation: Bus -> buses, Buses -> buses.
        let errors = check_source(
            "entity Bus {\n    id: uuid primary,\n}\nentity Buses {\n    id: uuid primary,\n}\n",
        );
        assert!(
            errors
                .iter()
                .any(|e| matches!(e, TypeCheckError::TableNameCollision { .. })),
            "{:?}",
            errors
        );
    }

    #[test]
    fn test_exact_duplicate_entity_is_not_reported_as_collision() {
        let errors = check_source(
            "entity User {\n    id: uuid primary,\n}\nentity User {\n    id: uuid primary,\n}\n",
        );
        assert!(
            !errors
                .iter()
                .any(|e| matches!(e, TypeCheckError::TableNameCollision { .. })),
            "{:?}",
            errors
        );
    }

    #[test]
    fn test_table_name_longer_than_63_bytes_is_rejected() {
        // 62 letters + "s" = 63 bytes: accepted.
        let ok = format!(
            "entity {} {{\n    id: uuid primary,\n}}\n",
            "A".to_string() + &"b".repeat(61)
        );
        assert!(check_source(&ok).is_empty(), "{:?}", check_source(&ok));
        // 63 letters + "s" = 64 bytes: PostgreSQL would truncate it.
        let long = format!(
            "entity {} {{\n    id: uuid primary,\n}}\n",
            "A".to_string() + &"b".repeat(62)
        );
        let errors = check_source(&long);
        let message = errors
            .iter()
            .map(|e| e.to_string())
            .collect::<Vec<_>>()
            .join(" | ");
        assert!(
            errors
                .iter()
                .any(|e| matches!(e, TypeCheckError::InvalidTableName { len: 64, .. })),
            "{}",
            message
        );
        assert!(message.contains("at most 63 bytes"), "{}", message);
    }

    #[test]
    fn test_fields_whose_columns_collide_or_are_too_long_are_rejected() {
        let errors = check_source(
            "entity User {\n    id: uuid primary,\n    email: string,\n    Email: string,\n}\n",
        );
        assert!(
            errors.iter().any(|e| matches!(e, TypeCheckError::ColumnNameCollision { column, .. } if column == "email")),
            "{:?}",
            errors
        );

        let long = format!(
            "entity User {{\n    id: uuid primary,\n    {}: string,\n}}\n",
            "f".repeat(64)
        );
        let errors = check_source(&long);
        assert!(
            errors
                .iter()
                .any(|e| matches!(e, TypeCheckError::InvalidColumnName { len: 64, .. })),
            "{:?}",
            errors
        );
    }

    #[test]
    fn test_irregular_and_y_plurals_are_used_in_migrations() {
        let schema = crate::parse_schema(
            "entity Person {\n    id: uuid primary,\n    addresses: [Address] via person_id,\n}\nentity Address {\n    id: uuid primary,\n    person_id: uuid,\n    person: Person,\n}\nentity Category {\n    id: uuid primary,\n}\n",
        )
        .unwrap();
        assert!(
            type_check(&schema).is_valid(),
            "{}",
            type_check(&schema).error_report()
        );
        let sql = crate::generate_migration(&schema).unwrap().sql;
        for table in ["people", "addresses", "categories"] {
            assert!(
                sql.contains(&format!("CREATE TABLE IF NOT EXISTS {} (", table)),
                "{}",
                sql
            );
        }
        assert!(sql.contains("REFERENCES people(id)"), "{}", sql);
    }

    // ADR-0016, decision 4: defaults matrix.
    #[test]
    fn test_date_and_json_accept_no_default() {
        for ty in ["date", "json"] {
            for default in [
                "now()",
                "uuid()",
                "\"2026-01-01\"",
                "\"{}\"",
                "1",
                "1.5",
                "true",
            ] {
                let src = format!(
                    "entity U {{\n    id: uuid primary,\n    v: {} default {},\n}}\n",
                    ty, default
                );
                let errors = check_source(&src);
                assert_eq!(errors.len(), 1, "{} default {}: {:?}", ty, default, errors);
                assert!(
                    matches!(
                        errors[0],
                        TypeCheckError::InvalidDefaultValue { .. }
                            | TypeCheckError::UnsupportedDefaultFunction { .. }
                    ),
                    "{} default {}: {:?}",
                    ty,
                    default,
                    errors
                );
            }
        }
    }

    #[test]
    fn test_now_is_only_allowed_on_timestamp() {
        assert!(check_source(
            "entity U {\n    id: uuid primary,\n    t: timestamp default now(),\n}\n"
        )
        .is_empty());
        for ty in ["date", "int", "string", "json", "bool"] {
            let src = format!(
                "entity U {{\n    id: uuid primary,\n    v: {} default now(),\n}}\n",
                ty
            );
            let message = check_source(&src)
                .iter()
                .map(|e| e.to_string())
                .collect::<Vec<_>>()
                .join(" | ");
            assert!(
                message.contains("unsupported default function 'now()'"),
                "{}: {}",
                ty,
                message
            );
        }
        let errors = check_source(
            "entity U {\n    id: uuid primary,\n    t: timestamp default \"2026-01-01\",\n}\n",
        );
        assert!(
            matches!(
                errors.as_slice(),
                [TypeCheckError::InvalidDefaultValue { .. }]
            ),
            "{:?}",
            errors
        );
    }

    #[test]
    fn test_phase1_types_without_defaults_are_valid() {
        let errors = check_source(
            "entity U {\n    id: uuid primary,\n    d: date,\n    j: json nullable,\n    ds: [date],\n    js: [json],\n    n: int default 9223372036854775807,\n}\n",
        );
        assert!(errors.is_empty(), "{:?}", errors);
    }
}

#[cfg(test)]
mod relational_tests;
