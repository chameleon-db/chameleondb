package integration

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/chameleon-db/chameleondb/chameleon/pkg/engine"
	"github.com/chameleon-db/chameleondb/chameleon/pkg/engine/introspect"
)

// Validation of ADR-0016 phase 1 on PostgreSQL 16 (docs/types.md).

const typesSchema = `
entity Sample {
    id: uuid primary default uuid(),
    label: string,
    n: int nullable,
    at: timestamp nullable,
    day: date nullable,
    doc: json nullable,
    days: [date] nullable,
    docs: [json] nullable,
}
`

type typesEnv struct {
	t    *testing.T
	ctx  context.Context
	eng  *engine.Engine
	conn *pgx.Conn
}

func setupTypes(t *testing.T) *typesEnv {
	t.Helper()
	skipIfNoDocker(t)

	ctx := context.Background()
	config := testConfig()

	eng := engine.NewEngineForCLI()
	_, err := eng.LoadSchemaFromString(typesSchema)
	require.NoError(t, err)
	require.NoError(t, eng.Connect(ctx, config))

	conn, err := pgx.Connect(ctx, config.ConnectionString())
	require.NoError(t, err)

	drop := func() { _, _ = conn.Exec(ctx, "DROP TABLE IF EXISTS samples CASCADE") }
	drop()
	t.Cleanup(func() {
		drop()
		conn.Close(ctx)
		eng.Close()
	})

	runMigration(t, eng, ctx)
	return &typesEnv{t: t, ctx: ctx, eng: eng, conn: conn}
}

// insert writes one row through the mutation layer and returns its id.
func (e *typesEnv) insert(label string, values map[string]interface{}) string {
	e.t.Helper()
	b := e.eng.Insert("Sample").Set("label", label)
	for k, v := range values {
		b = b.Set(k, v)
	}
	res, err := b.Execute(e.ctx)
	require.NoError(e.t, err, label)
	return uuidString(e.t, res.Record["id"])
}

// read returns the row with the given id through the query layer.
func (e *typesEnv) read(id string) engine.Row {
	e.t.Helper()
	res, err := e.eng.Query("Sample").Filter("id", "eq", id).Execute(e.ctx)
	require.NoError(e.t, err)
	require.Len(e.t, res.Rows, 1)
	return res.Rows[0]
}

func (e *typesEnv) columnType(column string) string {
	e.t.Helper()
	var dataType string
	err := e.conn.QueryRow(e.ctx,
		"SELECT data_type FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'samples' AND column_name = $1",
		column).Scan(&dataType)
	require.NoError(e.t, err)
	return dataType
}

func TestTypes_ColumnsMatchTheContract(t *testing.T) {
	e := setupTypes(t)
	for column, want := range map[string]string{
		"n":    "bigint",
		"at":   "timestamp with time zone",
		"day":  "date",
		"doc":  "jsonb",
		"days": "ARRAY",
		"docs": "ARRAY",
	} {
		require.Equal(t, want, e.columnType(column), column)
	}
}

func TestTypes_IntExtremesRoundTrip(t *testing.T) {
	e := setupTypes(t)
	for _, v := range []int64{math.MinInt64, math.MaxInt64, 0, -1, math.MaxInt32 + 1} {
		id := e.insert("int", map[string]interface{}{"n": v})
		require.Equal(t, v, e.read(id)["n"], "value %d", v)
	}
}

func TestTypes_TimestampIsAnInstant(t *testing.T) {
	e := setupTypes(t)

	instant := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	buenosAires := time.FixedZone("UTC-3", -3*3600)
	tokyo := time.FixedZone("UTC+9", 9*3600)

	// The same instant written from two sessions with different time zones,
	// with its wall clock in each zone.
	ids := make([]string, 0, 2)
	for _, tc := range []struct {
		zone  string
		value time.Time
	}{
		{"America/Argentina/Buenos_Aires", instant.In(buenosAires)},
		{"Asia/Tokyo", instant.In(tokyo)},
	} {
		conn, err := pgx.Connect(e.ctx, testConfig().ConnectionString())
		require.NoError(t, err)
		_, err = conn.Exec(e.ctx, "SET TIME ZONE '"+tc.zone+"'")
		require.NoError(t, err)
		var id string
		err = conn.QueryRow(e.ctx, "INSERT INTO samples (label, at) VALUES ($1, $2) RETURNING id::text", tc.zone, tc.value).Scan(&id)
		require.NoError(t, err)
		conn.Close(e.ctx)
		ids = append(ids, id)
	}

	// And once through the mutation layer.
	ids = append(ids, e.insert("engine", map[string]interface{}{"at": instant.In(tokyo)}))

	for _, id := range ids {
		got, ok := e.read(id)["at"].(time.Time)
		require.True(t, ok, "timestamp reads back as time.Time")
		require.Truef(t, got.Equal(instant), "read %s, want the instant %s", got, instant)
	}

	// PostgreSQL keeps microseconds. The Go driver truncates a time.Time
	// before sending it; text input is rounded by PostgreSQL.
	withNanos := time.Date(2026, 3, 1, 12, 0, 0, 123456789, time.UTC)
	got := e.read(e.insert("nanos", map[string]interface{}{"at": withNanos}))["at"].(time.Time)
	require.True(t, got.Equal(time.Date(2026, 3, 1, 12, 0, 0, 123456000, time.UTC)), "got %s", got.UTC())
	var rounded time.Time
	require.NoError(t, e.conn.QueryRow(e.ctx, "SELECT '2026-03-01 12:00:00.1234567+00'::timestamptz").Scan(&rounded))
	require.True(t, rounded.Equal(time.Date(2026, 3, 1, 12, 0, 0, 123457000, time.UTC)), "got %s", rounded.UTC())

	// The location of the value read back is not part of the contract; the
	// driver uses the process's local zone.
	require.Equal(t, time.Local, got.Location())
}

func TestTypes_DateRoundTrip(t *testing.T) {
	e := setupTypes(t)

	// 23:30 on March 1 at UTC-3 is already March 2 in UTC: the date is
	// taken from the value's own location.
	late := time.Date(2026, 3, 1, 23, 30, 0, 0, time.FixedZone("UTC-3", -3*3600))
	got := e.read(e.insert("date", map[string]interface{}{"day": late}))["day"]
	require.Equal(t, time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), got)

	// A string is passed to PostgreSQL as text.
	got = e.read(e.insert("date-string", map[string]interface{}{"day": "2024-02-29"}))["day"]
	require.Equal(t, time.Date(2024, 2, 29, 0, 0, 0, 0, time.UTC), got)
}

func TestTypes_JSONRoundTrip(t *testing.T) {
	e := setupTypes(t)

	// Reordered keys: equal as JSON.
	id := e.insert("raw", map[string]interface{}{"doc": json.RawMessage(`{"b": 1, "a": {"y": [1, 2], "x": null}}`)})
	want := map[string]interface{}{"a": map[string]interface{}{"x": nil, "y": []interface{}{float64(1), float64(2)}}, "b": float64(1)}
	require.Equal(t, want, e.read(id)["doc"])

	id = e.insert("map", map[string]interface{}{"doc": map[string]interface{}{"b": 1, "a": map[string]interface{}{"x": nil, "y": []int{1, 2}}}})
	require.Equal(t, want, e.read(id)["doc"])

	// Any value encoding/json can encode, including a Go string and a struct.
	id = e.insert("string", map[string]interface{}{"doc": "hello"})
	require.Equal(t, "hello", e.read(id)["doc"])
	id = e.insert("struct", map[string]interface{}{"doc": struct {
		Name string `json:"name"`
	}{"x"}})
	require.Equal(t, map[string]interface{}{"name": "x"}, e.read(id)["doc"])

	// The stored text is normalised (JSONB): keys sorted, no whitespace kept.
	var text string
	require.NoError(t, e.conn.QueryRow(e.ctx, "SELECT doc::text FROM samples WHERE label = 'raw'").Scan(&text))
	require.Equal(t, `{"a": {"x": null, "y": [1, 2]}, "b": 1}`, text)

	// Invalid raw JSON is rejected before reaching the database.
	_, err := e.eng.Insert("Sample").Set("label", "bad").Set("doc", json.RawMessage(`{"a":`)).Execute(e.ctx)
	var format *engine.FieldFormatError
	require.ErrorAs(t, err, &format)
}

func TestTypes_JSONNullIsNotSQLNull(t *testing.T) {
	e := setupTypes(t)

	sqlNull := e.insert("nil", map[string]interface{}{"doc": nil})
	var nilMap map[string]interface{}
	typedNil := e.insert("typed-nil", map[string]interface{}{"doc": nilMap})
	jsonNull := e.insert("json-null", map[string]interface{}{"doc": json.RawMessage("null")})

	require.Nil(t, e.read(sqlNull)["doc"])
	require.Nil(t, e.read(typedNil)["doc"])
	require.Equal(t, json.RawMessage("null"), e.read(jsonNull)["doc"])

	var nulls, jsonNulls int
	require.NoError(t, e.conn.QueryRow(e.ctx,
		"SELECT count(*) FILTER (WHERE doc IS NULL), count(*) FILTER (WHERE doc = 'null'::jsonb) FROM samples").Scan(&nulls, &jsonNulls))
	require.Equal(t, 2, nulls)
	require.Equal(t, 1, jsonNulls)
}

func TestTypes_ArraysOfDateAndJSON(t *testing.T) {
	e := setupTypes(t)

	id := e.insert("arrays", map[string]interface{}{
		"days": []time.Time{time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)},
		"docs": []interface{}{map[string]interface{}{"k": "v"}, []int{1, 2}, "s"},
	})
	row := e.read(id)
	require.Equal(t, []interface{}{time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)}, row["days"])
	require.Equal(t, []interface{}{map[string]interface{}{"k": "v"}, []interface{}{float64(1), float64(2)}, "s"}, row["docs"])
}

// The migration notes of the CHANGELOG, applied to a table as v1.3.3
// created it (INTEGER, TIMESTAMP without zone).
func TestTypes_MigrationNotesOnAV133Table(t *testing.T) {
	e := setupTypes(t)
	_, err := e.conn.Exec(e.ctx, "DROP TABLE samples")
	require.NoError(t, err)
	_, err = e.conn.Exec(e.ctx, `
CREATE TABLE IF NOT EXISTS samples (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    at TIMESTAMP,
    day VARCHAR,
    days VARCHAR[],
    doc VARCHAR,
    docs VARCHAR[],
    label VARCHAR NOT NULL,
    n INTEGER
)`)
	require.NoError(t, err)
	_, err = e.conn.Exec(e.ctx, `INSERT INTO samples (label, n, at) VALUES ('old', 2147483647, '2026-03-01 09:00:00')`)
	require.NoError(t, err)

	// Before: the 64-bit value does not fit.
	_, err = e.eng.Insert("Sample").Set("label", "big").Set("n", int64(math.MaxInt64)).Execute(e.ctx)
	require.Error(t, err)

	// The statements of the migration notes. The old values were written as
	// wall-clock readings in UTC-3 in this example.
	_, err = e.conn.Exec(e.ctx, `ALTER TABLE samples ALTER COLUMN n TYPE BIGINT`)
	require.NoError(t, err)
	_, err = e.conn.Exec(e.ctx, `ALTER TABLE samples ALTER COLUMN at TYPE TIMESTAMPTZ USING at AT TIME ZONE 'America/Argentina/Buenos_Aires'`)
	require.NoError(t, err)

	require.Equal(t, "bigint", e.columnType("n"))
	require.Equal(t, "timestamp with time zone", e.columnType("at"))

	var n int64
	var at time.Time
	require.NoError(t, e.conn.QueryRow(e.ctx, "SELECT n, at FROM samples WHERE label = 'old'").Scan(&n, &at))
	require.Equal(t, int64(2147483647), n)
	require.True(t, at.Equal(time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)), "got %s", at.UTC())

	_, err = e.eng.Insert("Sample").Set("label", "big").Set("n", int64(math.MaxInt64)).Execute(e.ctx)
	require.NoError(t, err)
}

// ADR-0016, decision 6, against a real catalog: in-process and through the
// CLI's --json envelope.
func TestTypes_IntrospectReportsWarningsAndUnmapped(t *testing.T) {
	e := setupTypes(t)
	_, err := e.conn.Exec(e.ctx, `
DROP TABLE IF EXISTS legacy_readings;
CREATE TABLE legacy_readings (
    id UUID PRIMARY KEY,
    count INTEGER NOT NULL,
    taken_at TIMESTAMP NOT NULL,
    payload JSON,
    captured TIMESTAMPTZ DEFAULT clock_timestamp(),
    blob BYTEA,
    CONSTRAINT positive_count CHECK (count >= 0)
)`)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = e.conn.Exec(e.ctx, "DROP TABLE IF EXISTS legacy_readings") })

	inspector, err := introspect.NewIntrospector(e.ctx, testConfig().ConnectionString())
	require.NoError(t, err)
	defer inspector.Close()
	tables, err := inspector.GetAllTables(e.ctx)
	require.NoError(t, err)

	_, notes, err := introspect.GenerateChameleonSchemaReport(tables)
	require.NoError(t, err)
	got := map[string]string{}
	for _, n := range notes {
		if n.Table == "legacy_readings" || n.Table == "samples" {
			got[n.Table+"."+n.Column] = n.Kind
		}
	}
	require.Equal(t, map[string]string{
		"legacy_readings.count":    introspect.NoteWarning,
		"legacy_readings.taken_at": introspect.NoteWarning,
		"legacy_readings.payload":  introspect.NoteWarning,
		"legacy_readings.blob":     introspect.NoteUnmapped,
	}, got)

	p := &cliProject{t: t, dir: t.TempDir(), dbURL: testConfig().ConnectionString()}
	require.NoError(t, os.MkdirAll(filepath.Join(p.dir, "schemas"), 0o755))
	env := p.want(p.run(nil, "introspect", p.dbURL, "-o", "out.cham", "--json"), 0)
	require.Contains(t, env.Data["unsupported"], map[string]any{"path": "legacy_readings.payload", "construct": "unsupported_type", "detail": "PostgreSQL type json"})
	require.Contains(t, env.Data["unsupported"], map[string]any{"path": "legacy_readings.captured", "construct": "unsupported_default", "detail": "Default expression has no canonical representation"})
	require.Contains(t, env.Data["unsupported"], map[string]any{"path": "legacy_readings.positive_count", "construct": "check_constraint", "detail": "Check constraint"})
	unmapped, ok := env.Data["unmapped"].([]interface{})
	require.True(t, ok, "data.unmapped is an array: %v", env.Data)
	warnings, ok := env.Data["warnings"].([]interface{})
	require.True(t, ok, "data.warnings is an array: %v", env.Data)
	require.Len(t, unmapped, 1)
	require.GreaterOrEqual(t, len(warnings), 3)
	first := unmapped[0].(map[string]interface{})
	for _, key := range []string{"table", "column", "sql_type", "dsl_type", "kind", "message"} {
		require.Contains(t, first, key)
	}
}
