package ffi

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRuntimeSchemaContract(t *testing.T) {
	raw, err := ParseSchema(`naming exact;
 @table("Order Lines") entity Line { sku:string @column("Code"), region:int, primary (region,sku); }
 entity Log { text:string, }`)
	require.NoError(t, err)
	got, err := RuntimeSchema(raw)
	require.NoError(t, err)
	require.JSONEq(t, `{
 "Line":{"table":"Order Lines","columns":{"sku":"Code","region":"region"},"primary":["region","Code"]},
 "Log":{"table":"log","columns":{"text":"text"},"primary":[]}
 }`, got)
	for _, invalid := range []string{"{", raw + "\x00", string([]byte{0xff})} {
		result, err := RuntimeSchema(invalid)
		require.Error(t, err)
		require.Empty(t, result)
	}
}

func TestMutationSchemaCacheLifecycle(t *testing.T) {
	// This adapter shares a process-wide cache. Keep the test serial.
	t.Cleanup(func() { ClearSchemaCache() })
	type response struct {
		Valid      bool
		SQL, Error string
		Params     []string
	}
	decode := func(raw string) response {
		t.Helper()
		var r response
		require.NoError(t, json.Unmarshal([]byte(raw), &r))
		return r
	}
	raw, err := ParseSchema(`@table("Stock") entity Item { sku:string primary @column("Code"), }`)
	require.NoError(t, err)
	const request = `{"type":"delete","entity":"Item","filters":{"sku":"abc"}}`
	require.True(t, decode(ClearSchemaCache()).Valid)
	require.False(t, decode(GenerateMutationSQL(request, "")).Valid)
	require.True(t, decode(SetSchemaCache(raw)).Valid)
	cached := decode(GenerateMutationSQL(request, ""))
	require.True(t, cached.Valid, cached.Error)
	require.Equal(t, `DELETE FROM "Stock" WHERE "Code"=$1`, cached.SQL)
	require.Equal(t, []string{"sku"}, cached.Params)
	require.Equal(t, cached, decode(GenerateMutationSQL(request, raw)))
	for _, bad := range []string{"{", "\x00"} {
		for _, result := range []string{SetSchemaCache(bad), GenerateMutationSQL(bad, raw), GenerateMutationSQL(request, bad)} {
			r := decode(result)
			require.False(t, r.Valid)
			require.Empty(t, r.SQL)
			require.NotEmpty(t, r.Error)
		}
	}
	require.True(t, decode(ClearSchemaCache()).Valid)
	require.False(t, decode(GenerateMutationSQL(request, "")).Valid)
}
