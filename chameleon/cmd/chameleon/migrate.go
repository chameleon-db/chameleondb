package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/chameleon-db/chameleondb/chameleon/internal/admin"
	"github.com/chameleon-db/chameleondb/chameleon/internal/cliout"
	"github.com/chameleon-db/chameleondb/chameleon/internal/config"
	"github.com/chameleon-db/chameleondb/chameleon/internal/schema"
	"github.com/chameleon-db/chameleondb/chameleon/internal/state"
	"github.com/chameleon-db/chameleondb/chameleon/pkg/engine"
	"github.com/chameleon-db/chameleondb/chameleon/pkg/vault"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var (
	dryRun         bool
	applyMigration bool
	migrateNoInput bool
	migrateSetMode string
	checkOnly      bool
)

var migrateCmd = &cobra.Command{
	Use:   "migrate",
	Short: "Manage database migrations",
	Long: `Generate, validate, or apply database migrations from schema files.

By default, displays what would be migrated (--check).
Use --apply to execute the migration against the database.
Use --dry-run to preview without applying.

Examples:
  chameleon migrate              # Check for pending migrations
  chameleon migrate --dry-run    # Preview SQL without applying
  chameleon migrate --apply      # Apply pending migrations

With --json it prints one document: the plan (SQL, version, changes) and, with
--apply, the result. It never asks questions in that mode.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		report := &migrateReport{Mode: "check"}
		if applyMigration {
			report.Mode = "apply"
		} else if dryRun {
			report.Mode = "dry_run"
		}
		setResult(report)

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		// Get working directory
		workDir, err := os.Getwd()
		if err != nil {
			return cliout.Errorf(cliout.CodeInternal, "failed to get working directory: %w", err)
		}

		// A preview (the default, --check or --dry-run) changes nothing in the
		// project except the journal: it does not create the Schema Vault and
		// does not save the merged schema. The first --apply creates the vault.
		preview := dryRun || !applyMigration

		// Initialize admin factory
		printInfo("Loading configuration...")
		factory := admin.NewManagerFactory(workDir)

		// Load config
		configLoader := factory.CreateConfigLoader()
		cfg, err := configLoader.Load()
		if err != nil {
			if errors.Is(err, config.ErrNotFound) {
				return cliout.Errorf(cliout.CodeNotInitialized, "failed to load config: %w", err).
					WithHint("run 'chameleon init' first")
			}
			return cliout.Errorf(cliout.CodeInternal, "failed to load config: %w", err)
		}
		printSuccess("Configuration loaded from .chameleon.yml")

		// Create journal logger
		journalLogger, err := factory.CreateJournalLogger()
		if err != nil {
			return cliout.Errorf(cliout.CodeInternal, "failed to initialize journal: %w", err)
		}

		// Create state tracker
		stateTracker, err := factory.CreateStateTracker()
		if err != nil {
			return cliout.Errorf(cliout.CodeInternal, "failed to initialize state tracker: %w", err)
		}

		// SCHEMA VAULT INTEGRATION

		// Initialize Schema Vault
		v := vault.NewVault(workDir)

		// Auto-initialize vault on the first apply (a preview leaves no vault)
		if !v.Exists() && !preview {
			printInfo("Initializing Schema Vault...")
			if err := v.Initialize(); err != nil {
				journalLogger.LogError("migrate", err, map[string]interface{}{"action": "vault_init"})
				return cliout.Errorf(cliout.CodeInternal, "failed to initialize vault: %w", err)
			}
			printSuccess("Created .chameleon/vault/")
		}

		// Verify integrity (there is nothing to verify before the first apply)
		vaultResult := &vault.VerificationResult{Valid: true}
		if v.Exists() {
			printInfo("Verifying schema integrity...")
			vaultResult, err = v.VerifyIntegrity()
			if err != nil {
				journalLogger.LogError("migrate", err, map[string]interface{}{"action": "verify_integrity"})
				return cliout.Errorf(cliout.CodeIntegrityFailed, "integrity verification failed: %w", err)
			}
		}

		if !vaultResult.Valid {
			for _, issue := range vaultResult.Issues {
				if strings.HasPrefix(issue, "mode.json ") {
					return cliout.New(cliout.CodeIntegrityFailed, "failed to read paranoid mode: "+issue).
						WithHint("mode.json is missing or was modified; run 'chameleon verify'")
				}
			}

			fmt.Println()
			printError("INTEGRITY VIOLATION DETECTED")
			fmt.Println()
			for _, issue := range vaultResult.Issues {
				printError("  • %s", issue)
			}
			fmt.Println()
			printError("Schema vault has been modified!")
			fmt.Println("Recovery options:")
			fmt.Println("   1. Run 'chameleon verify' for details")
			fmt.Println("   2. Check .chameleon/vault/integrity.log")
			fmt.Println("   3. Contact your DBA")
			fmt.Println()
			printError("Migration aborted for safety")

			journalLogger.LogError("migrate",
				fmt.Errorf("integrity violation: %d issues", len(vaultResult.Issues)),
				map[string]interface{}{"action": "verify_integrity"})

			details := make([]cliout.Detail, 0, len(vaultResult.Issues))
			for _, issue := range vaultResult.Issues {
				details = append(details, cliout.Detail{Code: cliout.CodeIntegrityFailed, Message: issue})
			}
			return cliout.New(cliout.CodeIntegrityFailed, "integrity check failed").
				WithDetails(details...).
				WithHint("run 'chameleon verify' for details")
		}

		// Log migration start
		logDetails := map[string]interface{}{
			"action":  "check",
			"dry_run": dryRun,
			"apply":   applyMigration,
		}
		journalLogger.Log("migrate", "started", logDetails, nil)

		lastAppliedMigration, err := stateTracker.GetLastMigration()
		if err != nil {
			journalLogger.LogError("migrate", err, map[string]interface{}{"action": "get_last_migration"})
			return cliout.Errorf(cliout.CodeInternal, "failed to get last migration: %w", err)
		}

		// firstApply: no version has been applied yet, neither according to the
		// vault (versioned, so a clone of an applied project sees it) nor to the
		// local state. Readonly locks the schema only after the first successful
		// apply, and the first-apply mode flow (--set-mode, the password offer)
		// runs on that apply, whoever created the vault and however many
		// attempts it took.
		vaultApplied, err := v.HasAppliedVersion()
		if err != nil {
			journalLogger.LogError("migrate", err, map[string]interface{}{"action": "read_applied"})
			return cliout.Errorf(cliout.CodeIntegrityFailed, "failed to read the integrity log: %w", err)
		}
		firstApply := !vaultApplied && lastAppliedMigration == nil

		if migrateSetMode != "" && !(applyMigration && firstApply) {
			if applyMigration {
				printWarning("--set-mode only applies to the first successful apply; a version was already applied, so the mode will not change")
			} else {
				printWarning("--set-mode only applies with --apply; the mode will not change")
			}
		}

		// Show current vault status
		if v.Manifest != nil && v.Manifest.CurrentVersion != "" {
			current, _ := v.GetCurrentVersion()
			if current != nil {
				printSuccess("Current version: %s (%s)", current.Version, versionIdentity(v, current))
				mode, modeErr := v.GetParanoidMode()
				if modeErr != nil {
					journalLogger.LogError("migrate", modeErr, map[string]interface{}{"action": "read_mode"})
					return cliout.Errorf(cliout.CodeIntegrityFailed, "failed to read paranoid mode: %w", modeErr)
				}

				if mode == "readonly" && firstApply {
					printInfo("Paranoid Mode active: readonly (no version applied yet; the schema locks after the first successful apply)")
				} else if mode == "readonly" {
					printError("Read Only Paranoid Mode is active - schema modifications are blocked")
					fmt.Println()
					printInfo("To override (not recommended):")
					fmt.Println("   1. Set mode password: chameleon config auth set-password")
					fmt.Println("   2. Upgrade paranoid mode: chameleon config set mode=standard")
					fmt.Println("   3. Fix integrity issues first")
					fmt.Println()
					journalLogger.Log("migrate", "aborted_readonly", logDetails, nil)
					return cliout.New(cliout.CodeModeBlocked, "readonly mode: schema locked").
						WithHint("upgrade the mode first: chameleon config auth set-password && chameleon config set mode=standard")
				} else {
					printInfo("Paranoid Mode active: %s", mode)
				}
			}
		} else {
			printInfo("No schema versions registered yet")
		}

		// Load and merge schemas
		printInfo("Loading schemas from: %v", cfg.Schema.Paths)
		eng := engine.NewEngineForCLI()

		// Load all schema files using FileLoader
		loader := schema.NewFileLoader(cfg.Schema.Paths)
		filenames, schemaContents, err := loader.LoadAll()
		if err != nil {
			journalLogger.LogError("migrate", err, map[string]interface{}{"action": "load_schemas"})
			return cliout.Errorf(cliout.CodeSchemaInvalid, "failed to load schemas: %w", err)
		}

		printSuccess("Found %d schema file(s): %v", len(filenames), filenames)

		// Merge schemas using SimpleMerger with source tracking
		merger := schema.NewSimpleMerger()
		mergedResult, err := merger.Merge(filenames, schemaContents)
		if err != nil {
			journalLogger.LogError("migrate", err, map[string]interface{}{"action": "merge_schemas"})
			return cliout.Errorf(cliout.CodeSchemaInvalid, "failed to merge schemas: %w", err)
		}

		mergedSchema := mergedResult.Content
		lineMap := mergedResult.LineMap

		// Validate merged schema
		if err := merger.Validate(mergedSchema); err != nil {
			journalLogger.LogError("migrate", err, map[string]interface{}{"action": "validate_schemas"})
			return cliout.Errorf(cliout.CodeSchemaInvalid, "schema validation failed: %w", err)
		}

		// Parse merged schema (capture errors with source mapping)
		_, err = eng.LoadSchemaFromString(mergedSchema)
		if err != nil {
			// Try to map error line to source file
			errMsg := err.Error()
			sourceInfo := tryMapErrorToSource(errMsg, lineMap)
			if sourceInfo != "" {
				errMsg = strings.ReplaceAll(errMsg, "schema.cham", sourceInfo)
				errMsg = sourceInfo + "\n" + errMsg
			}

			journalLogger.LogError("migrate", fmt.Errorf("%s", errMsg), map[string]interface{}{
				"action": "parse_schema",
				"files":  filenames,
			})

			// Save merged schema for debugging with timestamp
			if len(cfg.Schema.Paths) > 0 {
				debugDir := filepath.Join(filepath.Dir(cfg.Schema.Paths[0]), ".chameleon", "state", "debug")
				if mkErr := os.MkdirAll(debugDir, 0755); mkErr != nil {
					printError("Could not create debug directory: %v", mkErr)
				} else {
					timestamp := time.Now().Format("20060102-150405")
					debugPath := filepath.Join(debugDir, fmt.Sprintf("schema.merged.%s.cham", timestamp))
					if writeErr := os.WriteFile(debugPath, []byte(mergedSchema), 0644); writeErr != nil {
						printError("Could not write debug schema: %v", writeErr)
					} else {
						printError("Schema saved to %s for debugging", debugPath)
					}
				}
			}

			return cliout.Errorf(cliout.CodeSchemaInvalid, "failed to parse merged schemas:\n%s", errMsg).
				WithDetails(cliout.Detail{Code: cliout.CodeSchemaInvalid, Message: err.Error()})
		}

		printSuccess("Schema loaded and validated")

		// An apply needs a database. With no connection string (the default
		// ${DATABASE_URL} is not set in this shell) fail now, with the cause,
		// before the vault records a version or a failed migration for what is
		// only a missing variable.
		if !preview && strings.TrimSpace(cfg.Database.ConnectionString) == "" {
			journalLogger.LogError("migrate", fmt.Errorf("empty connection string"), map[string]interface{}{"action": "connection_string"})
			return cliout.New(cliout.CodeConnectionFailed, "no database connection string: database.connection_string in .chameleon.yml is empty after reading the environment (the default is ${DATABASE_URL}, and it is not set in this shell)").
				WithHint(`export DATABASE_URL="postgresql://user:password@localhost/dbname" (or set database.connection_string in .chameleon.yml), then run 'chameleon migrate --apply' again`)
		}

		// Preflight the complete DDL before changing the vault or returning up to date.
		printInfo("Generating migration SQL...")
		migrationSQL, err := eng.GenerateMigration()
		if err != nil {
			journalLogger.LogError("migrate", err, map[string]interface{}{"action": "generate"})
			return cliout.Errorf(cliout.CodeInternal, "failed to generate migration: %w", err)
		}

		// The merged schema is saved for vault registration and for 'verify'.
		// A preview works on a temporary copy and leaves the saved one alone.
		mergedSchemaPath := cfg.Schema.MergedOutput
		if strings.TrimSpace(mergedSchemaPath) == "" {
			mergedSchemaPath = filepath.Join(workDir, ".chameleon", "state", "schema.merged.cham")
		}
		if preview {
			tmp, tmpErr := os.CreateTemp("", "chameleon-merged-*.cham")
			if tmpErr != nil {
				journalLogger.LogError("migrate", tmpErr, map[string]interface{}{"action": "temp_merged_schema"})
				return cliout.Errorf(cliout.CodeInternal, "failed to create a temporary schema file: %w", tmpErr)
			}
			tmpPath := tmp.Name()
			defer os.Remove(tmpPath)
			_, writeErr := tmp.WriteString(mergedSchema)
			if closeErr := tmp.Close(); writeErr == nil {
				writeErr = closeErr
			}
			if writeErr != nil {
				journalLogger.LogError("migrate", writeErr, map[string]interface{}{"action": "temp_merged_schema"})
				return cliout.Errorf(cliout.CodeInternal, "failed to write a temporary schema file: %w", writeErr)
			}
			mergedSchemaPath = tmpPath
		} else {
			if err := os.MkdirAll(filepath.Dir(mergedSchemaPath), 0755); err != nil {
				journalLogger.LogError("migrate", err, map[string]interface{}{"action": "ensure_merged_schema_dir"})
				return cliout.Errorf(cliout.CodeInternal, "failed to prepare merged schema directory: %w", err)
			}
			if err := os.WriteFile(mergedSchemaPath, []byte(mergedSchema), 0644); err != nil {
				journalLogger.LogError("migrate", err, map[string]interface{}{"action": "save_merged_schema"})
				return cliout.Errorf(cliout.CodeInternal, "failed to save merged schema: %w", err)
			}
		}

		// Get current state early (needed for both normal and retry paths)
		currentState, err := stateTracker.LoadCurrent()
		if err != nil {
			journalLogger.LogError("migrate", err, map[string]interface{}{"action": "load_state"})
			return cliout.Errorf(cliout.CodeInternal, "failed to load current state: %w", err)
		}

		// Versions with missing or chm1 digests need a refresh. An apply
		// records them now (the integrity check above has passed); a preview
		// computes them in memory and writes nothing.
		if !preview {
			if err := migrateVaultDigests(v); err != nil {
				journalLogger.LogError("migrate", err, map[string]interface{}{"action": "migrate_digests"})
				return cliout.Errorf(cliout.CodeInternal, "failed to record schema digests: %w", err)
			}
		}

		// DETECT SCHEMA CHANGES (Schema Vault)

		changed, changesSummary, err := v.DetectChanges(mergedSchemaPath)
		if err != nil {
			journalLogger.LogError("migrate", err, map[string]interface{}{"action": "detect_changes"})
			return cliout.Errorf(cliout.CodeInternal, "failed to detect changes: %w", err)
		}

		currentVaultVersion := ""
		if v.Manifest != nil {
			currentVaultVersion = v.Manifest.CurrentVersion
		}

		hasPendingUnappliedVersion := currentVaultVersion != "" && (lastAppliedMigration == nil || lastAppliedMigration.Version != currentVaultVersion)

		if !changed {
			if !hasPendingUnappliedVersion {
				printInfo("No schema changes detected")
				fmt.Println()
				printSuccess("Schema is up to date")
				report.UpToDate = true
				report.Version = currentVaultVersion
				journalLogger.Log("migrate", "no_changes", map[string]interface{}{"action": "check"}, nil)
				return nil
			}

			changesSummary = fmt.Sprintf("Retry pending migration for %s", currentVaultVersion)
			printWarning("Schema unchanged, but latest version %s is not applied to database", currentVaultVersion)
			journalLogger.Log("migrate", "pending_unapplied", map[string]interface{}{
				"vault_version": currentVaultVersion,
			}, nil)
		}

		printInfo("Schema changes detected: %s", changesSummary)
		report.Changed = changed
		report.PendingUnapplied = hasPendingUnappliedVersion
		report.Summary = changesSummary

		printSuccess("Migration SQL generated")
		report.SQL = migrationSQL

		// Display migration plan
		fmt.Println()
		fmt.Println("─────────────────────────────────────────────────")
		fmt.Println("Migration SQL:")
		fmt.Println("─────────────────────────────────────────────────")
		fmt.Println(migrationSQL)
		fmt.Println("─────────────────────────────────────────────────")
		fmt.Println()
		printInfo("This migration is create-only: it never drops or alters data.")
		printWarning("Tables that already exist are NOT modified. Changed storage names can create new tables alongside the old ones. Rename existing tables or columns manually before applying.")
		fmt.Println()

		if preview {
			printInfo("Dry-run mode. Use --apply to execute migration.")
			journalLogger.Log("migrate", "dry_run", map[string]interface{}{"action": "check"}, nil)
			return nil
		}

		// REGISTER VERSION IN VAULT (before applying)

		if changed {
			printInfo("Registering new schema version...")
		} else {
			printInfo("Registering the pending schema version %s again (it was not applied yet)...", currentVaultVersion)
		}

		// Get author (current user or from config)
		author := os.Getenv("USER")
		if author == "" {
			author = "unknown"
		}

		newVersion, err := v.RegisterVersion(mergedSchemaPath, author, changesSummary)
		if err != nil {
			journalLogger.LogError("migrate", err, map[string]interface{}{"action": "register_version"})
			return cliout.Errorf(cliout.CodeInternal, "failed to register version: %w", err)
		}

		printSuccess("Registered as %s (%s)", newVersion.Version, versionIdentity(v, newVersion))
		report.Version = newVersion.Version
		report.Hash = newVersion.Hash
		report.SchemaDigest = newVersion.SchemaDigest
		if newVersion.Parent != nil {
			printInfo("Parent version: %s", *newVersion.Parent)
		}

		printInfo("Connecting to database...")

		// Connect to database
		connCtx, connCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer connCancel()

		conn, err := connectMigration(connCtx, cfg.Database.ConnectionString, report)
		if err != nil {
			currentState.Status = "pending_migration"
			if saveErr := stateTracker.SaveCurrent(currentState); saveErr != nil {
				journalLogger.LogError("migrate", saveErr, map[string]interface{}{"action": "save_state_connect_failure"})
			}

			failedMigration := &state.Migration{
				Version:     newVersion.Version,
				Timestamp:   time.Now(),
				Type:        "auto",
				Description: changesSummary,
				Status:      "failed",
				SchemaHash:  newVersion.Hash,
				DDLHash:     state.HashDDL(migrationSQL),
				Checksum:    "pending",
			}
			if addErr := stateTracker.AddMigration(failedMigration); addErr != nil {
				journalLogger.LogError("migrate", addErr, map[string]interface{}{"action": "record_failed_migration_connect"})
			}

			journalLogger.LogMigration(newVersion.Version, "failed", 0, "", map[string]interface{}{
				"error": err.Error(),
			})
			v.AppendLog("MIGRATE", newVersion.Version, map[string]string{
				"status": "failed",
				"error":  err.Error(),
			})

			journalLogger.LogError("migrate", err, map[string]interface{}{"action": "connect"})
			return cliout.Errorf(cliout.CodeConnectionFailed, "failed to connect to database: %w", err).
				WithHint("check database.connection_string in .chameleon.yml; the schema version was registered and can be retried")
		}
		defer conn.Close(connCtx)

		printSuccess("Connected to database")

		// ChameleonDB does not create backups. The migration is create-only,
		// but take your own backup before applying.
		printInfo("No backup is created by ChameleonDB; use pg_dump if you need one")

		// Apply migration
		printInfo("Applying migration...")
		startTime := time.Now()

		_, err = conn.Exec(ctx, migrationSQL)
		if err != nil {
			duration := time.Since(startTime).Milliseconds()

			currentState.Status = "pending_migration"
			if saveErr := stateTracker.SaveCurrent(currentState); saveErr != nil {
				journalLogger.LogError("migrate", saveErr, map[string]interface{}{"action": "save_state_exec_failure"})
			}

			failedMigration := &state.Migration{
				Version:     newVersion.Version,
				Timestamp:   time.Now(),
				Type:        "auto",
				Description: changesSummary,
				Status:      "failed",
				SchemaHash:  newVersion.Hash,
				DDLHash:     state.HashDDL(migrationSQL),
				Checksum:    "pending",
			}
			if addErr := stateTracker.AddMigration(failedMigration); addErr != nil {
				journalLogger.LogError("migrate", addErr, map[string]interface{}{"action": "record_failed_migration_exec"})
			}

			journalLogger.LogMigration(newVersion.Version, "failed", duration, "", map[string]interface{}{
				"error": err.Error(),
			})

			// Log failure in vault
			v.AppendLog("MIGRATE", newVersion.Version, map[string]string{
				"status": "failed",
				"error":  err.Error(),
			})

			printError("Migration failed")
			return cliout.Errorf(cliout.CodeApplyFailed, "failed to execute migration: %w", err)
		}

		duration := time.Since(startTime).Milliseconds()
		printSuccess("Migration applied successfully")

		// Update state
		printInfo("Updating state...")
		currentState.Status = "in_sync"
		currentState.Migrations.AppliedCount++
		currentState.Migrations.LastAppliedAt = time.Now()

		if err := stateTracker.SaveCurrent(currentState); err != nil {
			journalLogger.LogError("migrate", err, map[string]interface{}{"action": "save_state"})
			// Don't fail on state update error, migration was successful
			printError("Warning: Failed to update state: %v", err)
		} else {
			printSuccess("State updated")
		}

		// Add migration to manifest
		migration := &state.Migration{
			Version:     newVersion.Version, // Use vault version
			Timestamp:   time.Now(),
			Type:        "auto",
			Description: changesSummary,
			AppliedAt:   time.Now(),
			Status:      "applied",
			SchemaHash:  newVersion.Hash, // Use vault hash
			DDLHash:     state.HashDDL(migrationSQL),
			Checksum:    "verified",
		}

		if err := stateTracker.AddMigration(migration); err != nil {
			journalLogger.LogError("migrate", err, map[string]interface{}{"action": "add_migration"})
			// Don't fail, migration was successful
			printError("Warning: Failed to record migration: %v", err)
		}

		// Log migration success (both journal and vault)
		journalLogger.LogMigration(migration.Version, "applied", duration, "", map[string]interface{}{
			"tables_created": 0,
		})

		v.AppendLog("MIGRATE", newVersion.Version, map[string]string{
			"status":   "applied",
			"duration": fmt.Sprintf("%dms", duration),
		})

		report.Applied = true
		report.DurationMs = duration

		fmt.Println()
		printSuccess("Migration completed successfully!")
		fmt.Println()
		fmt.Println("Summary:")
		fmt.Printf("  Version:  %s\n", migration.Version)
		if newVersion.SchemaDigest != "" {
			fmt.Printf("  Digest:   %s\n", vault.ShortID(newVersion.SchemaDigest))
		} else {
			fmt.Printf("  Hash:     %s\n", newVersion.Hash[:16]+"...")
		}
		fmt.Printf("  Duration: %dms\n", duration)
		fmt.Printf("  Status:   applied\n")
		fmt.Println()

		if firstApply {
			if err := afterFirstApply(v, journalLogger, noInput(migrateNoInput), migrateSetMode); err != nil {
				return err
			}
		}

		if mode, modeErr := v.GetParanoidMode(); modeErr == nil {
			if notice := readonlyNotice(mode); notice != "" {
				fmt.Print(notice)
				fmt.Println()
			}
		}

		return nil
	},
}

// Only notices emitted by the deferred constraint guard are differences.
func connectMigration(ctx context.Context, url string, report *migrateReport) (*pgx.Conn, error) {
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	cfg.OnNotice = report.onNotice
	return pgx.ConnectConfig(ctx, cfg)
}

func (report *migrateReport) onNotice(_ *pgconn.PgConn, n *pgconn.Notice) {
	if n.Code == "CH001" {
		report.Differences = append(report.Differences, n.Message)
		printWarning("%s", n.Message)
	}
}

// migrateReport includes the SQL plan when changes are detected.
type migrateReport struct {
	Differences      []string `json:"differences,omitempty"`
	Mode             string   `json:"mode"` // check | dry_run | apply
	UpToDate         bool     `json:"up_to_date"`
	Changed          bool     `json:"changed"`
	PendingUnapplied bool     `json:"pending_unapplied"`
	Summary          string   `json:"summary,omitempty"`
	SQL              string   `json:"sql,omitempty"`
	Applied          bool     `json:"applied"`
	Version          string   `json:"version,omitempty"`
	// Hash is the SHA-256 of the registered snapshot's bytes.
	Hash string `json:"hash,omitempty"`
	// SchemaDigest is the canonical digest of the registered version
	// ("chm2:sha256:<hex>"), its identity. Since v1.4.0.
	SchemaDigest string `json:"schema_digest,omitempty"`
	DurationMs   int64  `json:"duration_ms,omitempty"`
}

// versionIdentity is how a version is shown to people: "digest <12 hex>", or
// "hash <12 hex>..." for a version without a digest.
func versionIdentity(v *vault.Vault, entry *vault.VersionEntry) string {
	if digest := v.VersionDigest(entry); digest != "" {
		return "digest " + vault.ShortID(digest)
	}
	return "hash " + vault.ShortID(entry.Hash) + "..."
}

// migrateVaultDigests records the schema digest of the versions registered
// before v1.4.0 and says what it did.
func migrateVaultDigests(v *vault.Vault) error {
	results, err := v.MigrateSchemaDigests()
	if err != nil {
		return err
	}
	for _, r := range results {
		switch {
		case r.Skipped:
			printWarning("Schema digest of %s not computed: its snapshot fails its content hash (%s)", r.Version, r.Reason)
		case r.SchemaDigest != "":
			printInfo("Recorded schema digest of %s: %s", r.Version, vault.ShortID(r.SchemaDigest))
		default:
			printWarning("%s has no schema digest: %s", r.Version, r.Reason)
		}
	}
	return nil
}

func init() {
	supportJSON(migrateCmd)
	migrateCmd.Flags().BoolVar(&dryRun, "dry-run", false, "show migration SQL without applying")
	migrateCmd.Flags().BoolVar(&applyMigration, "apply", false, "apply migration to database")
	migrateCmd.Flags().BoolVar(&checkOnly, "check", false, "only check for pending migrations (default)")
	migrateCmd.Flags().BoolVar(&migrateNoInput, "no-input", false, "never ask questions (also the case without a terminal or with CI set)")
	migrateCmd.Flags().StringVar(&migrateSetMode, "set-mode", "", "after the first successful apply, switch to this mode (only \"standard\"); reads the password from CHAMELEON_MODE_PASSWORD")

	rootCmd.AddCommand(migrateCmd)
}

// tryMapErrorToSource maps parser line numbers to source schema files.
func tryMapErrorToSource(errMsg string, lineMap map[int]schema.SourceLine) string {
	// Supported patterns: "line 25", "--> file:25:5", " 25 │".
	patterns := []string{
		`line (\d+)`,
		`-->.*?:(\d+):`,
		`\s(\d+)\s*│`,
	}

	for _, pattern := range patterns {
		re := regexp.MustCompile(pattern)
		matches := re.FindStringSubmatch(errMsg)
		if len(matches) > 1 {
			lineNum, _ := strconv.Atoi(matches[1])

			if source, exists := lineMap[lineNum]; exists {
				return fmt.Sprintf("Error in %s:%d", source.File, source.LineNumber)
			}

			// Look for a nearby source line when offsets differ.
			for offset := 1; offset <= 5; offset++ {
				if source, exists := lineMap[lineNum-offset]; exists {
					return fmt.Sprintf("Error in %s:%d", source.File, source.LineNumber+offset)
				}
				if source, exists := lineMap[lineNum+offset]; exists {
					return fmt.Sprintf("Error in %s:%d", source.File, source.LineNumber-offset)
				}
			}
		}
	}

	return ""
}
