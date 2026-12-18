package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chameleon-db/chameleondb/chameleon/internal/ffi"
)

func TestRuntimeNaming(t *testing.T) {
	for _, tc := range []struct{ construct, want, source string }{
		{"naming exact", `"product"`, "naming exact; entity Product { id: int primary, }"},
		{"@table", `"Inventory"`, `@table("Inventory") entity Product { id: int primary, }`},
		{"@column", `"SKU"`, `entity Product { id: int primary, } entity Item { id: int primary @column("ID"), code: string @column("SKU"), }`},
	} {
		t.Run(tc.construct, func(t *testing.T) {
			e := NewEngineForCLI()
			if _, raw, err := e.LoadSchemaFromStringRaw(tc.source); err != nil {
				t.Fatalf("validation failed: %s %v", raw, err)
			}
			if digest, err := ffi.SchemaDigest(tc.source); err != nil || !strings.HasPrefix(digest, "chm2:") {
				t.Fatalf("digest: %q, %v", digest, err)
			}
			project := initProject(t)
			path := filepath.Join(project, defaultMergedSchemaPath)
			if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(tc.source), 0600); err != nil {
				t.Fatal(err)
			}
			loaded, err := NewEngineAt(project)
			if err != nil {
				t.Fatal(err)
			}
			name := "Product"
			if tc.construct == "@column" {
				name = "Item"
			}
			for _, eng := range []*Engine{e, loaded} {
				sql, err := eng.Query(name).ToSQL()
				if err != nil || !strings.Contains(sql.MainQuery, tc.want) {
					t.Fatalf("unexpected query %v: %v", sql, err)
				}
			}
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
