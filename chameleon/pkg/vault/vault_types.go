package vault

import (
	"time"
)

// Vault represents the Schema Vault system
type Vault struct {
	RootPath string    // .chameleon/vault/
	Manifest *Manifest // Current state
}

// Manifest represents the vault's manifest.json
type Manifest struct {
	CurrentVersion string         `json:"current_version"`
	Versions       []VersionEntry `json:"versions"`
	ParanoidMode   string         `json:"paranoid_mode"` // Legacy compatibility field
}

// ModeConfig stores current security/paranoid mode (source of truth)
type ModeConfig struct {
	ParanoidMode string `json:"paranoid_mode"`
}

// ModeAuthConfig stores password verifier for privileged mode changes.
//
// Hash is an Argon2id verifier in PHC format. Files written before the change
// hold a hex SHA-256 in Hash and its salt in Salt; they are upgraded the first
// time the password is verified.
type ModeAuthConfig struct {
	Salt string `json:"salt,omitempty"`
	Hash string `json:"hash"`
}

// VersionEntry represents a single schema version in the vault.
//
// A version has two values with different jobs. SchemaDigest is its identity:
// the canonical digest of the schema (ADR-0005), shared by schemas that
// differ only in formatting, comments or declaration order; it decides
// whether a schema is a new version. Hash is the SHA-256 of the stored
// snapshot's bytes; it detects a snapshot changed after registration.
type VersionEntry struct {
	Version   string    `json:"version"`   // v001, v002, etc.
	Hash      string    `json:"hash"`      // SHA-256 of the snapshot bytes
	Timestamp time.Time `json:"timestamp"` // When registered
	Author    string    `json:"author"`    // Who registered it
	Parent    *string   `json:"parent"`    // Parent version (null for v001)
	Locked    bool      `json:"locked"`    // Immutability flag
	// Human-readable description
	ChangesSummary string   `json:"changes_summary"`
	Files          []string `json:"files"` // Schema files included

	// SchemaDigest is the canonical digest of the snapshot,
	// "chm1:sha256:<64 hex>". Empty for a version registered before v1.4.0
	// that has not been migrated yet (see MigrateSchemaDigests), or when the
	// snapshot has no canonical form (SchemaDigestError says why).
	SchemaDigest string `json:"schema_digest,omitempty"`
	// SchemaDigestError says why SchemaDigest is empty: the snapshot does not
	// parse, does not type-check or has no canonical form.
	SchemaDigestError string `json:"schema_digest_error,omitempty"`
}

// IntegrityLogEntry represents a single entry in integrity.log
type IntegrityLogEntry struct {
	Timestamp time.Time
	Action    string // INIT, REGISTER, MIGRATE, VERIFY, etc.
	Version   string
	Details   map[string]string
}

// VaultStatus represents current vault state
type VaultStatus struct {
	Exists         bool
	CurrentVersion string
	TotalVersions  int
	IntegrityOK    bool
	LastModified   time.Time
}

// VerificationResult represents integrity check results
type VerificationResult struct {
	Valid        bool
	Issues       []string
	VersionsOK   []string
	VersionsFail []string
}
