package mutation

import (
	"testing"

	"github.com/chameleon-db/chameleondb/chameleon/pkg/engine"
	"github.com/stretchr/testify/require"
)

func TestRuntimeNamingDirectMutations(t *testing.T) {
	s, err := engine.NewEngineForCLI().LoadSchemaFromString(`@table("Inventory") entity Product { code:int @column("SKU"), tenant:int, label:string @column("Title"), primary (tenant,code); }`)
	require.NoError(t, err)
	key := engine.Key{"tenant": 1, "code": 2}
	ub := NewUpdateBuilder(s, nil, "Product", key)
	ub.Set("label", "new")
	sql, args, err := ub.generateSQL()
	require.NoError(t, err)
	require.Equal(t, `UPDATE "Inventory" SET "Title" = $1 WHERE "SKU" = $2 AND "tenant" = $3 RETURNING *`, sql)
	require.Equal(t, []any{"new", 2, 1}, args)
	db := NewDeleteBuilder(s, nil, "Product", key)
	sql, _, err = db.generateSQL()
	require.NoError(t, err)
	require.Contains(t, sql, `DELETE FROM "Inventory" WHERE "SKU" = $1 AND "tenant" = $2`)
	ib := NewInsertBuilder(s, nil, "Product")
	ib.Set("code", 2).Set("tenant", 1).Set("label", "new")
	sql, _, err = ib.generateSQL()
	require.NoError(t, err)
	require.Contains(t, sql, `INSERT INTO "Inventory" ("SKU", "Title", "tenant")`)
	_, err = NewDeleteBuilder(s, nil, "Product", 1).Execute(t.Context())
	require.ErrorContains(t, err, "tenant, code")
	_, err = NewUpdateBuilder(s, nil, "Product", engine.Key{"tenant": 1}).Execute(t.Context())
	require.ErrorContains(t, err, "tenant, code")
	_, err = NewUpdateBuilder(s, nil, "Product", key).Set("tenant", 2).Execute(t.Context())
	require.ErrorContains(t, err, "Primary keys")
	raw, err := s.ToJSON()
	require.NoError(t, err)
	require.NoError(t, SetSchemaCache(raw))
	defer ClearSchemaCache()
	for _, schema := range []string{raw, ""} {
		stmt, err := GenerateMutationSQL("insert", "Product", map[string]any{"code": 2}, nil, schema)
		require.NoError(t, err)
		require.Contains(t, stmt.SQL, `"Inventory"`)
		require.Contains(t, stmt.SQL, `"SKU"`)
		_, err = GenerateMutationSQL("delete", "Product", nil, map[string]any{"tenant": 1}, schema)
		require.ErrorContains(t, err, "tenant, code")
		_, err = GenerateMutationSQL("update", "Product", map[string]any{"code": 3}, key, schema)
		require.ErrorContains(t, err, "primary key")
	}
}
