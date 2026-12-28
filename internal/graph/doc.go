// Package graph builds the Snapshot that queries run on: every symbol ID numbered densely, with its outgoing
// and incoming uses and its implements and dispatch rows as CSR arrays (one flat array per direction, plus
// offsets).
//
// A Snapshot is read-only once built. The package keeps no package-level state, so M4 can swap in a new
// Snapshot while queries are still running on the old one.
//
// Working here:
//   - Load streams rows from store.Reader and never asks for a whole table: the row list and the Snapshot must
//     not be in memory together (decisions.md, 2026-12-14). Columns no walk needs (signature, doc, body words)
//     stay in SQLite.
//   - Size matters at 10-50x x/tools (millions of uses): an Edge is 16 bytes, file paths are interned, name keys
//     share their ID's bytes, a node's package and name are read from its ID. Measure before adding a field to Node or Edge.
//   - Only uses a query reads are kept: calls, interface calls, and other uses whose target is a function or
//     method (value references). Keeping more is a memory decision; ask the owner.
//   - Every ID a kept edge or a parent names gets a node, with or without a symbol row (HasRow), so edges into packages that
//     failed to load survive.
package graph
