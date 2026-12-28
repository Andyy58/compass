// Package store owns the SQLite index: the schema, writing it in place (WAL, one transaction per write), reading
// it back, keyword search over the search documents (Search, one ranked FTS5 query), and Dump, a deterministic
// text form used by golden and differential tests.
//
// It is the only package that imports database/sql or the SQLite driver. It never sees analyzer types.
//
// Working here:
//   - A schema change bumps the schema version constant (no migrations: a mismatch rebuilds) and needs a
//     docs/decisions.md entry. Ask the owner first. Then run `make golden`: docs/generated/schema.md is
//     generated from schema.go, and a test fails until it matches.
//   - Every write is one transaction on index.db itself, so readers see old or new and a failure rolls back.
//     Never delete or rename the file, even on a schema change (drop the tables instead): readers may hold it
//     open, and its -wal and -shm files are found by name (decisions.md, 2026-12-14).
//   - replacePackage is the per-package update M3 uses; a full write drops and recreates the tables and builds
//     the indexes last, about twice as fast on a large repo. Write refuses a SQLite file that is not an index.
//   - Each search document belongs to one symbol: its rowid is that symbol's num, which never leaves store.
//     Fields and interface methods have none. Every write path that inserts or deletes symbols does the same to
//     their documents, and deletes the documents first (their rowids are found through the symbols). A document left without its symbol shows in
//     Dump as a "#<rowid>" line, and the store tests check there is none.
//   - Read through openReadOnly, inside one short read transaction per query: a long one stalls checkpoints.
//     Reader holds one for a whole Snapshot build, so it streams rows to callbacks and is closed right after.
//     Open every database through fileURI: the driver drops SQLite's URI parameters from a plain name and cuts
//     it at '?'.
//   - Dump stays deterministic: fixed table order, rows sorted. After an intended change to stored output, run
//     `make golden` and show the owner the golden diff.
package store
