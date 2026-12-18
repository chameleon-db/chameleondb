//! One PostgreSQL statement owns both the existence snapshot and all DDL.
use super::generator::{ident, reference, Result};
use crate::canonical::ForeignKey;
use sha2::{Digest, Sha256};
use std::collections::BTreeSet;

fn literal(value: &str) -> String {
    format!("E'{}'", value.replace('\\', "\\\\").replace('\'', "''"))
}

pub(super) fn constraint_name(
    table: &str,
    columns: &[String],
    used: &mut BTreeSet<String>,
) -> String {
    let name = format!("{}_{}_fkey", table, columns.join("_"));
    if name.len() <= 63 && used.insert(name.clone()) {
        return name;
    }
    // Preserve UTF-8 boundaries and distinguish tuples whose joined names coincide.
    let mut len = name.len().min(46);
    while !name.is_char_boundary(len) {
        len -= 1;
    }
    let mut salt = 0u64;
    loop {
        let mut hash = Sha256::new();
        for part in std::iter::once(table).chain(columns.iter().map(String::as_str)) {
            hash.update(part.as_bytes());
            hash.update([0]);
        }
        hash.update(salt.to_be_bytes());
        let digest = format!("{:x}", hash.finalize());
        let short = format!("{}_{}", &name[..len], &digest[..16]);
        if used.insert(short.clone()) {
            return short;
        }
        salt += 1;
    }
}

#[derive(Default)]
pub(super) struct Block {
    declarations: Vec<String>,
    creates: Vec<String>,
    constraints: Vec<String>,
}

impl Block {
    pub(super) fn add(
        &mut self,
        name: &str,
        create: &str,
        keys: &[&ForeignKey],
        mut used: BTreeSet<String>,
    ) -> Result<()> {
        if keys.is_empty() {
            self.creates.push(create.into());
            return Ok(());
        }
        let flag = format!("chm_new_{}", self.declarations.len());
        let table = ident(name)?;
        let oid = format!(
            "pg_catalog.to_regclass(pg_catalog.format('%I.%I', pg_catalog.current_schema(), {}))",
            literal(name)
        );
        self.declarations
            .push(format!("{flag} boolean := {oid} IS NULL;"));
        self.creates
            .push(format!("IF {flag} THEN\n{create}\nEND IF;"));
        for key in keys {
            let constraint = constraint_name(name, &key.columns, &mut used);
            let quoted = ident(&constraint)?;
            let predicate = format!("conrelid = {oid} AND conname = {}", literal(&constraint));
            let message = literal(&format!(
                "table {table} exists without constraint {quoted}; not altered"
            ));
            let fk = reference(key)?;
            self.constraints.push(format!(
                "IF NOT EXISTS (SELECT 1 FROM pg_catalog.pg_constraint WHERE {predicate}) THEN
    IF {flag} THEN
        ALTER TABLE {table} ADD CONSTRAINT {quoted} {fk};
    ELSE
        RAISE NOTICE USING ERRCODE = 'CH001', MESSAGE = {message};
    END IF;
END IF;"
            ));
        }
        Ok(())
    }

    pub(super) fn finish(self) -> String {
        let creates = self.creates.join("\n\n");
        if self.declarations.is_empty() && self.creates.len() <= 1 {
            return creates;
        }
        // Resolve unqualified relations in the CREATE namespace even when
        // temporary tables shadow their names. Restore the caller's path.
        let mut declarations =
            vec!["chm_path text := pg_catalog.current_setting('search_path');".to_owned()];
        declarations.extend(self.declarations);
        let declarations = declarations.join("\n    ");
        let constraints = self.constraints.join("\n\n");
        let body=format!("DECLARE
    {declarations}
BEGIN
PERFORM pg_catalog.set_config('search_path', pg_catalog.format('%I, pg_temp', pg_catalog.current_schema()), true);

{creates}

{constraints}
PERFORM pg_catalog.set_config('search_path', chm_path, true);
END;");
        // The tag must not occur inside a quoted identifier or string default.
        let mut tag = "$chm$".to_owned();
        while body.contains(&tag) {
            tag.insert(1, '_');
        }
        format!("DO {tag}\n{body}\n{tag};")
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn shortened_names_are_stable_and_fit() {
        let name = "é".repeat(30);
        let make = || constraint_name(&name, &["ab".into()], &mut BTreeSet::new());
        assert_eq!(make(), make());
        assert!(make().len() <= 63);
        let mut used = BTreeSet::new();
        assert_ne!(
            constraint_name("t", &["a_b".into()], &mut used),
            constraint_name("t", &["a".into(), "b".into()], &mut used)
        );
    }
}
