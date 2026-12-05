package main

import (
	"strings"
	"testing"

	"github.com/chameleon-db/chameleondb/chameleon/pkg/engine/introspect"
)

func TestSplitAndPrintTypeNotes(t *testing.T) {
	notes := []introspect.TypeNote{
		{Table: "t", Column: "a", SQLType: "integer", DSLType: "int", Kind: introspect.NoteWarning, Message: "the column is 32-bit"},
		{Table: "t", Column: "b", SQLType: "bytea", DSLType: "string", Kind: introspect.NoteUnmapped, Message: "no equivalent"},
		{Table: "t", Column: "c", SQLType: "real", DSLType: "float", Kind: introspect.NoteWarning, Message: "binary32"},
	}
	warnings, unmapped := splitTypeNotes(notes)
	if len(warnings) != 2 || warnings[0].Column != "a" || warnings[1].Column != "c" {
		t.Fatalf("warnings = %+v", warnings)
	}
	if len(unmapped) != 1 || unmapped[0].Column != "b" {
		t.Fatalf("unmapped = %+v", unmapped)
	}

	out := captureStdout(t, func() { printTypeNotes(warnings, unmapped) })
	for _, want := range []string{
		"1 column(s) have no ChameleonDB type",
		"t.b (bytea)",
		"2 column(s) do not meet the contract",
		"t.a (integer -> int): the column is 32-bit",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}

	// Nothing to report: empty, non-nil slices (the --json fields are arrays).
	warnings, unmapped = splitTypeNotes(nil)
	if warnings == nil || unmapped == nil {
		t.Fatal("want empty slices, not nil")
	}
	if out := captureStdout(t, func() { printTypeNotes(warnings, unmapped) }); out != "" {
		t.Fatalf("want no output, got %q", out)
	}
}
