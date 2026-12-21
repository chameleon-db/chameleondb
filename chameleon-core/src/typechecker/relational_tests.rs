use crate::canonical::{canonicalize, canonicalize_source, CanonicalSchema};
use crate::{generate_migration, parse_schema, type_check};

#[path = "../../tests/support/ddl_safety.rs"]
mod ddl_safety;

fn checked(source: &str) -> CanonicalSchema {
    let schema = parse_schema(source).unwrap();
    let result = type_check(&schema);
    assert!(result.is_valid(), "{source}: {}", result.error_report());
    ddl_safety::assert_create_only(&generate_migration(&schema).unwrap().sql);
    canonicalize(&schema).unwrap()
}

fn rejected(source: &str, expected: &[&str]) {
    let schema = parse_schema(source).unwrap();
    let result = type_check(&schema);
    assert!(!result.is_valid(), "{source}");
    let message = result.error_report();
    for part in expected {
        assert!(message.contains(part), "{part:?} missing from {message}");
    }
    assert!(generate_migration(&schema).is_err());
    assert!(canonicalize_source(source).is_err());
}

#[test]
fn navigation_direction_and_declaration_order_preserve_storage() {
    for (fields, via, references) in [
        ("code: string primary,", "slug", ""),
        (
            "id: int primary, code: string unique,",
            "slug",
            "references (code)",
        ),
        (
            "tenant: int, code: string, primary (tenant, code);",
            "(org, slug)",
            "",
        ),
        (
            "id: int primary, tenant: int, code: string, unique (tenant, code);",
            "(org, slug)",
            "references (tenant, code)",
        ),
    ] {
        for actions in [
            "",
            "on delete no action",
            "on delete cascade on update restrict",
            "on update set null on delete set default",
        ] {
            let suffix = format!("via {via} {references} {actions},");
            let mut baseline = None;
            for (many, one) in [(true, false), (false, true), (true, true)] {
                let children = if many {
                    format!("items: [Item] {suffix}")
                } else {
                    String::new()
                };
                let owner = if one {
                    format!("owner: Owner {suffix}")
                } else {
                    String::new()
                };
                let parent = format!("entity Owner {{ {fields} {children} }}");
                let child = format!("entity Item {{ id: uuid primary, org: int nullable, slug: string nullable, {owner} }}");
                for source in [format!("{parent} {child}"), format!("{child} {parent}")] {
                    let storage = checked(&source).storage;
                    let keys = &storage.tables[0].foreign_keys;
                    assert_eq!(keys.len(), 1);
                    assert_eq!(keys[0].on_delete.is_some(), !actions.is_empty());
                    assert_eq!(keys[0].on_update.is_some(), actions.contains("on update"));
                    assert_eq!(&storage, baseline.get_or_insert_with(|| storage.clone()));
                }
            }
        }
    }
}

#[test]
fn storage_names_preserve_case_and_key_order() {
    let model = checked(
        r#"naming exact;
        @table("Order") entity Parent {
            z: int @column("Zed"), a: int, primary (z,a); unique (a,z);
        }
        entity HTTPServer {
            id: int primary, x: int, y: int @column("Código"),
            owner: Parent via (y,x) references (a,z),
        }"#,
    );
    let tables = &model.storage.tables;
    assert_eq!(tables[0].name, "Order");
    assert_eq!(tables[0].primary_key, ["Zed", "a"]);
    assert_eq!(tables[0].unique[0], ["a", "Zed"]);
    assert_eq!(tables[1].name, "http_server");
    let fk = &tables[1].foreign_keys[0];
    assert_eq!(fk.columns, ["Código", "x"]);
    assert_eq!(fk.referenced_table, "Order");
    assert_eq!(fk.referenced_columns, ["a", "Zed"]);
    let source = "entity User { id: int primary, }";
    assert_eq!(
        checked(source),
        checked(&format!("naming plural; {source}"))
    );
    checked(r#"entity E { a: int primary @column("X"), x: int, }"#);
}

#[test]
fn names_use_utf8_bytes_and_collisions_report_both_paths() {
    let source = |name: &str| format!(r#"@table("{name}") entity E {{ id: int primary, }}"#);
    checked(&source(&format!("{}x", "é".repeat(31))));
    for name in [
        "".to_string(),
        "é".repeat(32),
        "a\\\"b".into(),
        "a\0b".into(),
    ] {
        rejected(&source(&name), &["E"]);
    }
    rejected(
        r#"entity User { id: int primary, } @table("users") entity Client { id: int primary, }"#,
        &["User", "Client"],
    );
    rejected(
        r#"entity E { id: int primary, x: int @column("id"), }"#,
        &["E.id", "E.x"],
    );
}

#[test]
fn invalid_constraints_and_actions_are_positioned() {
    for (members, reason) in [
        ("id: int primary, x: int, primary (id,x);", "conflicts"),
        ("id: int, primary (id,id);", "duplicate"),
        ("id: int primary, unique (id,x);", "unknown"),
        ("id: int nullable, x: int, primary (id,x);", "nullable"),
    ] {
        rejected(&format!("entity E {{ {members} }}"), &[reason]);
    }
    for (key, reason) in [
        ("via x", "referenced fields"),
        ("via (x,x)", "duplicate"),
        ("via (x,y)", "Child.y"),
        ("via (x,z) references (a,missing)", "Parent.missing"),
        ("via (x,z) references (c,b)", "unique"),
        ("via (x,z) on delete set null", "SET NULL"),
        ("via (x,z) on update set default", "SET DEFAULT"),
    ] {
        let src = format!(
            "entity Parent {{ a: int, b: string, c: int, primary (a,b); }}
entity Child {{ id: int primary, x: int, y: int, z: string,
    owner: Parent {key}, }}"
        );
        rejected(&src, &["owner", reason]);
        let schema = parse_schema(&src).unwrap();
        let err = &type_check(&schema).errors[0];
        assert_eq!(err.offset(&schema), src.find("owner:"));
    }
    rejected(
        "entity A { id: int primary, items: [B] via a_id on delete cascade, }
        entity B { id: int primary, a_id: int, owner: A via a_id, }",
        &["A.items", "B.owner"],
    );
}

#[test]
fn cycles_and_self_references_keep_their_foreign_keys() {
    for (source, deferred) in [
        ("entity Node { id: int primary, parent_id: int nullable, children: [Node] via parent_id, parent: Node via parent_id, }", false),
        ("entity A { id: int primary, b_id: int, items: [B] via a_id, } entity B { id: int primary, a_id: int, items: [A] via b_id, }", true),
    ] {
        let model = checked(source);
        assert!(model.storage.tables.iter().all(|t| t.foreign_keys.len()==1));
        let sql=generate_migration(&parse_schema(source).unwrap()).unwrap().sql;
        assert_eq!(sql.matches("FOREIGN KEY").count(), model.storage.tables.len());
        assert_eq!(sql.contains("ADD CONSTRAINT"), deferred);
    }
}

#[test]
fn conflicting_foreign_key_actions_name_the_option_to_align() {
    let source = "entity Quiz { id: uuid primary, questions: [Question] via quiz_id, }
        entity Question { id: uuid primary, quiz_id: uuid, quiz: Quiz on delete cascade, }";
    rejected(
        source,
        &[
            "conflicting foreign keys at",
            "`on delete` is cascade at Question.quiz",
            "but not declared at Quiz.questions",
            "declare the same actions on both sides",
        ],
    );
    // Declared the same on both sides, the schema is accepted.
    checked(
        "entity Quiz { id: uuid primary, questions: [Question] via quiz_id on delete cascade, }
        entity Question { id: uuid primary, quiz_id: uuid, quiz: Quiz on delete cascade, }",
    );
}
