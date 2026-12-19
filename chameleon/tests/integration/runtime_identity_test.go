package integration

import (
	"testing"

	"github.com/chameleon-db/chameleondb/chameleon/pkg/engine"
	"github.com/stretchr/testify/require"
)

func TestRuntimeCompositeIdentity(t *testing.T) {
	p := newCLIProject(t)
	p.writeSchema(`naming exact;
 @table("Parent List") entity Parent {
 code:string @column("Code"), tenant:int @column("Org"), label:string,
 primary (tenant,code); unique (code,tenant);
 entries:[Entry] via (owner,org) references (code,tenant),
 }
 entity Entry {
 number:int primary @column("Number"), owner:string @column("Owner"), org:int,
 parent:Parent via (owner,org) references (code,tenant),
 }`)
	applyDDL(t, p)
	e, err := engine.NewEngineAt(p.dir)
	require.NoError(t, err)
	defer e.Close()
	ctx := t.Context()
	require.NoError(t, e.Connect(ctx, testConfig()))
	key := func(org int64, code string) engine.Key { return engine.Key{"tenant": org, "code": code} }
	// Crossed tuples must not match a batch of independently filtered columns.
	for i, k := range []engine.Key{key(1, "A"), key(2, "B"), key(1, "B"), key(2, "A")} {
		label := "skip"
		if i < 2 {
			label = "keep"
		}
		row, err := e.Insert("Parent").Set("code", k["code"]).Set("tenant", k["tenant"]).Set("label", label).Execute(ctx)
		require.NoError(t, err)
		require.Equal(t, k, row.ID)
		require.Equal(t, k["code"], row.Record["code"])
		child, err := e.Insert("Entry").Set("number", i+1).Set("owner", k["code"]).Set("org", k["tenant"]).Execute(ctx)
		require.NoError(t, err)
		require.Equal(t, int64(i+1), child.ID)
	}
	parents, err := e.Query("Parent").Select("label").Filter("label", "eq", "keep").Include("entries.parent").Execute(ctx)
	require.NoError(t, err)
	require.Len(t, parents.Rows, 2)
	require.Equal(t, engine.Row{"label": "keep"}, parents.Rows[0])
	require.Len(t, parents.Relations["entries"], 2)
	require.Len(t, parents.Relations["entries.parent"], 2)
	for _, row := range parents.Relations["entries.parent"] {
		require.Equal(t, "keep", row["label"])
	}
	entries, err := e.Query("Entry").Filter("parent.label", "eq", "keep").Execute(ctx)
	require.NoError(t, err)
	require.Len(t, entries.Rows, 2)
	one, err := e.Get(ctx, "Entry", 1)
	require.NoError(t, err)
	require.Equal(t, "A", one["owner"])
	for _, bad := range []any{1, engine.Key{"tenant": 1}} {
		_, err = e.Get(ctx, "Parent", bad)
		require.ErrorContains(t, err, "tenant, code")
		_, err = e.Update("Parent", bad).Set("label", "bad").Execute(ctx)
		require.ErrorContains(t, err, "tenant, code")
		_, err = e.Delete("Parent", bad).Execute(ctx)
		require.ErrorContains(t, err, "tenant, code")
	}
	_, err = e.Delete("Parent").Filter("tenant", "eq", 1).Execute(ctx)
	require.ErrorContains(t, err, "tenant, code")
	updated, err := e.Update("Parent", key(1, "A")).Set("label", "new").Execute(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, updated.Affected)
	require.Equal(t, "A", updated.Records[0]["code"])
	row, err := e.Get(ctx, "Parent", key(1, "A"))
	require.NoError(t, err)
	require.Equal(t, "new", row["label"])
	_, err = e.Delete("Entry", 1).Execute(ctx)
	require.NoError(t, err)
	deleted, err := e.Delete("Parent", key(1, "A")).Execute(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, deleted.Affected)
	_, err = e.Get(ctx, "Parent", key(1, "A"))
	require.ErrorAs(t, err, new(*engine.NotFoundError))
	other, err := e.Get(ctx, "Parent", key(2, "A"))
	require.NoError(t, err)
	require.Equal(t, "skip", other["label"])
}

func TestRuntimeKeyless(t *testing.T) {
	newCLIProject(t)
	e := engine.NewEngineForCLI()
	_, err := e.LoadSchemaFromString(`entity Log { id:int, msg:string, keyless; }`)
	require.NoError(t, err)
	ctx := t.Context()
	require.NoError(t, e.Connect(ctx, testConfig()))
	defer e.Close()
	ddl, err := e.GenerateMigration()
	require.NoError(t, err)
	require.NotContains(t, ddl, "PRIMARY KEY")
	for range 2 {
		_, err = e.Connector().Pool().Exec(ctx, ddl)
		require.NoError(t, err)
	}
	_, err = e.Connector().Pool().Exec(ctx, `INSERT INTO logs (id,msg) VALUES (1,'one'),(1,'two')`)
	require.NoError(t, err)
	rows, err := e.Query("Log").OrderBy("msg", "asc").Execute(ctx)
	require.NoError(t, err)
	require.Equal(t, []engine.Row{{"id": int64(1), "msg": "one"}, {"id": int64(1), "msg": "two"}}, rows.Rows)
	_, err = e.Update("Log", 1).Set("msg", "x").Execute(ctx)
	require.ErrorContains(t, err, "no primary key")
	_, err = e.Delete("Log", 1).Execute(ctx)
	require.ErrorContains(t, err, "no primary key")
}

func TestRuntimeSingleMappedUUID(t *testing.T) {
	p := newCLIProject(t)
	p.writeSchema(`@table("Catalog") entity Product { code:uuid primary @column("SKU"), title:string @column("Display"), }`)
	applyDDL(t, p)
	e, err := engine.NewEngineAt(p.dir)
	require.NoError(t, err)
	defer e.Close()
	ctx := t.Context()
	require.NoError(t, e.Connect(ctx, testConfig()))
	code := "12345678-1234-4321-8765-123456789012"
	inserted, err := e.Insert("Product").Set("code", code).Set("title", "initial").Execute(ctx)
	require.NoError(t, err)
	updated, err := e.Update("Product", code).Set("title", "changed").Execute(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, updated.Affected)
	row, err := e.Get(ctx, "Product", inserted.ID)
	require.NoError(t, err)
	require.Equal(t, "changed", row["title"])
	deleted, err := e.Delete("Product", code).Execute(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, deleted.Affected)
}

func TestRuntimeEagerPlanErrors(t *testing.T) {
	p := newCLIProject(t)
	p.writeSchema(`entity Parent { code:int primary, children:[Child] via parent_code, }
 entity Child { number:int primary, parent_code:int, }`)
	applyDDL(t, p)
	e, err := engine.NewEngineAt(p.dir)
	require.NoError(t, err)
	defer e.Close()
	ctx := t.Context()
	require.NoError(t, e.Connect(ctx, testConfig()))
	_, err = e.Insert("Parent").Set("code", 1).Execute(ctx)
	require.NoError(t, err)
	qb := e.Query("Parent").Include("children")
	executor := engine.NewExecutor(e.Connector())
	for _, tc := range []struct {
		name, want string
		change     func(*engine.GeneratedSQL)
	}{
		{"missing batch", "invalid eager query format", func(g *engine.GeneratedSQL) { g.EagerBatches = nil }},
		{"missing target", "unknown entity", func(g *engine.GeneratedSQL) { g.EagerBatches[0].Target = "Unknown" }},
		{"missing parent field", "missing relation field", func(g *engine.GeneratedSQL) { g.EagerBatches[0].Fields = []string{"absent"} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan, err := qb.ToSQL()
			require.NoError(t, err)
			tc.change(plan)
			result, err := executor.Execute(ctx, qb, plan)
			require.ErrorContains(t, err, tc.want)
			require.Nil(t, result)
		})
	}
	// A valid plan can outlive its target table name.
	_, err = e.Connector().Pool().Exec(ctx, `ALTER TABLE children RENAME TO moved_children`)
	require.NoError(t, err)
	result, err := qb.Execute(ctx)
	require.ErrorContains(t, err, "eager query 'children'")
	require.Nil(t, result)
}
