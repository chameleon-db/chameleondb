package engine

import (
	"strings"
	"testing"
)

func TestQuoteIdentAcceptsPlainNames(t *testing.T) {
	cases := map[string]string{
		"users":                 `"users"`,
		"_a1":                   `"_a1"`,
		"createdAt":             `"createdAt"`,
		strings.Repeat("a", 63): `"` + strings.Repeat("a", 63) + `"`,
	}
	for name, want := range cases {
		got, err := QuoteIdent(name)
		if err != nil || got != want {
			t.Errorf("QuoteIdent(%q) = %q, %v; want %q", name, got, err, want)
		}
	}
}

func TestQuoteIdentRejectsOtherNames(t *testing.T) {
	for _, name := range []string{"1a", "a b", "a-b", "a.b", "a'b", "a;b", "a--b", "a/*b", "a\\b", "éa", "aé"} {
		if got, err := QuoteIdent(name); err != nil || got != "\""+name+"\"" {
			t.Errorf("QuoteIdent(%q) = %q, %v", name, got, err)
		}
	}
	for _, name := range []string{"", "a\"b", "a\x00b", strings.Repeat("é", 32), strings.Repeat("a", 64)} {
		if _, err := QuoteIdent(name); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
}
