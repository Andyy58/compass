// Package repocheck enforces the repo's own rules as a test: the import table in ARCHITECTURE.md, where
// stdout and SQLite may be used, package-level state in graph and query, doc.go files, file size, and the
// docs map.
//
// Every failure says which rule was broken and how to fix it. It has no runtime code.
package repocheck
