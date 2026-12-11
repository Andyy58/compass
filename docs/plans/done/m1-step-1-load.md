# M1 step 1 — Load

**Status: done 2026-12-10.** Approved with all four decisions as recommended; Decisions 5–8 were added during the build.

## Goal

`compass index <dir>` hands the repo to `go/packages`, gets every package back parsed and type-checked, and
reports each one's path, files and status. Nothing is extracted or stored yet. This is the input every later
step reads.

Check (from docs/design.md § Step 1): on `testdata/shop`, it lists 4 packages, `auth`, `db`, `api` and
`cmd/server`, all `ok`.

Also in this step: confirm that `modernc.org/sqlite` has FTS5, before anything is designed on top of it.

## What gets built

| Where | What |
|---|---|
| `internal/load` | `Load(ctx, dir, patterns)`: calls `packages.Load`, classifies each package's status, returns plain results plus the loaded package for later steps |
| `internal/indexer` | `Index(ctx, opts)`: for now just calls `load`. Steps 2–5 add to it |
| `cmd/compass` | `index` subcommand: flags, calls `indexer`, prints the result |
| `internal/store` | one test proving FTS5 and `bm25()` work in the driver (adds the `modernc.org/sqlite` dependency) |
| `testdata/broken` | a second fixture module with one package per kind of breakage |

### `load`'s result

```go
type Result struct {
	Module   string    // "example.com/shop", from go.mod
	Root     string    // absolute repo root
	Packages []Package // sorted by Path
}

type Package struct {
	Path   string   // "example.com/shop/auth"
	Name   string   // "auth"
	Dir    string   // "auth", relative to Root, forward slashes ("." for the root package)
	Files  []string // "auth/store.go", "auth/token.go": relative, sorted
	Status Status   // ok | type_errors | parse_error | load_failed
	Errors []string // "auth/token.go:12:5: undefined: Prase", relative paths, sorted

	Pkg *packages.Package // the analyzer's output, for steps 2–4; never stored, never leaves extract/link
}
```

### How `Load` works

1. Check that `dir` holds a `go.mod`; if not, return an error saying so (see decision 1).
2. Call `packages.Load` with:
   - `Dir: dir`, `Tests: false`, `Context: ctx`
   - Mode: `NeedName | NeedFiles | NeedCompiledGoFiles | NeedImports | NeedModule | NeedTypes | NeedSyntax | NeedTypesInfo`.
     No `NeedDeps`: dependencies come in as compiled type summaries, not source. Our own packages are all
     roots (`./...`), so they are all type-checked from source.
3. A bad pattern makes `Load` itself fail; return that error. Errors inside a package don't: they are in
   `pkg.Errors`, tagged with a kind.
4. Status per package. It says how complete the package's facts will be, not where an error came from.
   Checked in order (revised 2026-12-10, see Decisions 5–6):

   | Condition | Status |
   |---|---|
   | no syntax trees, and a `ListError` (or `UnknownError`) | `load_failed` |
   | any `ParseError` | `parse_error` |
   | any `TypeError` | `type_errors` |
   | otherwise | `ok` |

   A `ListError` on a package that does have syntax trees doesn't change its status. Without `NeedDeps`, the
   `go` command compiles each package to produce type summaries, and the compiler re-reports our own parse
   and type errors as unpositioned `ListError`s that begin `# <pkgpath>`. A missing import puts its
   "not found" error on the placeholder for the imported package; the importing package itself gets only a
   type error ("could not import ...").
5. Errors are kept for display, except the compiler's block (an unpositioned `ListError` beginning
   `# <own pkgpath>`) when the package has parse or type errors of its own: ours are where every fact comes from,
   and the compiler's copy can differ in position and wording. With no errors of our own, the compiler's block
   stays, since it is the only clue (embed, cgo, linkname problems). Matching on message text is used for this
   display rule only, never for the status.
6. Keep only packages in our module (`pkg.Module.Path == Result.Module`), convert paths to relative, sort
   everything.

### Output of `compass index`

```
$ compass index testdata/shop
example.com/shop: 4 packages (4 ok) in 210ms

$ compass index -v testdata/broken
example.com/broken: 8 packages (3 ok, 4 type_errors, 1 parse_error) in 180ms
  badimport      type_errors  badimport/x.go
      badimport/x.go:5:8: could not import example.com/broken/nope (invalid package name: "")
  cyclea         type_errors  cyclea/a.go
      cyclea/a.go:4:8: could not import example.com/broken/cycleb (import cycle: [...])
      import cycle not allowed: import stack: [...]
  cycleb         ok           cycleb/b.go
  importsbroken  ok           importsbroken/i.go
  mixedpkg       type_errors  mixedpkg/a.go mixedpkg/b.go
      found packages mixedpkg (a.go) and other (b.go) in mixedpkg
      mixedpkg/b.go:2:1: package other; expected package mixedpkg
  ok             ok           ok/ok.go
  parseerr       parse_error  parseerr/p.go
      parseerr/p.go:6:11: expected ';', found 'EOF'
      parseerr/p.go:6:11: expected '}', found 'EOF'
  typeerr        type_errors  typeerr/t.go
      typeerr/t.go:6:9: undefined: Prase
```

The summary goes to stdout. `-v` adds one line per package (its directory, status and files) and its errors
indented under it. Timing is printed now so real repos give us a baseline. The exact error text comes from the
Go tools; the lines above only show the shape.

## Tests

| Test | Checks |
|---|---|
| `load`: shop | 4 packages, paths, names, dirs, sorted files, all `ok`, module `example.com/shop` |
| `load`: shop resolves across packages | In `api`, the `Parse` in `auth.Parse(raw)` resolves to an object from package `example.com/shop/auth`. That's the property steps 3–4 rely on, so it's tested here at the source. |
| `load`: broken | each package in `testdata/broken` gets the expected status; each non-`ok` package has at least one error, positioned ones naming its own file; no compiler block left in `typeerr` or `parseerr` |
| `load`: status function | the `load_failed` branch, on a hand-built package with no syntax trees and a list error (no real folder produces this on Go 1.26; see Decisions 7) |
| `load`: through a symlink | a repo reached through a symlink still gets relative paths |
| `load`: not a module | a folder with no `go.mod` returns the "not a module root" error |
| `store`: FTS5 | in-memory database: create an `fts5` table, insert 3 rows, `MATCH` with `OR`, order by `bm25()`, expected row first |
| `cmd/compass`: none | it only formats; covered by running it (below) |

`testdata/broken` (its own `go.mod`, `module example.com/broken`):

| Package | Breakage | Expected |
|---|---|---|
| `ok` | none | `ok` |
| `typeerr` | calls an undefined function (`Prase`); also has one correct function, `Good` | `type_errors` |
| `parseerr` | missing closing brace | `parse_error` |
| `badimport` | imports a package that doesn't exist | `type_errors` |
| `mixedpkg` | two files declaring different package names | `type_errors` (pins an accepted gap: trees exist, so facts exist) |
| `cyclea` / `cycleb` | import each other | `type_errors` / `ok`: `go list` reports the cycle on `cyclea` only (accepted gap) |
| `importsbroken` | imports `typeerr` and uses only `Good` | `ok` (guards against errors cascading to importers) |

## Done when

- `go run ./cmd/compass index -v testdata/shop` prints the 4 packages, all `ok`.
- `-v testdata/broken` shows the expected statuses from the fixture table.
- It runs on this repo and on `~/Documents/personal/cue` without errors; the timings are noted in the log
  below.
- `make check` passes.

## Decisions (approved 2026-12-10)

1. **Repo root must be a module root.** M1 requires `go.mod` in the folder given; no `go.work` workspaces, no
   pointing at a subfolder. Recommendation: yes. Workspaces can come later if a real repo needs them.
2. **Output shape: a summary line, with per-package detail behind `-v`.** Real repos have hundreds of packages,
   so listing all of them by default isn't useful past step 1. Recommendation: build it this way now, so the
   check runs with `-v` and nothing changes later.
3. **FTS5 test now, which adds `modernc.org/sqlite` to `go.mod` in this step.** If FTS5 is missing we switch
   drivers before `store` is designed. Recommendation: yes. A decisions.md entry already covers the dependency.
4. **List `GoFiles`, not `CompiledGoFiles`.** They differ only for cgo packages (generated files). We list the
   files a person wrote; step 2 pairs syntax trees with `CompiledGoFiles` internally. cgo is out of scope for
   M1. Recommendation: yes, with a tech-debt line about cgo.
5. **Status rule revised during commit 2** (approved 2026-12-10). "Worst error kind wins" was wrong: without
   `NeedDeps`, every parse and type error also arrives as a compiler `ListError`, and a missing import never puts
   a `ListError` on the importing package. Status now follows how complete the facts are (table above). The
   load mode stays: loading dependencies from source (`NeedDeps`) removed the duplicates but was about 3× slower
   warm (compass 86 ms vs 260 ms, cue 55 ms vs 175 ms), growing with dependencies, and it bypasses the build
   cache that M3 benefits from.
6. **`badimport` is `type_errors`, not `load_failed`**: it is listed and parsed fine. A real `load_failed` case
   case and a knock-on guard (`importsbroken`) were added to the fixture. Import cycles and mismatched package
   names may come out `ok`/`type_errors` instead of `load_failed`; accepted, in tech-debt.md.
7. **`load_failed` is a safety net no fixture reaches** (approved 2026-12-10). On Go 1.26 every package returned
   with an error still has syntax trees: fully build-ignored folders aren't returned at all, and mixed package
   names, cycles and missing imports all parse. Having trees means listing didn't fail at the part we depend on
   (finding the files), so the facts exist, which is what the status measures. Whole-repo failures (bad
   `go.mod`, unreachable dependency) make `packages.Load` itself return an error. The branch stays for mid-edit
   reloads in M3/M4 and other Go versions, tested by a unit test on the status function; `mixedpkg` is checked in
   as `type_errors`.
8. **The compiler's block is dropped whenever the package has its own parse or type errors**, not only when it
   is an exact duplicate: for `parseerr` the compiler reports a different position and wording for the same
   problem.

## Commit structure

Each commit is self-contained, about 100–200 lines of logic (tests and fixtures not counted), and left
uncommitted for the owner to review before the next one starts.

| # | Contents | Logic size | Check on its own | Why the cut is here |
|---|---|---|---|---|
| 0 | This plan, its decisions entry, the plan-format change in AGENTS.md, the cgo tech-debt line | docs only | `make check` (links, AGENTS.md size) | Settles what is built before any code |
| 1 | `modernc.org/sqlite` dependency + the FTS5 test in `store` | ~0 (one test, ~50 lines) | `go test ./internal/store/` | The riskiest assumption, checked first and alone: if FTS5 is missing we change drivers before anything depends on it. Touches nothing else |
| 2 | `testdata/broken` fixture + `load.Load` with status classification and the four `load` tests | ~150 | `go test ./internal/load/` | `load` is a library with no caller yet; its tests are the whole check. Fixture and code that reads it belong together |
| 3 | `indexer.Index` + the `compass index` command with `-v` output; run on shop, broken, this repo and `cue`, timings in the log | ~120 | the four runs, shown in the review | The first runnable command. Separate from 2 so the output format is reviewed on its own, against `load`'s already-reviewed result |

After commit 3: tick step 1 in `docs/plans/m1.md` and move this plan to `docs/plans/done/` (in commit 3).

## Not in this step

Extracting anything (steps 2–4), writing SQLite (step 5), where the index lives on disk, test files
(`Tests: false`), cgo, `go.work`.

## Log

- 2026-12-09: plan drafted.
- 2026-12-10: approved with all four decisions as recommended; commit structure added.
- 2026-12-10: commit 1 (FTS5) done. Commit 2 paused: go/packages reports errors differently from the plan's
  status table. Owner chose the revised rule (Decisions 5–6); plan updated.
- 2026-12-10: no fixture can reach `load_failed`, and the compiler's parse error isn't an exact duplicate.
  Owner chose a unit test plus `mixedpkg`, and the wider display rule (Decisions 7–8).
- 2026-12-10: commit 2 built. Review fixes: absolute repo paths inside error messages made relative (output
  must not depend on the machine); a package with no files gets its directory from its import path; a symlink
  test added. Checked that a symlinked repo root needs no special handling: the go command reports paths
  under the folder as given.
- 2026-12-10: commit 3 built: `indexer.Index` and `compass index [-v] [dir]` (exit 2 on usage errors, 1 on index
  errors; broken packages are not errors). Step check passed: `-v testdata/shop` lists the 4 packages, all `ok`;
  `testdata/broken` gives every expected status. Warm timings (built binary): `testdata/shop` 4 packages ~65 ms;
  this repo 13 packages ~85 ms; `cue` 3 packages ~53 ms (256 ms cold); `golang.org/x/tools` v0.52.0 216
  packages, 289 ms warm, 6.7 s cold (the go command compiles every package once for its type summaries, then
  reuses the build cache). `cue` is a 3-package module, so x/tools is the real baseline. Step done.
