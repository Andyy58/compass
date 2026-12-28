// Package model holds the plain data types shared by every other package: symbol IDs, symbols, uses,
// implements rows, search documents (SearchDoc), the per-package fact bundle (PackageFacts), and the packages, files and whole Index that
// store writes.
//
// It holds data only, no logic, and never imports go/types or go/ast: IDs are full-path strings, so nothing
// here depends on a particular load of the analyzer.
package model
