package vault

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// ComputeSchemaHash computes SHA256 hash of schema file(s)
func (v *Vault) ComputeSchemaHash(schemaPath string) (string, error) {
	// Open schema file
	f, err := os.Open(schemaPath)
	if err != nil {
		return "", fmt.Errorf("failed to open schema: %w", err)
	}
	defer f.Close()

	// Compute SHA256
	hasher := sha256.New()
	if _, err := io.Copy(hasher, f); err != nil {
		return "", fmt.Errorf("failed to hash schema: %w", err)
	}

	hash := hex.EncodeToString(hasher.Sum(nil))
	return hash, nil
}

// VerifyIntegrity checks vault integrity
func (v *Vault) VerifyIntegrity() (*VerificationResult, error) {
	if !v.Exists() {
		return &VerificationResult{
			Valid:  false,
			Issues: []string{"vault does not exist"},
		}, nil
	}

	if err := v.Load(); err != nil {
		return &VerificationResult{
			Valid:  false,
			Issues: []string{fmt.Sprintf("failed to load manifest: %v", err)},
		}, nil
	}

	result := &VerificationResult{
		Valid:        true,
		Issues:       []string{},
		VersionsOK:   []string{},
		VersionsFail: []string{},
	}

	// Verify each version
	for _, entry := range v.Manifest.Versions {
		if err := v.verifyVersion(&entry); err != nil {
			result.Valid = false
			result.VersionsFail = append(result.VersionsFail, entry.Version)
			result.Issues = append(result.Issues, fmt.Sprintf("%s: %v", entry.Version, err))
		} else {
			result.VersionsOK = append(result.VersionsOK, entry.Version)
		}
	}

	if issue := v.checkModeConsistency(); issue != "" {
		result.Valid = false
		result.Issues = append(result.Issues, issue)
	}

	return result, nil
}

// verifyVersion checks that the stored snapshot of a version still has the
// content hash recorded in its hash file and in the manifest. It does not
// check the schema digest: a digest is an identity, and recomputing it with a
// newer core could legitimately differ (ADR-0005).
func (v *Vault) verifyVersion(entry *VersionEntry) error {
	_, err := v.readVerifiedSnapshot(entry)
	return err
}

// SaveVersion saves a version snapshot to vault
func (v *Vault) SaveVersion(version string, schemaContent []byte, hash string) error {
	vaultPath := filepath.Join(v.RootPath, VaultDirName)

	// Save version file
	versionPath := filepath.Join(vaultPath, VersionsDirName, version+".json")
	if err := os.WriteFile(versionPath, schemaContent, 0644); err != nil {
		return fmt.Errorf("failed to save version: %w", err)
	}

	// Save hash file
	hashPath := filepath.Join(vaultPath, HashesDirName, version+".hash")
	if err := os.WriteFile(hashPath, []byte(hash), 0644); err != nil {
		return fmt.Errorf("failed to save hash: %w", err)
	}

	return nil
}
