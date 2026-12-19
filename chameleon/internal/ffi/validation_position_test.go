package ffi

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidationPosition(t *testing.T) {
	raw, err := ValidateSchemaRaw("entity Product {\n    id: int primary,\n    other: int @column(\"id\"),\n}")
	var result struct {
		Errors []struct {
			Message, Snippet string
			Line, Column     int
		}
	}
	if err == nil || json.Unmarshal([]byte(raw), &result) != nil || len(result.Errors) != 1 {
		t.Fatalf("unexpected validation result %s, %v", raw, err)
	}
	issue := result.Errors[0]
	if issue.Line != 3 || issue.Column != 5 || !strings.Contains(issue.Snippet, "other:") || !strings.Contains(issue.Message, "Product.id") || !strings.Contains(issue.Message, "Product.other") {
		t.Fatal(raw)
	}
}
