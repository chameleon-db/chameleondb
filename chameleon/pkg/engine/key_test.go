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
	im := NewIdentityMap()
	im.schema = s
	rows := im.Deduplicate("Pair", []Row{{"a": "y:z", "b": "x"}, {"b": "x:y", "a": "z"}, {"a": "y:z", "b": "x"}})
	rows[0]["changed"] = true
	require.Nil(t, rows[1]["changed"])
	require.Equal(t, true, rows[2]["changed"])
	logs := im.Deduplicate("Log", []Row{{"id": "same"}, {"id": "same"}})
	logs[0]["x"] = 1
	require.Nil(t, logs[1]["x"])
}
