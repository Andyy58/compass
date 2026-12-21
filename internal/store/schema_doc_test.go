package store

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// schemaDocPath is the generated description of the schema: the tables and indexes exactly as schema.go creates
// them, so the docs cannot drift from the code (decisions.md, 2026-12-16).
var schemaDocPath = filepath.Join("..", "..", "docs", "generated", "schema.md")

// schemaDoc renders schema.go's constants as markdown.
func schemaDoc() string {
	return fmt.Sprintf(`# Index schema

Generated from [internal/store/schema.go](../../internal/store/schema.go) by `+"`make golden`"+`; do not edit.
A test fails when this file and schema.go disagree. What the tables mean is in
[docs/design.md](../design.md) § Step 5 and § The data.

Schema version: **%d**

## Tables

`+"```sql\n%s\n```"+`

## Indexes

Created after the rows are inserted.

`+"```sql\n%s\n```"+`
`, SchemaVersion, strings.TrimSpace(tables), strings.TrimSpace(indexes))
}

// TestSchemaDoc checks that docs/generated/schema.md matches schema.go, or rewrites it when UPDATE_GOLDEN=1.
func TestSchemaDoc(t *testing.T) {
	got := schemaDoc()
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(schemaDocPath, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(schemaDocPath)
	if err != nil {
		t.Fatalf("%v; run `make golden` to create it, then review it", err)
	}
	if string(want) != got {
		t.Errorf("docs/generated/schema.md does not match internal/store/schema.go: run `make golden` and " +
			"review the diff")
	}
}
