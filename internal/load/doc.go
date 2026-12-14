// Package load wraps go/packages. It takes a repo folder and an explicit list of packages and returns them
// parsed and type-checked, each with a status (ok, type_errors, parse_error, load_failed) and its errors.
//
// Each Package also carries the exact bytes every syntax tree was parsed from (Sources, aligned with
// Pkg.Syntax), so extract can read declarations' text without I/O.
// Its Files record each Go file's hash, size and modification time, taken while the bytes are at hand, for the
// index's files table.
//
// It never extracts facts or touches storage. Taking an explicit package list lets M3 reload only the
// packages that changed.
package load
