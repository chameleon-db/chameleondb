package ffi

import (
	"regexp"
	"strings"
	"testing"
)

var digestPattern = regexp.MustCompile(`^chm1:sha256:[0-9a-f]{64}$`)

func TestSchemaDigest(t *testing.T) {
	a := "entity User {\n    id: uuid primary,\n    email: string unique,\n}\n"
	// Same meaning: other order, formatting and comments.
	b := "// users\nentity User { email: string unique, id: uuid primary, }"
	// Different meaning: email is nullable.
	c := "entity User {\n    id: uuid primary,\n    email: string unique nullable,\n}\n"

	da, err := SchemaDigest(a)
	if err != nil {
		t.Fatalf("SchemaDigest(a): %v", err)
	}
	if !digestPattern.MatchString(da) || !strings.HasPrefix(da, SchemaDigestPrefix) {
		t.Fatalf("unexpected digest form: %q", da)
	}
	if db, err := SchemaDigest(b); err != nil || db != da {
		t.Fatalf("equivalent schema: got %q, %v; want %q", db, err, da)
	}
	if dc, err := SchemaDigest(c); err != nil || dc == da {
		t.Fatalf("different schema: got %q, %v; want a digest other than %q", dc, err, da)
	}
	// Stable across calls.
	for i := 0; i < 20; i++ {
		if again, _ := SchemaDigest(a); again != da {
			t.Fatalf("call %d: digest changed: %q != %q", i, again, da)
		}
	}
}

func TestSchemaDigestErrors(t *testing.T) {
	tests := []struct {
		name, source, want string
	}{
		{"does not parse", "entity {", "does not parse"},
		{"does not type-check", "entity A { id: uuid primary, b: Missing, }", "not valid"},
		{"unknown escape", `entity A { id: uuid primary, s: string default "C:\p", }`, "Unknown escape"},
		{"NUL byte", "entity A { id: uuid primary, }\x00entity B {", "NUL byte"},
		{"invalid UTF-8", "entity \xff {", "not valid UTF-8"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := SchemaDigest(tt.source)
			if err == nil {
				t.Fatalf("expected an error, got %q", got)
			}
			if got != "" {
				t.Fatalf("expected no digest with an error, got %q", got)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error %q does not contain %q", err, tt.want)
			}
		})
	}
}
