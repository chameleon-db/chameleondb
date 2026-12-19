package introspect

import (
	"cmp"
	"slices"
	"strings"
)

// Catalog is the observed part of chm2. Logical names exist only in declarations.
type Catalog struct {
	Format      string        `json:"format"`
	Storage     Storage       `json:"storage"`
	Unsupported []Unsupported `json:"unsupported"`
}

type Storage struct {
	Tables []StoredTable `json:"tables"`
}

type StoredTable struct {
	Name        string           `json:"name"`
	Columns     []StoredColumn   `json:"columns"`
	PrimaryKey  []string         `json:"primary_key"`
	Unique      [][]string       `json:"unique"`
	ForeignKeys []ForeignKeyInfo `json:"foreign_keys"`
}

type StoredColumn struct {
	Name     string   `json:"name"`
	Type     string   `json:"type"`
	Nullable bool     `json:"nullable"`
	Default  *Default `json:"default"`
}

func canonicalType(sql string) string {
	if inner, ok := strings.CutSuffix(sql, "[]"); ok {
		if base := canonicalType(inner); base != "" {
			return "array<" + base + ">"
		}
		return ""
	}
	switch sql {
	case "integer":
		return "int32"
	case "smallint":
		return "int16"
	case "timestamp without time zone":
		return "local_datetime"
	case "time without time zone":
		return "time"
	case "bytea":
		return "bytes"
	case "character", "real", "json":
		return ""
	}
	m := mapColumn(sql)
	if !m.mapped || m.warning != "" {
		return ""
	}
	switch m.dslType {
	case "timestamp":
		return "instant"
	case "int":
		return "int64"
	case "float":
		return "float64"
	}
	return m.dslType
}

// Project sorts columns by physical name without changing their ordinal order
// in the reader or the order of columns inside a key.
func Project(tables []TableInfo) (Catalog, error) {
	doc := Catalog{Format: "chm2", Storage: Storage{Tables: []StoredTable{}}, Unsupported: []Unsupported{}}
	// An unsupported column cannot participate in an observed key. Index
	// exclusions by physical names so references work in either table order.
	excluded := make(map[string]map[string]bool)
	for _, t := range tables {
		table := StoredTable{Name: t.Name, Columns: []StoredColumn{}, PrimaryKey: []string{}, Unique: [][]string{}, ForeignKeys: []ForeignKeyInfo{}}
		doc.Unsupported = append(doc.Unsupported, t.Unsupported...)
		for _, c := range t.Columns {
			path := t.Name + "." + c.Name
			typ := canonicalType(c.Type)
			def := observedDefault(c, mapColumn(c.Type).dslType)
			if c.Generated || c.DefaultVal != nil && def == nil {
				detail := "Default expression has no canonical representation"
				if c.Generated {
					detail = "Identity or generated column"
				}
				doc.Unsupported = append(doc.Unsupported, Unsupported{"unsupported_default", detail, path})
			}
			if typ == "" {
				doc.Unsupported = append(doc.Unsupported, Unsupported{"unsupported_type", "PostgreSQL type " + c.Type, path})
				if excluded[t.Name] == nil {
					excluded[t.Name] = make(map[string]bool)
				}
				excluded[t.Name][c.Name] = true
				continue
			}
			table.Columns = append(table.Columns, StoredColumn{c.Name, typ, c.Nullable, def})
		}
		slices.SortFunc(table.Columns, func(a, b StoredColumn) int { return cmp.Compare(a.Name, b.Name) })
		doc.Storage.Tables = append(doc.Storage.Tables, table)
	}
	supported := func(name string, cols []string) bool {
		return !slices.ContainsFunc(cols, func(col string) bool { return excluded[name][col] })
	}
	for i, t := range tables {
		table := &doc.Storage.Tables[i]
		if supported(t.Name, t.PrimaryKey) {
			table.PrimaryKey = append(table.PrimaryKey, t.PrimaryKey...)
		}
		for _, key := range t.Unique {
			if supported(t.Name, key) {
				table.Unique = append(table.Unique, key)
			}
		}
		for _, fk := range t.ForeignKeys {
			if supported(t.Name, fk.Columns) && supported(fk.ReferencedTable, fk.ReferencedColumns) {
				table.ForeignKeys = append(table.ForeignKeys, fk)
			}
		}
	}
	slices.SortFunc(doc.Storage.Tables, func(a, b StoredTable) int { return cmp.Compare(a.Name, b.Name) })
	slices.SortFunc(doc.Unsupported, func(a, b Unsupported) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Construct, b.Construct))
	})
	return doc, nil
}
