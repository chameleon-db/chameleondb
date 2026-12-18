package mutation

import (
	"strings"
	"testing"

	"github.com/chameleon-db/chameleondb/chameleon/pkg/engine"
)

func TestRuntimeNamingDirectMutations(t *testing.T) {
	e := engine.NewEngineForCLI()
	s, err := e.LoadSchemaFromString(`@table("Inventory") entity Product { id: int primary, }`)
	if err != nil {
		t.Fatal(err)
	}
	check := func(err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "@table at entity Product") {
			t.Fatalf("expected naming error, got %v", err)
		}
	}
	_, err = NewInsertBuilder(s, nil, "Product").Execute(t.Context())
	check(err)
	_, err = NewUpdateBuilder(s, nil, "Product").Execute(t.Context())
	check(err)
	_, err = NewDeleteBuilder(s, nil, "Product").Execute(t.Context())
	check(err)
	raw, err := s.ToJSON()
	if err != nil {
		t.Fatal(err)
	}
	check(SetSchemaCache(raw))
	_, err = GenerateMutationSQL("insert", "Product", nil, nil, raw)
	check(err)
}
