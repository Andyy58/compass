// Package load wraps go/packages. It takes a repo folder and an explicit list of packages and returns them
// parsed and type-checked, each with a status (ok, type_errors, parse_error, load_failed) and its errors.
//
// Each Package also carries the exact bytes every syntax tree was parsed from (Sources, aligned with
// Pkg.Syntax), so extract can read declarations' text without I/O.
// Its Files record each Go file's hash, size and modification time, taken while the bytes are at hand, for the
// index's files table. A modification time is kept only if it is before the load began, which proves the bytes
// hashed are that version (for a file go/packages did not parse, compass stats it, then reads it); otherwise it is zero (unknown), which M3 must treat as changed, so an edit made
// during a load is reindexed rather than missed (decisions.md, 2026-12-14).
//
// It never extracts facts or touches storage. Taking an explicit package list lets M3 reload only the
// packages that changed.
package load
