package introspect

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/chameleon-db/chameleondb/chameleon/internal/ffi"
)

var invalidChars = regexp.MustCompile(`[^a-zA-Z0-9_]+`)

func validName(s string) bool {
	switch s {
	case "", "entity", "via", "primary", "unique", "nullable", "default", "true", "false":
		return false
	}
	return !(s[0] >= '0' && s[0] <= '9') && !invalidChars.MatchString(s)
}

func derivedName(raw, fallback string) string {
	s := strings.Trim(invalidChars.ReplaceAllString(raw, "_"), "_")
	if s == "" {
		return fallback
	}
	if !validName(s) {
		return fallback + "_" + s
	}
	return s
}

type nameSet map[string]bool

func (used nameSet) reserve(base string) string {
	s := base
	for i := 2; used[s]; i++ {
		s = fmt.Sprintf("%s_%d", base, i)
	}
	used[s] = true
	return s
}

func toEntityName(table string) (string, error) {
	if _, err := ffi.QuoteIdent(table); err != nil {
		return "", fmt.Errorf("table name %q cannot be represented in the DSL", table)
	}
	var b strings.Builder
	for _, word := range strings.Split(derivedName(table, "Table"), "_") {
		if word != "" {
			b.WriteString(strings.ToUpper(word[:1]) + word[1:])
		}
	}
	return b.String(), nil
}

type names struct {
	entity   string
	override bool
	fields   map[string]string
	used     nameSet
}

func inferNames(tables []TableInfo) (map[string]names, error) {
	result := map[string]names{}
	entities := nameSet{}
	for _, t := range tables {
		base, err := toEntityName(t.Name)
		if err != nil {
			return nil, err
		}
		entity := entities.reserve(base)
		physical, err := ffi.ExactTable(entity)
		if err != nil {
			return nil, err
		}
		n := names{entity, physical != t.Name, map[string]string{}, nameSet{}}
		// Reserve verbatim identifiers first so a derived alias never displaces one.
		for _, c := range t.Columns {
			if _, err := ffi.QuoteIdent(c.Name); err != nil {
				return nil, fmt.Errorf("column name %q in %q cannot be represented in the DSL", c.Name, t.Name)
			}
			if validName(c.Name) {
				n.fields[c.Name] = n.used.reserve(c.Name)
			}
		}
		for _, c := range t.Columns {
			if n.fields[c.Name] == "" {
				n.fields[c.Name] = n.used.reserve(derivedName(c.Name, "field"))
			}
		}
		result[t.Name] = n
	}
	return result, nil
}

func (n names) key(columns []string) (string, error) {
	fields := make([]string, len(columns))
	for i, c := range columns {
		if n.fields[c] == "" {
			return "", fmt.Errorf("unknown column %q on %s", c, n.entity)
		}
		fields[i] = n.fields[c]
	}
	return "(" + strings.Join(fields, ", ") + ")", nil
}

func (n names) relationName(fk ForeignKeyInfo) string {
	if len(fk.Columns) == 1 {
		base := strings.TrimSuffix(fk.Columns[0], "_id")
		if validName(base) && !n.used[base] {
			return n.used.reserve(base)
		}
	}
	return n.used.reserve(derivedName(fk.ReferencedTable+"_by_"+strings.Join(fk.Columns, "_"), "relation"))
}

var escapes = strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\n", "\\n", "\r", "\\r", "\t", "\\t")

func quoted(s string) string { return "\"" + escapes.Replace(s) + "\"" }
