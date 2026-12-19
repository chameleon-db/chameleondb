use super::*;
use crate::ast::{BackendAnnotation, Entity, Field, FieldType, Relation, RelationKind, Schema};

const BASE: &str = r#"
entity User {
    id: uuid primary default uuid(),
    email: string unique,
    age: int nullable,
    score: float default 1,
    created_at: timestamp default now(),
    orders: [Order] via user_id,
}

entity Order {
    id: uuid primary,
    total: decimal,
    user_id: uuid,
    user: User,
}
"#;

fn digest_of(source: &str) -> SchemaDigest {
    canonicalize_source(source)
        .unwrap_or_else(|e| panic!("canonicalize failed: {}\n{}", e, source))
        .digest()
}

fn field(name: &str, field_type: FieldType) -> Field {
    Field {
        name: name.to_string(),
        field_type,
        nullable: false,
        unique: false,
        primary_key: false,
        default: None,
        backend: None,
    }
}

fn entity_with_id(name: &str) -> Entity {
    let mut entity = Entity::new(name.to_string());
    let mut id = field("id", FieldType::UUID);
    id.primary_key = true;
    entity.add_field(id);
    entity
}

// ─── Equal meaning, equal digest ───

#[test]
fn formatting_comments_and_order_do_not_change_the_digest() {
    let variant = r#"// leading comment
entity Order { user: User, user_id: uuid,   total: decimal, id: uuid primary, }
entity User {
    // a comment between fields
    orders: [Order] via user_id,
    created_at: timestamp default (now()),
    score: float default 1.0,
    age: int nullable,
    email: string unique,
    id: uuid primary default uuid_v4(),
}"#;
    assert_eq!(digest_of(BASE), digest_of(variant));
}

#[test]
fn digest_is_stable_across_parses() {
    // HashMap iteration order changes with every instance.
    let first = digest_of(BASE);
    for _ in 0..50 {
        assert_eq!(digest_of(BASE), first);
    }
}

// ─── Different meaning, different digest ───

#[test]
fn each_semantic_change_changes_the_digest() {
    let changes: &[(&str, &str)] = &[
        ("age: int nullable", "age: int"),
        ("age: int nullable", "age: float nullable"),
        ("age: int nullable", "years: int nullable"),
        ("email: string unique", "email: string"),
        ("score: float default 1", "score: float default 2"),
        ("score: float default 1", "score: float"),
        (
            "created_at: timestamp default now()",
            "created_at: timestamp",
        ),
        ("id: uuid primary default uuid()", "id: uuid primary"),
        ("total: decimal", "total: decimal nullable"),
        ("entity Order {", "entity Purchase {"),
        (
            "orders: [Order] via user_id",
            "purchases: [Order] via user_id",
        ),
        ("user: User,", ""),
        ("age: int nullable,", "age: int nullable @cache,"),
    ];
    let base = digest_of(BASE);
    let mut seen = vec![base.clone()];
    for (from, to) in changes {
        assert!(BASE.contains(from), "bad test: {:?}", from);
        let changed = BASE.replacen(from, to, 1);
        let changed = if *from == "entity Order {" {
            changed.replace("[Order]", "[Purchase]")
        } else {
            changed
        };
        let digest = digest_of(&changed);
        assert!(
            !seen.contains(&digest),
            "change {:?} -> {:?} kept a digest",
            from,
            to
        );
        seen.push(digest);
    }
}

#[test]
fn string_and_number_defaults_are_distinct() {
    let a = "entity A { id: uuid primary, s: string default \"1\", }";
    let b = "entity A { id: uuid primary, s: string default \"01\", }";
    assert_ne!(digest_of(a), digest_of(b));
}

// ─── Model content ───

#[test]
fn storage_section_matches_the_migration() {
    let c = canonicalize_source(BASE).unwrap();
    let names: Vec<&str> = c.storage.tables.iter().map(|t| t.name.as_str()).collect();
    assert_eq!(names, vec!["orders", "users"]);

    let orders = &c.storage.tables[0];
    assert_eq!(orders.primary_key, vec!["id"]);
    assert_eq!(
        orders.foreign_keys,
        vec![ForeignKey {
            columns: vec!["user_id".into()],
            on_delete: None,
            on_update: None,
            referenced_columns: vec!["id".into()],
            referenced_table: "users".into(),
        }]
    );

    let users = &c.storage.tables[1];
    assert_eq!(users.unique, vec![vec!["email".to_string()]]);
    let cols: Vec<(&str, &str, bool)> = users
        .columns
        .iter()
        .map(|c| (c.name.as_str(), c.column_type.as_str(), c.nullable))
        .collect();
    assert_eq!(
        cols,
        vec![
            ("age", "int64", true),
            ("created_at", "instant", false),
            ("email", "string", false),
            ("id", "uuid", false),
            ("score", "float64", false),
        ]
    );

    // Every foreign key the migration emits is in the canonical model.
    let sql = crate::generate_migration(&crate::parse_schema(BASE).unwrap())
        .unwrap()
        .sql;
    assert!(sql.contains("FOREIGN KEY (\"user_id\") REFERENCES \"users\"(\"id\")"));
}

#[test]
fn logical_section_keeps_names_and_resolved_keys() {
    let c = canonicalize_source(BASE).unwrap();
    assert_eq!(
        c.logical.entities,
        vec![
            EntityName {
                name: "Order".into(),
                table: "orders".into()
            },
            EntityName {
                name: "User".into(),
                table: "users".into()
            },
        ]
    );
    assert_eq!(
        c.logical.relations,
        vec![
            LogicalRelation {
                entity: "Order".into(),
                source_columns: Some(vec!["user_id".into()]),
                target_columns: Some(vec!["id".into()]),
                kind: "belongs_to".into(),
                name: "user".into(),
                target: "User".into(),
            },
            LogicalRelation {
                entity: "User".into(),
                source_columns: Some(vec!["id".into()]),
                target_columns: Some(vec!["user_id".into()]),
                kind: "has_many".into(),
                name: "orders".into(),
                target: "Order".into(),
            },
        ]
    );
}

#[test]
fn column_names_preserve_case() {
    let c = canonicalize_source("entity A { id: uuid primary, displayName: string, }").unwrap();
    assert_eq!(c.storage.tables[0].columns[0].name, "displayName");
}

// ─── Unsupported constructs are listed ───

#[test]
fn backend_annotations_are_listed_as_unsupported() {
    let c = canonicalize_source("entity A { id: uuid primary, v: string @cache, }").unwrap();
    assert_eq!(
        c.unsupported,
        vec![Unsupported {
            construct: "backend_annotation".into(),
            detail: "@cache".into(),
            path: "A.v".into(),
        }]
    );
}

#[test]
fn relation_kinds_without_grammar_are_listed_as_unsupported() {
    let mut schema = Schema::new();
    let mut a = entity_with_id("A");
    a.add_relation(Relation {
        name: "b".into(),
        kind: RelationKind::HasOne,
        target_entity: "B".into(),
        foreign_key: None,
        options: Default::default(),
        through: None,
    });
    a.add_relation(Relation {
        name: "cs".into(),
        kind: RelationKind::HasMany,
        target_entity: "B".into(),
        foreign_key: None,
        options: Default::default(),
        through: Some("AB".into()),
    });
    a.add_relation(Relation {
        name: "ds".into(),
        kind: RelationKind::ManyToMany,
        target_entity: "B".into(),
        foreign_key: None,
        options: Default::default(),
        through: None,
    });
    schema.add_entity(a);
    schema.add_entity(entity_with_id("B"));

    let c = canonicalize(&schema).unwrap();
    assert_eq!(c.logical.relations.len(), 3);
    assert!(c
        .logical
        .relations
        .iter()
        .all(|r| r.source_columns.is_none() && r.target_columns.is_none()));
    let constructs: Vec<(&str, &str)> = c
        .unsupported
        .iter()
        .map(|u| (u.construct.as_str(), u.path.as_str()))
        .collect();
    assert_eq!(
        constructs,
        vec![
            ("relation_kind", "A.b"),
            ("relation_kind", "A.ds"),
            ("relation_through", "A.cs")
        ]
    );
    assert_eq!(c.unsupported[0].detail, "has_one");
    assert_eq!(c.unsupported[1].detail, "many_to_many");
    assert_eq!(c.unsupported[2].detail, "through AB");
}

#[test]
fn missing_relation_columns_are_explicit_nulls_in_json() {
    let mut schema = Schema::new();
    let mut child = entity_with_id("Child");
    for (name, kind) in [
        ("owner", RelationKind::BelongsTo),
        ("other", RelationKind::HasOne),
    ] {
        child.add_relation(Relation {
            name: name.into(),
            kind,
            target_entity: "Parent".into(),
            foreign_key: None,
            options: Default::default(),
            through: None,
        });
    }
    schema.add_entity(child);
    schema.add_entity(entity_with_id("Parent"));
    // An unchecked AST can still contain a relation without a resolvable key.
    let model = canonicalize(&schema).unwrap();
    let json: serde_json::Value = serde_json::from_str(&model.to_canonical_json()).unwrap();
    let relations = json["logical"]["relations"].as_array().unwrap();
    assert_eq!(relations.len(), 2);
    for relation in relations {
        for key in ["source_columns", "target_columns"] {
            assert_eq!(relation.get(key), Some(&serde_json::Value::Null));
        }
        let name = relation["name"].as_str().unwrap();
        let construct = if name == "owner" {
            "unresolved_relation"
        } else {
            "relation_kind"
        };
        assert!(model
            .unsupported
            .iter()
            .any(|u| u.path == format!("Child.{name}") && u.construct == construct));
    }
}

#[test]
fn composite_primary_key_is_listed_as_unsupported() {
    let mut schema = Schema::new();
    let mut a = entity_with_id("A");
    let mut b = field("b", FieldType::Int);
    b.primary_key = true;
    a.add_field(b);
    schema.add_entity(a);

    let c = canonicalize(&schema).unwrap();
    assert_eq!(c.unsupported[0].construct, "composite_primary_key");
    assert_eq!(c.unsupported[0].detail, "b,id");
}

#[test]
fn unsupported_constructs_change_the_digest() {
    let plain = "entity A { id: uuid primary, v: string, }";
    let cache = "entity A { id: uuid primary, v: string @cache, }";
    let olap = "entity A { id: uuid primary, v: string @olap, }";
    let digests = [digest_of(plain), digest_of(cache), digest_of(olap)];
    assert_ne!(digests[0], digests[1]);
    assert_ne!(digests[1], digests[2]);
}

#[test]
fn backend_annotation_on_ast_is_listed() {
    let mut schema = Schema::new();
    let mut a = entity_with_id("A");
    let mut v = field("v", FieldType::Vector(3));
    v.backend = Some(BackendAnnotation::Vector);
    a.add_field(v);
    schema.add_entity(a);
    let c = canonicalize(&schema).unwrap();
    assert_eq!(c.unsupported[0].detail, "@vector");
    assert_eq!(c.storage.tables[0].columns[1].column_type, "vector(3)");
}

// ─── Errors ───

/// The builder's own checks, on an AST that did not go through the type
/// checker. Since E1-17 the type checker rejects these schemas first (see
/// `type_checker_rejects_storage_name_problems_first`).
fn canonicalize_unchecked(source: &str) -> Result<CanonicalSchema, CanonicalError> {
    canonicalize(&crate::parser::parse_schema(source).expect("schema should parse"))
}

#[test]
fn type_checker_rejects_storage_name_problems_first() {
    let long_field = format!(
        "entity A {{ id: uuid primary, {}: string, }}",
        "a".repeat(64)
    );
    let long_entity = format!("entity E{} {{ id: uuid primary, }}", "a".repeat(62));
    for src in [
        "entity User { id: uuid primary, }\nentity USER { id: uuid primary, }",
        "entity A { id: uuid primary, Name: string @column(\"name\"), name: string, }",
        long_field.as_str(),
        long_entity.as_str(),
    ] {
        let err = canonicalize_source(src).unwrap_err();
        assert!(matches!(err, CanonicalError::TypeCheck(_)), "{:?}", err);
    }
}

#[test]
fn entities_that_share_a_table_are_rejected() {
    let err = canonicalize_unchecked(
        "entity User { id: uuid primary, }\nentity USER { id: uuid primary, }",
    )
    .unwrap_err();
    assert_eq!(
        err,
        CanonicalError::NameCollision {
            name: "users".into(),
            first: "User".into(),
            second: "USER".into(),
        }
    );
    assert!(err.to_string().contains("users"));
}

#[test]
fn fields_that_share_a_column_are_rejected() {
    let err = canonicalize_unchecked(
        "entity A { id: uuid primary, Name: string @column(\"name\"), name: string, }",
    )
    .unwrap_err();
    assert!(
        matches!(err, CanonicalError::NameCollision { .. }),
        "{:?}",
        err
    );
    assert_eq!(
        err.to_string(),
        "A.Name and A.name both map to the storage name 'as.name'"
    );
}

#[test]
fn names_the_database_would_truncate_are_rejected() {
    let long = "a".repeat(64);
    let src = format!("entity A {{ id: uuid primary, {}: string, }}", long);
    let err = canonicalize_unchecked(&src).unwrap_err();
    assert!(
        matches!(err, CanonicalError::InvalidStorageName { .. }),
        "{:?}",
        err
    );

    // 63 characters plus the plural "s".
    let entity = format!("E{}", "a".repeat(62));
    let err =
        canonicalize_unchecked(&format!("entity {} {{ id: uuid primary, }}", entity)).unwrap_err();
    assert!(
        matches!(err, CanonicalError::InvalidStorageName { .. }),
        "{:?}",
        err
    );
    assert!(err.to_string().contains("not a storable identifier"));
}

#[test]
fn unknown_relation_target_is_rejected_on_unchecked_ast() {
    let mut schema = Schema::new();
    let mut a = entity_with_id("A");
    a.add_relation(Relation {
        name: "bs".into(),
        kind: RelationKind::HasMany,
        target_entity: "Missing".into(),
        foreign_key: Some("a_id".into()),
        options: Default::default(),
        through: None,
    });
    schema.add_entity(a);
    let err = canonicalize(&schema).unwrap_err();
    assert!(matches!(err, CanonicalError::UnknownEntity { .. }));
    assert!(err.to_string().contains("Missing"));
}

#[test]
fn has_many_on_entity_without_primary_key_is_rejected_on_unchecked_ast() {
    let mut schema = Schema::new();
    let mut a = Entity::new("A".into());
    a.add_field(field("x", FieldType::Int));
    a.add_relation(Relation {
        name: "bs".into(),
        kind: RelationKind::HasMany,
        target_entity: "B".into(),
        foreign_key: Some("a_id".into()),
        options: Default::default(),
        through: None,
    });
    schema.add_entity(a);
    schema.add_entity(entity_with_id("B"));
    let err = canonicalize(&schema).unwrap_err();
    assert!(matches!(err, CanonicalError::MissingPrimaryKey { .. }));
    assert!(err.to_string().contains("primary key"));
}

#[test]
fn invalid_sources_are_rejected() {
    let err = canonicalize_source("entity {").unwrap_err();
    assert!(matches!(err, CanonicalError::Parse(_)));
    assert!(err.to_string().starts_with("schema does not parse"));

    let err = canonicalize_source("entity A { x: int, }").unwrap_err();
    assert!(matches!(err, CanonicalError::TypeCheck(_)));
    assert!(err.to_string().starts_with("schema is not valid"));
}

#[test]
fn empty_schema_has_a_digest() {
    let c = canonicalize_source("// nothing here\n").unwrap();
    assert_eq!(
        c.to_canonical_json(),
        r#"{"format":"chm2","logical":{"entities":[],"fields":[],"naming":"plural","relations":[]},"storage":{"tables":[]},"unsupported":[]}"#
    );
}

// ─── Encoding ───

fn assert_canonical_value(v: &serde_json::Value) {
    match v {
        serde_json::Value::Object(map) => {
            let keys: Vec<&String> = map.keys().collect();
            let mut sorted = keys.clone();
            sorted.sort();
            assert_eq!(keys, sorted);
            map.values().for_each(assert_canonical_value);
        }
        serde_json::Value::Array(items) => items.iter().for_each(assert_canonical_value),
        serde_json::Value::Number(n) => panic!("number {} in canonical document", n),
        _ => {}
    }
}

#[test]
fn encoding_is_compact_sorted_and_float_free() {
    let json = canonicalize_source(BASE).unwrap().to_canonical_json();
    assert!(!json.contains('\n') && !json.contains(": ") && !json.contains(", "));
    let value: serde_json::Value = serde_json::from_str(&json).unwrap();
    assert_canonical_value(&value);
    // Re-encoding the parsed document gives the same bytes.
    assert_eq!(value.to_string(), json);
}

#[test]
fn strings_use_minimal_json_escaping() {
    let c = canonicalize_source(
        "entity A { id: uuid primary, s: string default \"a\\tb/ñ\\\\\\\"\", }",
    )
    .unwrap();
    let json = c.to_canonical_json();
    // The DSL decodes `\t`, `\\` and `\"`; JSON writes the tab as `\t`,
    // escapes the backslash and the quote, and leaves `/` and `ñ` as they are.
    assert!(json.contains(r#""value":"a\tb/ñ\\\"""#), "{}", json);
}

// ─── Digest strings ───

#[test]
fn digest_has_format_and_algorithm_prefix() {
    let d = digest_of(BASE);
    assert!(d.as_str().starts_with("chm2:sha256:"));
    assert_eq!(d.as_str().len(), "chm2:sha256:".len() + 64);
    assert_eq!(d.to_string(), d.as_str());
    assert_eq!(classify_digest(d.as_str()), DigestKind::Canonical);
}

#[test]
fn digest_is_sha256_of_the_canonical_json() {
    let c = canonicalize_source("").unwrap();
    // sha256 of the empty-schema document, computed independently with
    // `printf '%s' '<json>' | sha256sum`.
    assert_eq!(
        c.digest().as_str(),
        "chm2:sha256:7e86efe0fc9d40994f21ee508341605547cfee5136ea43942581ca148bb9d2c7"
    );
}

#[test]
fn classify_tells_formats_apart() {
    let legacy = "a".repeat(64);
    assert_eq!(classify_digest(&legacy), DigestKind::LegacyRawSha256);
    assert_eq!(classify_digest(&"A".repeat(64)), DigestKind::Unknown);
    assert_eq!(classify_digest(&"a".repeat(63)), DigestKind::Unknown);
    assert_eq!(
        classify_digest(&format!("chm2:sha256:{}", "g".repeat(64))),
        DigestKind::Unknown
    );
    assert_eq!(
        classify_digest(&format!("chm3:sha256:{}", legacy)),
        DigestKind::Unknown
    );
    assert_eq!(
        classify_digest(&format!("chm2:sha512:{}", legacy)),
        DigestKind::Unknown
    );
    assert_eq!(classify_digest(""), DigestKind::Unknown);
}

// ─── Storage diff ───

#[test]
fn diff_is_empty_for_equal_storage() {
    let a = canonicalize_source(BASE).unwrap();
    assert!(diff_storage(&a, &a).is_empty());
}

#[test]
fn diff_reports_every_kind_of_difference() {
    let expected = canonicalize_source(BASE).unwrap();
    let actual = canonicalize_source(
        r#"
entity User {
    id: uuid primary,
    email: string,
    age: float,
    score: float default 1,
    nickname: string,
}
entity Order {
    id: uuid primary,
    total: decimal,
    user_id: uuid unique,
}
entity Extra { id: uuid primary, }
"#,
    )
    .unwrap();
    let lines: Vec<String> = diff_storage(&expected, &actual)
        .iter()
        .map(|d| d.to_string())
        .collect();
    assert_eq!(
        lines,
        vec![
            "extras: expected absent, found present",
            "orders.foreign_key(user_id): expected users(id), found absent",
            "orders.unique(user_id): expected absent, found present",
            "users.age.nullable: expected true, found false",
            "users.age.type: expected int64, found float64",
            "users.created_at: expected present, found absent",
            "users.id.default: expected function:uuid_v4, found no default",
            "users.nickname: expected absent, found present",
            "users.unique(email): expected present, found absent",
        ]
    );

    // And the other way round, for missing tables and extra keys.
    let back: Vec<String> = diff_storage(&actual, &expected)
        .iter()
        .map(|d| d.to_string())
        .collect();
    assert!(back.contains(&"extras: expected present, found absent".to_string()));
    assert!(
        back.contains(&"orders.foreign_key(user_id): expected absent, found users(id)".to_string())
    );
}

#[test]
fn diff_reports_primary_key_changes() {
    let a = canonicalize_source("entity A { id: uuid primary, code: string, }").unwrap();
    let b = canonicalize_source("entity A { id: uuid, code: string primary, }").unwrap();
    let lines: Vec<String> = diff_storage(&a, &b).iter().map(|d| d.to_string()).collect();
    assert!(
        lines.contains(&"as.primary_key: expected id, found code".to_string()),
        "{:?}",
        lines
    );
}

#[test]
fn declared_and_observed_actions() {
    let a = canonicalize_source(BASE).unwrap();
    let mut b = a.clone();
    b.storage.tables[0].foreign_keys[0].on_delete = Some(Action::NoAction);
    assert_ne!(a.digest(), b.digest());
    assert!(diff_schema(&a, &b, DiffMode::Observed).is_empty());
    let changes = diff_schema(&a, &b, DiffMode::Declared);
    assert_eq!(changes.len(), 1);
    assert_eq!(changes[0].to_string(),"orders.foreign_key(user_id).on_delete: expected absent, found no action (same behavior in PostgreSQL)");
    let mut c = b.clone();
    c.storage.tables[0].foreign_keys[0].on_delete = Some(Action::Restrict);
    for other in [&a, &b] {
        assert_eq!(diff_schema(other, &c, DiffMode::Observed).len(), 1);
    }
    c.storage.tables[0].foreign_keys[0].on_update = Some(Action::Cascade);
    assert!(diff_storage(&b, &c)
        .iter()
        .any(|d| d.path.ends_with(".on_update")));
    for (action, name) in [
        (Action::SetNull, "set null"),
        (Action::SetDefault, "set default"),
        (Action::Cascade, "cascade"),
        (Action::Restrict, "restrict"),
    ] {
        assert_eq!(serde_json::to_value(action).unwrap(), name);
    }
}

#[test]
fn logical_changes_preserve_storage() {
    let original = canonicalize_source(BASE).unwrap();
    let renamed_relation =
        canonicalize_source(&BASE.replace("orders: [Order]", "purchases: [Order]")).unwrap();
    assert_ne!(original.digest(), renamed_relation.digest());
    assert!(diff_schema(&original, &renamed_relation, DiffMode::Observed).is_empty());
    assert_eq!(
        diff_schema(&original, &renamed_relation, DiffMode::Declared).len(),
        2
    );
    let mut renamed = original.clone();
    renamed.logical.naming = Naming::Exact;
    assert_eq!(
        diff_schema(&original, &renamed, DiffMode::Declared)[0].path,
        "logical.naming"
    );
    assert!(diff_schema(&original, &renamed, DiffMode::Observed).is_empty());
    let a = canonicalize_source(
        "entity A { id: uuid primary, userName: string @column(\"username\"), }",
    )
    .unwrap();
    let b = canonicalize_source("entity A { id: uuid primary, username: string, }").unwrap();
    assert_ne!(a.digest(), b.digest());
    assert!(diff_storage(&a, &b).is_empty());
    let mut a = original.clone();
    let mut relation = a.logical.relations[0].clone();
    relation.source_columns = Some(vec!["tenant".into(), "author".into()]);
    relation.target_columns = Some(vec!["tenant".into(), "id".into()]);
    relation.name = "author".into();
    let mut second = relation.clone();
    second.name = "editor".into();
    second.source_columns = Some(vec!["tenant".into(), "editor".into()]);
    a.logical.relations = vec![relation, second];
    let mut b = a.clone();
    b.logical.relations.swap(0, 1);
    b.logical.relations[0].name = "author".into();
    b.logical.relations[1].name = "editor".into();
    assert_ne!(a.digest(), b.digest());
    assert!(diff_storage(&a, &b).is_empty());
}

#[test]
fn relation_sides_share_one_constraint() {
    let mut versions = Vec::new();
    for (many, one) in [
        ("children: [Child] via parent_id,", ""),
        ("", "parent: Parent,"),
        ("children: [Child] via parent_id,", "parent: Parent,"),
    ] {
        let source = format!(
            "entity Parent {{ id: uuid primary, {many} }}
             entity Child {{ id: uuid primary, parent_id: uuid, {one} }}"
        );
        let model = canonicalize_source(&source).unwrap();
        assert_eq!(
            model
                .storage
                .tables
                .iter()
                .map(|t| t.foreign_keys.len())
                .sum::<usize>(),
            1
        );
        versions.push(model.storage);
    }
    assert!(versions.windows(2).all(|pair| pair[0] == pair[1]));
    let err = canonicalize_source(
        "entity A { id: uuid primary, items: [Item] via owner_id, }
         entity B { id: uuid primary, items: [Item] via owner_id, }
         entity Item { id: uuid primary, owner_id: uuid, }",
    )
    .unwrap_err()
    .to_string();
    assert!(err.contains("A.items") && err.contains("B.items"), "{err}");
}

#[test]
fn keyless_requires_an_explicit_exclusive_declaration() {
    let source = "naming exact; entity Reading { keyless: int unique, keyless; }";
    let doc = canonicalize_source(source).unwrap();
    let table = &doc.storage.tables[0];
    assert!(table.primary_key.is_empty());
    assert_eq!(table.unique, vec![vec!["keyless"]]);
    let missing = canonicalize_source("entity Reading { value: int, }")
        .unwrap_err()
        .to_string();
    assert!(
        missing.contains("primary key") && missing.contains("keyless;"),
        "{missing}"
    );
    for invalid in [
        "entity Reading { id: int primary, keyless; }",
        "entity Reading { keyless; a: int, b: int, primary (a,b); }",
        "entity Reading { value: int, keyless; keyless; }",
    ] {
        let err = canonicalize_source(invalid).unwrap_err().to_string();
        assert!(err.contains("keyless"), "{err}");
    }
}
