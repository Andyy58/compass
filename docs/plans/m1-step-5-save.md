# M1 step 5 — Save

**Status: approved 2026-12-14; building commit 1.**

## Goal

`compass index` writes everything steps 1–4 produce to one SQLite file, replaced atomically, and `store.Dump`
gives a deterministic text form of it for golden tests. Step 6 reads it into a Snapshot; step 7 adds search.

Check (from docs/design.md § Step 5), by hand with `sqlite3` on the written index:

```sql
SELECT from_id, line, how FROM uses WHERE to_id = 'example.com/shop/auth#Parse';
-- example.com/shop/api#Server.HandleLogin|16|call
```

## What gets built

| Where | What |
|---|---|
| `internal/model` | `Package{Path, Name, Dir, Status, Errors}`, `File{Path, Pkg, Hash, Size, ModTime}` and `Index`, the bundle `store` writes (module, root, packages, files, facts, implements) |
| `internal/load` | records each Go file's hash, size and modification time while it already reads the bytes (decision 5) |
| `internal/store` | the schema; `Write(path, Index)`: temp file in the same folder, one transaction, indexes, close, rename; `Dump(path)`; `DefaultPath(root)` |
| `internal/indexer`, `cmd/compass` | `Index` writes the index; `compass index --index <path>`; the summary names the file |
| `internal/indexer` tests | goldens of `Dump` over shop and kinds, replacing extract's and link's goldens (decision 6) |

### Schema (version 1)

```
meta        (key TEXT PRIMARY KEY, value TEXT)          schema_version, module, root, indexed_at
packages    (path TEXT PRIMARY KEY, name, dir, status, errors)        errors: JSON array of strings
files       (path TEXT PRIMARY KEY, pkg, hash, size INTEGER, mtime INTEGER)   mtime: Unix nanoseconds
symbols     (id TEXT PRIMARY KEY, kind, name, parent, pkg, file, start_line INTEGER, end_line INTEGER,
             signature, doc, hash)
uses        (from_id, to_id, file, line INTEGER, how, owner_pkg)      index on from_id, index on to_id
implements  (rel, from_id, to_id)                                     index on from_id, index on to_id
```

No foreign keys (design rule 4: edges may point at IDs with no row). `parent` and `doc` are `''` when absent, not
NULL, so queries never need `IS NULL`. `uses` has no primary key: identical rows are allowed (step 3's decision
3). Body words are not stored yet (decision 3).

### How a write works

```
dir := folder of path; MkdirAll
tmp := os.CreateTemp(dir, "index-*.db.tmp")
open tmp; PRAGMA journal_mode = DELETE (decision 1); create tables (no indexes yet)
one transaction: insert meta, packages, files, symbols, uses, implements with prepared statements; commit
create indexes; close
rename tmp → path                      (on any error: close and remove tmp)
```

Indexes are built after the inserts, which is faster than updating them row by row. Readers (step 6) open with
`mode=ro&immutable=1`: the file at a path never changes once renamed into place, so they take no locks and make
no side files, and a server notices a reindex by the path's inode changing.

### Dump

One section per table in a fixed order, one line per row, rows sorted by their natural key (symbols by id, uses
by from, file, line, to, how, as step 3 sorts them). `indexed_at` and `mtime` are left out, so the same code
always dumps the same text.

## Decisions

1. **No WAL mode** (changes decisions.md, 2026-12-09). SQLite's docs: renaming or unlinking a database while it
   is open and putting a new file at its name "results in behavior that is undefined", because journal and WAL
   files are found by name (sqlite.org/howtocorrupt.html § 2.5). In WAL mode every reader creates
   `index.db-wal` and `-shm`, so a server still reading the old file and one opening the new file would share
   them. With the default rollback journal, only a writer makes a journal, and nothing ever writes to
   `index.db` itself: we write a temp file and rename it. Readers open read-only and `immutable=1`.
   Recommendation: drop WAL.
2. **Column names `from_id` / `to_id`**, not the design's `"from"` / `"to"`: both are SQL keywords and would need
   quoting in every query. Recommendation: yes; design.md's check changes to match.
3. **Search table in step 7, not here.** `symbols_fts` needs search documents (name words, path words, fields
   folded into their struct's doc), which are step 7's work, and its check (`explore "expired token"`) is what
   tells whether those documents are right. Step 7 adds the table and bumps the schema version, which costs
   nothing (a mismatch rebuilds). Until then `Symbol.BodyWords` is extracted but not stored.
   - Alternative: build search documents now and write the FTS table in this step; step 7 is then only the
     query. Splits one feature across two steps and reviews documents before anything ranks them.
   Recommendation: step 7.
4. **No `owner_pkg` on `implements`.** The design marks these rows global with `owner_pkg = ''`. The table is
   always rewritten whole (in M3 too, when method sets change), so the column would hold only `''`.
   Recommendation: leave it out; the table itself is the "global" marker. ARCHITECTURE.md rule 2 is reworded.
5. **File facts come from `load`.** `files` rows need each Go file's hash, size and modification time (M3 change
   detection, step 7's `[stale]` marker). `load` already reads every file's bytes in its `ParseFile` hook; it
   adds an `os.Stat` and keeps `Package.Files` as `[]load.File{Path, Hash, Size, ModTime}`. Hash: SHA-256, first
   16 hex characters, as for symbols. Files outside the root (cgo output) get no row.
   - Alternative: `indexer` stats and hashes the files itself. Puts file I/O in the package that only wires
     steps together.
   Recommendation: `load`.
6. **Goldens move to the index.** ARCHITECTURE.md says goldens are of `store.Dump` from step 5, and step 3's
   decision 7 said `Dump` replaces the per-package goldens. The test that turns a fixture into an index must
   import `extract`, `link` and `store`, so it lives in `indexer`: `testdata/shop.index.golden` and
   `kinds.index.golden`. The four `*.facts.golden` / `*.links.golden` files and their render helpers are
   deleted; extract's and link's targeted tests (HandleLogin, shop's 4 rows, ends exist, broken code) stay.
   Recommendation: yes.
7. **Where the index goes:** `~/Library/Caches/compass/<first 16 hex of SHA-256 of the absolute root>/index.db`
   (ARCHITECTURE.md § Data on disk), from `os.UserCacheDir`; `--index <path>` overrides it. Recommendation: as
   written.

All of 1–7 settled 2026-12-14 as recommended.

## Tests

| Test | Checks |
|---|---|
| `store`: round trip | a hand-built `Index` written and dumped gives the expected text, rows sorted, `''` for empty fields |
| `store`: atomic replace | writing over an existing index replaces it; a write that fails (an invalid row) leaves the old index and no temp file |
| `store`: no side files | after a write and a read-only open, only `index.db` is in the folder (no `-wal`, `-shm`, `-journal`) |
| `store`: schema version | `meta.schema_version` is written and matches the constant |
| `load`: file facts | shop's files have the right sizes and hashes, and a modification time |
| `indexer`: goldens | `Dump` of shop and kinds |
| `indexer`: the check | the step's SQL against the written shop index gives the one row |

## Commit structure

Each commit is self-contained, about 100–200 lines of logic (tests and fixtures not counted), and left
uncommitted for the owner to review before the next one starts.

| # | Contents | Logic size | Check on its own | Why the cut is here |
|---|---|---|---|---|
| 0 | This plan, its decisions entry, design.md, ARCHITECTURE.md and gotchas.md updates per the decisions | docs only | `make check` | Settles the schema before any code |
| 1 | `model.Package`, `model.File`, `model.Index`; `load` records file facts; load test | ~60 | load test | The inputs `store` needs, reviewed apart from SQL |
| 2 | `store`: schema, `Write`, `Dump`, `DefaultPath`; the four store tests | ~180 | store tests | All SQL in one diff, tested without the pipeline |
| 3 | `indexer` builds the `Index` and writes it; `--index`; Dump goldens replace the four old goldens; the check by `sqlite3`; x/tools timings; tick step 5; move this plan to `done/` | ~70 | the step check plus timed runs | Wiring and scale, as in steps 2–4 |

## Not in this step

The search table and search documents (step 7); reading the index into a Snapshot (step 6); incremental
writes (M3); `is_test` columns (test files are not indexed in M1).

## Log

- 2026-12-14: commit 2 built: schema version 1, `Write` (temp file, one transaction, indexes, rename),
  `Dump`, `DefaultPath`. The no-WAL test reads the file header (bytes 18–19), since an immutable reader does not
  report WAL and the -wal file is gone once the writer closes.
- 2026-12-14: commit 1 built: `model.Package`, `model.File`, `model.Index`; `load.Package.Files` carries each
  file's hash, size and modification time (`FilePaths()` for the plain list).
- 2026-12-14: decisions 1–7 settled as recommended.
- 2026-12-13: plan drafted; SQLite's docs checked on renaming open databases (decision 1).
