// Package query answers the tool questions (symbol, callers, callees, implementations, explore) from a
// Snapshot and returns data.
//
// It never formats text (that is render) and keeps no package-level state: every function takes the Snapshot
// it reads from.
//
// Working here:
//   - Names resolve in five exact tiers, most specific first; the first tier with any match decides
//     (Resolve's doc). Never fall through to a vaguer tier to make a name unique.
//   - Callers and callees walk breadth-first with a visited set; an interface call and its dispatch are one
//     level. Depth has no maximum: MaxResults bounds the output and keeps the closest hits (decisions.md,
//     2026-12-14). The walk stops after the level that reaches the cap and probes the next for one hit
//     (Calls.MoreAtLeast): it costs every level up to and including that one, which may be thousands of hits
//     to return 50, plus the probe, never the whole reachable graph past it.
//   - Results carry full IDs, never Snapshot node numbers: those mean nothing outside one Snapshot.
//   - Columns the Snapshot leaves in SQLite (signature, doc) are read through store for Symbol and Explore.
//   - Read declarations and file facts through the same store.Reader. Close it before reading source.
//   - Check each file once per query. Stale hits keep indexed metadata and omit source.
package query
