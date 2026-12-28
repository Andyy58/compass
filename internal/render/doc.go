// Package render turns query results into text for an agent. The structural queries print as aligned lines,
// callers and callees as a tree; grouping, ranking and token budgets arrive with explore and MCP (steps 7–8).
//
// It decides how results look, never which results are relevant. It imports query only for the result types.
//
// Working here:
//   - IDs are shown without the module path (short); one outside the module stays whole.
//   - Callers and callees print as a tree: a deeper hit goes under the hit its Path runs through (tree). Hits
//     arrive breadth-first, so the tree is rebuilt here, never by re-walking.
//   - Token budgets are not here yet (steps 7 and 8); the query cap of 50 bounds the output for now.
//   - The goldens (testdata/*.queries.golden) are this package's tests: after an intended change to the text,
//     run `make golden` and show the owner the diff.
package render
