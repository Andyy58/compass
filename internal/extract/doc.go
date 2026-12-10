// Package extract turns one loaded package into its facts: symbol rows, use rows and search documents
// (model.PackageFacts), each labelled with the package that produced it.
//
// It is pure: the result depends only on the package passed in. It never reads another package's results,
// never does I/O, and never imports storage, so M3 can rerun it on just the packages that changed. To refer to
// something in another package, build its ID string from the analyzer object.
//
// Working here:
//   - docs/design.md § Step 2 and § Step 3 give the exact rows testdata/shop must produce; they are the tests.
//   - Sort every slice returned; never build output by ranging over a map without sorting after.
//   - docs/references/gotchas.md § go/packages lists the lookup traps (Uses vs Selections, pointer receivers,
//     broken code).
package extract
