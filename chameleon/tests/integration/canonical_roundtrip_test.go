package integration

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chameleon-db/chameleondb/chameleon/pkg/engine"
	"github.com/chameleon-db/chameleondb/chameleon/pkg/engine/introspect"
	"github.com/jackc/pgx/v5"
)

// Round-trip experiment of the canonical schema digest spike (E1-12).
//
// Schema S is migrated into PostgreSQL and introspected back. The test checks
// the introspected `.cham` and the raw catalog values against golden files in
// the Rust test data; the Rust test `roundtrip_differences_are_the_documented_ones`
// then compares canonical(S) with canonical(introspected) from those files.
// Set CHAMELEON_UPDATE_GOLDEN=1 to rewrite the golden files.

const roundTripDir = "../../../chameleon-core/tests/data/canonical/roundtrip"

var roundTripTables = []string{"canon_authors", "canon_books", "canon_reviews"}

func TestCanonicalRoundTrip(t *testing.T) {
	skipIfNoDocker(t)

	ctx := context.Background()
	config := testConfig()

	source, err := os.ReadFile(filepath.Join(roundTripDir, "schema.cham"))
	if err != nil {
		t.Fatalf("read schema: %v", err)
	}

	eng := engine.NewEngineForCLI()
	if _, err := eng.LoadSchemaFromString(string(source)); err != nil {
		t.Fatalf("load schema: %v", err)
	}

	conn, err := pgx.Connect(ctx, config.ConnectionString())
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer conn.Close(ctx)

	drop := func() {
		for i := len(roundTripTables) - 1; i >= 0; i-- {
			if _, err := conn.Exec(ctx, "DROP TABLE IF EXISTS "+roundTripTables[i]+" CASCADE"); err != nil {
				t.Logf("drop %s: %v", roundTripTables[i], err)
			}
		}
	}
	drop()
	defer drop()

	migration, err := eng.GenerateMigration()
	if err != nil {
		t.Fatalf("generate migration: %v", err)
	}
	if _, err := conn.Exec(ctx, migration); err != nil {
		t.Fatalf("apply migration: %v\n%s", err, migration)
	}

	inspector, err := introspect.NewIntrospector(ctx, config.ConnectionString())
	if err != nil {
		t.Fatalf("introspector: %v", err)
	}
	defer inspector.Close()

	// Only the experiment's tables: other tests may leave tables behind.
	var tables []introspect.TableInfo
	for _, name := range roundTripTables {
		table, err := inspector.InspectTable(ctx, name)
		if err != nil {
			t.Fatalf("inspect %s: %v", name, err)
		}
		tables = append(tables, *table)
	}

	generated, err := introspect.GenerateChameleonSchema(tables)
	if err != nil {
		t.Fatalf("generate .cham: %v", err)
	}
	doc, err := introspect.Project(tables)
	if err != nil {
		t.Fatal(err)
	}
	storage := doc.Storage
	compareObserved(t, string(source), storage)
	compareObserved(t, generated, storage)
	checkGolden(t, filepath.Join(roundTripDir, "introspected.cham"), generated)

	// Raw catalog values, kept as evidence of what a catalog front-end would
	// have to normalise (type names, default expressions).
	catalog, err := json.MarshalIndent(tables, "", "  ")
	if err != nil {
		t.Fatalf("marshal catalog: %v", err)
	}
	checkGolden(t, filepath.Join(roundTripDir, "catalog.json"), string(catalog))

	// Check both the independent catalog count and the reader.
	if len(tables[1].ForeignKeys) != 1 || len(tables[2].ForeignKeys) != 1 {
		t.Fatal("missing observed foreign keys")
	}
	var fkCount int
	if err := conn.QueryRow(ctx, `
		SELECT count(*) FROM pg_constraint
		WHERE contype = 'f' AND conrelid::regclass::text = ANY($1)`,
		roundTripTables).Scan(&fkCount); err != nil {
		t.Fatalf("count foreign keys: %v", err)
	}
	if fkCount != 2 {
		t.Fatalf("expected 2 foreign keys in the database, found %d", fkCount)
	}
}

// TestCanonicalForeignTable introspects a table written by hand with
// PostgreSQL features outside the canonical subset. The golden files record
// what the introspection -> .cham path keeps; the spike report lists what it
// loses (it is evidence for E1-13 and E2-02, not desired behaviour).
func TestCanonicalForeignTable(t *testing.T) {
	skipIfNoDocker(t)

	ctx := context.Background()
	config := testConfig()

	ddl, err := os.ReadFile(filepath.Join(roundTripDir, "foreign.sql"))
	if err != nil {
		t.Fatalf("read foreign.sql: %v", err)
	}

	conn, err := pgx.Connect(ctx, config.ConnectionString())
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer conn.Close(ctx)

	drop := func() {
		if _, err := conn.Exec(ctx, "DROP TABLE IF EXISTS canon_foreign_events CASCADE"); err != nil {
			t.Logf("drop: %v", err)
		}
	}
	drop()
	defer drop()

	if _, err := conn.Exec(ctx, string(ddl)); err != nil {
		t.Fatalf("apply foreign.sql: %v", err)
	}

	inspector, err := introspect.NewIntrospector(ctx, config.ConnectionString())
	if err != nil {
		t.Fatalf("introspector: %v", err)
	}
	defer inspector.Close()

	table, err := inspector.InspectTable(ctx, "canon_foreign_events")
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	tables := []introspect.TableInfo{*table}

	generated, err := introspect.GenerateChameleonSchema(tables)
	if err != nil {
		t.Fatalf("generate .cham: %v", err)
	}
	checkGolden(t, filepath.Join(roundTripDir, "foreign-introspected.cham"), generated)

	catalog, err := json.MarshalIndent(tables, "", "  ")
	if err != nil {
		t.Fatalf("marshal catalog: %v", err)
	}
	checkGolden(t, filepath.Join(roundTripDir, "foreign-catalog.json"), string(catalog))
}

// checkGolden compares content with a golden file, ignoring trailing
// whitespace and line endings, or rewrites it when CHAMELEON_UPDATE_GOLDEN=1.
func checkGolden(t *testing.T, path, content string) {
	t.Helper()
	content = strings.TrimRight(content, "\n") + "\n"
	if os.Getenv("CHAMELEON_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	normalize := func(s string) string {
		return strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	}
	if normalize(string(want)) != normalize(content) {
		t.Fatalf("%s differs from the database result (CHAMELEON_UPDATE_GOLDEN=1 rewrites it)\n--- want\n%s\n--- got\n%s",
			path, want, content)
	}
}
