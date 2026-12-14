// Package indexer runs the pipeline in order: load, extract each package, link, then write with store.
//
// It is the only package that knows the order of the steps. M3 replaces the full rebuild here with a partial
// update; the order and wiring change nowhere else (M3's stored method sets add work inside extract, link and
// store).
//
// Working here:
//   - The whole-index goldens (testdata/*.index.golden, of store.Dump) are this package's tests. A change to
//     what extract, link or store output changes them: run `make golden` and show the owner the golden diff.
package indexer
