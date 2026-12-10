// Package graph builds the Snapshot that queries run on: every symbol numbered densely, with lists of
// incoming and outgoing edges derived from the stored uses and dispatch rows.
//
// A Snapshot is read-only once built. The package keeps no package-level state, so M4 can swap in a new
// Snapshot while queries are still running on the old one.
package graph
