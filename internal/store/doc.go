// Package store owns the SQLite index: the schema, writing a full index (temp file, then an atomic
// rename), reading it back, and Dump, a deterministic text form used by golden and differential tests.
//
// It is the only package that imports database/sql or the SQLite driver. It never sees analyzer types.
//
// Working here:
//   - A schema change bumps the schema version constant (no migrations: a mismatch rebuilds) and needs a
//     docs/decisions.md entry. Ask the owner first.
//   - Writes go to a uniquely named temp file in one transaction, then an atomic rename. Never write index.db
//     in place.
//   - Dump stays deterministic: fixed table order, rows sorted. After an intended change to stored output, run
//     `make golden` and show the owner the golden diff.
package store
