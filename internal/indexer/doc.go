// Package indexer runs the pipeline in order: load, extract each package, link, then write with store.
//
// It is the only package that knows the order of the steps. M3 replaces the full rebuild here with a partial
// update, and nothing outside this package changes.
package indexer
