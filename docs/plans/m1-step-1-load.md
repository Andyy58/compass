# M1 step 1 — Load

**Status: approved 2026-12-10 (all four decisions as recommended). Building commit by commit.**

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
4. Status per package, worst first:

   | `pkg.Errors` contains | Status |
   |---|---|
   | a `ListError` (or `UnknownError`) | `load_failed` |
   | a `ParseError` | `parse_error` |
   | a `TypeError` | `type_errors` |
   | nothing | `ok` |

5. Keep only packages in our module (`pkg.Module.Path == Result.Module`), convert paths to relative, sort
   everything.

### Output of `compass index`

```
$ compass index testdata/shop
example.com/shop: 4 packages (4 ok) in 210ms

$ compass index -v testdata/broken
example.com/broken: 4 packages (1 ok, 1 type_errors, 1 parse_error, 1 load_failed) in 180ms
  badimport     load_failed  badimport/x.go
      badimport/x.go:3:8: package example.com/broken/nope is not in std (...)
  ok            ok           ok/ok.go
  parseerr      parse_error  parseerr/p.go
      parseerr/p.go:5:1: expected '}', found 'EOF'
  typeerr       type_errors  typeerr/t.go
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
| `load`: broken | each package in `testdata/broken` gets the expected status and at least one error naming the right file |
| `load`: not a module | a folder with no `go.mod` returns the "not a module root" error |
| `store`: FTS5 | in-memory database: create an `fts5` table, insert 3 rows, `MATCH` with `OR`, order by `bm25()`, expected row first |
| `cmd/compass`: none | it only formats; covered by running it (below) |

`testdata/broken` (its own `go.mod`, `module example.com/broken`):

| Package | Breakage |
|---|---|
| `ok` | none |
| `typeerr` | calls an undefined function (`Prase`) |
| `parseerr` | missing closing brace |
| `badimport` | imports a package that doesn't exist |

## Done when

- `go run ./cmd/compass index -v testdata/shop` prints the 4 packages, all `ok`.
- `-v testdata/broken` shows the 4 statuses.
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
