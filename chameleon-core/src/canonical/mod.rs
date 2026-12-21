//! Canonical schema model and digest, format `chm2` (ADR-0005).
//!
//! The digest is the identity of a schema: two schemas that mean the same
//! thing share it, whatever their formatting, comments or declaration order.
//! The vault records it for every version (`schema_digest`), and `migrate`,
//! `status` and `verify` compare schemas by it. The FFI exposes it as
//! `chameleon_schema_digest`. Design notes: `docs/spikes/e1-12-canonical-digest.md`.
//!
//! Rules that keep the format stable (do not break them without a new format
//! identifier, see [`FORMAT`]):
//! 1. the encoded document has no JSON numbers;
//! 2. object keys are sorted (struct fields are declared alphabetically);
//! 3. no `Debug` formatting reaches a canonical value;
//! 4. every collection is sorted and deduplicated;
//! 5. a changed golden digest is a format change: bump `chm2` when the
//!    encoding or the meaning of a canonical value changes incompatibly;
//! 6. nothing here panics on user input;
//! 7. documentation describes an identity, not a protection.
//!
//! A digest identifies content. It is not a signature: anyone who can rewrite
//! a schema can also recompute its digest.
//!
//! Pipeline: `ast::Schema` -> [`canonicalize`] -> [`CanonicalSchema`] ->
//! [`CanonicalSchema::to_canonical_json`] (deterministic bytes) ->
//! [`CanonicalSchema::digest`] (`chm2:sha256:<64 hex>`).

mod diff;
mod from_ast;
mod model;
pub(crate) mod vocabulary;

use std::fmt;

use sha2::{Digest, Sha256};

pub use diff::{diff_schema, diff_storage, DiffMode, Difference};
pub use from_ast::canonicalize;
pub use model::*;
pub use vocabulary::canonical_type;

use crate::parser::parse_schema;
use crate::typechecker::checked_model;

/// Identifier of the canonical format. Change it whenever the encoding or the
/// meaning of any canonical value changes incompatibly.
pub const FORMAT: &str = "chm2";

/// Hash algorithm used by this format.
pub const ALGORITHM: &str = "sha256";

/// Why a schema has no canonical form.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum CanonicalError {
    /// The source did not parse.
    Parse(String),
    /// The schema did not pass the type checker.
    TypeCheck(Vec<String>),
    /// Two names map to the same storage name.
    NameCollision {
        name: String,
        first: String,
        second: String,
    },
    /// A storage name that the database would not keep as it is.
    InvalidStorageName {
        path: String,
        name: String,
    },
    /// A relation points at an entity that does not exist.
    UnknownEntity {
        path: String,
        entity: String,
    },
    /// Two declarations of one foreign key disagree; `difference` says on what.
    ConflictingKeys {
        first: String,
        second: String,
        difference: String,
    },
    /// A relation on an entity without a primary key.
    MissingPrimaryKey {
        path: String,
        entity: String,
    },
}

impl fmt::Display for CanonicalError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            CanonicalError::Parse(e) => write!(f, "schema does not parse: {}", e),
            CanonicalError::TypeCheck(errors) => {
                write!(f, "schema is not valid: {}", errors.join("; "))
            }
            CanonicalError::NameCollision {
                name,
                first,
                second,
            } => write!(
                f,
                "{} and {} both map to the storage name '{}'",
                first, second, name
            ),
            CanonicalError::InvalidStorageName { path, name } => write!(
                f,
                "{} maps to '{}', which is not a storable identifier",
                path, name
            ),
            CanonicalError::UnknownEntity { path, entity } => {
                write!(f, "{} refers to unknown entity '{}'", path, entity)
            }
            CanonicalError::ConflictingKeys {
                first,
                second,
                difference,
            } => write!(
                f,
                "conflicting foreign keys at {first} and {second}: {difference}"
            ),
            CanonicalError::MissingPrimaryKey { path, entity } => write!(
                f,
                "{} needs a primary key on '{}' to reference",
                path, entity
            ),
        }
    }
}

impl std::error::Error for CanonicalError {}

/// Parse, type-check and canonicalize `.cham` source.
pub fn canonicalize_source(source: &str) -> Result<CanonicalSchema, CanonicalError> {
    let schema = parse_schema(source).map_err(|e| CanonicalError::Parse(e.to_string()))?;
    checked_model(&schema).map_err(|issues| {
        let mut errors: Vec<String> = issues.iter().map(|e| e.to_string()).collect();
        errors.sort();
        CanonicalError::TypeCheck(errors)
    })
}

impl CanonicalSchema {
    /// The bytes that are hashed: compact JSON, object keys sorted, no
    /// insignificant whitespace, no floating-point numbers. For documents of
    /// this shape the output coincides with RFC 8785 (JCS).
    pub fn to_canonical_json(&self) -> String {
        // `serde_json::Value` keeps object keys in a BTreeMap (the
        // `preserve_order` feature is not enabled), so keys come out sorted
        // by byte, which equals JCS order for ASCII keys.
        let value = serde_json::to_value(self).unwrap_or(serde_json::Value::Null);
        value.to_string()
    }

    /// Versioned digest of [`Self::to_canonical_json`].
    pub fn digest(&self) -> SchemaDigest {
        let hash = Sha256::digest(self.to_canonical_json().as_bytes());
        SchemaDigest(format!("{}:{}:{}", FORMAT, ALGORITHM, hex(&hash)))
    }
}

/// A digest string `chm2:sha256:<64 lower-case hex digits>`.
#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub struct SchemaDigest(String);

impl SchemaDigest {
    pub fn as_str(&self) -> &str {
        &self.0
    }
}

impl fmt::Display for SchemaDigest {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.0)
    }
}

/// What kind of value a stored schema hash is.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum DigestKind {
    /// `chm2:sha256:<hex>`: canonical digest of this format.
    Canonical,
    OlderCanonical,
    /// 64 hex digits with no prefix: the current vault hash (SHA-256 of the
    /// raw file bytes).
    LegacyRawSha256,
    /// Anything else, including other `chmN` formats this build does not know.
    Unknown,
}

/// Tell apart a canonical digest and a current vault hash, so that both can
/// coexist during a migration.
pub fn classify_digest(value: &str) -> DigestKind {
    let prefix = format!("{}:{}:", FORMAT, ALGORITHM);
    if let Some(rest) = value.strip_prefix(&prefix) {
        if is_lower_hex(rest, 64) {
            return DigestKind::Canonical;
        }
        return DigestKind::Unknown;
    }
    if value
        .strip_prefix("chm1:sha256:")
        .is_some_and(|hash| is_lower_hex(hash, 64))
    {
        return DigestKind::OlderCanonical;
    }
    if is_lower_hex(value, 64) {
        return DigestKind::LegacyRawSha256;
    }
    DigestKind::Unknown
}

fn is_lower_hex(s: &str, len: usize) -> bool {
    s.len() == len
        && s.bytes()
            .all(|b| b.is_ascii_digit() || (b'a'..=b'f').contains(&b))
}

fn hex(bytes: &[u8]) -> String {
    const DIGITS: &[u8; 16] = b"0123456789abcdef";
    let mut out = String::with_capacity(bytes.len() * 2);
    for b in bytes {
        out.push(DIGITS[(b >> 4) as usize] as char);
        out.push(DIGITS[(b & 0x0f) as usize] as char);
    }
    out
}

#[cfg(test)]
mod tests;
