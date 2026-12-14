# M1 step 5 — Save

**Status: done 2026-12-14.**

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

### How a write works (commits 2–3; replaced by commit 4)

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

1. **No WAL mode** (changes decisions.md, 2026-12-09; reversed by commit 4, below). SQLite's docs: renaming or unlinking a database while it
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
| 4 | `store` updates `index.db` in place with WAL (below); the tests and docs that change with it; move this plan to `done/` | ~70–90 | store tests, goldens unchanged, the step check, x/tools timings | Changes only how `store` writes, after the pipeline's output is settled and reviewed |

## Commit 4: in-place updates with WAL (owner, 2026-12-14)

Replaces decision 1. M3 will write only the packages that changed, and step 6's readers are built against the
final storage, so the switch happens now rather than in M3.

**What changes**

- `replacePackage(tx, facts)`: delete the package's rows (`symbols WHERE pkg = ?`, `uses WHERE owner_pkg = ?`;
  its search rows from step 7), then insert its new ones. M3 calls it for the changed packages only.
- `Write(path, idx)` opens or creates `index.db` itself with `_pragma=journal_mode(WAL)` and `busy_timeout`.
  One transaction: create the tables if missing; delete the rows of packages no longer in `idx`; call
  `replacePackage` for every package; rewrite `meta`, `packages`, `files` and `implements` whole; commit.
  *As built:* that took ~300 ms on x/tools, so (open question 1) a full write empties every table, drops the
  indexes, inserts, and recreates them in the same transaction: ~200 ms. `replacePackage` stays for M3, tested
  directly. Two indexes were added for it (`symbols.pkg`, `uses.owner_pkg`) and the schema version is now 2. A
  failure rolls back and leaves the previous index as it was. No temp file, no rename.
- Schema version mismatch: drop and recreate the tables inside that transaction. Never delete or rename the file:
  that is the hazard of decision 1, with readers holding it open.
- Readers (`Dump` now, step 6 later): `mode=ro` without `immutable=1`, since the file now changes. `Dump` runs
  all its queries in one read transaction, so it sees one version; step 6 uses one short read transaction per
  query, so checkpoints are never held back.
- ~~Indexes stay on the tables permanently.~~ Superseded as built: a full write builds them after its inserts.

**Tests:** round trip as now. Replace: a second full index over an existing one gives the same Dump; a write
that fails partway (a duplicate symbol ID) rolls back to the previous index. Concurrent: a reader that holds a
read transaction while a writer replaces the index sees only the old index, and a new one sees only the new.
Schema bump: an index with another `schema_version` is rebuilt in place. A package removed from the module
loses its rows. Side files: in WAL mode `-wal` and `-shm` beside `index.db` are expected; the test instead
checks the header says WAL (bytes 18–19 = 2) and that no temp file is left.

**Docs:** rewrite decision 1 and the M3 entry in decisions.md as one decision (in-place updates with WAL: why,
and the rejected rename-replace and per-package shard files); design.md § Step 5 and M3; ARCHITECTURE.md § Data
on disk; store's doc.go; gotchas.md (keep the `file:` URI note; add "keep read transactions short, or
checkpoints stall and the WAL grows").

**Open questions**

1. *Full-index cost.* Inserting with the indexes already in place is slower than building them after. Measure on
   x/tools (now ~435 ms warm in all). If it costs much more than ~100 ms, a full index could drop the four
   indexes, insert, and recreate them, inside the same transaction. Recommend: measure first, add that only if
   needed.
2. *Read-only readers and WAL.* A `mode=ro` reader of a WAL database needs the `-shm` file to exist or be
   creatable. The cache folder is the user's own and writable, so this holds. Recommend: keep `mode=ro` and
   note it in gotchas.md, rather than opening readers read-write with `query_only`.
3. *Two writers at once* (two `compass index` runs, or M4's daemon and a manual run): `busy_timeout` makes the
   second wait for the first's transaction. Recommend 5 s, then fail with a clear error.

## Not in this step

The search table and search documents (step 7); reading the index into a Snapshot (step 6); incremental
writes (M3); `is_test` columns (test files are not indexed in M1).

## Log

- 2026-12-14: branch review (Opus and Codex). Fixed: `Write` dropped every table of any SQLite file named by
  `--index` (now refused unless it has `meta.schema_version`); a schema bump over an FTS5 table would fail on
  its shadow tables (`DROP TABLE IF EXISTS`); `DefaultPath` gave one repo two indexes through a symlink (now
  resolved); an unparsed file kept a time from during the load. A full write now drops and recreates the
  tables, so the version check, the deletes and the list of index names are gone. Docs: gotchas (driver URI,
  `_txlock`, FTS5 drops, the system `sqlite3`), `pkg`/`owner_pkg`, indexer's goldens. Accepted, not fixed: a use
  of the dropped declaration of a duplicated ID points at the kept row (decisions.md). x/tools ~510 ms warm.
- 2026-12-14: commit 4 built (owner's decision to update in place with WAL now). Full write of x/tools: ~300 ms
  replacing package by package, ~200 ms dropping and rebuilding the indexes (kept), ~190 ms adding
  `synchronous=NORMAL` (not kept: too little for another setting); by rename it was ~140 ms. Whole run ~540 ms
  warm, 25 MB. Goldens changed only in `schema_version` (2). The step check by `sqlite3` gives the same row;
  macOS's `sqlite3 -readonly` cannot open the index after the writer closes (gotchas.md). New store tests fail
  with their code removed (removed packages, schema bump).
- 2026-12-14: pre-PR review (Opus and Codex). Fixed: a field and method of one name, or an interface method
  written twice, gave two rows with one ID and failed the whole write (extract keeps the first); a file's time
  taken after its bytes could hide a save made during the load (a time from during the load is now 0, unknown);
  a `?` in the index path made the writer publish an empty index (store opens `file:` URIs throughout); the
  read-only test wrote to a closed handle; stale docs (owner_pkg, goldens, edge columns, is_test, determinism,
  body words). Simplified the inserts and Dump's scan. The step check gives the same row; x/tools ~435 ms warm.
- 2026-12-14: commit 3 built; step done. `compass index -index …/shop.db testdata/shop`, then the step's query in
  `sqlite3` prints `example.com/shop/api#Server.HandleLogin|16|call`; journal mode `delete`, no side files.
  The automated form of the check reads the uses table from `Dump` (`TestShopUsesOfParse`), since only `store`
  may run SQL. x/tools: ~460 ms warm with the write (step 4: ~320 ms), a 21 MB index. This repo: 229 symbols,
  667 uses, 170 ms.
- 2026-12-14: commit 2 built: schema version 1, `Write` (temp file, one transaction, indexes, rename),
  `Dump`, `DefaultPath`. The no-WAL test reads the file header (bytes 18–19), since an immutable reader does not
  report WAL and the -wal file is gone once the writer closes.
- 2026-12-14: commit 1 built: `model.Package`, `model.File`, `model.Index`; `load.Package.Files` carries each
  file's hash, size and modification time (`FilePaths()` for the plain list).
- 2026-12-14: decisions 1–7 settled as recommended.
- 2026-12-13: plan drafted; SQLite's docs checked on renaming open databases (decision 1).
