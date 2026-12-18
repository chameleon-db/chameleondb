package vault

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/chameleon-db/chameleondb/chameleon/internal/ffi"
)

// Schema identity in the vault (E1-13, ADR-0005).
//
// A version is identified by the canonical digest of its schema
// (VersionEntry.SchemaDigest), computed by the Rust core. The SHA-256 of the
// snapshot bytes (VersionEntry.Hash) stays, and keeps its own job: detecting a
// snapshot that changed after it was registered ('chameleon verify').
//
// Earlier vaults have missing or chm1 digests. Until MigrateSchemaDigests
// records them (on the next 'migrate --apply'), a digest is computed in memory
// from the stored snapshot, and only from a snapshot that passes its content
// hash. When no digest is available on either side, the comparison falls back
// to the content hash, as before v1.4.0.

// Comparison methods reported by CompareWithVersion.
const (
	ComparedBySchemaDigest = "schema_digest"
	ComparedByHash         = "hash"
)

// SchemaDigestOf returns the canonical digest of schema source text.
func SchemaDigestOf(content []byte) (string, error) {
	return ffi.SchemaDigest(string(content))
}

// IsSchemaDigest reports whether value is a canonical digest of the current
// format, as opposed to a content hash (64 hex digits, no prefix).
func IsSchemaDigest(value string) bool {
	rest, ok := strings.CutPrefix(value, ffi.SchemaDigestPrefix)
	return ok && isLowerHex(rest, 64)
}

const previousPrefix = "chm1:sha256:"

// IsOlderDigest recognizes only the previous format with a valid hash.
func IsOlderDigest(value string) bool {
	hash, ok := strings.CutPrefix(value, previousPrefix)
	return ok && isLowerHex(hash, 64)
}

// Unknown formats and previously recorded failures are left untouched.
func needsDigest(entry *VersionEntry) bool {
	return entry.SchemaDigestError == "" && (entry.SchemaDigest == "" || IsOlderDigest(entry.SchemaDigest))
}

// ShortID is the form shown to people: the first 12 hex digits of a digest,
// without its format prefix, or of a content hash.
func ShortID(value string) string {
	rest := strings.TrimPrefix(value, ffi.SchemaDigestPrefix)
	if IsOlderDigest(value) {
		rest = strings.TrimPrefix(value, previousPrefix)
	}
	if len(rest) > 12 {
		return rest[:12]
	}
	return rest
}

// DisplayID is what identifies entry for people: its short digest, or its
// short content hash when it has no digest.
func DisplayID(entry *VersionEntry) string {
	if entry.SchemaDigest != "" {
		return ShortID(entry.SchemaDigest)
	}
	return ShortID(entry.Hash)
}

func isLowerHex(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func contentHash(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// readVerifiedSnapshot reads the stored snapshot of entry and checks it
// against its hash file and the manifest. It returns the snapshot only when
// both match.
func (v *Vault) readVerifiedSnapshot(entry *VersionEntry) ([]byte, error) {
	vaultPath := filepath.Join(v.RootPath, VaultDirName)

	storedHash, err := os.ReadFile(filepath.Join(vaultPath, HashesDirName, entry.Version+".hash"))
	if err != nil {
		return nil, fmt.Errorf("hash file missing: %w", err)
	}

	content, err := os.ReadFile(filepath.Join(vaultPath, VersionsDirName, entry.Version+".json"))
	if err != nil {
		return nil, fmt.Errorf("version file missing: %w", err)
	}

	currentHash := contentHash(content)
	if currentHash != string(storedHash) {
		return nil, fmt.Errorf("hash mismatch (expected: %s, got: %s)", storedHash, currentHash)
	}
	if currentHash != entry.Hash {
		return nil, fmt.Errorf("manifest hash mismatch")
	}
	return content, nil
}

// VersionDigest returns the digest that identifies entry: the recorded one,
// or, for a missing or chm1 digest, one
// computed in memory from its snapshot. It returns "" when the version has
// no digest: the snapshot has no canonical form, or it fails its content
// hash. Nothing is written.
func (v *Vault) VersionDigest(entry *VersionEntry) string {
	if !needsDigest(entry) {
		return entry.SchemaDigest
	}
	content, err := v.readVerifiedSnapshot(entry)
	if err != nil {
		return ""
	}
	digest, err := SchemaDigestOf(content)
	if err != nil {
		return ""
	}
	return digest
}

// CompareWithVersion reports whether content is the schema of entry, and how
// it was compared: by canonical digest when both sides have one, otherwise by
// content hash.
func (v *Vault) CompareWithVersion(entry *VersionEntry, content []byte) (same bool, comparedBy string) {
	if digest, err := SchemaDigestOf(content); err == nil {
		if recorded := v.VersionDigest(entry); recorded != "" {
			return digest == recorded, ComparedBySchemaDigest
		}
	}
	return contentHash(content) == entry.Hash, ComparedByHash
}

// DigestMigration is what MigrateSchemaDigests did for one version.
type DigestMigration struct {
	PreviousDigest string
	Version        string
	// Hash is the content hash of the version, unchanged.
	Hash string
	// SchemaDigest is the digest recorded, or "".
	SchemaDigest string
	// Reason says why no digest was recorded.
	Reason string
	// Skipped: the snapshot failed its content hash, so no digest was
	// computed and nothing was recorded for this version.
	Skipped bool
}

// MigrateSchemaDigests records a schema digest for every version that has
// a missing or chm1 digest and no recorded failure.
//
// For each such version the stored snapshot is first checked against its
// content hash; a snapshot that fails is skipped and nothing is recorded for
// it. A snapshot that passes gets its digest, or, when it has no canonical
// form, the reason in schema_digest_error. The content hash is kept. Every
// recorded value is written to the integrity log with the version's content
// hash.
//
// It returns one item per version it looked at, in version order. Nothing is
// written when no version needs a digest.
func (v *Vault) MigrateSchemaDigests() ([]DigestMigration, error) {
	if err := v.Load(); err != nil {
		return nil, err
	}

	var results []DigestMigration
	changed := false
	for i := range v.Manifest.Versions {
		entry := &v.Manifest.Versions[i]
		if !needsDigest(entry) {
			continue
		}
		result := DigestMigration{Version: entry.Version, Hash: entry.Hash, PreviousDigest: entry.SchemaDigest}
		content, err := v.readVerifiedSnapshot(entry)
		if err != nil {
			result.Skipped = true
			result.Reason = err.Error()
			results = append(results, result)
			continue
		}
		if digest, err := SchemaDigestOf(content); err == nil {
			entry.SchemaDigest = digest
			result.SchemaDigest = digest
		} else {
			entry.SchemaDigest = ""
			entry.SchemaDigestError = err.Error()
			result.Reason = err.Error()
		}
		changed = true
		results = append(results, result)
	}

	if !changed {
		return results, nil
	}
	if err := v.saveManifest(v.Manifest); err != nil {
		return nil, err
	}

	for _, r := range results {
		if r.Skipped {
			continue
		}
		details := map[string]string{"hash": r.Hash}
		if r.PreviousDigest != "" {
			details["previous_schema_digest"] = r.PreviousDigest
		}
		if r.SchemaDigest != "" {
			details["action"] = "schema_digest_added"
			details["schema_digest"] = r.SchemaDigest
		} else {
			details["action"] = "schema_digest_unavailable"
			details["reason"] = strconv.Quote(r.Reason)
		}
		if err := v.AppendLog("DIGEST", r.Version, details); err != nil {
			return nil, err
		}
	}
	return results, nil
}
