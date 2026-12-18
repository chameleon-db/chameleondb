package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/chameleon-db/chameleondb/chameleon/internal/cliout"
	"github.com/chameleon-db/chameleondb/chameleon/internal/config"
	"github.com/chameleon-db/chameleondb/chameleon/pkg/vault"
	"github.com/spf13/cobra"
)

var verifyCmd = &cobra.Command{
	Use:   "verify",
	Short: "Verify schema vault integrity",
	Long: `Run comprehensive integrity checks on the Schema Vault.
	
Verifies:
  • Manifest validity
  • Version snapshots: each still has the content hash recorded when it was
    registered (SHA-256 of its bytes)
  • Schema file: whether the merged schema is the current version (compared
    by schema digest, or by content hash when either side has no digest)

These checks detect accidental or unexpected changes to vault files. They do
not stop someone who can rewrite both a snapshot and its hashes.

Exits 0 when every check passes, 5 when the integrity check fails and 7 when
there is no vault. With --json it prints one document with the details.`,
	RunE: runVerify,
}

func init() {
	supportJSON(verifyCmd)
	rootCmd.AddCommand(verifyCmd)
}

// verifyVersion is the result for one registered version.
type verifyVersion struct {
	OlderFormat bool   `json:"older_format,omitempty"`
	Version     string `json:"version"`
	OK          bool   `json:"ok"`
	Issue       string `json:"issue,omitempty"`
	// SchemaDigest is the digest recorded in the manifest (since v1.4.0);
	// empty for a version that has none yet.
	SchemaDigest string `json:"schema_digest,omitempty"`
}

// verifySchemaFile is the result for the merged schema file.
type verifySchemaFile struct {
	Exists bool `json:"exists"`
	// MatchesCurrent is nil when there is no current version to compare with.
	// Since v1.4.0 it compares schema identity (see ComparedBy), so a merged
	// file that differs from the snapshot only in comments or formatting
	// matches.
	MatchesCurrent *bool `json:"matches_current,omitempty"`
	// ComparedBy is "schema_digest", or "hash" when either side has no digest.
	ComparedBy string `json:"compared_by,omitempty"`
	// ContentMatchesCurrent reports whether the merged file has the same
	// bytes as the current version's snapshot (its content hash), the check
	// matches_current made before v1.4.0. Nil when there is no current
	// version to compare with.
	ContentMatchesCurrent *bool `json:"content_matches_current,omitempty"`
}

type verifyReport struct {
	Valid      bool             `json:"valid"`
	Versions   []verifyVersion  `json:"versions"`
	Issues     []string         `json:"issues"`
	SchemaFile verifySchemaFile `json:"schema_file"`
}

func runVerify(cmd *cobra.Command, args []string) error {
	v := vault.NewVault(".")

	if !v.Exists() {
		fmt.Println("❌ No vault found")
		fmt.Println("   Run 'chameleon migrate --apply' to initialize")
		return cliout.New(cliout.CodeNotInitialized, "no vault found").
			WithHint("run 'chameleon migrate --apply' to initialize").AsSilent()
	}

	fmt.Println("🔍 Running Integrity Verification...")
	fmt.Println()

	// Load manifest
	fmt.Print("Vault:")
	if err := v.Load(); err != nil {
		fmt.Printf(" ❌\n")
		fmt.Printf("   Failed to load manifest: %v\n", err)
		return cliout.Errorf(cliout.CodeIntegrityFailed, "failed to load manifest: %w", err).AsSilent()
	}
	fmt.Println()

	// Verify manifest is valid JSON
	fmt.Print("  ✓ manifest.json is valid\n")

	// Verify each version
	result, err := v.VerifyIntegrity()
	if err != nil {
		fmt.Printf("❌ Verification failed: %v\n", err)
		return cliout.Errorf(cliout.CodeIntegrityFailed, "verification failed: %w", err).AsSilent()
	}

	report := verifyReport{Valid: result.Valid, Versions: []verifyVersion{}, Issues: append([]string{}, result.Issues...)}

	versionReport := func(version string) verifyVersion {
		item := verifyVersion{Version: version}
		if entry, err := v.GetVersion(version); err == nil {
			item.SchemaDigest = entry.SchemaDigest
			item.OlderFormat = vault.IsOlderDigest(entry.SchemaDigest)
			if item.OlderFormat {
				fmt.Printf("  %s recorded with an older format (chm1)\n", version)
			}
		}
		return item
	}

	for _, version := range result.VersionsOK {
		fmt.Printf("  ✓ %s integrity OK\n", version)
		item := versionReport(version)
		item.OK = true
		report.Versions = append(report.Versions, item)
	}

	for i, version := range result.VersionsFail {
		fmt.Printf("  ❌ %s integrity FAILED\n", version)
		entry := versionReport(version)
		if i < len(result.Issues) {
			fmt.Printf("     %s\n", result.Issues[i])
			entry.Issue = result.Issues[i]
		}
		report.Versions = append(report.Versions, entry)
	}

	if len(result.VersionsFail) == 0 {
		fmt.Println("  ✓ Every snapshot matches its recorded hash")
	}

	fmt.Println()

	// Verify schema files
	fmt.Println("Schema Files:")
	workDir, err := os.Getwd()
	if err != nil {
		fmt.Printf("❌ Failed to get working directory: %v\n", err)
		return cliout.Errorf(cliout.CodeInternal, "failed to get working directory: %w", err).AsSilent()
	}

	schemaPath := filepath.Join(workDir, ".chameleon", "state", "schema.merged.cham")
	loader := config.NewLoader(workDir)
	if cfg, loadErr := loader.Load(); loadErr == nil && cfg.Schema.MergedOutput != "" {
		schemaPath = cfg.Schema.MergedOutput
	}

	if _, err := os.Stat(schemaPath); err != nil {
		fmt.Println("  ⚠️  schema *.cham not found")
	} else {
		fmt.Println("  ✓ schema *.cham exists")
		report.SchemaFile.Exists = true

		// Check if it is the current version
		if v.Manifest.CurrentVersion != "" {
			matches := false
			current, curErr := v.GetCurrentVersion()
			content, readErr := os.ReadFile(schemaPath)
			if curErr == nil && readErr == nil {
				matches, report.SchemaFile.ComparedBy = v.CompareWithVersion(current, content)
			}
			sameBytes := false
			if curErr == nil {
				if fileHash, hashErr := v.ComputeSchemaHash(schemaPath); hashErr == nil {
					sameBytes = fileHash == current.Hash
				}
			}
			report.SchemaFile.ContentMatchesCurrent = &sameBytes
			report.SchemaFile.MatchesCurrent = &matches
			by := "schema digest"
			if report.SchemaFile.ComparedBy == vault.ComparedByHash {
				by = "content hash"
			}
			if matches {
				fmt.Printf("  ✓ Matches %s (%s)\n", v.Manifest.CurrentVersion, by)
			} else {
				fmt.Printf("  ⚠️  Modified (not matching %s)\n", v.Manifest.CurrentVersion)
			}
		}
	}

	fmt.Println()
	setResult(report)

	// Summary
	if result.Valid {
		fmt.Println("✅ All checks passed")
		return nil
	}

	fmt.Printf("❌ %d integrity issues found\n", len(result.Issues))
	fmt.Println()
	fmt.Println("🔧 Recovery options:")
	fmt.Println("   • Check integrity.log for the recorded history")
	fmt.Println("   • Review recent changes to vault files")
	fmt.Println("   • Contact your DBA if the change is unexpected")

	details := make([]cliout.Detail, 0, len(result.Issues))
	for _, issue := range result.Issues {
		details = append(details, cliout.Detail{Code: cliout.CodeIntegrityFailed, Message: issue})
	}
	return cliout.Errorf(cliout.CodeIntegrityFailed, "%d integrity issues found", len(result.Issues)).
		WithDetails(details...).
		WithHint("check .chameleon/vault/integrity.log for the recorded history").
		AsSilent()
}
