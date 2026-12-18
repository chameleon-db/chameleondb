package integration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chameleon-db/chameleondb/chameleon/internal/state"
	"github.com/chameleon-db/chameleondb/chameleon/pkg/vault"
	"github.com/stretchr/testify/require"
)

// Schema digest in the vault (E1-13, ADR-0005), end to end: a project whose
// vault was written by v1.3.3-alpha (pkg/vault/testdata/v1.3.3) is applied
// with this build against PostgreSQL 16.

// digestV003Schema has the meaning of the fixture's current version, v003.
const digestV003Schema = `entity User {
    id: uuid primary,
    email: string unique,
    name: string,
    created_at: timestamp default now(),
    posts: [Post] via author_id,
}

entity Post {
    id: uuid primary,
    title: string,
    author_id: uuid,
    author: User,
}
`

func (p *cliProject) installV133Vault(name string) {
	p.t.Helper()
	src := filepath.Join("..", "..", "pkg", "vault", "testdata", "v1.3.3", name)
	dst := filepath.Join(p.dir, ".chameleon", "vault")
	if err := os.RemoveAll(dst); err != nil {
		p.t.Fatal(err)
	}
	err := filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		p.t.Fatal(err)
	}
}

func (p *cliProject) vaultFile(name string) string {
	p.t.Helper()
	data, err := os.ReadFile(filepath.Join(p.dir, ".chameleon", "vault", name))
	if err != nil {
		p.t.Fatal(err)
	}
	return string(data)
}

func countLines(text, substr string) int {
	n := 0
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, substr) {
			n++
		}
	}
	return n
}

// TestCLISchemaDigestOnV133Vault: preview writes nothing; the first apply
// records digests for the old versions, keeps their hashes and logs it; the
// digest is stable across runs; a formatting change is not a new version; a
// real change is; status and verify compare by digest.
func TestCLISchemaDigestOnV133Vault(t *testing.T) {
	p := newCLIProject(t)
	p.writeSchema("// app schema, reformatted since v003 was registered\n" + digestV003Schema)
	p.installV133Vault("clean")
	manifest := p.vaultFile("manifest.json")
	v003Hash := strings.TrimSpace(p.vaultFile(filepath.Join("hashes", "v003.hash")))

	// A preview writes nothing to the vault.
	p.want(p.run(nil, "migrate", "--dry-run", "--json"), 0)
	p.want(p.run(nil, "migrate", "--json"), 0)
	if p.vaultFile("manifest.json") != manifest {
		t.Fatal("a preview rewrote the manifest")
	}
	if strings.Contains(p.vaultFile("integrity.log"), "[DIGEST]") {
		t.Fatal("a preview wrote to the integrity log")
	}

	// status, before any migration, already compares by digest (in memory).
	env := p.want(p.run(nil, "status", "--json"), 0)
	schema, _ := env.Data["schema"].(map[string]any)
	digest, _ := schema["schema_digest"].(string)
	if schema["state"] != "up_to_date" || schema["compared_by"] != "schema_digest" ||
		!strings.HasPrefix(digest, "chm2:sha256:") || schema["hash"] != v003Hash {
		t.Fatalf("status before apply: %v", schema)
	}

	// First apply: same schema as v003, which is not applied yet, so v003 is
	// applied. The digests are recorded.
	modeEnv := []string{"CHAMELEON_MODE_PASSWORD=" + cliModePassword}
	r := p.run(modeEnv, "migrate", "--apply", "--json", "--no-input", "--set-mode", "standard")
	env = p.want(r, 0)
	if env.Data["applied"] != true || env.Data["version"] != "v003" {
		t.Fatalf("first apply: %v\n%s", env.Data, r)
	}
	if env.Data["schema_digest"] != digest || env.Data["hash"] != v003Hash {
		t.Fatalf("first apply identity: %v (want digest %s, hash %s)", env.Data, digest, v003Hash)
	}
	if !tableExists(t, "users") || !tableExists(t, "posts") {
		t.Fatal("tables were not created")
	}
	if strings.Contains(r.stderr, "chm2:sha256:") {
		t.Errorf("human output should show the digest without its prefix:\n%s", r.stderr)
	}

	migrated := p.vaultFile("manifest.json")
	if strings.Count(migrated, `"schema_digest": "chm2:sha256:`) != 2 ||
		strings.Count(migrated, `"schema_digest_error"`) != 1 ||
		!strings.Contains(migrated, `"hash": "`+v003Hash+`"`) {
		t.Fatalf("manifest after the first apply:\n%s", migrated)
	}
	log := p.vaultFile("integrity.log")
	if countLines(log, "[DIGEST]") != 3 || countLines(log, "action=schema_digest_unavailable") != 1 {
		t.Fatalf("integrity log:\n%s", log)
	}

	// Stable across runs: nothing changes, nothing is logged again.
	for i := 0; i < 2; i++ {
		env = p.want(p.run(nil, "migrate", "--apply", "--json", "--no-input"), 0)
		if env.Data["up_to_date"] != true || env.Data["applied"] != false {
			t.Fatalf("run %d: %v", i, env.Data)
		}
	}
	if p.vaultFile("manifest.json") != migrated || countLines(p.vaultFile("integrity.log"), "[DIGEST]") != 3 {
		t.Fatal("later runs changed the digests")
	}

	// Formatting and comments are not a new version.
	p.writeSchema(strings.ReplaceAll(digestV003Schema, "    ", "\t") + "\n// trailing note\n")
	env = p.want(p.run(nil, "migrate", "--apply", "--json", "--no-input"), 0)
	if env.Data["up_to_date"] != true {
		t.Fatalf("reformatted schema: %v", env.Data)
	}

	// status and verify agree.
	env = p.want(p.run(nil, "status", "--json"), 0)
	schema, _ = env.Data["schema"].(map[string]any)
	if schema["state"] != "up_to_date" || schema["schema_digest"] != digest {
		t.Fatalf("status: %v", schema)
	}
	env = p.want(p.run(nil, "verify", "--json"), 0)
	file, _ := env.Data["schema_file"].(map[string]any)
	if env.Data["valid"] != true || file["matches_current"] != true || file["compared_by"] != "schema_digest" {
		t.Fatalf("verify: %v", env.Data)
	}
	// The merged file was reformatted, so its bytes differ from the snapshot.
	if file["content_matches_current"] != false {
		t.Fatalf("verify content_matches_current: %v", file)
	}

	// A real change is a new version with a new digest.
	p.writeSchema(strings.Replace(digestV003Schema, "    title: string,\n", "    title: string,\n    body: string nullable,\n", 1))
	env = p.want(p.run(nil, "migrate", "--apply", "--json", "--no-input"), 0)
	if env.Data["version"] != "v004" || env.Data["schema_digest"] == digest {
		t.Fatalf("changed schema: %v", env.Data)
	}
}

// TestCLIEditedV133SnapshotBlocksApply: a vault whose snapshot fails its
// content hash still fails the integrity check, and nothing is recorded.
func TestCLIEditedV133SnapshotBlocksApply(t *testing.T) {
	p := newCLIProject(t)
	p.writeSchema(digestV003Schema)
	p.installV133Vault("edited")
	manifest := p.vaultFile("manifest.json")

	env := p.want(p.run(nil, "migrate", "--apply", "--json", "--no-input"), 5)
	if env.Errors[0].Code != "integrity_failed" {
		t.Fatalf("errors: %+v", env.Errors)
	}
	if p.vaultFile("manifest.json") != manifest {
		t.Fatal("a failed integrity check must not record digests")
	}
	if tableExists(t, "users") {
		t.Fatal("the database was changed")
	}
	env = p.want(p.run(nil, "verify", "--json"), 5)
	if env.Data["valid"] != false {
		t.Fatalf("verify: %v", env.Data)
	}
}

func TestCLIUpgradeCHM1(t *testing.T) {
	p := newCLIProject(t)
	p.writeSchema(digestV003Schema)
	p.installV133Vault("clean")
	old := "chm1:sha256:" + strings.Repeat("a", 64)
	before := strings.Replace(p.vaultFile("manifest.json"), `"version": "v003",`, `"version": "v003", "schema_digest": "`+old+`",`, 1)
	if err := os.WriteFile(filepath.Join(p.dir, ".chameleon", "vault", "manifest.json"), []byte(before), 0644); err != nil {
		t.Fatal(err)
	}
	r := p.run(nil, "verify", "--json")
	report := p.want(r, 0)
	require.Equal(t, 1, report.SchemaVersion)
	require.Contains(t, r.stderr, "recorded with an older format")
	versions, ok := report.Data["versions"].([]any)
	require.True(t, ok)
	require.Len(t, versions, 3)
	found := false
	for _, raw := range versions {
		version, ok := raw.(map[string]any)
		require.True(t, ok)
		if version["version"] == "v003" {
			require.Equal(t, old, version["schema_digest"])
			require.Equal(t, true, version["older_format"])
			found = true
		} else {
			require.NotContains(t, version, "older_format")
		}
	}
	require.True(t, found)
	p.want(p.run(nil, "migrate", "--dry-run", "--json"), 0)
	if p.vaultFile("manifest.json") != before {
		t.Fatal("preview persisted the upgrade")
	}
	env := p.want(p.run([]string{"CHAMELEON_MODE_PASSWORD=" + cliModePassword}, "migrate", "--apply", "--json", "--no-input", "--set-mode", "standard"), 0)
	after := p.vaultFile("manifest.json")
	verified := p.run(nil, "verify", "--json")
	p.want(verified, 0)
	require.NotContains(t, verified.stdout, `"older_format"`)
	if env.Data["version"] != "v003" || strings.Contains(after, old) || strings.Count(after, "chm2:sha256:") != 2 || !strings.Contains(p.vaultFile("integrity.log"), old) {
		t.Fatal("upgrade did not preserve the version and record the transition")
	}
	p.want(p.run(nil, "migrate", "--apply", "--json", "--no-input"), 0)
	if p.vaultFile("manifest.json") != after {
		t.Fatal("second apply rewrote the manifest")
	}
}

func TestCLIRejectsInvalidDDLBeforeExecution(t *testing.T) {
	p := newCLIProject(t)
	// A table that would sort first exposes any partial DDL execution.
	p.writeSchema(`entity Anchor { id: uuid primary, }
entity Category { id: uuid primary, parent_id: uuid nullable, parent: Category on delete cascade, children: [Category] via parent_id, }`)
	p.installV133Vault("clean")
	var firstMessage string
	check := func(flag string) {
		t.Helper()
		before := p.vaultFile("manifest.json")
		r := p.run([]string{"CHAMELEON_MODE_PASSWORD=" + cliModePassword}, "migrate", flag, "--json", "--no-input")
		report := p.want(r, 1)
		message := report.Errors[0].Message
		require.Contains(t, message, "Category.parent")
		require.Contains(t, message, "Category.children")
		if firstMessage == "" {
			firstMessage = message
		}
		require.Equal(t, firstMessage, message)
		require.Empty(t, report.Data["sql"])
		require.False(t, tableExists(t, "anchors"))
		require.False(t, tableExists(t, "categories"))
		require.Equal(t, before, p.vaultFile("manifest.json"))
	}
	check("--dry-run")
	check("--apply")

	// The no-change path must also reject conflicting declarations.
	v := vault.NewVault(p.dir)
	require.NoError(t, v.SetParanoidMode("standard"))
	source := filepath.Join(p.dir, "schemas", "app.cham")
	entry, err := v.RegisterVersion(source, "fixture", "existing schema")
	require.NoError(t, err)
	tracker, err := state.NewTracker(filepath.Join(p.dir, ".chameleon", "state"))
	require.NoError(t, err)
	require.NoError(t, tracker.AddMigration(&state.Migration{Version: entry.Version, Status: "applied"}))
	changed, _, err := v.DetectChanges(source)
	require.NoError(t, err)
	require.False(t, changed)
	check("--dry-run")
	check("--apply")
}
