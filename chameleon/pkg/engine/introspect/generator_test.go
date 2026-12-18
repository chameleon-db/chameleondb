package introspect

import (
	"strings"
	"testing"
)

func TestToEntityName(t *testing.T) {
	for table, want := range map[string]string{"users": "Users", "user_posts": "UserPosts", "people": "People", "Order": "Order", "foo bar": "FooBar", "123": "Table123", "é": "Table"} {
		got, err := toEntityName(table)
		if err != nil || got != want {
			t.Errorf("%s: got %q (%v), want %q", table, got, err, want)
		}
	}
}

func TestToEntityNameRejectsInvalidInput(t *testing.T) {
	if _, err := toEntityName("users\x00x"); err == nil {
		t.Fatal("expected an error for a table name with a NUL byte")
	}
	if _, err := GenerateChameleonSchema([]TableInfo{{Name: "bad\xff"}}); err == nil {
		t.Fatal("expected GenerateChameleonSchema to fail on an invalid table name")
	}
}

func TestMapColumnType(t *testing.T) {
	tests := []struct {
		name    string
		sqlType string
		want    string
	}{
		{name: "uuid", sqlType: "uuid", want: "uuid"},
		{name: "varchar", sqlType: "varchar", want: "string"},
		{name: "integer", sqlType: "integer", want: "int"},
		{name: "numeric", sqlType: "numeric", want: "decimal"},
		{name: "double precision", sqlType: "double precision", want: "float"},
		{name: "boolean", sqlType: "boolean", want: "bool"},
		{name: "timestamp with tz", sqlType: "timestamp with time zone", want: "timestamp"},
		{name: "timestamp without tz", sqlType: "timestamp without time zone", want: "timestamp"},
		{name: "character", sqlType: "character", want: "string"},
		{name: "bigint", sqlType: "bigint", want: "int"},
		{name: "smallint", sqlType: "smallint", want: "int"},
		{name: "real", sqlType: "real", want: "float"},
		{name: "date", sqlType: "date", want: "date"},
		{name: "jsonb", sqlType: "jsonb", want: "json"},
		{name: "json", sqlType: "json", want: "json"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, mapped := mapColumnType(tt.sqlType)
			if got != tt.want {
				t.Fatalf("mapColumnType(%q) = %q, want %q", tt.sqlType, got, tt.want)
			}
			if !mapped {
				t.Fatalf("mapColumnType(%q) reported no mapping", tt.sqlType)
			}
		})
	}
}

func TestMapColumnType_UnknownTypeIsFlagged(t *testing.T) {
	for _, sqlType := range []string{"ARRAY", "USER-DEFINED", "bytea", "time without time zone", "xml"} {
		got, mapped := mapColumnType(sqlType)
		if got != "string" || mapped {
			t.Fatalf("mapColumnType(%q) = (%q, %v), want (\"string\", false)", sqlType, got, mapped)
		}
	}
}

// ADR-0016, decision 6: warnings for columns that do not meet the contract
// of the suggested type, and unmapped types, in the schema and in the report.
func TestGenerateChameleonSchemaReport_WarningsAndUnmapped(t *testing.T) {
	tables := []TableInfo{
		{
			Name: "events",
			Columns: []ColumnInfo{
				{Name: "id", Type: "uuid", PrimaryKey: true},
				{Name: "seq", Type: "bigint"},
				{Name: "small", Type: "smallint"},
				{Name: "count", Type: "integer"},
				{Name: "at", Type: "timestamp with time zone"},
				{Name: "local_at", Type: "timestamp without time zone"},
				{Name: "day", Type: "date"},
				{Name: "doc", Type: "jsonb"},
				{Name: "raw_doc", Type: "json"},
				{Name: "ratio", Type: "real"},
				{Name: "blob", Type: "bytea", Nullable: true},
			},
		},
	}

	schema, notes, err := GenerateChameleonSchemaReport(tables)
	if err != nil {
		t.Fatalf("GenerateChameleonSchemaReport failed: %v", err)
	}

	for _, line := range []string{
		"seq: int,\n",
		"at: timestamp,\n",
		"day: date,\n",
		"doc: json,\n",
		"small: int, // WARNING: the column is 16-bit (smallint); the DSL int is 64-bit\n",
		"count: int, // WARNING: the column is 32-bit (integer); the DSL int is 64-bit\n",
		"local_at: timestamp, // WARNING: the column holds wall-clock readings without a zone; the DSL timestamp is an instant\n",
		"raw_doc: json, // WARNING: the column (json) keeps text and key order; the DSL json (jsonb) does not\n",
		"ratio: float, // WARNING: the column is binary32 (real); the DSL float is binary64\n",
		`blob: string nullable, // WARNING: PostgreSQL type "bytea" has no ChameleonDB equivalent; mapped to string, review it` + "\n",
	} {
		if !strings.Contains(schema, line) {
			t.Errorf("expected %q in:\n%s", line, schema)
		}
	}

	type key struct{ column, kind string }
	var got []key
	for _, n := range notes {
		if n.Table != "events" || n.SQLType == "" || n.DSLType == "" || n.Message == "" {
			t.Errorf("incomplete note: %+v", n)
		}
		got = append(got, key{n.Column, n.Kind})
	}
	want := []key{
		{"small", NoteWarning},
		{"count", NoteWarning},
		{"local_at", NoteWarning},
		{"raw_doc", NoteWarning},
		{"ratio", NoteWarning},
		{"blob", NoteUnmapped},
	}
	if len(got) != len(want) {
		t.Fatalf("notes = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("notes = %+v, want %+v", got, want)
		}
	}
}

func TestGenerateChameleonSchemaReport_NoNotesIsEmptyNotNil(t *testing.T) {
	_, notes, err := GenerateChameleonSchemaReport([]TableInfo{{Name: "users", Columns: []ColumnInfo{{Name: "id", Type: "uuid", PrimaryKey: true}}}})
	if err != nil {
		t.Fatal(err)
	}
	if notes == nil || len(notes) != 0 {
		t.Fatalf("notes = %#v, want an empty slice", notes)
	}
}

func TestGenerateChameleonSchema(t *testing.T) {
	tables := []TableInfo{
		{
			Name: "users",
			Columns: []ColumnInfo{
				{Name: "id", Type: "uuid", PrimaryKey: true},
				{Name: "email", Type: "varchar", Unique: true},
				{Name: "name", Type: "text", Nullable: true},
			},
		},
		{
			Name: "posts",
			Columns: []ColumnInfo{
				{Name: "id", Type: "uuid", PrimaryKey: true},
				{
					Name: "author_id",
					Type: "uuid",
					ForeignKey: &ForeignKeyInfo{
						ReferencedTable:  "users",
						ReferencedColumn: "id",
					},
				},
			},
		},
	}

	schema, err := GenerateChameleonSchema(tables)
	if err != nil {
		t.Fatalf("GenerateChameleonSchema() error = %v", err)
	}

	checks := []string{
		"// Auto-generated by: chameleon introspect",
		"entity Users {",
		"id: uuid primary,",
		"email: string unique,",
		"name: string nullable,",
		"entity Posts {",
		"author_id: uuid,",
		"naming exact;",
		"author: Users via (author_id) references (id),",
	}

	for _, check := range checks {
		if !strings.Contains(schema, check) {
			t.Fatalf("expected generated schema to contain %q\nGot:\n%s", check, schema)
		}
	}
}
