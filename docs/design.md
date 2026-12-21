# compass — design

Status: draft. M1 is described in detail; M2–M5 are outlines to be expanded when we get there.

## Goal

`compass` indexes one Go repository into a small graph of facts (symbols, uses, implements) and serves it to coding agents (Claude Code) over MCP. Agents use it to find relevant code from a vague description (`explore`) and to follow structure that text search can't see: who calls what, including through interfaces.

v1 = "functionally like Cursor's indexing, and it works": indexes automatically, stays fresh within seconds of edits, survives broken code. v1 is built in milestones:

| Milestone | Adds |
|---|---|
| **M1** | End-to-end thin slice: full index, keyword search, structural tools, MCP server, Tier 1 eval |
| M2 | Better ranking: vector search, rank fusion, graph-walk ranking |
| M3 | Incremental indexing: re-index only what changed |
| M4 | Background daemon with live freshness |
| M5 | Agent-in-the-loop eval, polished tool output |

## Running example: `shop`

All examples use this repo (module `example.com/shop`). It is also the unit-test fixture.

```
shop/
├── go.mod                  module example.com/shop
├── auth/token.go           Token{UserID, Expires}, ErrMalformed, ErrNotFound, Parse, Token.Valid
├── auth/store.go           Store interface{Get}, MemStore{tokens}, MemStore.Get
├── db/store.go             DBStore{rows}, New, DBStore.Get
├── api/handler.go          Server{Store}, Server.HandleLogin
└── cmd/server/main.go      main
```

Key property: `MemStore` and `DBStore` implement `Store` without saying so, and `HandleLogin` calls `s.Store.Get(...)`. Grep can't connect `HandleLogin` to `DBStore.Get`; our index can.

---

# M1

## Big picture

```
your repo
   │
   ▼
[1] Go's analyzer (go/packages)   reads the code, works out what every name means
   │
   ▼
[2] our translator                turns that into simple facts (symbols, uses, implements)
   │
   ▼
[3] SQLite file                   stores the facts; full-text search
   │
   ▼
[4] our query functions           answer questions from the facts
   │
   ▼
[5] MCP server (Go SDK)           exposes those functions to Claude Code as tools
```

Commands: `compass index` (1→3), `compass serve` (3→5), `compass eval` (scores `explore`).

### Black boxes (use, don't reimplement)

| Black box | Give it | Get back |
|---|---|---|
| `go/packages` + `go/types` | a folder | per package: parsed files (a tree of nodes) + lookup tables that say what every name means |
| SQLite + FTS5 | rows; a text query | stored rows; matching rows ranked by BM25 |
| MCP Go SDK | a Go function + description | a tool Claude Code can call |

### Design rules (these keep M3 possible)

1. **IDs are full-path strings** (`example.com/shop/auth#Parse`), never in-memory analyzer objects. Objects are new on every load; strings are stable.
2. **Each package's facts come from that package alone and are labeled with it** (`symbols.pkg`, `uses.owner_pkg`). Exception: implements/dispatch facts are global.
3. **`explore` is built in stages**: prepare → find → combine → expand → finish → format. M1's combine and expand are pass-throughs.
4. **Edges may point at IDs that have no symbol row** (no foreign keys). Rows connect by matching ID strings; the one exception is inside the database, where a search document's rowid is its symbol's `num`.

## The data

### Symbols

A **symbol** is a named declaration that someone outside its function could point at. Our definition:

| Symbol ✓ | Not a symbol ✗ |
|---|---|
| top-level functions, types, vars, consts | local variables, local consts/types |
| methods | parameters and receivers |
| interface methods | anonymous functions |
| struct fields | imports, package names |

Locals are excluded because nothing outside their function can refer to them; their names still go into the enclosing function's search text.

**ID format:**

```
<import path>#<Name>                 example.com/shop/auth#Parse
<import path>#<Type>.<Method>        example.com/shop/auth#Token.Valid      (no *, pointer/value receivers share)
<import path>#<Interface>.<Method>   example.com/shop/auth#Store.Get
<import path>#<Type>.<Field>         example.com/shop/auth#Token.Expires    (can't clash: Go forbids same-named field + method)
```

`init` functions are the one exception to stable IDs: `<import path>#init@<file>`, then `#2`, `#3` for more in
the same file, so an `init`'s ID may change on an unrelated edit to its file. That is safe because nothing can
call or reference an `init`: no other package's rows hold its ID, and its own uses are rewritten with its
package. M3 must not assume every ID is stable across edits.

`shop` has **20 symbols**: 15 functions/methods/types/vars/interface methods + 5 fields (`Token.UserID`, `Token.Expires`, `MemStore.tokens`, `DBStore.rows`, `Server.Store`).

**Symbol row** (plain values only):

| Field | Example |
|---|---|
| id | `example.com/shop/auth#Token.Valid` |
| kind | func / method / struct / interface / type / iface_method / field / var / const (`type`: other named types and aliases) |
| name | `Valid` |
| parent | `example.com/shop/auth#Token` (fields, methods, interface methods) |
| pkg | `example.com/shop/auth` |
| file, start_line, end_line | `auth/token.go`, 36, 38 |
| signature | `func (t *Token) Valid(now int64) bool` |
| doc | comment directly above the declaration |
| hash | content hash of the declaration's source (M2 embedding cache, M3 change detection) |

Source text is not stored; output reads it from the file by line range.

### Uses

"Symbol A uses symbol B, here, in this way": in its body or initializer, or as a type named in its signature
or declaration. Written once as `from → to`, indexed both ways so one row answers both "what does A use" and "who uses B".

| from | to | file:line | how | owner_pkg |
|---|---|---|---|---|
| `api#Server.HandleLogin` | `auth#Parse` | handler.go:16 | call | api |
| `api#Server.HandleLogin` | `auth#Store.Get` | handler.go:23 | iface_call | api |
| `api#Server.HandleLogin` | `auth#ErrMalformed` | handler.go:21 | other | api |

`how` ∈ {`call`, `iface_call`, `other`}. Finer roles (read/write/type mention) are deferred.

### Implements / dispatch (global)

| Kind | Example |
|---|---|
| implements | `db#DBStore → auth#Store` |
| dispatches_to | `auth#Store.Get → db#DBStore.Get` |

### Search documents

Only units worth reading on their own get a search document: functions, methods, structs, interfaces, other named types, vars/consts. **Fields and interface methods get none**; their names, types and comments are folded into their parent's document. So each struct appears at most once in results, and a field match is a struct match.

| Column | Content | Starting weight |
|---|---|---|
| name_words | name incl. parent type, split (`HandleLogin` → `handle login`, `HTTPServer` → `http server`) | 5 |
| path_words | package path **minus module prefix** + file base name, split (`auth token`) | 1 |
| signature | declaration line, split | 2 |
| doc | comment directly above, split; for structs/interfaces also their fields'/methods' signatures (name + type) + comments | 3 |
| body_words | identifiers + string literals + comments inside the body, split (on punctuation, then case changes, the same for all three), lowercased, noise dropped (`err`, `nil`, single letters, digit-only words, `true`/`false`); repeats kept for now | 1 |

`body_words` for a var/const = its initializer (`errors.New("token not found")` → `errors new token not found`). Structs/interfaces have none. Body words are BM25-only (M2 vectors embed real source text).

Documents are built in `extract` with the package's other facts and stored in `symbols_fts`, an FTS5 table:

- **Contentless** (`content=''`, `contentless_delete=1`): it keeps the inverted index only, a third of the size of
  a table that also stores the text (1.9 MB against 6.1 MB on x/tools). Nothing is displayed from it; signature
  and doc come from `symbols`, source from disk.
- **Linked by number:** a document's rowid is `symbols.num`, an explicit `INTEGER PRIMARY KEY` (an implicit rowid
  may be renumbered by `VACUUM`).
- **Stemmed** (`porter unicode61`): `expired` finds `Expires`. It also merges generate / generic / general and
  misses expiry / expired. Stemming happens at index time, so changing it rebuilds the table.
- **Every word is kept**; stopwords are dropped from the query only, so the list can change without re-indexing.

Weights and stemming are starting points; the eval decides.

## The steps

Each step is runnable and has one check. Steps 2–3 run per package; Step 4 runs once after all packages; nothing touches the database until Step 5.

```
Step 1  load                           → packages (analyzer output, in memory)
for each package:
  Step 2  symbols                      → symbol rows
  Step 3  uses (+ body words)          → use rows, body words
Step 4  implements (global)            → implements + dispatch rows
Step 5  save                           → SQLite (in place, WAL, one transaction)
Step 6  structural queries             (read side)
Step 7  explore
Step 8  MCP server
Step 9  eval
```

### Step 1: Load

**Build:** `compass index <dir>` calls `packages.Load` on `./...` and prints each package's path, files and status.

**How it works:** one library call. Internally: `go list` finds packages and files → each file is parsed into a tree of nodes → each package is type-checked in dependency order. Per package you get:

- **the tree**: every declaration, statement, expression, name and string in each file is a node (box), nested inside its parents.
- **lookup tables** (`pkg.TypesInfo`), keyed by node:
  - `Defs`: name node where something is declared → the object declared
  - `Uses`: name node where something is used → the object it refers to (many nodes can point to one object)
  - `Selections`: an `x.Name` node where `x` is a value → which field/method, and the receiver's type (not used for `iface_call`: see Step 3)
- an **object** = the analyzer's record of one declaration: kind (Func, Var, Const, TypeName, PkgName, Builtin, Nil), name, package, type, and for methods the receiver type. Vars include fields, params and locals.

Config: `Tests: false` in M1. `load` takes an explicit package list (M3 reuses it). Broken packages are recorded with status `ok` / `type_errors` / `parse_error` / `load_failed` and their errors; everything that loaded is still indexed.

**Check:** on `shop`, prints 4 packages: `auth`, `db`, `api`, `cmd/server`.

### Step 2: Symbols

**Build:** for each package, produce its symbol rows.

**How it works:** loop over each file's **top-level declarations** only (never inside bodies, so locals never come up):

```
for each top-level declaration:
    import                → skip
    func / method         → one row
    type                  → one row; + one row per field (struct) or per method (interface)
    var / const block     → one row per name declared
```

Name, lines and doc are read off the declaration node (fields, vars and consts also take their end-of-line comment as doc, and a const's signature shows its value: decisions.md, 2026-12-11); the ID and signature use the `Defs` lookup (package path, receiver type). Method sets are not stored: Step 4 computes them in memory from the loaded packages, and M3 stores them (decisions.md, 2026-12-11).

**Check:** `shop` gives the 20 symbols above.

### Step 3: Uses (and body words)

**Build:** for each symbol with a body (functions, methods, var/const initializers), walk the body and record what it uses.
Also walk the types named in signatures, fields, interface methods and type declarations (receivers excluded),
recording them as `other` (decisions.md, 2026-12-13).

**How it works:**

```
for each name node in the body:
    look the node up in Uses          → object (what it refers to)
    care about it?
        kind is Func / package-level Var / field / Const / TypeName
        and its package is inside our module
    if yes:
        build its ID from the object (package + [receiver type] + name)
        decide how:
            node is the function part of a call and the object is a function or method → call
              and the method is declared in an interface → iface_call
            otherwise → other
        append use row: (symbol being walked) → (ID), file:line, how, owner_pkg
    add the node's name (split) to body words
also add string literals and comments inside the body to body words
```

Notes:
- The lookup is a table read; the analyzer already did the work during Step 1.
- Uses into other packages need nothing from those packages: the ID is built from the object.
- Uses of the standard library / dependencies (calls, types, vars) are dropped and counted.
- Anonymous functions are walked as part of their enclosing symbol.
- Broken code: a name with no lookup entry is skipped (no row).
- `iface_call` is read from the method object, not `Selections`: through an embedded interface field the
  receiver is a struct but the call still dispatches.

**Check:** `HandleLogin` produces exactly:

```
→ auth#Parse          handler.go:16  call
→ auth#Token.Valid    handler.go:20  call
→ auth#ErrMalformed   handler.go:21  other
→ api#Server.Store    handler.go:23  other
→ auth#Store.Get      handler.go:23  iface_call
→ auth#Token.UserID   handler.go:23  other
→ auth#Token.UserID   handler.go:27  other
```

### Step 4: Implements (global)

**Build:** a pass after all packages, connecting interface methods to the methods that can actually run.

**How it works:** nothing in Go code states "T implements I", and the analyzer keeps no such table, so we ask for each likely pair:

```
index: each module type's methods (from *T's method set), keyed by method Id → the types that have it
for each module interface I (skip if it requires no methods, is a constraint, or is generic):
    for each module type T (not an alias) listed under every one of I's method Ids:
        if types.Implements(T, I) or types.Implements(*T, I):
            row: T implements I
            for each method M that I requires:
                row: M dispatches_to the method T runs for it (skip if that is itself abstract)
```

M is the method object as calls resolve to it (declared on the embedded interface, if it came from one); a
promoted method's target is the embedded type's method. Rows are de-duplicated, and targets outside the module
are dropped and counted (decisions.md, 2026-12-13).

`types.Implements` computes the answer on request (a method-list comparison, not a table read). It needs full method sets: embedded interfaces, both `T` and `*T`, methods promoted from embedded types in other packages, and signatures resolved across packages. In M3 the plan is to store these method sets with comparable fingerprints (decisions.md, 2026-12-11), with `types.Implements` as the test oracle. The method-Id index keeps `types.Implements` to the types that have every method name an interface needs, as x/tools' CHA does. These rows are global: the `implements` table is always rewritten whole and has no `owner_pkg`.

**Check:** 2 implements rows (`MemStore`, `DBStore` → `Store`) and 2 dispatch rows (`Store.Get` → `MemStore.Get`, `DBStore.Get`).

### Step 5: Save

**Build:** write everything to one SQLite file. The exact tables and indexes are in [generated/schema.md](generated/schema.md), generated from `store/schema.go`.

| Table | One row per |
|---|---|
| `meta` | setting (schema version, module, root, indexed time) |
| `packages` | package (path, name, dir, status, errors) |
| `files` | file (path, pkg, hash, size, mtime) |
| `symbols` | symbol (`num`, an integer key used only inside the database, then the symbol row's fields) |
| `uses` | use (indexes on `from_id` and `to_id`) |
| `implements` | implements / dispatch fact (indexes on `from_id` and `to_id`) |
| `symbols_fts` | search document (FTS5, contentless; rowid = `symbols.num`); added in Step 7 |

**How it works:** open `index.db` in WAL mode → one transaction: drop the tables if it is an index (refuse a SQLite file that is not) → create them → insert everything → create the indexes → commit. Readers see the old index or the new one, never half; a failure rolls back. The file is never deleted or renamed, since readers may hold it open. Readers open it read-only and use one short read transaction per query; the two exceptions are `Dump` and the Snapshot build (`store.Reader`), which hold one for their whole run (~70 ms on x/tools, ~3.5 s at 50×) and so delay checkpoints that long. M3 updates only changed packages through the same code (`replacePackage`). See decisions.md, 2026-12-14. Driver: `modernc.org/sqlite` (pure Go). Edge columns are `from_id` / `to_id`.

**Check:** query by hand with `sqlite3`:

```sql
SELECT from_id, line, how FROM uses WHERE to_id = 'example.com/shop/auth#Parse';
-- example.com/shop/api#Server.HandleLogin | 16 | call
```

### Step 6: Structural queries (from the terminal)

**Build:** `compass symbol`, `compass callers`, `compass callees`, `compass implementations` as plain Go functions over a `Snapshot`.

**How it works:** at startup, `graph` streams the stored rows into a Snapshot, never holding every row at once: symbols numbered densely (sorted by ID; an ID a kept edge names still gets a node without a row), and for each one its outgoing and incoming uses as flat CSR arrays (one edge array per direction plus offsets; file paths interned as integers), plus implements and dispatch in both directions. Signatures, docs and body words stay in SQLite. Tools take the Snapshot as an argument and never read globals (M4 swaps it).

| Tool | Lookup |
|---|---|
| `symbol(X)` | X's row + its members (`parent = X`) + source from file |
| `callees(X)` | outgoing call / iface_call uses; iface_call also follows dispatch rows; value references only on request (an interface method value `i.M` follows dispatch rows too) |
| `callers(X)` | incoming call uses (and iface_call uses when X is an interface method); plus, if an interface method dispatches to X, that method's incoming iface_call uses; plus value references to X (a func or method passed as a value), or to such an interface method, marked, unless calls only are asked |
| `implementations(X)` | by X's kind: interface → the types implementing it; type → the interfaces it implements (implements rows); interface method → the methods it dispatches to; concrete method → the interface methods that dispatch to it (dispatch rows). Anything else is an error pointing to `symbol` |

Names: resolve in tiers, most specific first: full ID, ID without the module, `pkgname.Rest`, the part after `#` (`MemStore.Get`), the last name (`Get`). The first tier with any match decides; several matches there return the candidates. Exact and case-sensitive.

Depth: default 1, no maximum; the walk is breadth-first and stops after the level that reaches the result cap (50, with "… N more", or "… N+ more" when a deeper level is known to hold more), so the closest results are kept. An interface call + dispatch counts as **one** level. Track visited symbols (cycles). For depth > 1, show results as a tree under the result each was reached from. Callers or callees of something that is not a function or method is an error pointing to `symbol` / `implementations`.

**Check:** `compass callers MemStore.Get` → `api#Server.HandleLogin` (handler.go:23, via interface `Store.Get`).

### Step 7: Search (`explore`)

**Build:** `compass explore "<text>"`.

**How it works:**

```
1. prepare  split like identifiers, lowercase, drop stopwords and repeats, join with OR
            ("Login fails when the token is expired" → login OR fails OR token OR expired;
             "HandleLogin" → handle OR login). If every word is a stopword, all are used.
2. find     FTS5 MATCH, ORDER BY bm25(symbols_fts, <column weights>) ascending, then ID; top 20
3. combine  pass-through (M2: + vector results, RRF)
4. expand   pass-through (M2: personalized PageRank over the graph)
5. finish   mark stale results; read source from disk for the top few that are not stale
6. format   in rank order (not grouped by file) until the token budget (2,000 tokens, estimated as
            characters ÷ 4) is full: full source for the top few, one line of signature + doc for
            the rest, then "… N more" (just "…" if even the count cannot fit).
            Omit the heading if it would leave no room for the count.
```

**Freshness.** `symbol` and `explore` verify the exact bytes used for source against the indexed file hash.
For files that need no source, matching size and known modification time are enough. Otherwise the hash
decides, so a `touch` alone is harmless. A missing file, failed verification or hash mismatch marks the
result `[stale]`. It keeps its indexed signature and doc and omits source because the lines may have moved.

**Check:** `explore "expired token"` ranks `Token.Valid` first.

### Step 8: MCP server

**Build:** `compass serve --repo <dir>`, registering `explore`, `symbol`, `callers`, `callees`, `implementations`, `reindex` with the MCP Go SDK over stdio.

**How it works:** Claude Code starts `compass serve` as a subprocess; the SDK handles the protocol. Logs go to stderr only (stdout is the protocol channel). `reindex` runs Steps 1–5 and swaps the Snapshot.

**Check:** in Claude Code, ask about a repo and watch it call `explore` / `callers`.

### Step 9: Eval (Tier 1)

**Build:** `compass eval`.

**How it works:** tasks = Go issues from SWE-bench Multilingual / Multi-SWE-bench (repo, base commit, issue text, gold patch).

```
for each task:
    worktree at base commit (one shared clone per project); go mod download
    compass index
    explore(issue text) → ranked symbols
    gold labels: diff hunks → changed lines at base commit → enclosing declarations
                 (skip _test.go; insert-only hunks → surrounding declaration;
                  functions the patch adds → file level only)
    score: recall@1/5/10, MRR, at function and file level
write per-task rows + averages + config hash
```

**Check:** a first set of numbers: M2's baseline.

## M1 open decisions

- Index test files in v1? (M1: `Tests: false`; the schema has no `is_test` yet, so including tests means a schema
  bump.)
- "Find references" as a 7th tool or an option on `symbol`?
- Store method sets (`method_sets` table) so Step 4 can rerun from the database. Direction settled (decisions.md, 2026-12-11): storing them is where this ends up; Step 4 uses `types.Implements` on loaded packages in M1. The summaries-only reload was measured in step 4 and is barely faster than a full load and misses cross-package matches, so M3 stores method sets (gopls-style fingerprints and bit masks), tested against `types.Implements`.
- Hub interfaces: skip empty interfaces (decided); stdlib interfaces like `fmt.Stringer` don't count in M1
  (decided 2026-12-13: only module interfaces).
- External callees: drop and count (M1) vs stub nodes later.
- Token budgets and the output of the MCP tools. The terminal form is settled for the structural queries
  (decisions.md, 2026-12-14, step 6) and for `explore` (2026-12-16, step 7; see `testdata/shop.queries.golden`).
- Symbol ID edge cases: generics (`Origin()`), multiple `init` per package.

---

# M2–M5 (outlines, to expand)

## M2: Ranking

- Embed each symbol's real source text (signature + doc + body); cache embeddings by content hash.
- Vector search as a second "find" list; merge with BM25 via RRF in "combine".
- Personalized PageRank (seeded by the merged results, α≈0.2, ~30 iterations) over the use/dispatch graph in "expand"; use counts as edge weights.
- Compare in Tier 1: BM25 vs vectors vs RRF vs RRF + PageRank.
- Possible extra signal: files that change together in git history.
- Open: embedding model (local vs API), expansion direction, hub interface handling.

## M3: Incremental indexing

- Detect changed files by hash; map to packages.
- Invalidation: a package's symbols depend on its own files; its uses also depend on imported packages' exported API. **Early cutoff:** if a package's exported-API hash is unchanged (body-only edit), importers aren't redone.
- Rerun Steps 2–3 for affected packages only; in one transaction delete the package's rows (`symbols.pkg = X`, `uses.owner_pkg = X`) and insert new ones; rerun Step 4 if method sets changed; re-embed only changed symbols.
- Changed packages' rows are replaced in place by `store`'s `replacePackage`, built in step 5 (decisions.md, 2026-12-14).
- Keep last good data for packages that stop compiling.
- Bulk changes (checkout, go.mod edit) above a threshold → full rebuild.
- *Idea, not decided:* the index follows the working tree, not git, so a branch switch is just many file changes.
  Facts could be cached per package by a content key (its file hashes plus its dependencies' export data), so
  switching back to a branch indexed before reuses them instead of re-extracting. Only if M3/M4 measurements show
  branch switches are slow.
- Differential test: random edit sequences, incremental index must equal full rebuild.
- Keep one large repo as a smoke test from here on.

## M4: Daemon + live freshness

- Process model: one shared daemon per repo vs a stdio server per session (single writer to the SQLite file either way).
- File watcher (fsnotify) → debounce → background reindex via M3.
- Atomic Snapshot swap (`atomic.Pointer[Snapshot]`): running queries keep the old one.
- Catch up from the saved index on restart.
- Respect `.gitignore`; skip vendored and generated code.
- Measure query p99 during background reindex.

## M5: Agent eval + polish

- Tier 2: Claude Code headless on the same Go tasks, with vs without `compass`; measure success, tokens, tool calls.
- Tune tool descriptions and output formats from what the agent actually does.
- Open: model, task count, runs per task, cost ceiling.
