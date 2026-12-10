// Package render turns query results into text for an agent: grouped by file, best first, cut to a token
// budget.
//
// It decides how results look, never which results are relevant. It imports query only for the result types.
package render
