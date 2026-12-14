// Package extract turns one loaded package into its facts: symbol rows, use rows and search documents
// (model.PackageFacts), each labelled with the package that produced it.
//
// It is pure: the result depends only on the package passed in and the set of the module's packages
// (load.Result.InModule), which decides whether a use is kept or counted as external. It never reads another
// package's results, never does I/O, and never imports storage, so M3 can rerun it on just the packages that
// changed; when packages are added to or removed from the module, the packages that use them must be rerun. To refer to
// something in another package, build its ID string from the analyzer object.
//
// Working here:
//   - docs/design.md § Step 2 and § Step 3 give the exact rows testdata/shop must produce; they are the tests.
//   - Sort every slice returned; never build output by ranging over a map without sorting after.
//   - IDs (ids.go) is also link's ID builder: a change to how an object becomes an ID changes link's rows too.
//     Run link's tests (TestEndsExist, TestIfaceCallsJoin) and the index goldens as well as extract's.
//   - docs/references/gotchas.md § go/packages lists the lookup traps (Uses vs Selections, pointer receivers,
//     broken code).
package extract
