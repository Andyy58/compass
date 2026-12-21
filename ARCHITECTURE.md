# Architecture

How the code is laid out and the rules that keep it that way. What the system does and why is in
[docs/design.md](docs/design.md); this file is about where code goes. The rules marked *enforced* are checked by
`make check` (see [internal/repocheck](internal/repocheck)).

## Pipeline

```
compass index   load ──► extract (per package) ──► link (global) ──► store.Write
compass serve   store ──► graph.Snapshot ──► query ──► render ──► mcpserver (stdio)
compass eval    indexer + query, scored on data (never on rendered text)
```

## Packages

| Package | Owns | Never |
|---|---|---|
| `internal/model` | Plain data types shared by everything: `SymbolID`, `Symbol`, `Use`, `SearchDoc`, `PackageFacts`, kinds | logic; any `go/*` analyzer type |
| `internal/words` | Splitting text into search words (`Split`) and a search text into query words (`Query`), so documents and queries split by one rule | state beyond fixed word lists |
| `internal/load` | Wraps `go/packages`: a folder and package list in, loaded packages with a status out | extraction, storage |
| `internal/extract` | One loaded package and the module's package set in, its `PackageFacts` out. Pure: same input, same output | reading other packages' results; I/O |
| `internal/link` | The global pass: implements and dispatch rows across all packages | per-package facts |
| `internal/store` | SQLite: schema, writes in place (WAL, one transaction), streamed reads (`Reader`), keyword search (`Search`), `Dump` | analyzer types |
| `internal/indexer` | The order of the pipeline steps. The only package that knows it | query logic |
| `internal/graph` | The `Snapshot`, built from streamed rows: symbols numbered densely, uses, implements and dispatch as CSR arrays both ways | package-level state |
| `internal/query` | `symbol`, `callers`, `callees`, `implementations`, `explore`. Returns data | formatting text; package-level state |
| `internal/render` | Query results → text for an agent, within a token budget | deciding what is relevant |
| `internal/mcpserver` | Registers query + render as MCP tools over stdio | logic of its own |
| `internal/eval` | Tasks, gold labels, metrics, run records | rendering |
| `internal/repocheck` | The repo's own rules, run as a test | anything at runtime |
| `cmd/compass` | Subcommands and flags; wires the packages together | logic of its own |

## Layers

Which package may import which (*enforced*). This block is read by the check, so changing a rule means changing
this table. `*` means any package of ours. Standard library and third-party imports are not listed here; the few
rules about them are under [Other enforced rules](#other-enforced-rules).

```imports
model       →
words       →
load        → model
extract     → model, load, words
link        → model, load, extract
store       → model
indexer     → model, load, extract, link, store
graph       → model, store
query       → model, graph, store, words
render      → model, query
mcpserver   → model, graph, indexer, query, render
eval        → model, graph, indexer, query, store
repocheck   →
cmd/compass → *
```

Why the shape matters:

- `extract` sees only `model`, `load` and `words`, so it can run on one package with no database. M3 re-runs it on the
  packages that changed.
- `indexer` is the only package that knows the step order. M3 replaces its full rebuild with a partial update;
  the pipeline's order and wiring change nowhere else. M3's stored method sets (decisions.md, 2026-12-11) are new
  work in `extract`, `link` and `store`, not a change of order.
- `query` returns data and `render` turns data into text. `render` imports `query` only for the result types.
  `mcpserver` uses both; `eval` uses only `query`, so scores never depend on formatting.

## Design rules

These keep M3 (incremental) and M4 (live snapshot swap) possible. See [docs/design.md](docs/design.md) § Design rules.

1. **IDs are full-path strings** (`example.com/shop/auth#Token.Valid`). Analyzer objects never leave `extract`
   and `link`; `model` cannot import `go/types` (*enforced*).
2. **Each package's facts come from that package alone** and carry it (`symbols.pkg`, `uses.owner_pkg`). `implements` and
   `dispatches_to` rows are global: their table is always rewritten whole and has no `owner_pkg`.
3. **Rows connect by ID string, with no foreign keys.** A use may point at an ID with no symbol row. The one
   exception is inside `store`: a search document's rowid is its symbol's `num` (decisions.md, 2026-12-16).
4. **Output is deterministic.** Rows are sorted before writing, so indexing the same code twice gives the same
   `store.Dump` text (it leaves out the root, the time indexed, file modification times and `symbols.num`, and
   shows the search table as each document's stemmed tokens). Golden tests and M3's differential test depend on
   it.
5. **Queries take a `Snapshot` argument** and never read package-level state (*enforced* for `graph` and `query`).

## Other enforced rules

- Only `cmd/compass` and `internal/mcpserver` write to stdout. In `serve`, stdout is the MCP channel; one stray
  print breaks the protocol.
- Logging is `log/slog` to stderr. The `log` package is not used.
- `database/sql` and the SQLite driver are imported only by `store`.
- Every package has a `doc.go` with a package comment saying what it owns and what it never does.
- Every package appears in the tables above, and every package in the tables exists.
- Go files stay under 500 lines (tests and `testdata/` excepted). Split by responsibility.
- `gofmt`, `go vet` and `staticcheck` pass.

## Data on disk

- The index lives outside the repo it describes: `~/Library/Caches/compass/<hash of repo path>/index.db`,
  overridable with `--index`. This keeps it out of `git status` and out of M4's file watcher (which would
  otherwise see our own writes), and eval worktrees each get their own without copying.
- File paths in the index are relative to the repo root, with forward slashes.
- The tables and indexes are in `docs/generated/schema.md`, generated from `internal/store/schema.go` by
  `make golden` and checked by a test. `meta.schema_version` is one integer in `store`. A mismatch means the
  tables are dropped and rebuilt, in place and in one transaction; there are no migrations, because the index is
  a cache.
- `index.db` is updated in place in WAL mode, one transaction per write, and never deleted or renamed: readers may
  hold it open. `index.db-wal` and `index.db-shm` beside it are SQLite's.
- Eval data: `~/Library/Caches/compass/eval/` (`repos/`, `worktrees/`, `runs/`). Task lists are checked in under
  the `eval` package's `tasks/` folder.

## Process model (M1)

One `compass serve` per Claude Code session, read-only, plus the `reindex` tool. A reindex updates `index.db` in
one transaction; concurrent reindexes queue on SQLite's write lock (each waits up to 5 s) and the last to commit
wins. Before each query a server checks whether `index.db` changed and, if so, rebuilds its Snapshot. One shared daemon per repo is M4.

## Testing

| Layer | What | Where |
|---|---|---|
| Unit | Small pure functions: identifier splitting, query building, diff → gold labels | next to the code |
| Golden | Render a package's output as text and compare with a checked-in `.golden` file under `testdata/` (from step 5: the whole index via `store.Dump`); `make golden` (`UPDATE_GOLDEN=1`) rewrites them, and the diff is reviewed | `indexer` for the whole-index goldens (`testdata/*.index.golden`); otherwise the package that produces the output |
| Repo rules | Layers, stdout, doc.go, file size, docs links | `internal/repocheck` |
| Real repos | Index real Go repos; nothing panics, statuses look sane; later, compare with scip-go's output | `internal/eval` |

`go test -race ./...` always: extraction runs in parallel now, and M4 swaps snapshots under live queries.
Tests describe behaviour (what a package returns), not how it gets there.

`testdata/shop` is the running example from the design doc, with its own `go.mod`. The Go tool ignores folders
named `testdata`, so it does not interfere with this module.
