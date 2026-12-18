package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chameleon-db/chameleondb/chameleon/internal/ffi"
)

func TestRuntimeNaming(t *testing.T) {
	for _, tc := range []struct{ construct, path, source string }{
		{"naming exact", "Product", "naming exact; entity Product { id: int primary, }"},
		{"@table", "Product", `@table("Inventory") entity Product { id: int primary, }`},
		{"@column", "Item.code", `entity Product { id: int primary, } entity Item { id: int primary @column("ID"), code: string @column("SKU"), }`},
	} {
		t.Run(tc.construct, func(t *testing.T) {
			e := NewEngineForCLI()
			if _, raw, err := e.LoadSchemaFromStringRaw(tc.source); err != nil {
				t.Fatalf("validation failed: %s %v", raw, err)
			}
			if digest, err := ffi.SchemaDigest(tc.source); err != nil || !strings.HasPrefix(digest, "chm2:") {
				t.Fatalf("digest: %q, %v", digest, err)
			}
			check := func(err error) {
				t.Helper()
				for _, part := range []string{"current ChameleonDB runtime limitation", tc.construct, tc.path, "planned for a later v1.5 stage"} {
					if err == nil || !strings.Contains(err.Error(), part) {
						t.Fatalf("expected %q in %v", part, err)
					}
				}
			}
			project := initProject(t)
			path := filepath.Join(project, defaultMergedSchemaPath)
			if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(tc.source), 0600); err != nil {
				t.Fatal(err)
			}
			_, err := NewEngineAt(project)
			check(err)
			q := e.Query("Product")
			sql, err := q.ToSQL()
			check(err)
			if sql != nil {
				t.Fatal("unexpected SQL")
			}
			_, err = q.Execute(t.Context())
			check(err)
			_, err = NewExecutor(nil).Execute(t.Context(), q, &GeneratedSQL{})
			check(err)
			_, err = e.Insert("Product").Set("id", 1).Execute(t.Context())
			check(err)
			_, err = e.Update("Product").Filter("id", "eq", 1).Execute(t.Context())
			check(err)
			_, err = e.Delete("Product").Filter("id", "eq", 1).Execute(t.Context())
			check(err)
		})
	}
}

func TestPlainRuntimeNaming(t *testing.T) {
	for _, prefix := range []string{"", "naming plural; "} {
		e := NewEngineForCLI()
		if _, err := e.LoadSchemaFromString(prefix + "entity Product { id: int primary, }"); err != nil {
			t.Fatal(err)
		}
		sql, err := e.Query("Product").ToSQL()
		if err != nil || !strings.Contains(sql.MainQuery, "products") {
			t.Fatalf("query: %v, %v", sql, err)
		}
		if _, err := e.Insert("Product").Execute(t.Context()); err == nil || !strings.Contains(err.Error(), "not connected") {
			t.Fatalf("expected normal connectivity check, got %v", err)
		}
	}
}
