// Package link runs the global pass after every package has been extracted: which types implement which
// interfaces, and which concrete methods an interface method can dispatch to (CHA).
//
// Its rows are global (owner_pkg is empty). It never produces per-package facts.
package link
