package store

import (
	"database/sql"
	"fmt"
	"strings"
)

// dumpSections lists what Dump prints, in order: each table, its columns joined by " | ", and the order that
// makes the output deterministic. meta.root, meta.indexed_at and files.mtime are left out: they depend on the
// machine and the moment, not on the code indexed.
var dumpSections = []struct{ name, query string }{
	{"meta", `SELECT key, value FROM meta WHERE key NOT IN ('root', 'indexed_at') ORDER BY key`},
	{"packages", `SELECT path, name, dir, status, errors FROM packages ORDER BY path`},
	{"files", `SELECT path, pkg, hash, size FROM files ORDER BY path`},
	{"symbols", `SELECT id, kind, name, parent, pkg, file, start_line, end_line, signature, doc, hash
		FROM symbols ORDER BY id`},
	{"uses", `SELECT from_id, to_id, file, line, how, owner_pkg FROM uses
		ORDER BY from_id, file, line, to_id, how, owner_pkg`},
	{"implements", `SELECT rel, from_id, to_id FROM implements ORDER BY rel, from_id, to_id`},
}

// Dump returns the index at path as text: a header per table, then one line per row with its columns joined by
// " | " and newlines inside a value written as \n. The same code always dumps the same text, so golden tests and
// M3's differential test compare dumps. It opens the index read-only.
func Dump(path string) (string, error) {
	db, err := openReadOnly(path)
	if err != nil {
		return "", err
	}
	defer db.Close()
	var b strings.Builder
	for _, sec := range dumpSections {
		fmt.Fprintf(&b, "== %s\n", sec.name)
		if err := dumpRows(db, sec.query, &b); err != nil {
			return "", fmt.Errorf("store: dump %s: %w", sec.name, err)
		}
	}
	return b.String(), nil
}

// dumpRows writes one line per row of query.
func dumpRows(db *sql.DB, query string, b *strings.Builder) error {
	rows, err := db.Query(query)
	if err != nil {
		return err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return err
	}
	vals := make([]sql.NullString, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		parts := make([]string, len(vals))
		for i, v := range vals {
			parts[i] = strings.ReplaceAll(v.String, "\n", `\n`)
		}
		b.WriteString(strings.Join(parts, " | "))
		b.WriteByte('\n')
	}
	return rows.Err()
}
