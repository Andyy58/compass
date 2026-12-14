package model

import "time"

// Package is one package of the module as indexed: where it is and how completely it loaded.
type Package struct {
	Path   string   // import path, e.g. "example.com/shop/auth"
	Name   string   // package name, e.g. "auth"
	Dir    string   // relative to the repo root, forward slashes; "." for the root package
	Status string   // ok, type_errors, parse_error or load_failed: how complete its facts are
	Errors []string // "<file:line:col>: <msg>", sorted; a message may span lines
}

// File is one Go file of the module as it was read, for M3 to tell which files changed and step 7 to mark stale
// results.
type File struct {
	Path  string // relative to the repo root, forward slashes
	Pkg   string // import path of the package it belongs to
	Hash  string // first 16 hex characters of the SHA-256 of its bytes; "" if they could not be read
	Size  int64  // bytes
	MTime int64  // modification time, Unix nanoseconds; 0 if unknown (the file changed while it was loaded)
}

// Index is everything one index run produced: what store writes and Dump prints.
type Index struct {
	Module     string         // module path from go.mod
	Root       string         // absolute repo root the paths are relative to
	IndexedAt  time.Time      // when the run finished
	Packages   []Package      // sorted by Path
	Files      []File         // sorted by Path
	Facts      []PackageFacts // one per package, in package order
	Implements []Implements   // global rows, sorted
}
