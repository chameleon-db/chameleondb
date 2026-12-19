package integration

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/chameleon-db/chameleondb/chameleon/internal/ffi"
	"github.com/chameleon-db/chameleondb/chameleon/pkg/engine/introspect"
)

// Keep the creating session open so temporary objects are visible to the reader.
func inspectDDL(t *testing.T, ddl string) ([]introspect.TableInfo, introspect.Catalog) {
	t.Helper()
	skipIfNoDocker(t)
	ctx := t.Context()
	cfg := testConfig()
	cleanupDatabase(t, ctx, cfg)
	defer cleanupDatabase(t, ctx, cfg)
	conn, err := pgx.Connect(ctx, cfg.ConnectionString())
	require.NoError(t, err)
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, ddl)
	require.NoError(t, err)
	tables, err := introspect.ReadCatalog(ctx, conn)
	require.NoError(t, err)
	doc, err := introspect.Project(tables)
	require.NoError(t, err)
	return tables, doc
}

func TestIntrospectPrimaryKeyOutsideProjection(t *testing.T) {
	tables, doc := inspectDDL(t, `
 CREATE TABLE parent (id varchar(12) PRIMARY KEY, tenant bigint NOT NULL, UNIQUE (id, tenant));
 CREATE TABLE child (id bigint PRIMARY KEY, parent_id text NOT NULL REFERENCES parent(id));
 `)
	actual, err := json.Marshal(doc)
	require.NoError(t, err)
	require.JSONEq(t, `{
 "format":"chm2","storage":{"tables":[
 {"name":"child","columns":[
 {"name":"id","type":"int64","nullable":false,"default":null},
 {"name":"parent_id","type":"string","nullable":false,"default":null}],
 "primary_key":["id"],"unique":[],"foreign_keys":[]},
 {"name":"parent","columns":[{"name":"tenant","type":"int64","nullable":false,"default":null}],
 "primary_key":[],"unique":[],"foreign_keys":[]}]},
 "unsupported":[{"path":"parent.id","construct":"unsupported_type","detail":"PostgreSQL type character varying(12)"}]}`, string(actual))
	require.Equal(t, []string{"id"}, tables[1].PrimaryKey)
	require.Equal(t, [][]string{{"id", "tenant"}}, tables[1].Unique)
	require.Len(t, tables[0].ForeignKeys, 1)
	source, err := introspect.GenerateChameleonSchema(tables)
	require.NoError(t, err)
	require.NotContains(t, source, "keyless;")
	require.Contains(t, source, "id: string primary, // WARNING: length or precision is not preserved")
	require.Contains(t, source, "unique (id, tenant);")
	require.Contains(t, source, "parent: Parent via (parent_id) references (id),")
	_, err = ffi.SchemaDigest(source)
	require.NoError(t, err)
	t.Logf("Observed catalog: %s\n%s", actual, source)
}

func TestIntrospectIntegerPrimaryKeys(t *testing.T) {
	tables, doc := inspectDDL(t, `CREATE TABLE counter (id serial PRIMARY KEY);
 CREATE TABLE item (id integer PRIMARY KEY);`)
	require.Equal(t, []introspect.Unsupported{{Construct: "unsupported_default", Path: "counter.id", Detail: "Default expression has no canonical representation"}}, doc.Unsupported)
	for _, table := range doc.Storage.Tables {
		require.Equal(t, []string{"id"}, table.PrimaryKey)
		require.Equal(t, []introspect.StoredColumn{{Name: "id", Type: "int32"}}, table.Columns)
	}
	source, notes, err := introspect.GenerateChameleonSchemaReport(tables)
	require.NoError(t, err)
	require.NotContains(t, source, "keyless;")
	require.Equal(t, 2, strings.Count(source, "id: int primary,"))
	require.Len(t, notes, 2)
	for _, n := range notes {
		require.Equal(t, "int", n.DSLType)
		require.Equal(t, introspect.NoteWarning, n.Kind)
	}
	require.Contains(t, source, "generation or default expression cannot be represented")
	_, err = ffi.SchemaDigest(source)
	require.NoError(t, err)
	t.Log(source)
}

func TestIntrospectObjectScope(t *testing.T) {
	tables, doc := inspectDDL(t, `
 CREATE TABLE events (id bigint PRIMARY KEY) PARTITION BY RANGE (id);
 CREATE TABLE events_first PARTITION OF events FOR VALUES FROM (0) TO (10);
 CREATE TABLE base (id bigint PRIMARY KEY);
 CREATE TABLE derived (label text) INHERITS (base);
 CREATE UNLOGGED TABLE cache (id bigint PRIMARY KEY);
 CREATE TEMPORARY TABLE transient (id bigint);
 ALTER TABLE base ENABLE ROW LEVEL SECURITY;
 CREATE POLICY base_visible ON base FOR SELECT USING (true);
 CREATE FUNCTION before_base() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RETURN NEW; END';
 CREATE TRIGGER base_insert BEFORE INSERT ON base FOR EACH ROW EXECUTE FUNCTION before_base();
 CREATE INDEX base_secondary ON base (id);
 CREATE VIEW summary AS SELECT id FROM base;
 CREATE SEQUENCE standalone;
 CREATE TYPE state AS ENUM ('ready','done');
 CREATE TABLE jobs (id bigint PRIMARY KEY, status state);
 `)
	var names []string
	for _, table := range tables {
		names = append(names, table.Name)
	}
	require.Equal(t, []string{"base", "cache", "derived", "events", "jobs"}, names)
	require.Equal(t, []introspect.Unsupported{
		{Construct: "partitioned_table", Path: "events", Detail: "Partitioning is not represented in the generated schema"},
		{Construct: "unsupported_type", Path: "jobs.status", Detail: "PostgreSQL type public.state"},
	}, doc.Unsupported)
	for _, i := range []int{0, 1, 3} {
		table := doc.Storage.Tables[i]
		require.Equal(t, []introspect.StoredColumn{{Name: "id", Type: "int64"}}, table.Columns)
		require.Equal(t, []string{"id"}, table.PrimaryKey)
		require.Empty(t, table.Unique)
	}
	derived := doc.Storage.Tables[2]
	require.Empty(t, derived.PrimaryKey)
	require.Equal(t, []introspect.StoredColumn{{Name: "id", Type: "int64"}, {Name: "label", Type: "string", Nullable: true}}, derived.Columns)
}

func TestIntrospectPostgresTypeMatrix(t *testing.T) {
	tables, doc := inspectDDL(t, `CREATE TABLE matrix (
 i2 smallint, i4 integer, i8 bigint, s4 serial, s8 bigserial,
 txt text, unlimited varchar, bounded varchar(12), padded char(3),
 amount numeric(8,2), unbounded numeric, f4 real, f8 double precision,
 flag boolean, token uuid PRIMARY KEY, day date, local_time timestamp without time zone,
 instant timestamptz, raw_json json, binary_json jsonb, bytes bytea,
 labels text[], numbers integer[], dates date[], documents jsonb[], fixed varchar(3)[]);`)
	supported := map[string]string{}
	for _, col := range doc.Storage.Tables[0].Columns {
		supported[col.Name] = col.Type
		require.Nil(t, col.Default)
	}
	require.Equal(t, map[string]string{
		"i2": "int16", "i4": "int32", "i8": "int64", "s4": "int32", "s8": "int64",
		"txt": "string", "unlimited": "string", "unbounded": "decimal", "f8": "float64",
		"flag": "bool", "token": "uuid", "day": "date", "local_time": "local_datetime", "instant": "instant",
		"binary_json": "json", "bytes": "bytes", "labels": "array<string>", "numbers": "array<int32>",
		"dates": "array<date>", "documents": "array<json>",
	}, supported)
	var findings []string
	for _, item := range doc.Unsupported {
		findings = append(findings, item.Path+" "+item.Construct)
	}
	require.Equal(t, []string{
		"matrix.amount unsupported_type", "matrix.bounded unsupported_type", "matrix.f4 unsupported_type",
		"matrix.fixed unsupported_type", "matrix.padded unsupported_type", "matrix.raw_json unsupported_type",
		"matrix.s4 unsupported_default", "matrix.s8 unsupported_default",
	}, findings)
	source, notes, err := introspect.GenerateChameleonSchemaReport(tables)
	require.NoError(t, err)
	for _, field := range []string{
		"i2: int nullable", "i4: int nullable", "i8: int nullable", "s4: int", "s8: int",
		"txt: string nullable", "unlimited: string nullable", "bounded: string nullable", "padded: string nullable",
		"amount: decimal nullable", "unbounded: decimal nullable", "f4: float nullable", "f8: float nullable",
		"flag: bool nullable", "token: uuid primary", "day: date nullable",
		"local_time: timestamp nullable", "instant: timestamp nullable",
		"raw_json: json nullable", "binary_json: json nullable", "bytes: string nullable",
		"labels: [string] nullable", "numbers: [int] nullable", "dates: [date] nullable",
		"documents: [json] nullable", "fixed: [string] nullable",
	} {
		require.Contains(t, source, "    "+field+",")
	}
	var warnings, unmapped []string
	for _, n := range notes {
		if n.Kind == introspect.NoteUnmapped {
			unmapped = append(unmapped, n.Column)
		} else {
			warnings = append(warnings, n.Column)
		}
	}
	require.Equal(t, []string{"bytes"}, unmapped)
	require.Equal(t, []string{"i2", "i4", "s4", "bounded", "padded", "amount", "f4", "local_time", "raw_json", "numbers", "fixed"}, warnings)
}

func TestCLIIntrospectPartitionedRoot(t *testing.T) {
	p := newCLIProject(t)
	ctx := t.Context()
	conn, err := pgx.Connect(ctx, p.dbURL)
	require.NoError(t, err)
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, `
 CREATE TABLE "Event Log" (tenant bigint, seq bigint, PRIMARY KEY (tenant, seq)) PARTITION BY LIST (tenant);
 CREATE TABLE tenant_one PARTITION OF "Event Log" FOR VALUES IN (1) PARTITION BY RANGE (seq);
 CREATE TABLE first_batch PARTITION OF tenant_one FOR VALUES FROM (0) TO (10);`)
	require.NoError(t, err)
	env := p.want(p.run(nil, "introspect", p.dbURL, "-o", "observed.cham", "--json"), 0)
	require.Equal(t, float64(1), env.Data["tables"])
	require.Equal(t, []any{map[string]any{
		"construct": "partitioned_table", "path": "Event Log", "detail": "Partitioning is not represented in the generated schema",
	}}, env.Data["unsupported"])
	data, err := os.ReadFile(filepath.Join(p.dir, "schemas", "observed.cham"))
	require.NoError(t, err)
	source := string(data)
	require.Contains(t, source, `@table("Event Log")`)
	require.Contains(t, source, "primary (tenant, seq);")
	require.Equal(t, 1, strings.Count(source, "entity "))
	_, err = ffi.SchemaDigest(source)
	require.NoError(t, err)
}
