package introspect

import (
	"testing"

	"github.com/chameleon-db/chameleondb/chameleon/internal/ffi"
	"github.com/stretchr/testify/require"
)

func TestObservedVocabulary(t *testing.T) {
	for sql, want := range map[string]string{"smallint": "int16",
		"integer":                     "int32",
		"bigint":                      "int64",
		"bytea":                       "bytes",
		"timestamp without time zone": "local_datetime",
		"time without time zone":      "time",
		"double precision":            "float64",
		"timestamp with time zone":    "instant",
		"character varying[]":         "array<string>",
		"jsonb[]":                     "array<json>",
		"date[]":                      "array<date>",
		"integer[]":                   "array<int32>",
		"real":                        "",
		"json":                        "",
		"point[]":                     "",
		"numeric(9,2)":                "",
	} {
		require.Equal(t, want, canonicalType(sql), sql)
	}
	for _, tc := range []struct{ typ, expr, literal string }{
		{"uuid", "gen_random_uuid()", "uuid_v4()"}, {"timestamp", "CURRENT_TIMESTAMP", "now()"},
		{"int", "'-3'::integer", "-3"}, {"decimal", "1.2500", "1.25"}, {"float", "-0.0", "0"},
		{"string", `'O''Brien "x"'::text`, `"O'Brien \"x\""`}, {"bool", "false", "false"},
		{"bool", "random() < 0.2", ""}, {"int", "1+1", ""}, {"string", "'a' || 'b'", ""}, {"int", "9999999999999999999999", ""}, {"decimal", "0.123456789012345678901", ""},
	} {
		d := observedDefault(ColumnInfo{DefaultVal: &tc.expr}, tc.typ)
		if tc.literal == "" {
			require.Nil(t, d, tc.expr)
		} else {
			require.NotNil(t, d)
			require.Equal(t, tc.literal, d.literal())
		}
	}
}

func TestAliasesAndRelationsRoundTrip(t *testing.T) {
	tables := []TableInfo{
		{Name: "a b", Columns: []ColumnInfo{{Name: "primary", Type: "bigint", PrimaryKey: true}}},
		{Name: "a_b", Columns: []ColumnInfo{{Name: "id", Type: "bigint", PrimaryKey: true}, {Name: "a b", Type: "bigint"}, {Name: "a_b", Type: "bigint"}, {Name: "a_b_id", Type: "bigint"}, {Name: "x\n\\", Type: "text"}},
			ForeignKeys: []ForeignKeyInfo{
				{Columns: []string{"a b"}, ReferencedTable: "a b", ReferencedColumns: []string{"primary"}},
				{Columns: []string{"a_b_id"}, ReferencedTable: "a b", ReferencedColumns: []string{"primary"}},
			}},
	}
	_, err := GenerateChameleonSchema([]TableInfo{{Name: "users", Columns: []ColumnInfo{{Name: `col"name`}}}})
	require.Error(t, err)
	source, err := GenerateChameleonSchema(tables)
	require.NoError(t, err)
	for _, piece := range []string{`@table("a b") entity AB`, "entity AB_2", `a_b_2: int @column("a b")`, "a_b_by_a_b_id: AB", `@column("x\n\\")`} {
		require.Contains(t, source, piece)
	}
	_, err = ffi.SchemaDigest(source)
	require.NoError(t, err, source)
	_, err = GenerateChameleonSchema(tables[1:])
	require.Error(t, err)
	tables[1].ForeignKeys[0].ReferencedColumns = []string{"missing"}
	_, err = GenerateChameleonSchema(tables)
	require.Error(t, err)
}

func TestNoInventedCatalogValues(t *testing.T) {
	expr := "clock_timestamp()"
	tables := []TableInfo{
		{Name: "child", Columns: []ColumnInfo{{Name: "ref", Type: "bigint"}}, ForeignKeys: []ForeignKeyInfo{{Columns: []string{"ref"}, ReferencedTable: "sample", ReferencedColumns: []string{"address"}}}},
		{Name: "sample", PrimaryKey: []string{"address"}, Unique: [][]string{{"address", "created"}, {"created"}}, Columns: []ColumnInfo{
			{Name: "created", Type: "timestamp with time zone", DefaultVal: &expr},
			{Name: "address", Type: "inet", DefaultVal: &expr},
			{Name: "seq", Type: "bigint", Generated: true},
		}},
	}
	doc, err := Project(tables)
	require.NoError(t, err)
	require.Equal(t, []Unsupported{
		{"unsupported_default", "Default expression has no canonical representation", "sample.address"},
		{"unsupported_type", "PostgreSQL type inet", "sample.address"},
		{"unsupported_default", "Default expression has no canonical representation", "sample.created"},
		{"unsupported_default", "Identity or generated column", "sample.seq"},
	}, doc.Unsupported)
	require.Empty(t, doc.Storage.Tables[0].ForeignKeys)
	sample := doc.Storage.Tables[1]
	require.Empty(t, sample.PrimaryKey)
	require.Equal(t, [][]string{{"created"}}, sample.Unique)
	require.Equal(t, []StoredColumn{{Name: "created", Type: "instant"}, {Name: "seq", Type: "int64"}}, sample.Columns)
	source, err := GenerateChameleonSchema(tables[1:])
	require.NoError(t, err)
	require.Contains(t, source, "WARNING")
	require.NotContains(t, source, expr)
}
