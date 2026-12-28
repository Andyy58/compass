// Package words splits text into the lowercase words that search documents are made of and that queries are
// matched by. extract uses it to build documents and query to prepare a search, so both split by one rule: a
// search for HandleLogin finds a document that says handle login.
//
// It is a leaf: it imports only the standard library and holds no state but fixed word lists.
//
// Working here:
//   - A change to Split changes every stored document: rebuild the indexes (the index goldens show it).
//   - Stopwords apply to queries only (decisions.md, 2026-12-16); documents keep every word, so the list can
//     change without re-indexing.
package words
