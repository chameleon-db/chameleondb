package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chameleon-db/chameleondb/chameleon/pkg/vault"
)

// In-process tests of the schema-digest behaviour of status, verify and
// migrate (E1-13), on a vault written by v1.3.3-alpha
// (pkg/vault/testdata/v1.3.3, see its README).

const v133Fixtures = "../../pkg/vault/testdata/v1.3.3"

// v003Source is the schema of the fixture's current version, v003, without
// the merger's header comment.
const v003Source = `entity User {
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

// projectWithV133Vault creates a project whose schemas/schema.cham holds
// schemaSource and whose vault is a copy of the fixture `name`.
func projectWithV133Vault(t *testing.T, name, schemaSource string) string {
	t.Helper()
	dir := t.TempDir()
	wantExit(t, runCLI(t, dir, "init", "--no-input", "--no-example"), 0)
	writeSchema(t, dir, schemaSource)

	src := filepath.Join(v133Fixtures, name)
	dst := filepath.Join(dir, vault.VaultDirName)
	if err := os.RemoveAll(dst); err != nil {
		t.Fatal(err)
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
		t.Fatal(err)
	}
	return dir
}

func writeSchema(t *testing.T, dir, source string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "schemas"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "schemas", "schema.cham"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readManifest(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, vault.VaultDirName, vault.ManifestFileName))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func chdir(t *testing.T, dir string) {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
}

func TestStatusComparesByDigestOnUnmigratedV133Vault(t *testing.T) {
	// The project schema has the same meaning as v003 but other bytes (a
	// comment, no merger header from the same path).
	dir := projectWithV133Vault(t, "clean", "// edited comment\n"+v003Source)
	manifest := readManifest(t, dir)

	v := vault.NewVault(dir)
	report := buildStatusReport(v, dir, nil)
	s := report.Schema
	if s.State != schemaStateUpToDate || s.ComparedBy != vault.ComparedBySchemaDigest {
		t.Fatalf("status: %+v", s)
	}
	if s.CurrentVersion != "v003" || !vault.IsSchemaDigest(s.SchemaDigest) || len(s.Hash) != 64 {
		t.Fatalf("status identity: %+v", s)
	}
	want, err := vault.SchemaDigestOf([]byte(v003Source))
	if err != nil || s.SchemaDigest != want {
		t.Fatalf("schema_digest = %q, want %q (%v)", s.SchemaDigest, want, err)
	}
	if report.Vault.Integrity != "ok" {
		t.Fatalf("vault: %+v", report.Vault)
	}

	// status writes nothing, also on a vault that has no digests yet.
	if readManifest(t, dir) != manifest {
		t.Fatal("status rewrote the manifest")
	}

	// A real change is reported.
	writeSchema(t, dir, strings.Replace(v003Source, "title: string,", "title: string nullable,", 1))
	if s := buildStatusReport(v, dir, nil).Schema; s.State != schemaStateModified || s.ComparedBy != vault.ComparedBySchemaDigest {
		t.Fatalf("modified schema: %+v", s)
	}

	// A project schema without canonical form falls back to the content hash.
	writeSchema(t, dir, "entity User { id: uuid primary, s: string default \"C:\\p\", }")
	if s := buildStatusReport(v, dir, nil).Schema; s.State != schemaStateModified || s.ComparedBy != vault.ComparedByHash {
		t.Fatalf("schema without digest: %+v", s)
	}
}

func TestStatusCurrentVersionWithoutDigest(t *testing.T) {
	dir := projectWithV133Vault(t, "clean", v003Source)
	// Make v002 current: its snapshot has no canonical form.
	data := strings.Replace(readManifest(t, dir), `"current_version": "v003"`, `"current_version": "v002"`, 1)
	if err := os.WriteFile(filepath.Join(dir, vault.VaultDirName, vault.ManifestFileName), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}

	s := buildStatusReport(vault.NewVault(dir), dir, nil).Schema
	if s.CurrentVersion != "v002" || s.SchemaDigest != "" || s.ComparedBy != vault.ComparedByHash || s.State != schemaStateModified {
		t.Fatalf("status: %+v", s)
	}
	printSchemaStatus(s) // shows the hash; must not panic without a digest
}

func TestMigrateVaultDigestsRecordsAndIsStable(t *testing.T) {
	dir := projectWithV133Vault(t, "clean", v003Source)
	v := vault.NewVault(dir)

	if err := migrateVaultDigests(v); err != nil {
		t.Fatal(err)
	}
	first := readManifest(t, dir)
	if strings.Count(first, `"schema_digest": "chm1:sha256:`) != 2 || !strings.Contains(first, `"schema_digest_error"`) {
		t.Fatalf("manifest after migration:\n%s", first)
	}

	// Further runs change nothing.
	for i := 0; i < 3; i++ {
		if err := migrateVaultDigests(v); err != nil {
			t.Fatal(err)
		}
		if readManifest(t, dir) != first {
			t.Fatalf("run %d rewrote the manifest", i)
		}
	}

	if err := v.Load(); err != nil {
		t.Fatal(err)
	}
	current, err := v.GetCurrentVersion()
	if err != nil {
		t.Fatal(err)
	}
	if got := versionIdentity(v, current); got != "digest "+vault.ShortID(current.SchemaDigest) || strings.Contains(got, "chm1") {
		t.Fatalf("versionIdentity = %q", got)
	}
	noDigest, _ := v.GetVersion("v002")
	if got := versionIdentity(v, noDigest); got != "hash "+noDigest.Hash[:12]+"..." {
		t.Fatalf("versionIdentity without digest = %q", got)
	}
}

func TestMigrateVaultDigestsSkipsEditedSnapshot(t *testing.T) {
	dir := projectWithV133Vault(t, "edited", v003Source)
	if err := migrateVaultDigests(vault.NewVault(dir)); err != nil {
		t.Fatal(err)
	}
	v := vault.NewVault(dir)
	entry, err := v.GetVersion("v001")
	if err != nil {
		t.Fatal(err)
	}
	if entry.SchemaDigest != "" || entry.SchemaDigestError != "" {
		t.Fatalf("v001 fails its content hash; nothing may be recorded: %+v", entry)
	}
}

func TestVerifyComparesSchemaFileByDigest(t *testing.T) {
	dir := projectWithV133Vault(t, "clean", v003Source)
	chdir(t, dir)
	merged := filepath.Join(dir, ".chameleon", "state", "schema.merged.cham")
	if err := os.MkdirAll(filepath.Dir(merged), 0o755); err != nil {
		t.Fatal(err)
	}

	run := func(content string) verifyReport {
		t.Helper()
		if err := os.WriteFile(merged, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		jsonResult = nil
		if err := runVerify(verifyCmd, nil); err != nil {
			t.Fatalf("verify: %v", err)
		}
		report, ok := jsonResult.(verifyReport)
		if !ok {
			t.Fatalf("verify result: %#v", jsonResult)
		}
		return report
	}

	// Other bytes, same schema: it matches, by digest.
	r := run("// a comment the snapshot does not have\n" + v003Source)
	if r.SchemaFile.MatchesCurrent == nil || !*r.SchemaFile.MatchesCurrent || r.SchemaFile.ComparedBy != vault.ComparedBySchemaDigest {
		t.Fatalf("schema_file: %+v", r.SchemaFile)
	}
	if r.SchemaFile.ContentMatchesCurrent == nil || *r.SchemaFile.ContentMatchesCurrent {
		t.Fatalf("other bytes must not match by content: %+v", r.SchemaFile)
	}
	if !r.Valid || len(r.Versions) != 3 {
		t.Fatalf("report: %+v", r)
	}
	// Not migrated yet: no recorded digests to list.
	for _, ver := range r.Versions {
		if ver.SchemaDigest != "" {
			t.Fatalf("unmigrated version lists a digest: %+v", ver)
		}
	}

	// A different schema does not match.
	r = run(strings.Replace(v003Source, "name: string,", "name: string nullable,", 1))
	if r.SchemaFile.MatchesCurrent == nil || *r.SchemaFile.MatchesCurrent {
		t.Fatalf("schema_file: %+v", r.SchemaFile)
	}

	// After the migration, verify lists the recorded digests.
	if err := migrateVaultDigests(vault.NewVault(dir)); err != nil {
		t.Fatal(err)
	}
	// The exact bytes of the stored snapshot match by content too.
	snapshot, err := os.ReadFile(filepath.Join(dir, vault.VaultDirName, vault.VersionsDirName, "v003.json"))
	if err != nil {
		t.Fatal(err)
	}
	r = run(string(snapshot))
	if r.SchemaFile.ContentMatchesCurrent == nil || !*r.SchemaFile.ContentMatchesCurrent || !*r.SchemaFile.MatchesCurrent {
		t.Fatalf("identical bytes: %+v", r.SchemaFile)
	}

	r = run(v003Source)
	digests := 0
	for _, ver := range r.Versions {
		if ver.SchemaDigest != "" {
			digests++
		}
	}
	if digests != 2 {
		t.Fatalf("expected 2 listed digests: %+v", r.Versions)
	}
}

func TestVerifyStillReportsAnEditedSnapshot(t *testing.T) {
	dir := projectWithV133Vault(t, "edited", v003Source)
	chdir(t, dir)
	jsonResult = nil
	err := runVerify(verifyCmd, nil)
	if err == nil {
		t.Fatal("verify must fail on a snapshot that fails its content hash")
	}
	report := jsonResult.(verifyReport)
	if report.Valid || len(report.Versions) != 3 {
		t.Fatalf("report: %+v", report)
	}
	failed := ""
	for _, ver := range report.Versions {
		if !ver.OK {
			failed = ver.Version
		}
	}
	if failed != "v001" {
		t.Fatalf("expected v001 to fail: %+v", report.Versions)
	}
}
