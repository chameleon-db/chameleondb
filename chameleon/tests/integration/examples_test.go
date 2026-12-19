package integration

import (
	"bufio"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// The schemas in examples/ are part of the documentation, so CI keeps them
// working:
//   - every .cham outside examples/test-errors/ must validate, plan and apply
//     on PostgreSQL, and be up to date after the apply;
//   - every .cham in examples/test-errors/ must fail validation with
//     schema_invalid (exit 3) and the message its first line declares:
//     "// expect-error: <text found in the message or the hint>".
// New files are picked up without changing this test.

const examplesDir = "../../../examples"

const expectErrorPrefix = "// expect-error:"

// exampleSchemas returns the .cham files under examples/, sorted, split into
// the ones that must work and the ones that must fail.
func exampleSchemas(t *testing.T) (valid, invalid []string) {
	t.Helper()
	root, err := examplesRoot()
	if err != nil {
		t.Fatal(err)
	}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || filepath.Ext(path) != ".cham" {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		if strings.HasPrefix(filepath.ToSlash(rel), "test-errors/") {
			invalid = append(invalid, path)
		} else {
			valid = append(valid, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walking %s: %v", root, err)
	}
	sort.Strings(valid)
	sort.Strings(invalid)
	if len(valid) == 0 {
		t.Fatalf("no example schemas found under %s", root)
	}
	return valid, invalid
}

// expectedError reads the "// expect-error:" declaration on the first line.
func expectedError(t *testing.T, path string) string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	if sc.Scan() {
		if line := strings.TrimSpace(sc.Text()); strings.HasPrefix(line, expectErrorPrefix) {
			if want := strings.TrimSpace(strings.TrimPrefix(line, expectErrorPrefix)); want != "" {
				return want
			}
		}
	}
	t.Fatalf("%s: the first line must be %q followed by the expected message", path, expectErrorPrefix)
	return ""
}

// examplesRoot is examples/ as an absolute path with symlinks resolved
// (WalkDir does not descend into a symlinked root).
func examplesRoot() (string, error) {
	abs, err := filepath.Abs(examplesDir)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// exampleName is the path relative to examples/, used as the subtest name.
func exampleName(path string) string {
	root, err := examplesRoot()
	if err == nil {
		if rel, err := filepath.Rel(root, path); err == nil {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.Base(path)
}

// TestExamplesMigrate: each working example validates, plans, applies on a
// clean database and is up to date afterwards.
func TestExamplesMigrate(t *testing.T) {
	valid, _ := exampleSchemas(t)
	for _, path := range valid {
		path := path
		t.Run(exampleName(path), func(t *testing.T) {
			content, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}

			p := newCLIProject(t)
			p.want(p.run(nil, "validate", "--json", path), 0)

			p.writeSchema(string(content))

			env := p.want(p.run(nil, "migrate", "--dry-run", "--json"), 0)
			if sql, _ := env.Data["sql"].(string); !strings.Contains(sql, "CREATE TABLE") {
				t.Fatalf("the plan has no CREATE TABLE: %q", sql)
			}

			// standard mode, so the check below is not refused by readonly.
			r := p.run([]string{"CHAMELEON_MODE_PASSWORD=" + cliModePassword},
				"migrate", "--apply", "--json", "--no-input", "--set-mode", "standard")
			env = p.want(r, 0)
			if env.Data["applied"] != true || env.Data["version"] != "v001" {
				t.Fatalf("not applied: %v\n%s", env.Data, r)
			}

			// Preview and a second real apply must both leave the applied version alone.
			env = p.want(p.run(nil, "migrate", "--json"), 0)
			if env.Data["up_to_date"] != true {
				t.Fatalf("not up to date after the apply: %v", env.Data)
			}
			before := p.vaultFile("manifest.json")
			env = p.want(p.run(nil, "migrate", "--apply", "--json", "--no-input"), 0)
			if env.Data["up_to_date"] != true || env.Data["applied"] != false || env.Data["version"] != "v001" || p.vaultFile("manifest.json") != before {
				t.Fatalf("expected a no-op second apply at v001: %v", env.Data)
			}
		})
	}
}

// TestExamplesInvalid: each example in test-errors/ is rejected with
// schema_invalid and the message it declares.
func TestExamplesInvalid(t *testing.T) {
	_, invalid := exampleSchemas(t)
	if len(invalid) == 0 {
		t.Fatal("no examples under examples/test-errors/")
	}
	for _, path := range invalid {
		path := path
		t.Run(exampleName(path), func(t *testing.T) {
			want := expectedError(t, path)
			// validate needs no project and no database.
			p := &cliProject{t: t, dir: t.TempDir()}
			env := p.want(p.run(nil, "validate", "--json", path), 3)
			e := env.Errors[0]
			if e.Code != "schema_invalid" {
				t.Fatalf("want schema_invalid, got %+v", env.Errors)
			}
			if !strings.Contains(e.Message+"\n"+e.Hint, want) {
				t.Fatalf("want %q in the message or the hint, got message %q, hint %q", want, e.Message, e.Hint)
			}
		})
	}
}

// TestCLIInitExampleSchemaMigrates: the schema `chameleon init` writes is the
// first one a new user applies.
func TestCLIInitExampleSchemaMigrates(t *testing.T) {
	skipIfNoDocker(t)
	cleanupDatabase(t, context.Background(), testConfig())
	t.Cleanup(func() { cleanupDatabase(t, context.Background(), testConfig()) })

	p := &cliProject{t: t, dir: t.TempDir(), dbURL: testConfig().ConnectionString()}
	if r := p.run(nil, "init", "--no-input"); r.exit != 0 {
		t.Fatalf("init failed\n%s", r)
	}
	matches, _ := filepath.Glob(filepath.Join(p.dir, "schemas", "*.cham"))
	if len(matches) == 0 {
		t.Fatal("init wrote no example schema")
	}

	r := p.run(nil, "migrate", "--apply", "--json", "--no-input")
	if env := p.want(r, 0); env.Data["applied"] != true {
		t.Fatalf("the init example did not apply: %v\n%s", env.Data, r)
	}
	env := p.want(p.run(nil, "status", "--json"), 0)
	if schema, _ := env.Data["schema"].(map[string]any); schema["current_version"] != "v001" {
		t.Fatalf("status after apply: %v", env.Data)
	}
}
