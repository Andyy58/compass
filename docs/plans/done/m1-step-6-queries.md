# M1 step 6 — Structural queries

**Status: done 2026-12-15.**

## Goal

Answer the four structural questions from the terminal, reading the index that step 5 writes:

```
compass symbol MemStore.Get
compass callers MemStore.Get          → api#Server.HandleLogin  api/handler.go:23  via auth#Store.Get
compass callees Server.HandleLogin
compass implementations Store
```

The step's check (docs/design.md § Step 6): `compass callers MemStore.Get` → `api#Server.HandleLogin`
(handler.go:23, via interface `Store.Get`). The same query functions back the MCP tools in step 8.

## What gets built

| Where | What |
|---|---|
| `internal/store` | `OpenReader(path)`: one read transaction; refuses an index whose `schema_version` is not `SchemaVersion` ("run compass index"). It streams rows to callbacks in a fixed order (below) and never returns a whole table |
| `internal/graph` | `Load(path) (*Snapshot, error)`: builds the Snapshot from the reader's streams; CSR edge arrays, interned file paths, lookups by ID and by name |
| `internal/query` | `Resolve`, `Symbol`, `Callers`, `Callees`, `Implementations`: plain functions taking the Snapshot, returning result structs |
| `internal/render` | One text form per result type, for the terminal now and MCP in step 8 |
| `cmd/compass` | `compass symbol\|callers\|callees\|implementations [-repo dir] [-index path] [-depth n] [-calls-only] [-values] <name>` |

### Reading: streamed, never whole

`store` gives `graph` the rows one at a time, in the order the build needs, so the full row list and the
Snapshot never exist together:

1. `Meta`, `Packages` (for the `pkgname.Rest` tier), then `Files` (sorted by path): the file table; every edge refers to a file by its index there.
2. `Symbols` (sorted by ID): node *i* is the *i*-th symbol. Only what queries walk on is kept (below); signature
   and doc stay in SQLite and `Symbol` reads them for its one row.
3. `Uses` sorted by `from_id`, `to_id`, `file`, `line` (the `uses_from` index): edges arrive grouped by source
   node. Kept edges are appended in scan order, with a parallel array of source nodes (4 bytes an edge, dropped
   after the build); when every source has a row, the scan order is node order and the appended array becomes
   the outgoing CSR as it is, otherwise a counting sort regroups it into a new one. An ID with no symbol row
   gets a node numbered after the symbols, in scan order (deterministic). Incoming edges are filled from the
   outgoing array node by node. One scan of SQLite; no row list, only those temporary arrays.
4. `Implements` sorted by `rel`, `from_id`, `to_id`: rows are buffered as node pairs (8 bytes a row), then
   grouped by counting sort into CSR, both directions, for implements and for dispatch.

Callbacks (`func(model.Use) error`), not iterators: an error stops the scan and comes back from the read, with no
second value to check on every row. When step 7 stores body words, the Snapshot does not load them; `explore`
reads them from SQLite.

### The Snapshot

```
Snapshot
  Module, Root, IndexPath
  files    []string            interned paths; edges and nodes hold an int32 index
  nodes    []Node              0..n-1 have a symbol row (sorted by ID); rowless IDs after them
  byID     map[string]int32
  byQual   map[string][]int32  tier 4 key: the ID after '#'   (substrings of the IDs, no copies)
  byLast   map[string][]int32  tier 5 key: the last name
  out, in  CSR                 offsets []int32 (n+1), edges []Edge
  implOut, implIn, dispOut, dispIn   CSR of int32 node numbers

Node  { ID string; Kind model.Kind; HasRow bool; Parent, File int32; Start int32 }
      (the package is the ID up to '#'; the name is the ID's tail; Kind is one of the model constants)
Edge  { Other int32; File int32; Line int32; How uint8 }     16 bytes with padding
```

Edges kept: every `call` and `iface_call` use, and the `other` uses whose target is a func or method (value
references, see below). Other `other` uses (field reads, type mentions) are not loaded: no query in this step
reads them, and they are most of the rows.

Built once, read-only after (graph's doc.go), so M4 can swap a new one in while queries run on the old. IDs
become `int32` only inside the Snapshot; every result carries full `SymbolID`s.

### Names

A name the user types resolves in tiers, tried most specific first (1 → 5). The first tier with any match
decides: one match is the answer, several return the candidates (sorted by ID). It never falls through to a
vaguer tier to find a unique match.

| Tier | Matches | Example → ID |
|---|---|---|
| 1 | the full ID | `example.com/shop/auth#Store.Get` |
| 2 | ID without the module prefix | `auth#Store.Get` |
| 3 | `<package name>.<rest>` | `auth.Store.Get`, `db.DBStore.Get` |
| 4 | the part after `#` | `MemStore.Get`, `Server.HandleLogin` |
| 5 | the last name alone | `Get` → three candidates (`Store.Get`, `MemStore.Get`, `DBStore.Get`) |

Exact and case-sensitive (Go names are). Only nodes with a symbol row are named.

### The queries

| Query | Returns |
|---|---|
| `Symbol(X)` | X's row (signature and doc read from SQLite), its members (`parent = X`) and its source lines read from `Root/File` |
| `Callers(X, depth)` | incoming `call` uses of X; if X is an interface method, its incoming `iface_call` uses; if X is a concrete method an interface method dispatches to, that method's incoming `iface_call` uses, marked *via* it; and value references to X, or to such an interface method (`i.M` passed as a value may run X), marked *as value* (left out with `-calls-only`) |
| `Callees(X, depth)` | outgoing `call` uses; each outgoing `iface_call` gives the interface method and, from dispatch rows, the methods it may run; with `-values`, also the funcs and methods X references as values (an interface method value `i.M` carries its dispatch, like a call) |
| `Implementations(X)` | interface → the types implementing it; type → the interfaces it implements; interface method → the methods it dispatches to; concrete method → the interface methods that dispatch to it |

- **Value reference:** an `other` use whose target is a func or method, such as `mux.HandleFunc("/login",
  s.HandleLogin)`: `HandleLogin` runs, but not from a call in this code. Callers show them by default, since a
  caller list without them misses real entry points; callees leave them out by default, since most are
  arguments, not code X runs. Field reads and type mentions are in neither.
- One result per (symbol, via, as-value) triple, carrying every line of its uses from one predecessor (a
  function calling `Get` twice is one caller with two lines). At depth > 1, a result reached from two
  predecessors in one level keeps the first's path and lines (tech-debt.md).
- **Depth:** default 1, no maximum. The walk is breadth-first: every depth-1 result, then depth 2, and so on, to
  the depth asked. An interface call and its dispatch count as one level. A visited set stops cycles; each
  result at depth > 1 carries its path from X.
- **Cap:** 50 results per query, the closest first (breadth-first order makes them so). The walk finishes the
  level that reaches the cap and stops; what that level cut is counted (`… 12 more`), exact when no level
  remains. Otherwise the next level is probed up to its first new hit, which makes the count a lower bound
  (`… 13+ more`). Amended 2026-12-15 (owner): counting every level walked the whole reachable graph.
- Sorted: depth, then ID, then line.
- Callers and callees of something that is not a function or method (a type, var, field) return an error that
  says what it is and suggests `symbol` / `implementations`. Finding all references is not this step (design.md
  § M1 open decisions).

### Output (render)

IDs are shown without the module prefix. One line per result:

```
$ compass callers MemStore.Get
callers of auth#MemStore.Get (method, auth/store.go:13)
  api#Server.HandleLogin  api/handler.go:23  via auth#Store.Get

$ compass callees Server.HandleLogin
callees of api#Server.HandleLogin (method, api/handler.go:15)
  auth#Parse              api/handler.go:16
  auth#Token.Valid        api/handler.go:20
  auth#Store.Get          api/handler.go:23  interface call → auth#MemStore.Get, db#DBStore.Get

$ compass callers -depth 2 MemStore.Get
callers of auth#MemStore.Get (method, auth/store.go:13)
  api#Server.HandleLogin  api/handler.go:23  via auth#Store.Get
    cmd/server#main       cmd/server/main.go:12

$ compass callers Name.String          (kinds fixture)
callers of uses#Name.String (method, uses/uses.go:…)
  uses#Run                uses/uses.go:62  (as value)
```

(Exact text settles when built; the golden files show it. Token budgets are step 7/8.)

## Cost at scale

Design for repositories much larger than x/tools (decisions.md, 2026-12-14). x/tools today: 9,428 symbols,
57,579 uses. At 10–50× that is ~95k–470k symbols and ~0.6–2.9M uses.

**Measured on x/tools v0.52.0** (commit 3; Apple Silicon, warm cache, three runs agreeing):

| | x/tools | 10× (scaled) | 50× (scaled) |
|---|---|---|---|
| Kept edges (calls, interface calls, value references) | 11,068 of 57,579 uses | ~110k | ~550k |
| `graph.Load` (read + build) | ~70 ms | ~0.7 s | ~3.5 s |
| Snapshot retained after GC | 4.2 MB (~450 B a symbol, the name maps included) | ~42 MB | ~210 MB |
| Allocated during the build (garbage, mostly scanned strings) | 30 MB | ~300 MB | ~1.5 GB |
| `compass callers -depth 3` end to end | ~50 ms, 31 MB resident | | |
| Callers of the biggest hub (228 callers), any depth | 25–60 µs, 50 shown, "35+ more" | | |
| Callees of `packages.Load`, depth 1000 | ~30 µs, 50 shown, "7+ more" | | |

- The estimate counted every use as an edge; only 19% are kept, so edges are small and nodes plus the three name
  maps are most of the Snapshot. If memory at 50× matters, the name maps are the place to cut (they could be
  sorted arrays searched by prefix), not the edges.
- The build reads ~1M rows/s through the pure-Go driver, as assumed. Its garbage is short-lived: the whole
  CLI peaked at 31 MB resident on x/tools while 30 MB was allocated.
- Startup only: M3 and M4 update the Snapshot per package, not by reloading it. Queries stop after the level that
  reaches the cap, so even depth 1000 from a hub is microseconds.

## Decisions

1. **Streamed read, no whole `model.Index`.** `store` streams rows to callbacks and `graph` builds as they come,
   so peak memory is the Snapshot, not the Snapshot plus every row. Rejected: `store.Read` returning a
   `model.Index` (simplest; holds every row and every string at once, ~2× the Snapshot at build time).
2. **Every ID a kept edge or a parent names gets a node, row or not.** Uses may point at a symbol in a package
   that failed to load (rule 3). Those IDs get a node with `HasRow = false`, so edges stay intact and output shows
   them by ID. An `other` use whose target has no row is dropped with no node: its kind is unknown, so it cannot
   be shown to be a value reference.
3. **CSR from the start**: one flat edge array per direction with offsets, file paths interned (`int32`), edges
   16 bytes. Rejected: `[][]Edge` with a `string` file (a slice header per node and a string header per edge,
   ~2× the memory at scale).
4. **Name tiers** as above: most specific first, the first tier with a match decides, exact and case-sensitive.
   Rejected: fuzzy matching (more forgiving, more wrong answers; `explore` is the forgiving path).
5. **Callers include value references by default**, marked *as value*, `-calls-only` leaves them out; callees
   include them only with `-values`. Field reads and type mentions stay out of both; general references remain
   the open M1 decision.
6. **`render` gets its first code here**, plain text with module-relative IDs. The MCP tools in step 8 reuse it.
7. **No freshness check yet.** The CLI reads the index as it is. A missing index or another schema version is an
   error that says to run `compass index`. The `[stale]` mark is step 7; reloading on change is step 8.
8. **`Symbol` reads source from disk** by line range from `Root`, since source is not stored (design.md § The
   data). A file that is gone or shorter than the range gives the row with no source and a note, not an error.
9. **Depth has no maximum**; the cap of 50 results bounds the output, breadth-first order keeps the closest.

## Tests

| Test | Checks |
|---|---|
| `store`: reader | streams match `Dump` after `Write`, in the stated order; another schema version is refused; a callback error stops the scan and is returned |
| `graph`: build on shop | 20 nodes with rows; `HandleLogin`'s out-edges are its calls and value references; in-edges mirror out-edges; `MemStore.Get`'s dispatch-in is `Store.Get`; file indexes resolve to the right paths |
| `graph`: rowless IDs | a use to an ID with no row still gives an edge and a node with `HasRow = false` |
| `graph`: kept edges | field reads and type mentions are not loaded; a value reference to a method is |
| `query`: names | each tier on shop and kinds; `Get` gives candidates; a tier-4 tie is not resolved by tier 5 |
| `query`: the check | `Callers(MemStore.Get)` = `Server.HandleLogin`, line 23, via `Store.Get` |
| `query`: value references | on kinds, `Callers(Name.String)` has `Run` as value; not with calls-only; callees of `Run` show it only with values |
| `query`: callees, implementations, symbol | on shop, each against the expected rows; `Symbol` source equals the file's lines; a missing file gives a note |
| `query`: depth, cycles, cap | a cycle at a large depth ends; results come breadth-first and carry paths; the cap keeps the closest and counts the rest |
| `query`: not a function | callers of a type is an error naming `symbol` / `implementations` |
| `render`: goldens | the four outputs on shop, and value references on kinds (`testdata/*.queries.golden`) |

Tests in `query` and `render` index the fixture into a temp file with `indexer` (test files are outside the
import table).

## Commit structure

| # | Contents | Logic size | Check on its own | Why the cut is here |
|---|---|---|---|---|
| 0 | This plan; design.md § Step 6 updated per the decisions; decisions.md entries; the scale rule in AGENTS.md | docs only | `make check` | Settles shapes before code |
| 1 | `store` reader; `graph.Load`, the Snapshot and its CSR build; their tests | ~200 | store and graph tests | Data in memory, reviewed apart from query semantics |
| 2 | `query`: names, `Symbol`, `Callers`, `Callees`, `Implementations`, value references, depth, cap; tests incl. the check | ~200 | query tests | All the meaning in one diff, tested on data, before any text |
| 3 | `render` for the four results; the four `compass` subcommands; render goldens; x/tools timing and memory (read + build + query) replacing the estimates above; close-out | ~150 | the step check from the terminal | Output and wiring last, as in steps 2–5 |

## Not in this step

- `explore` and `[stale]` (step 7); MCP, reloading the Snapshot on change, token budgets (step 8).
- General references (field reads, type mentions) as a query; stub nodes for symbols outside the module.

## Log

- 2026-12-14: plan drafted.
- 2026-12-14: approved with changes (owner, relayed): streamed read, CSR with interned files, value references
  in callers, no depth maximum, cost section at 10–50× x/tools.
- 2026-12-15: commit 1 built (store reader, graph Snapshot); waiting for review.
- 2026-12-15: Codex review of commit 1 (correctness, scope, harness); fixes applied: rowless parents get
  nodes, a missing index says to run compass index, Node.Name dropped, simpler CSR grouping, docs match the
  build (temporary arrays, kept-edge nodes, per-use edges).
- 2026-12-15: commit 2 built (query: Resolve, Callers, Callees, Implementations, Symbol; store.ReadSymbol);
  waiting for review.
- 2026-12-15: owner (relayed): the walk stops after the level that reaches the cap, with Calls.MoreAtLeast for
  "N+ more"; the dropped second routes of a hit go to tech-debt.md as a step 9 eval check.
- 2026-12-15: commits 1 and 2 committed (a3a1324, fe5dde2). Codex review of commit 2; fixes: an interface
  method value carries its dispatch in callees, a shortened file shows no source, numbered init IDs resolve at
  tier 3, simpler seeds and walk (no frontier at the last level, no re-sorts), docs.
- 2026-12-15: commit 3 built: `render` (callers/callees as a tree by path, implementations, symbol), the four
  `compass` subcommands, render goldens (`testdata/{shop,kinds}.queries.golden`), x/tools measurements above.
  The step check passes from the terminal:
  `compass callers -repo testdata/shop MemStore.Get` → `api#Server.HandleLogin  api/handler.go:23  via
  auth#Store.Get`. Step done.
- 2026-12-15: commits 1–3 came out at about twice their planned logic size (~435, ~390, ~270 lines against
  ~200, ~200, ~150): the streamed reader with the CSR build, and the walk with its cap and probe, ran over the
  estimate; nothing was found to take out.
- 2026-12-15: pre-PR review (Codex Astra and Opus; Gemini pending). Fixes: under an interface call, a deeper
  callee names the implementation it was reached through; query commands no longer swallow Ctrl+C; the capped
  result keeps only its 50 hits; `Node.Pkg` and the test helper's extra symbols removed; docs (kept edges, the
  output decision, `implementations` by kind, Reader's long read transaction, render's contract).
- 2026-12-15: Gemini 4 Neon review (via `agy`). Fixes: callees of an interface method is an error pointing to
  implementations (it was an empty answer); two uses on one line are one site; the tiers test now has
  vaguer-tier rivals; `Node.End` dropped (unread; 8 bytes a node); the query functions state their full-ID
  precondition; design.md's tool table completed; this plan's status set to done.
