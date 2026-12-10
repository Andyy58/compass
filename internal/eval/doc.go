// Package eval measures explore against real bug fixes (Tier 1): it prepares a checkout at each task's base
// commit, indexes it, runs explore on the issue text, turns the fix's diff into gold symbols and files, and
// scores recall@k and MRR.
//
// It scores query results as data and never depends on render.
//
// Working here:
//   - Every run record carries a config hash of everything that changes results (weights, tokenizer, budgets,
//     code version), so numbers from different runs can be compared.
//   - Clones, worktrees and runs live under ~/Library/Caches/compass/eval/, never in this repo. Task lists are
//     checked in under this package's tasks/ folder.
package eval
