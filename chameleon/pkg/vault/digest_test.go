package vault

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The fixtures under testdata/v1.3.3 were written by the vault code of
// v1.3.3-alpha (see testdata/v1.3.3/README.md):
//
//	v001  parses and type-checks under this build
//	v002  parsed in v1.3.3 but not here: default "C:\profiles" uses an
//	      escape the DSL now rejects
//	v003  parses (current version)
//
// In "edited", v001's snapshot was changed after registration, so it fails
// its content hash.

// copyFixture copies testdata/v1.3.3/<name> into a new project's vault and
// returns the vault.
func copyFixture(t *testing.T, name string) *Vault {
	t.Helper()
	root := t.TempDir()
	src := filepath.Join("testdata", "v1.3.3", name)
	dst := filepath.Join(root, VaultDirName)
	err := filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0644)
	})
	if err != nil {
		t.Fatalf("copy fixture %s: %v", name, err)
	}
	return NewVault(root)
}

func readFixtureSnapshot(t *testing.T, name, version string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "v1.3.3", name, VersionsDirName, version+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func mustDigest(t *testing.T, content []byte) string {
	t.Helper()
	d, err := SchemaDigestOf(content)
	if err != nil {
		t.Fatalf("SchemaDigestOf: %v", err)
	}
	return d
}

func manifestBytes(t *testing.T, v *Vault) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(v.RootPath, VaultDirName, ManifestFileName))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func logLines(t *testing.T, v *Vault, action string) []string {
	t.Helper()
	lines, err := v.ReadLog()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, l := range lines {
		if strings.Contains(l, "["+action+"]") {
			out = append(out, l)
		}
	}
	return out
}

func TestFixtureIsAV133Vault(t *testing.T) {
	v := copyFixture(t, "clean")
	if err := v.Load(); err != nil {
		t.Fatal(err)
	}
	if len(v.Manifest.Versions) != 3 || v.Manifest.CurrentVersion != "v003" {
		t.Fatalf("unexpected fixture manifest: %+v", v.Manifest)
	}
	for _, e := range v.Manifest.Versions {
		if e.SchemaDigest != "" || e.SchemaDigestError != "" {
			t.Fatalf("%s: a v1.3.3 manifest has no digest fields", e.Version)
		}
	}
	if strings.Contains(string(manifestBytes(t, v)), "schema_digest") {
		t.Fatal("a v1.3.3 manifest has no schema_digest keys")
	}
	res, err := v.VerifyIntegrity()
	if err != nil || !res.Valid {
		t.Fatalf("clean fixture should verify: %v %+v", err, res)
	}
}

func TestMigrateSchemaDigestsFromV133(t *testing.T) {
	v := copyFixture(t, "clean")
	before := make(map[string]string)
	if err := v.Load(); err != nil {
		t.Fatal(err)
	}
	for _, e := range v.Manifest.Versions {
		before[e.Version] = e.Hash
	}

	results, err := v.MigrateSchemaDigests()
	if err != nil {
		t.Fatalf("MigrateSchemaDigests: %v", err)
	}
	if len(results) != 3 {
		t.Fatalf("expected 3 results, got %+v", results)
	}

	want1 := mustDigest(t, readFixtureSnapshot(t, "clean", "v001"))
	want3 := mustDigest(t, readFixtureSnapshot(t, "clean", "v003"))

	if r := results[0]; r.Version != "v001" || r.SchemaDigest != want1 || r.Skipped || r.Reason != "" {
		t.Fatalf("v001: %+v", r)
	}
	if r := results[1]; r.Version != "v002" || r.SchemaDigest != "" || r.Skipped || !strings.Contains(r.Reason, "Unknown escape") {
		t.Fatalf("v002: %+v", r)
	}
	if r := results[2]; r.Version != "v003" || r.SchemaDigest != want3 || r.Skipped {
		t.Fatalf("v003: %+v", r)
	}

	// Recorded in the manifest; the content hashes are kept.
	reloaded := NewVault(v.RootPath)
	if err := reloaded.Load(); err != nil {
		t.Fatal(err)
	}
	got := reloaded.Manifest.Versions
	if got[0].SchemaDigest != want1 || got[2].SchemaDigest != want3 {
		t.Fatalf("digests not recorded: %+v", got)
	}
	if got[1].SchemaDigest != "" || !strings.Contains(got[1].SchemaDigestError, "Unknown escape") {
		t.Fatalf("v002 should record the reason: %+v", got[1])
	}
	for _, e := range got {
		if e.Hash != before[e.Version] {
			t.Fatalf("%s: content hash changed from %s to %s", e.Version, before[e.Version], e.Hash)
		}
		if !IsSchemaDigest(e.SchemaDigest) && e.SchemaDigest != "" {
			t.Fatalf("%s: not a digest: %q", e.Version, e.SchemaDigest)
		}
		if IsSchemaDigest(e.Hash) {
			t.Fatalf("%s: a content hash must not look like a digest", e.Version)
		}
	}

	// Integrity still holds: snapshots and hash files were not touched.
	res, err := reloaded.VerifyIntegrity()
	if err != nil || !res.Valid {
		t.Fatalf("integrity after migration: %v %+v", err, res)
	}

	// The integrity log has one line per recorded version, with the old and
	// the new value.
	lines := logLines(t, v, "DIGEST")
	if len(lines) != 3 {
		t.Fatalf("expected 3 DIGEST log lines, got %q", lines)
	}
	if !strings.Contains(lines[0], "version=v001") || !strings.Contains(lines[0], "hash="+before["v001"]) ||
		!strings.Contains(lines[0], "schema_digest="+want1) || !strings.Contains(lines[0], "action=schema_digest_added") {
		t.Fatalf("v001 log line: %s", lines[0])
	}
	if !strings.Contains(lines[1], "version=v002") || !strings.Contains(lines[1], "action=schema_digest_unavailable") ||
		!strings.Contains(lines[1], `reason="`) {
		t.Fatalf("v002 log line: %s", lines[1])
	}

	// A second run finds nothing to do and writes nothing.
	manifest := manifestBytes(t, v)
	again, err := v.MigrateSchemaDigests()
	if err != nil || len(again) != 0 {
		t.Fatalf("second run: %+v %v", again, err)
	}
	if string(manifestBytes(t, v)) != string(manifest) {
		t.Fatal("second run rewrote the manifest")
	}
	if n := len(logLines(t, v, "DIGEST")); n != 3 {
		t.Fatalf("second run logged again: %d DIGEST lines", n)
	}
}

func TestMigrateSchemaDigestsSkipsSnapshotsThatFailTheirHash(t *testing.T) {
	v := copyFixture(t, "edited")

	results, err := v.MigrateSchemaDigests()
	if err != nil {
		t.Fatalf("MigrateSchemaDigests: %v", err)
	}
	if r := results[0]; r.Version != "v001" || !r.Skipped || r.SchemaDigest != "" || !strings.Contains(r.Reason, "hash mismatch") {
		t.Fatalf("v001 should be skipped: %+v", r)
	}

	if err := v.Load(); err != nil {
		t.Fatal(err)
	}
	e := v.Manifest.Versions[0]
	if e.SchemaDigest != "" || e.SchemaDigestError != "" {
		t.Fatalf("nothing may be recorded for a snapshot that fails its hash: %+v", e)
	}
	// Even though the edited snapshot parses, no digest was computed from it.
	if _, err := SchemaDigestOf(readFixtureSnapshot(t, "edited", "v001")); err != nil {
		t.Fatalf("the edited snapshot is expected to parse: %v", err)
	}
	if v.VersionDigest(&e) != "" {
		t.Fatal("VersionDigest must not compute a digest from a snapshot that fails its hash")
	}
	for _, l := range logLines(t, v, "DIGEST") {
		if strings.Contains(l, "version=v001") {
			t.Fatalf("skipped version was logged: %s", l)
		}
	}
	// The other versions were migrated.
	if v.Manifest.Versions[2].SchemaDigest == "" {
		t.Fatalf("v003 should have a digest: %+v", v.Manifest.Versions[2])
	}
	// verify still reports the changed snapshot.
	res, err := v.VerifyIntegrity()
	if err != nil || res.Valid || len(res.VersionsFail) != 1 || res.VersionsFail[0] != "v001" {
		t.Fatalf("verify should report v001: %v %+v", err, res)
	}
}

func TestDetectChangesOnUnmigratedV133Vault(t *testing.T) {
	v := copyFixture(t, "clean")
	manifest := manifestBytes(t, v)
	dir := t.TempDir()
	write := func(content string) string {
		p := filepath.Join(dir, "schema.cham")
		if err := os.WriteFile(p, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
		return p
	}

	// The current snapshot reformatted, without the merger's header comment:
	// a different content hash, the same schema.
	current := string(readFixtureSnapshot(t, "clean", "v003"))
	reformatted := strings.Join(strings.Fields(strings.ReplaceAll(stripComments(current), ",", ", ")), " ")
	changed, _, err := v.DetectChanges(write(reformatted))
	if err != nil || changed {
		t.Fatalf("reformatted schema: changed=%v err=%v", changed, err)
	}

	// A real change.
	changed, _, err = v.DetectChanges(write(strings.Replace(current, "title: string,", "title: string nullable,", 1)))
	if err != nil || !changed {
		t.Fatalf("changed schema: changed=%v err=%v", changed, err)
	}

	// Nothing was written: detection on an unmigrated vault is in memory.
	if string(manifestBytes(t, v)) != string(manifest) {
		t.Fatal("DetectChanges wrote the manifest")
	}
}

func TestCurrentVersionWithoutDigestFallsBackToHash(t *testing.T) {
	// Make v002 (no canonical form) the current version.
	v := copyFixture(t, "clean")
	if err := v.Load(); err != nil {
		t.Fatal(err)
	}
	v.Manifest.CurrentVersion = "v002"
	if err := v.saveManifest(v.Manifest); err != nil {
		t.Fatal(err)
	}
	entry, err := v.GetVersion("v002")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := readFixtureSnapshot(t, "clean", "v002")

	same, by := v.CompareWithVersion(entry, snapshot)
	if !same || by != ComparedByHash {
		t.Fatalf("identical bytes: same=%v by=%s", same, by)
	}
	same, by = v.CompareWithVersion(entry, append([]byte("// note\n"), snapshot...))
	if same || by != ComparedByHash {
		t.Fatalf("changed bytes, no digest: same=%v by=%s", same, by)
	}
}

func TestRegisterVersionRecordsDigestAndKeepsVersionForEquivalentSchema(t *testing.T) {
	root := t.TempDir()
	v := NewVault(root)
	schemaPath := filepath.Join(root, "schema.cham")
	write := func(s string) {
		if err := os.WriteFile(schemaPath, []byte(s), 0644); err != nil {
			t.Fatal(err)
		}
	}

	write("entity User {\n  id: uuid primary,\n  email: string,\n}\n")
	e1, err := v.RegisterVersion(schemaPath, "tester", "init")
	if err != nil {
		t.Fatal(err)
	}
	if !IsSchemaDigest(e1.SchemaDigest) || e1.SchemaDigestError != "" {
		t.Fatalf("expected a digest: %+v", e1)
	}
	if e1.Hash == e1.SchemaDigest || len(e1.Hash) != 64 {
		t.Fatalf("hash must stay the content hash: %+v", e1)
	}

	// Same schema, other formatting and a comment: no new version.
	write("// users\nentity User { email: string, id: uuid primary, }")
	again, err := v.RegisterVersion(schemaPath, "tester", "same")
	if err != nil || again.Version != "v001" {
		t.Fatalf("equivalent schema registered as %+v, %v", again, err)
	}

	// The digest is stable across runs.
	for i := 0; i < 3; i++ {
		write("entity User {\n  id: uuid primary,\n  email: string,\n}\n")
		e, err := v.RegisterVersion(schemaPath, "tester", "same")
		if err != nil || e.Version != "v001" || e.SchemaDigest != e1.SchemaDigest {
			t.Fatalf("run %d: %+v %v", i, e, err)
		}
	}

	// A relation rename changes the digest, so it is a new version even
	// though the database would not change (the runtime API does).
	write("entity User {\n  id: uuid primary,\n  posts: [Post] via author_id,\n}\nentity Post {\n  id: uuid primary,\n  author_id: uuid,\n}\n")
	e2, err := v.RegisterVersion(schemaPath, "tester", "posts")
	if err != nil || e2.Version != "v002" {
		t.Fatalf("%+v %v", e2, err)
	}
	write("entity User {\n  id: uuid primary,\n  articles: [Post] via author_id,\n}\nentity Post {\n  id: uuid primary,\n  author_id: uuid,\n}\n")
	e3, err := v.RegisterVersion(schemaPath, "tester", "rename relation")
	if err != nil || e3.Version != "v003" || e3.SchemaDigest == e2.SchemaDigest {
		t.Fatalf("relation rename: %+v %v", e3, err)
	}

	// A schema without canonical form is still registered, with the reason.
	write("entity User { id: uuid primary, s: string default \"C:\\p\", }")
	e4, err := v.RegisterVersion(schemaPath, "tester", "bad escape")
	if err != nil || e4.SchemaDigest != "" || !strings.Contains(e4.SchemaDigestError, "Unknown escape") {
		t.Fatalf("no canonical form: %+v %v", e4, err)
	}

	// The REGISTER line records the digest.
	lines := logLines(t, v, "REGISTER")
	if !strings.Contains(lines[0], "schema_digest="+e1.SchemaDigest) {
		t.Fatalf("REGISTER line: %s", lines[0])
	}

	// The manifest stores the new fields under their JSON names.
	var raw struct {
		Versions []map[string]interface{} `json:"versions"`
	}
	if err := json.Unmarshal(manifestBytes(t, v), &raw); err != nil {
		t.Fatal(err)
	}
	if raw.Versions[0]["schema_digest"] != e1.SchemaDigest {
		t.Fatalf("manifest: %+v", raw.Versions[0])
	}
	if _, ok := raw.Versions[0]["schema_digest_error"]; ok {
		t.Fatalf("schema_digest_error should be omitted when empty: %+v", raw.Versions[0])
	}
	if _, ok := raw.Versions[3]["schema_digest_error"]; !ok {
		t.Fatalf("schema_digest_error missing: %+v", raw.Versions[3])
	}
}

func TestShortIDAndDisplayID(t *testing.T) {
	digest := "chm2:sha256:" + strings.Repeat("ab", 32)
	hash := strings.Repeat("cd", 32)
	if got := ShortID(digest); got != "abababababab" {
		t.Fatalf("ShortID(digest) = %q", got)
	}
	if got := ShortID(hash); got != "cdcdcdcdcdcd" {
		t.Fatalf("ShortID(hash) = %q", got)
	}
	if got := ShortID("short"); got != "short" {
		t.Fatalf("ShortID(short) = %q", got)
	}
	if got := DisplayID(&VersionEntry{Hash: hash, SchemaDigest: digest}); got != "abababababab" {
		t.Fatalf("DisplayID with digest = %q", got)
	}
	if got := DisplayID(&VersionEntry{Hash: hash}); got != "cdcdcdcdcdcd" {
		t.Fatalf("DisplayID without digest = %q", got)
	}
	for value, want := range map[string]bool{
		digest:                                 true,
		hash:                                   false,
		"chm2:sha256:" + hash[:63]:             false,
		"chm2:sha256:" + strings.ToUpper(hash): false,
		"chm3:sha256:" + hash:                  false,
		"":                                     false,
	} {
		if IsSchemaDigest(value) != want {
			t.Errorf("IsSchemaDigest(%q) != %v", value, want)
		}
	}
}

func TestFormatVersionShowsDigestOrHash(t *testing.T) {
	entry := &VersionEntry{Version: "v001", Hash: strings.Repeat("c", 64)}
	if s := FormatVersion(entry); !strings.Contains(s, "Hash: cccccccccccc...") {
		t.Fatalf("without digest: %s", s)
	}
	entry.SchemaDigest = "chm2:sha256:" + strings.Repeat("a", 64)
	s := FormatVersion(entry)
	if !strings.Contains(s, "Digest: aaaaaaaaaaaa") || strings.Contains(s, "chm2:") {
		t.Fatalf("with digest: %s", s)
	}
}

func TestAppendLogOrdersKeys(t *testing.T) {
	v := NewVault(t.TempDir())
	if err := v.Initialize(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		if err := v.AppendLog("TEST", "v001", map[string]string{"zeta": "1", "alpha": "2", "mid": "3"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, l := range logLines(t, v, "TEST") {
		if !strings.HasSuffix(l, "version=v001 alpha=2 mid=3 zeta=1") {
			t.Fatalf("unordered log line: %s", l)
		}
	}
}

// stripComments drops "//" line comments.
func stripComments(s string) string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if i := strings.Index(line, "//"); i >= 0 {
			line = line[:i]
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

func TestOlderDigestUpgrade(t *testing.T) {
	old := previousPrefix + strings.Repeat("a", 64)
	if !IsOlderDigest(old) || IsSchemaDigest(old) || ShortID(old) != "aaaaaaaaaaaa" {
		t.Fatal("old format classification")
	}
	for _, malformed := range []string{old[:len(old)-1], old + "a", strings.ToUpper(old), "chm3:sha256:" + strings.Repeat("b", 64)} {
		if IsOlderDigest(malformed) || needsDigest(&VersionEntry{SchemaDigest: malformed}) {
			t.Fatal("unexpected upgrade")
		}
	}
	v := copyFixture(t, "edited")
	if err := v.Load(); err != nil {
		t.Fatal(err)
	}
	for i := range v.Manifest.Versions {
		v.Manifest.Versions[i].SchemaDigest = old
	}
	if err := v.saveManifest(v.Manifest); err != nil {
		t.Fatal(err)
	}
	before := string(manifestBytes(t, v))
	current := v.Manifest.Versions[2]
	want := mustDigest(t, readFixtureSnapshot(t, "edited", "v003"))
	if v.VersionDigest(&current) != want || v.VersionDigest(&v.Manifest.Versions[0]) != "" || string(manifestBytes(t, v)) != before {
		t.Fatal("read-only comparison failed")
	}
	results, err := v.MigrateSchemaDigests()
	if err != nil || len(results) != 3 || !results[0].Skipped || results[2].PreviousDigest != old {
		t.Fatalf("upgrade: %+v %v", results, err)
	}
	if err := v.Load(); err != nil {
		t.Fatal(err)
	}
	versions := v.Manifest.Versions
	if versions[0].SchemaDigest != old || versions[1].SchemaDigest != "" || versions[1].SchemaDigestError == "" || versions[2].SchemaDigest != want || versions[2].Hash != current.Hash {
		t.Fatal("unexpected upgraded identities")
	}
	again, err := v.MigrateSchemaDigests()
	if err != nil || len(again) != 1 || !again[0].Skipped {
		t.Fatalf("repeat: %+v %v", again, err)
	}
}
