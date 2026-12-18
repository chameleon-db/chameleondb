//! Golden test vectors of the canonical schema digest (`chm2`, ADR-0005).
//!
//! Layout and update procedure: `tests/data/canonical/README.md`.
//! Set `CHAMELEON_UPDATE_GOLDEN=1` to rewrite the expected files; review the
//! diff before committing, because a changed digest is a format change.

use std::collections::BTreeMap;
use std::fs;
use std::path::{Path, PathBuf};

use chameleon::canonical::{canonicalize_source, diff_storage, CanonicalError};

#[path = "support/ddl_safety.rs"]
mod ddl_safety;

fn data_dir() -> PathBuf {
    Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/data/canonical")
}

fn updating() -> bool {
    std::env::var("CHAMELEON_UPDATE_GOLDEN").is_ok_and(|v| v == "1")
}

/// `.cham` files of a directory, sorted by name.
fn cham_files(dir: &Path) -> Vec<PathBuf> {
    let mut files: Vec<PathBuf> = fs::read_dir(dir)
        .unwrap_or_else(|e| panic!("cannot read {}: {}", dir.display(), e))
        .map(|e| e.unwrap().path())
        .filter(|p| p.extension().is_some_and(|x| x == "cham"))
        .collect();
    files.sort();
    assert!(!files.is_empty(), "no .cham files in {}", dir.display());
    files
}

fn read(path: &Path) -> String {
    fs::read_to_string(path).unwrap_or_else(|e| panic!("cannot read {}: {}", path.display(), e))
}

/// Compare `actual` with a golden file, ignoring trailing whitespace so that a
/// final newline or a CRLF checkout does not matter.
fn check_golden(path: &Path, actual: &str) {
    if updating() {
        fs::write(path, format!("{}\n", actual)).unwrap();
        return;
    }
    let expected = read(path);
    assert_eq!(
        expected.trim_end(),
        actual,
        "golden file {} differs (CHAMELEON_UPDATE_GOLDEN=1 rewrites it)",
        path.display()
    );
}

fn digest(path: &Path) -> String {
    canonicalize_source(&read(path))
        .unwrap_or_else(|e| panic!("{}: {}", path.display(), e))
        .digest()
        .to_string()
}

#[test]
fn vectors_match_their_canonical_json_and_digest() {
    for input in cham_files(&data_dir().join("vectors")) {
        let canonical = canonicalize_source(&read(&input))
            .unwrap_or_else(|e| panic!("{}: {}", input.display(), e));
        check_golden(
            &input.with_extension("json"),
            &canonical.to_canonical_json(),
        );
        check_golden(&input.with_extension("digest"), canonical.digest().as_str());
    }
}

#[test]
fn vectors_do_not_depend_on_line_endings() {
    // A Windows checkout with autocrlf turns LF into CRLF.
    for input in cham_files(&data_dir().join("vectors")) {
        let lf = read(&input).replace("\r\n", "\n");
        let crlf = lf.replace('\n', "\r\n");
        assert_eq!(
            canonicalize_source(&lf).unwrap().digest(),
            canonicalize_source(&crlf).unwrap().digest(),
            "{}",
            input.display()
        );
    }
}

#[test]
fn equivalent_schemas_share_one_digest() {
    for group in fs::read_dir(data_dir().join("equivalent")).unwrap() {
        let group = group.unwrap().path();
        if !group.is_dir() {
            continue;
        }
        let files = cham_files(&group);
        assert!(
            files.len() >= 2,
            "group {} needs two inputs",
            group.display()
        );
        let first = digest(&files[0]);
        for file in &files[1..] {
            assert_eq!(
                digest(file),
                first,
                "{} differs from {}",
                file.display(),
                files[0].display()
            );
        }
        check_golden(&group.join("expected.digest"), &first);
    }
}

#[test]
fn semantically_different_schemas_have_distinct_digests() {
    let dir = data_dir().join("different");
    let mut seen: BTreeMap<String, String> = BTreeMap::new();
    let mut listing = Vec::new();
    for file in cham_files(&dir) {
        let d = digest(&file);
        let name = file.file_name().unwrap().to_string_lossy().to_string();
        if let Some(other) = seen.insert(d.clone(), name.clone()) {
            panic!("{} and {} share the digest {}", other, name, d);
        }
        listing.push(format!("{}  {}", d, name));
    }
    check_golden(&dir.join("expected.digests"), &listing.join("\n"));
}

#[test]
fn rejected_schemas_fail_with_the_declared_error() {
    for file in cham_files(&data_dir().join("rejected")) {
        let source = read(&file);
        let expected = source
            .lines()
            .next()
            .and_then(|l| l.strip_prefix("// expect-error: "))
            .unwrap_or_else(|| panic!("{} lacks an expect-error line", file.display()))
            .trim();
        let err: CanonicalError = canonicalize_source(&source)
            .err()
            .unwrap_or_else(|| panic!("{} was accepted", file.display()));
        assert!(
            err.to_string().contains(expected),
            "{}: got '{}'",
            file.display(),
            err
        );
    }
}

/// Round trip: S -> migration -> PostgreSQL 16 -> introspection -> `.cham`.
///
/// `roundtrip/introspected.cham` is written and checked by the Go integration
/// test `TestCanonicalRoundTrip`, which runs S against a real database. This
/// test compares the two canonical storage sections and checks the list of
/// differences against `roundtrip/differences.txt`. Each line there is
/// explained in `docs/spikes/e1-12-canonical-digest.md`.
#[test]
fn roundtrip_differences_are_the_documented_ones() {
    let dir = data_dir().join("roundtrip");
    let declared = canonicalize_source(&read(&dir.join("schema.cham"))).unwrap();
    let observed = canonicalize_source(&read(&dir.join("introspected.cham"))).unwrap();
    let lines: Vec<String> = diff_storage(&declared, &observed)
        .iter()
        .map(|d| d.to_string())
        .collect();
    check_golden(&dir.join("differences.txt"), &lines.join("\n"));

    // Table names survive the round trip; nothing appears or disappears.
    assert!(lines.iter().all(|l| l.contains('.')), "{:?}", lines);
}

/// Canonical form that a hand-written table gets through the introspection ->
/// `.cham` path (`roundtrip/foreign.sql`). Recorded as evidence of what that
/// path loses; `docs/spikes/e1-12-canonical-digest.md` explains each loss. Not desired behaviour.
#[test]
fn foreign_table_canonical_form_is_recorded() {
    let dir = data_dir().join("roundtrip");
    let observed = canonicalize_source(&read(&dir.join("foreign-introspected.cham"))).unwrap();
    check_golden(
        &dir.join("foreign-canonical.json"),
        &observed.to_canonical_json(),
    );

    // The composite UNIQUE (code, day) comes back as two single-column keys.
    let table = &observed.storage.tables[0];
    assert_eq!(
        table.unique,
        vec![vec!["code".to_string()], vec!["day".to_string()]]
    );
}

/// Migration path for existing vault hashes, shown on the equivalent group.
///
/// Today the vault stores SHA-256 of the raw file bytes (64 hex digits, no
/// prefix). Re-hashing a stored snapshot under `chm2` gives a prefixed digest;
/// both values can be kept side by side and told apart without a flag. Four
/// snapshots that differ only in form have four legacy hashes and one digest.
#[test]
fn legacy_vault_hashes_can_be_rehashed_and_told_apart() {
    use chameleon::canonical::{classify_digest, DigestKind};
    use sha2::{Digest, Sha256};

    let files = cham_files(&data_dir().join("equivalent/shop"));
    let mut legacy = Vec::new();
    let mut canonical = Vec::new();
    for file in &files {
        let bytes = fs::read(file).unwrap();
        // What `vault.ComputeSchemaHash` stores today (test-only copy).
        let old: String = Sha256::digest(&bytes)
            .iter()
            .map(|b| format!("{:02x}", b))
            .collect();
        let new = digest(file);
        assert_eq!(classify_digest(&old), DigestKind::LegacyRawSha256);
        assert_eq!(classify_digest(&new), DigestKind::Canonical);
        legacy.push(old);
        canonical.push(new);
    }
    legacy.sort();
    legacy.dedup();
    canonical.dedup();
    assert_eq!(legacy.len(), files.len());
    assert_eq!(canonical.len(), 1);
}

#[test]
fn previous_vectors_are_recognized_without_changing_their_identity() {
    use chameleon::canonical::{classify_digest, DigestKind};
    use sha2::{Digest, Sha256};
    let legacy = read(&data_dir().join("chm1.txt"));
    assert_eq!(legacy.lines().count(), 8);
    for line in legacy.lines() {
        let (digest, json) = line.split_once(' ').unwrap();
        let doc: serde_json::Value = serde_json::from_str(json).unwrap();
        assert_eq!(doc["format"], "chm1");
        assert_eq!(classify_digest(digest), DigestKind::OlderCanonical);
        assert_eq!(
            digest,
            format!("chm1:sha256:{:x}", Sha256::digest(json.as_bytes()))
        );
    }
}

#[test]
fn ddl_covers_canonical_constraints() {
    use chameleon::migration::generate_migration;
    let mut inputs = cham_files(&data_dir().join("vectors"));
    inputs.extend(cham_files(&data_dir().with_file_name("ddl")));
    inputs.extend(cham_files(
        &Path::new(env!("CARGO_MANIFEST_DIR")).join("../examples"),
    ));
    for path in inputs {
        let source = read(&path);
        let model = canonicalize_source(&source).unwrap();
        let ddl = generate_migration(&chameleon::parse_schema(&source).unwrap());
        let ddl = ddl.unwrap_or_else(|err| panic!("{path:?}: {err}"));
        ddl_safety::assert_create_only(&ddl.sql);
        assert_eq!(model.storage.tables.len(), ddl.statements.len());
        for table in model.storage.tables {
            let prefix = format!("\"{}\" (", table.name);
            let (entity, sql) = ddl
                .statements
                .iter()
                .find(|(_, sql)| sql.lines().next().unwrap().ends_with(&prefix))
                .unwrap();
            assert!(model
                .logical
                .entities
                .iter()
                .any(|e| e.name == *entity && e.table == table.name));
            assert!(sql.starts_with("CREATE TABLE "));
            assert_eq!(sql.matches("CREATE TABLE ").count(), 1);
            let column = |name: &str| {
                sql.lines()
                    .find(|line| line.trim_start().starts_with(&format!("\"{name}\" ")))
                    .unwrap()
            };
            let list = |key: &[String]| {
                key.iter()
                    .map(|s| format!("\"{s}\""))
                    .collect::<Vec<_>>()
                    .join(", ")
            };
            match table.primary_key.as_slice() {
                [name] => assert!(column(name).contains("PRIMARY KEY")),
                key => assert!(sql.contains(&format!("PRIMARY KEY ({})", list(key)))),
            }
            for key in &table.unique {
                match key.as_slice() {
                    [name] => assert!(column(name).contains("UNIQUE")),
                    key => assert!(sql.contains(&format!("UNIQUE ({})", list(key)))),
                }
            }
            let alters = ddl
                .sql
                .lines()
                .filter(|line| {
                    line.trim_start()
                        .starts_with(&format!("ALTER TABLE \"{}\" ADD CONSTRAINT ", table.name))
                })
                .collect::<Vec<_>>()
                .join("\n");
            let full = format!("{sql}\n{alters}");
            assert_eq!(
                full.matches("FOREIGN KEY (").count(),
                table.foreign_keys.len()
            );
            for fk in table.foreign_keys {
                assert!(full.contains(&format!(
                    "FOREIGN KEY ({}) REFERENCES \"{}\"({})",
                    list(&fk.columns),
                    fk.referenced_table,
                    list(&fk.referenced_columns)
                )));
            }
        }
    }
}

#[test]
fn migration_sql_vectors() {
    for path in cham_files(&data_dir().with_file_name("ddl")) {
        let schema = chameleon::parse_schema(&read(&path)).unwrap();
        let ddl = chameleon::generate_migration(&schema).unwrap();
        ddl_safety::assert_create_only(&ddl.sql);
        check_golden(&path.with_extension("sql"), &ddl.sql);
    }
}
