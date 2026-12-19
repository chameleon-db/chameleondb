package introspect

import (
	"regexp"
	"strconv"
	"strings"
)

type Default struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

func (d Default) literal() string {
	switch d.Kind {
	case "string":
		return quoted(d.Value)
	case "function":
		return d.Value + "()"
	}
	return d.Value
}

// Only accept a complete deparsed literal and its built-in coercion.
// Expressions are never evaluated or copied into the generated schema.
var textLiteral = regexp.MustCompile(`^'((?:[^']|'')*)'(?:::(?:character varying|text|bpchar))?$`)
var numericLiteral = regexp.MustCompile(`^(?:'(-?[0-9]+(?:\.[0-9]+)?)'|(-?[0-9]+(?:\.[0-9]+)?))(?:::(?:integer|bigint|smallint|numeric|double precision|real))?$`)

func observedDefault(c ColumnInfo, typ string) *Default {
	if c.DefaultVal == nil || c.Generated {
		return nil
	}
	s := *c.DefaultVal
	switch typ {
	case "timestamp":
		if s == "now()" || s == "CURRENT_TIMESTAMP" {
			return &Default{"function", "now"}
		}
	case "uuid":
		if s == "gen_random_uuid()" {
			return &Default{"function", "uuid_v4"}
		}
	case "bool":
		if s == "false" || s == "true" {
			return &Default{"bool", s}
		}
	case "string":
		if parts := textLiteral.FindStringSubmatch(s); parts != nil {
			return &Default{"string", strings.ReplaceAll(parts[1], "''", "'")}
		}
	case "int", "decimal", "float":
		if parts := numericLiteral.FindStringSubmatch(s); parts != nil {
			v := parts[1] + parts[2]
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				return &Default{"number", strconv.FormatInt(n, 10)}
			}
			if typ != "int" && strings.Contains(v, ".") {
				if f, err := strconv.ParseFloat(v, 64); err == nil {
					normalized := strconv.FormatFloat(f, 'f', -1, 64)
					if f == 0 {
						normalized = "0"
					}
					if typ == "decimal" && strings.TrimRight(strings.TrimRight(v, "0"), ".") != normalized {
						return nil
					}
					return &Default{"number", normalized}
				}
			}
		}
	}
	return nil
}
