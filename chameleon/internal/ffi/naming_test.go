package ffi

import "testing"

func TestPluralSuffixes(t *testing.T) {
	for entity, table := range map[string]string{"Topaz": "topazes", "Quiz": "quizzes", "Buzz": "buzzes", "Wish": "wishes", "Dish": "dishes", "Watch": "watches", "Church": "churches", "Prefix": "prefixes", "Suffix": "suffixes"} {
		if got, err := EntityToTable(entity); err != nil || got != table {
			t.Errorf("%s: %s %v", entity, got, err)
		}
		if got, err := TableToEntity(table); err != nil || got != entity {
			t.Errorf("%s: %s %v", table, got, err)
		}
	}
}

func TestEntityToTable(t *testing.T) {
	tests := map[string]string{
		"User":        "users",
		"OrderItem":   "order_items",
		"Person":      "people",
		"Category":    "categories",
		"Address":     "addresses",
		"HTTPServer":  "http_servers",
		"UUIDKey":     "uuid_keys",
		"News":        "news",
		"SalesPerson": "sales_people",
	}
	for entity, want := range tests {
		got, err := EntityToTable(entity)
		if err != nil {
			t.Fatalf("EntityToTable(%q) error: %v", entity, err)
		}
		if got != want {
			t.Errorf("EntityToTable(%q) = %q, want %q", entity, got, want)
		}
	}
}

func TestTableToEntity(t *testing.T) {
	tests := map[string]string{
		"users":       "User",
		"order_items": "OrderItem",
		"people":      "Person",
		"user_people": "UserPerson",
		"categories":  "Category",
		"statuses":    "Status",
		"profile":     "Profile",
	}
	for table, want := range tests {
		got, err := TableToEntity(table)
		if err != nil {
			t.Fatalf("TableToEntity(%q) error: %v", table, err)
		}
		if got != want {
			t.Errorf("TableToEntity(%q) = %q, want %q", table, got, want)
		}
	}
}

func TestNamingRejectsNULByte(t *testing.T) {
	for _, f := range []func(string) (string, error){EntityToTable, TableToEntity} {
		got, err := f("User\x00Other")
		if err == nil {
			t.Fatalf("expected an error for a name with a NUL byte, got %q", got)
		}
	}
}

func TestNamingRejectsInvalidUTF8(t *testing.T) {
	for _, f := range []func(string) (string, error){EntityToTable, TableToEntity} {
		got, err := f("U\xff\xfe")
		if err == nil {
			t.Fatalf("expected an error for invalid UTF-8, got %q", got)
		}
		if err.Error() != "Input is not valid UTF-8" {
			t.Fatalf("unexpected error: %v", err)
		}
	}
}
