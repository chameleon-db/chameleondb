package engine

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPrimaryTuple(t *testing.T) {
	e := NewEngineForCLI()
	s, err := e.LoadSchemaFromString(`naming exact; @table("Pairs") entity Pair { a:string, b:string @column("Code"), primary (b,a); } entity Log { id:string, }`)
	require.NoError(t, err)
	m, err := s.RuntimeEntity("Pair")
	require.NoError(t, err)
	require.Equal(t, []string{"Code", "a"}, m.Primary)
	a, err := s.KeyTuple("Pair", Key{"a": "y:z", "b": "x"})
	require.NoError(t, err)
	require.Equal(t, []any{"x", "y:z"}, a.Values)
	b, err := s.KeyTuple("Pair", Key{"b": "x:y", "a": "z"})
	require.NoError(t, err)
	require.NotEqual(t, a.String(), b.String())
	for _, bad := range []any{1, Key{"a": "only"}, Key{"b": nil, "a": "z"}, Key{"b": "x", "c": "y"}, Key{"a": 1, "b": 2, "c": 3}} {
		_, err = s.KeyTuple("Pair", bad)
		require.ErrorContains(t, err, "b, a")
	}
	_, err = s.KeyTuple("Log", 1)
	require.ErrorContains(t, err, "no primary key")
	im := NewIdentityMapForSchema(s)
	rows := im.Deduplicate("Pair", []Row{{"a": "y:z", "b": "x"}, {"b": "x:y", "a": "z"}, {"a": "y:z", "b": "x"}})
	rows[0]["changed"] = true
	require.Nil(t, rows[1]["changed"])
	require.Equal(t, true, rows[2]["changed"])
	logs := im.Deduplicate("Log", []Row{{"id": "same"}, {"id": "same"}})
	logs[0]["x"] = 1
	require.Nil(t, logs[1]["x"])
}

func TestBindRelationTuples(t *testing.T) {
	batch := EagerBatch{Fields: []string{"tenant", "code"}, Prefix: `SELECT * FROM "children" WHERE ("owner","slug") IN (`}
	rows := []Row{{"tenant": 1, "code": "left:right"}, {"tenant": 2, "code": "other"}, {"tenant": 1, "code": "left:right"}, {"tenant": nil, "code": "none"}}
	plans, err := batch.bind(rows, maxBindParams)
	require.NoError(t, err)
	require.Equal(t, batch.Prefix+"($1,$2),($3,$4))", plans[0].sql)
	require.Equal(t, []any{1, "left:right", 2, "other"}, plans[0].args)
	plans, err = batch.bind(rows, 3)
	require.NoError(t, err)
	require.Len(t, plans, 2)
	require.Equal(t, plans[0].sql, plans[1].sql)
	require.Equal(t, []any{2, "other"}, plans[1].args)
	_, err = batch.bind([]Row{{"tenant": 1}}, maxBindParams)
	require.ErrorContains(t, err, "missing relation field")
	plans, err = batch.bind(nil, maxBindParams)
	require.NoError(t, err)
	require.Empty(t, plans)
}

func TestIdentityFiltersBeforeConnection(t *testing.T) {
	e := NewEngineForCLI()
	_, err := e.LoadSchemaFromString(`entity Pair { left:int, right:int, primary (right,left); }`)
	require.NoError(t, err)
	key := Key{"left": 1, "right": 2}
	plan, err := e.Query("Pair").FilterKey(key).ToSQL()
	require.NoError(t, err)
	require.Contains(t, plan.MainQuery, `WHERE "right" = $1 AND "left" = $2`)
	require.Equal(t, []SQLParam{NewSQLParam(2), NewSQLParam(1)}, plan.MainParams)
	_, err = e.Query("Pair").FilterKey(1).ToSQL()
	require.ErrorContains(t, err, "right, left")
	_, err = e.Update("Pair", key, key).Execute(t.Context())
	require.ErrorContains(t, err, "one primary key")
	_, err = e.Delete("Pair", Key{"left": 1}).Execute(t.Context())
	require.ErrorContains(t, err, "right, left")
}

func TestRuntimeMetadataErrors(t *testing.T) {
	field := &Field{Name: "code", Type: FieldTypeString}
	for _, tc := range []struct {
		name string
		s    *Schema
		want string
	}{
		{"missing", nil, "schema not loaded"},
		{"nil entity", &Schema{Entities: []*Entity{nil}}, "nil entity"},
		{"duplicate entity", &Schema{Entities: []*Entity{{Name: "Item"}, {Name: "Item"}}}, "duplicate entity Item"},
		{"unknown key", &Schema{Entities: []*Entity{{Name: "Item", Storage: &StorageDeclaration{Primary: []string{"missing"}}}}}, "unknown primary column"},
		{"duplicate column", &Schema{Entities: []*Entity{{Name: "Item", Fields: map[string]*Field{"code": field, "sku": {Name: "sku", Type: FieldTypeString}}, Storage: &StorageDeclaration{Columns: map[string]string{"sku": "code"}}}}}, "duplicate column"},
		{"serialization", &Schema{Entities: []*Entity{{Name: "Item", Fields: map[string]*Field{"sku": {Name: "sku", Type: FieldType{Kind: "Vector", Param: make(chan int)}}}}}}, "unsupported type"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.s.QuoteTable("Item")
			require.ErrorContains(t, err, tc.want)
			_, err = tc.s.KeyTuple("Item", 1)
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestRuntimeLogicalIdentity(t *testing.T) {
	s, err := NewEngineForCLI().LoadSchemaFromString(`@table("Stock") entity Item { sku:string primary @column("Code"), } entity Log { msg:string, }`)
	require.NoError(t, err)
	m, err := s.RuntimeEntity("Item")
	require.NoError(t, err)
	col, err := m.QuoteColumn("sku")
	require.NoError(t, err)
	require.Equal(t, `"Code"`, col)
	_, err = m.QuoteColumn("Code")
	require.ErrorContains(t, err, "unknown field")
	row := m.LogicalRow(Row{"Code": "A", "extra": 1})
	require.Equal(t, Row{"sku": "A"}, row)
	require.Equal(t, "A", m.RowKey(row))
	scalar, err := s.KeyTuple("Item", "A")
	require.NoError(t, err)
	mapped, err := s.KeyTuple("Item", map[string]any{"sku": "A"})
	require.NoError(t, err)
	require.Equal(t, scalar, mapped)
	for _, key := range []any{(*int)(nil), []byte(nil), Key{"sku": nil}, Key{"Code": "A"}} {
		_, err = s.KeyTuple("Item", key)
		require.ErrorContains(t, err, "sku")
	}
	log, err := s.RuntimeEntity("Log")
	require.NoError(t, err)
	require.Nil(t, log.RowKey(Row{"msg": "hello"}))
	_, err = s.RuntimeEntity("Unknown")
	require.ErrorContains(t, err, "unknown entity")
}

func TestIdentityMapDoesNotMergeIncompleteOrUnencodableRows(t *testing.T) {
	s, err := NewEngineForCLI().LoadSchemaFromString(`entity Pair { a:int,b:string,primary (a,b); }`)
	require.NoError(t, err)
	im := NewIdentityMapForSchema(s)
	for _, value := range []any{nil, make(chan int)} {
		rows := im.Deduplicate("Pair", []Row{{"a": 1, "b": value}, {"a": 1, "b": value}})
		rows[0]["changed"] = true
		require.Nil(t, rows[1]["changed"])
	}
}

func TestKeyResolutionAndExecutorErrors(t *testing.T) {
	e := NewEngineForCLI()
	_, err := e.LoadSchemaFromString(`entity Pair { a:int,b:string,primary (a,b); }`)
	require.NoError(t, err)
	query := QueryJSON{Entity: "Pair", Key: map[string]any{"a": 1}}
	require.ErrorContains(t, query.ResolveKey(e.Schema()), "a, b")
	require.Empty(t, query.Filters)
	query.Key = map[string]any{"b": "str", "a": 1}
	require.NoError(t, query.ResolveKey(e.Schema()))
	require.NoError(t, query.ResolveKey(e.Schema()))
	require.Len(t, query.Filters, 2)
	require.Equal(t, []string{"a"}, query.Filters[0].Condition.Field.Segments)
	_, err = e.Query("Pair").FilterKey(1).FilterKey(Key{"a": 1, "b": "x"}).Execute(t.Context())
	require.ErrorContains(t, err, "a, b")
	_, err = e.Get(t.Context(), "Pair", Key{"b": "x"})
	require.ErrorContains(t, err, "a, b")
	_, err = NewExecutor(nil).Execute(t.Context(), e.Query("Pair"), &GeneratedSQL{})
	require.ErrorContains(t, err, "not connected")
	_, err = NewExecutor(nil).Execute(t.Context(), NewEngineForCLI().Query("Pair"), &GeneratedSQL{})
	require.ErrorContains(t, err, "schema not loaded")
	_, err = (EagerBatch{Fields: []string{"a", "b"}, Prefix: "IN ("}).bind(nil, 1)
	require.ErrorContains(t, err, "invalid batch plan")
}
