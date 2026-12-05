package integration

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/chameleon-db/chameleondb/chameleon/pkg/engine"
)

// tableNamesSchema has one entity per kind of name the table naming rule
// handles (E1-17): compound, irregular plural, consonant + y, a word ending in
// "s" from the dictionary, and an acronym followed by a word.
const tableNamesSchema = `
entity Person {
    id: uuid primary default uuid(),
    name: string,
    addresses: [Address] via person_id,
}

entity Address {
    id: uuid primary default uuid(),
    street: string,
    person_id: uuid,
    person: Person,
}

entity Category {
    id: uuid primary default uuid(),
    label: string,
}

entity OrderItem {
    id: uuid primary default uuid(),
    sku: string,
}

entity HTTPServer {
    id: uuid primary default uuid(),
    host: string,
}
`

// tableNamesExpected maps each entity to the table the migration must create.
var tableNamesExpected = map[string]string{
	"Person":     "people",
	"Address":    "addresses",
	"Category":   "categories",
	"OrderItem":  "order_items",
	"HTTPServer": "http_servers",
}

// TestTableNames_MutationsAndQueriesTargetMigratedTables migrates a schema and
// runs insert, query, update and delete on every entity. Before E1-17 the
// migration (Rust) and the mutations (Go) derived different names for several
// of these entities, so the mutation failed with "relation does not exist".
func TestTableNames_MutationsAndQueriesTargetMigratedTables(t *testing.T) {
	skipIfNoDocker(t)

	ctx := context.Background()
	config := testConfig()

	eng := engine.NewEngineForCLI()
	_, err := eng.LoadSchemaFromString(tableNamesSchema)
	require.NoError(t, err)
	require.NoError(t, eng.Connect(ctx, config))
	defer eng.Close()

	conn, err := pgx.Connect(ctx, config.ConnectionString())
	require.NoError(t, err)
	defer conn.Close(ctx)

	drop := func() {
		for _, table := range tableNamesExpected {
			_, _ = conn.Exec(ctx, "DROP TABLE IF EXISTS "+table+" CASCADE")
		}
	}
	drop()
	defer drop()

	runMigration(t, eng, ctx)

	for entity, table := range tableNamesExpected {
		var exists bool
		err := conn.QueryRow(ctx,
			"SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = $1)",
			table,
		).Scan(&exists)
		require.NoError(t, err)
		require.Truef(t, exists, "migration did not create table %q for entity %s", table, entity)
	}

	person, err := eng.Insert("Person").Set("name", "Ana").Execute(ctx)
	require.NoError(t, err)
	personID := uuidString(t, person.Record["id"])

	_, err = eng.Insert("Address").
		Set("street", "Main 1").
		Set("person_id", personID).
		Execute(ctx)
	require.NoError(t, err)

	_, err = eng.Insert("Category").Set("label", "books").Execute(ctx)
	require.NoError(t, err)
	_, err = eng.Insert("OrderItem").Set("sku", "A-1").Execute(ctx)
	require.NoError(t, err)
	_, err = eng.Insert("HTTPServer").Set("host", "example.test").Execute(ctx)
	require.NoError(t, err)

	// Queries go through the Rust SQL generator; includes use the foreign
	// key to the renamed table.
	people, err := eng.Query("Person").Include("addresses").Execute(ctx)
	require.NoError(t, err)
	require.Len(t, people.Rows, 1)
	require.Len(t, people.Relations["addresses"], 1)

	updates := map[string][2]string{
		"Category":   {"label", "books"},
		"OrderItem":  {"sku", "A-1"},
		"HTTPServer": {"host", "example.test"},
	}
	for entity, fv := range updates {
		res, err := eng.Update(entity).Filter(fv[0], "eq", fv[1]).Set(fv[0], "changed").Execute(ctx)
		require.NoErrorf(t, err, "update %s", entity)
		require.Equalf(t, 1, res.Affected, "update %s", entity)

		rows, err := eng.Query(entity).Filter(fv[0], "eq", "changed").Execute(ctx)
		require.NoErrorf(t, err, "query %s", entity)
		require.Lenf(t, rows.Rows, 1, "query %s", entity)

		del, err := eng.Delete(entity).Filter(fv[0], "eq", "changed").Execute(ctx)
		require.NoErrorf(t, err, "delete %s", entity)
		require.Equalf(t, 1, del.Affected, "delete %s", entity)
	}

	del, err := eng.Delete("Address").Filter("person_id", "eq", personID).Execute(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, del.Affected)
	del, err = eng.Delete("Person").Filter("id", "eq", personID).Execute(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, del.Affected)
}
