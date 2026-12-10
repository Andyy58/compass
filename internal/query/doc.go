// Package query answers the tool questions (symbol, callers, callees, implementations, explore) from a
// Snapshot and returns data.
//
// It never formats text (that is render) and keeps no package-level state: every function takes the Snapshot
// it reads from.
package query
