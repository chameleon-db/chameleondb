//! Structural assertions for the generated DDL fixtures and property cases.
use regex::Regex;
use std::sync::LazyLock;

pub fn assert_create_only(sql: &str) {
    static COMMAND: LazyLock<Regex> =
        LazyLock::new(|| Regex::new(r"(?i)\b(DROP|TRUNCATE|ALTER)\b").unwrap());
    static ADD: LazyLock<Regex> = LazyLock::new(|| {
        Regex::new(
            r#"^ALTER TABLE "([^"]+)" ADD CONSTRAINT "([^"]+)" FOREIGN KEY \(.+\) REFERENCES .+;$"#,
        )
        .unwrap()
    });
    let mut remaining = COMMAND.find_iter(sql).count();
    let lines: Vec<_> = sql.lines().map(str::trim).collect();
    for (i, line) in lines.iter().enumerate() {
        let Some(add) = ADD.captures(line) else {
            continue;
        };
        remaining -= 1;
        let (table, key) = (&add[1], &add[2]);
        let flag = lines[i - 1]
            .strip_prefix("IF chm_new_")
            .unwrap()
            .strip_suffix(" THEN")
            .unwrap();
        let guard = format!("IF chm_new_{flag} THEN");
        let literal = |name: &str| format!("E'{}'", name.replace('\\', "\\\\").replace('\'', "''"));
        let oid = format!(
            "pg_catalog.to_regclass(pg_catalog.format('%I.%I', pg_catalog.current_schema(), {}))",
            literal(table)
        );
        let snapshot = format!("chm_new_{flag} boolean := {oid} IS NULL;");
        let tag = lines[0].strip_prefix("DO ").unwrap();
        assert!(sql.trim_end().ends_with(&format!("END;\n{tag};")));
        let (declarations, body) = sql.split_once("\nBEGIN\n").unwrap();
        assert!(declarations.lines().any(|l| l.trim() == snapshot));
        let create = format!("{guard}\nCREATE TABLE \"{table}\" (\n");
        let (_, after_create) = body.split_once(&create).unwrap();
        assert!(after_create
            .split_once("\n);\nEND IF;")
            .unwrap()
            .1
            .contains(*line));
        let predicate = format!("conrelid = {oid} AND conname = {}", literal(key));
        assert_eq!(
            lines[i - 2],
            format!(
                "IF NOT EXISTS (SELECT 1 FROM pg_catalog.pg_constraint WHERE {predicate}) THEN"
            )
        );
        assert_eq!(lines[i + 1], "ELSE");
    }
    assert_eq!(remaining, 0, "unexpected DDL command in {sql}");
}
