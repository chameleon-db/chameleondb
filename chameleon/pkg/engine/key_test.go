package engine

import (
	"github.com/stretchr/testify/require"
	"testing"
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
	sql, args, err := batch.bind(rows)
	require.NoError(t, err)
	require.Equal(t, batch.Prefix+"($1,$2),($3,$4))", sql)
	require.Equal(t, []any{1, "left:right", 2, "other"}, args)
	_, _, err = batch.bind([]Row{{"tenant": 1}})
	require.ErrorContains(t, err, "missing relation field")
	sql, args, err = batch.bind(nil)
	require.NoError(t, err)
	require.Empty(t, sql)
	require.Empty(t, args)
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
