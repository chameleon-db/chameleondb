package integration

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chameleon-db/chameleondb/chameleon/internal/ffi"
	"github.com/chameleon-db/chameleondb/chameleon/pkg/engine/introspect"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

const corpusDir = "../../../chameleon-core/tests/data/corpus"

// This is the catalog projection only. Logical names cannot be read from PostgreSQL.
type corpusDocument struct {
	Format  string
	Storage struct {
		Tables []struct {
			Name    string
			Columns []struct {
				Name, Type string
				Nullable   *bool
				Default    json.RawMessage
			}
			PrimaryKey  []string `json:"primary_key"`
			Unique      [][]string
			ForeignKeys []struct {
				Columns           []string
				OnDelete          json.RawMessage `json:"on_delete"`
				OnUpdate          json.RawMessage `json:"on_update"`
				ReferencedColumns []string        `json:"referenced_columns"`
				ReferencedTable   string          `json:"referenced_table"`
			} `json:"foreign_keys"`
		}
	}
	Unsupported []struct{ Construct, Detail, Path string }
}

func validateCorpus(data []byte) error {
	var doc corpusDocument
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		return err
	}
	if !json.Valid(data) || doc.Format != "chm2" || len(doc.Storage.Tables) == 0 || doc.Unsupported == nil {
		return fmt.Errorf("expected a single chm2 catalog document with tables and unsupported")
	}
	tables := map[string]bool{}
	last := ""
	for _, table := range doc.Storage.Tables {
		if table.Name <= last || len(table.Columns) == 0 || table.PrimaryKey == nil || table.Unique == nil || table.ForeignKeys == nil {
			return fmt.Errorf("unordered or incomplete table %q", table.Name)
		}
		tables[table.Name] = true
		last = table.Name
		prev := ""
		for _, col := range table.Columns {
			if col.Name <= prev || col.Type == "" || col.Nullable == nil || col.Default == nil {
				return fmt.Errorf("unordered or incomplete column %s.%s", table.Name, col.Name)
			}
			prev = col.Name
		}
		for i, key := range table.Unique {
			if len(key) == 0 || i > 0 && slices.Compare(table.Unique[i-1], key) >= 0 {
				return fmt.Errorf("invalid unique keys on %s", table.Name)
			}
		}
		for i, fk := range table.ForeignKeys {
			if len(fk.Columns) == 0 || len(fk.Columns) != len(fk.ReferencedColumns) || fk.ReferencedTable == "" ||
				i > 0 && slices.Compare(table.ForeignKeys[i-1].Columns, fk.Columns) > 0 {
				return fmt.Errorf("invalid foreign keys on %s", table.Name)
			}
			for _, action := range []json.RawMessage{fk.OnDelete, fk.OnUpdate} {
				switch string(action) {
				case "null", `"cascade"`, `"restrict"`, `"set null"`, `"set default"`:
				default:
					return fmt.Errorf("invalid observed action %q on %s", action, table.Name)
				}
			}
		}
	}
	for i, u := range doc.Unsupported {
		table, object, qualified := strings.Cut(u.Path, ".")
		if !tables[table] || qualified && strings.TrimSpace(object) == "" || strings.TrimSpace(u.Detail) == "" {
			return fmt.Errorf("invalid unsupported item at %q", u.Path)
		}
		switch u.Construct {
		case "partitioned_table":
			if qualified {
				return fmt.Errorf("expected a table path for %s", u.Construct)
			}
		case "check_constraint", "deferrable_foreign_key", "partial_index", "exclusion_constraint", "fk_match_full", "set_null_column_list", "unsupported_type", "unsupported_default":
		default:
			return fmt.Errorf("unknown construct %q", u.Construct)
		}
		if i > 0 {
			prev := doc.Unsupported[i-1]
			if prev.Path > u.Path || prev.Path == u.Path && prev.Construct >= u.Construct {
				return fmt.Errorf("duplicate or unordered unsupported item at %s", u.Path)
			}
		}
	}
	return nil
}

func corpusFiles(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(corpusDir, "*.sql"))
	require.NoError(t, err)
	require.NotEmpty(t, files)
	return files
}

func TestCorpusFixtures(t *testing.T) {
	files := corpusFiles(t)
	expected, err := filepath.Glob(filepath.Join(corpusDir, "*.expected.json"))
	require.NoError(t, err)
	require.Len(t, expected, len(files))
	for _, file := range files {
		data, err := os.ReadFile(strings.TrimSuffix(file, ".sql") + ".expected.json")
		require.NoError(t, err)
		require.NoError(t, validateCorpus(data), file)
	}
}

func TestCorpusRejectsInvalidExpectations(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(corpusDir, "unsupported.expected.json"))
	require.NoError(t, err)
	for _, change := range [][2]string{
		{"chm2", "chm1"}, {`"storage":`, `"logical": {}, "storage":`},
		{`"name": "a"`, `"name": "z"`}, {"partial_index", "unknown"},
		{"samples.active_x", "samples.zzz"}, {"Partial index", " "},
	} {
		changed := bytes.Replace(data, []byte(change[0]), []byte(change[1]), 1)
		require.NotEqual(t, data, changed)
		require.Error(t, validateCorpus(changed), change[0])
	}
}

func TestCorpusLoad(t *testing.T) {
	config := testConfig()
	if os.Getenv("REQUIRE_CORPUS_DB") == "" {
		if config.Password == "" {
			t.Skip("run make corpus to start PostgreSQL")
		}
		skipIfNoDocker(t)
	}
	require.NoError(t, validateTestDatabase(config, false))
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, config.ConnectionString())
	require.NoError(t, err)
	defer admin.Close(ctx)
	var major int
	require.NoError(t, admin.QueryRow(ctx, "SELECT current_setting('server_version_num')::int / 10000").Scan(&major))
	t.Logf("Corpus PostgreSQL major: %d", major)
	for _, file := range corpusFiles(t) {
		t.Run(filepath.Base(file), func(t *testing.T) {
			sql, err := os.ReadFile(file)
			require.NoError(t, err)
			db := "corpus_" + rand.Text() + "_test"
			ident := pgx.Identifier{db}.Sanitize()
			_, err = admin.Exec(ctx, "CREATE DATABASE "+ident+" TEMPLATE template0")
			require.NoError(t, err)
			defer func() {
				if _, err := admin.Exec(ctx, "DROP DATABASE "+ident); err != nil {
					t.Error(err)
				}
			}()
			cfg := admin.Config().Copy()
			cfg.Database = db
			conn, err := pgx.ConnectConfig(ctx, cfg)
			require.NoError(t, err)
			defer conn.Close(ctx)
			_, err = conn.Exec(ctx, string(sql))
			require.NoError(t, err)
			tables, err := introspect.ReadCatalog(ctx, conn)
			require.NoError(t, err)
			data, err := os.ReadFile(strings.TrimSuffix(file, ".sql") + ".expected.json")
			require.NoError(t, err)
			doc, err := introspect.Project(tables)
			require.NoError(t, err)
			observed, err := json.Marshal(doc)
			require.NoError(t, err)
			require.JSONEq(t, string(data), string(observed))
			var expected corpusDocument
			require.NoError(t, json.Unmarshal(data, &expected))
			require.Len(t, tables, len(expected.Storage.Tables))
			for i, table := range tables {
				want := expected.Storage.Tables[i]
				require.Equal(t, want.Name, table.Name)
				require.Equal(t, want.PrimaryKey, table.PrimaryKey)
				require.Equal(t, want.Unique, table.Unique)
				require.Len(t, table.ForeignKeys, len(want.ForeignKeys))
				for j, c := range table.Columns {
					require.Equal(t, j+1, c.Position)
					if len(table.Unique) > 0 && len(table.Unique[0]) > 1 {
						require.False(t, c.Unique)
					}
				}
			}
			t.Run("roundtrip", func(t *testing.T) {
				source, err := introspect.GenerateChameleonSchema(tables)
				require.NoError(t, err)
				again, err := introspect.ReadCatalog(ctx, conn)
				require.NoError(t, err)
				second, err := introspect.GenerateChameleonSchema(again)
				require.NoError(t, err)
				require.Equal(t, source, second)
				compareObserved(t, source, doc.Storage)
				if filepath.Base(file) == "keyless.sql" {
					require.Contains(t, source, "keyless;")
				}
				if filepath.Base(file) == "reserved.sql" {
					renamed := strings.Replace(source, "user: User via", "buyer: User via", 1)
					a, err := ffi.SchemaDigest(source)
					require.NoError(t, err)
					b, err := ffi.SchemaDigest(renamed)
					require.NoError(t, err)
					require.NotEqual(t, a, b)
					compareObserved(t, renamed, doc.Storage)
				}
			})
		})
	}
}

func compareObserved(t *testing.T, source string, storage introspect.Storage) {
	t.Helper()
	request, err := json.Marshal(map[string]any{"source": source, "storage": storage})
	require.NoError(t, err)
	diff, err := ffi.DiffObserved(string(request))
	require.NoError(t, err, source)
	require.Empty(t, diff, source)
}
