package engine

import (
	"strings"
	"testing"
)

func TestGenerateMigration(t *testing.T) {
	eng := NewEngineForCLI()
	_, err := eng.LoadSchemaFromString(`
		entity User {
			id: uuid primary,
			email: string unique,
			name: string,
			orders: [Order] via user_id,
		}

		entity Order {
			id: uuid primary,
			total: decimal,
			user_id: uuid,
			user: User,
		}
	`)
	if err != nil {
		t.Fatalf("Failed to load schema: %v", err)
	}

	sql, err := eng.GenerateMigration()
	if err != nil {
		t.Fatalf("GenerateMigration failed: %v", err)
	}

	assertContains(t, sql, "CREATE TABLE IF NOT EXISTS \"users\"")
	assertContains(t, sql, "CREATE TABLE IF NOT EXISTS \"orders\"")
	assertContains(t, sql, "FOREIGN KEY (\"user_id\") REFERENCES \"users\"(\"id\")")
}

// The generated migration must be create-only: it must never contain
// statements that destroy or alter existing data.
func TestGenerateMigrationIsNonDestructive(t *testing.T) {
	eng := NewEngineForCLI()
	_, err := eng.LoadSchemaFromString(`
		entity User {
			id: uuid primary,
			email: string unique,
			orders: [Order] via user_id,
		}

		entity Order {
			id: uuid primary,
			user_id: uuid,
			user: User,
		}
	`)
	if err != nil {
		t.Fatalf("Failed to load schema: %v", err)
	}

	sql, err := eng.GenerateMigration()
	if err != nil {
		t.Fatalf("GenerateMigration failed: %v", err)
	}

	upper := strings.ToUpper(sql)
	for _, forbidden := range []string{"DROP ", "TRUNCATE", "DELETE ", "ALTER ", "CASCADE"} {
		if strings.Contains(upper, forbidden) {
			t.Errorf("migration must be create-only, found %q in:\n%s", forbidden, sql)
		}
	}
}

func TestGenerateMigrationNoSchema(t *testing.T) {
	eng := NewEngineWithoutSchema()

	_, err := eng.GenerateMigration()
	if err == nil {
		t.Fatal("Expected error when no schema loaded")
	}
}

func TestStorageDeclarationsSurviveSchemaRoundTrip(t *testing.T) {
	for src, want := range map[string]string{
		"naming exact; entity Product { id: int primary, }":                                                                          `"product"`,
		`@table("Order") entity Product { id: int primary, }`:                                                                        `"Order"`,
		`entity Product { id: int primary @column("ID"), }`:                                                                          `"ID"`,
		"entity Product { id: int, code: int, primary (id,code); }":                                                                  `PRIMARY KEY ("id", "code")`,
		"entity Product { id: int primary, code: int, unique (code,id); }":                                                           `UNIQUE ("code", "id")`,
		"entity Product { id: int primary, } entity Item { id: int primary, pid: int, product: Product via pid on update cascade, }": `ON UPDATE CASCADE`,
	} {
		eng := NewEngineForCLI()
		if _, err := eng.LoadSchemaFromString(src); err != nil {
			t.Fatal(err)
		}
		if sql, err := eng.GenerateMigration(); err != nil || !strings.Contains(sql, want) {
			t.Errorf("%s: got %q, %v", src, sql, err)
		}
	}
}

func TestReferenceToUniqueField(t *testing.T) {
	eng := NewEngineForCLI()
	_, err := eng.LoadSchemaFromString("entity Product { id: int primary, code: string unique, } entity Item { id: int primary, sku: string, product: Product via sku references (code), }")
	if err != nil {
		t.Fatal(err)
	}
	sql, err := eng.GenerateMigration()
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, sql, "FOREIGN KEY (\"sku\") REFERENCES \"products\"(\"code\")")
}
