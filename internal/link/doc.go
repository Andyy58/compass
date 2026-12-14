// Package link runs the global pass after every package has been extracted: which types implement which
// interfaces, and which concrete methods an interface method can dispatch to (CHA).
//
// Its rows are global (owner_pkg is empty). It never produces per-package facts.
//
// Working here:
//   - Build every ID with extract.IDs, never by hand: step 6 joins dispatch rows to extract's iface_call uses
//     and symbol rows by ID string, so the two must agree exactly (TestEndsExist, TestIfaceCallsJoin).
//   - docs/design.md § Step 4 gives shop's 4 rows; the skips and their reasons are in decisions.md (2026-12-13).
package link
