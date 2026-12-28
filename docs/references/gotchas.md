# Gotchas

Traps already found in the libraries we use. Add one when you hit a new one; keep each to a few lines with what
to do instead.

## go/packages and go/types

- In `x.Name`, `TypesInfo.Uses` gives the `Name` identifier's object whether `x` is a package (`auth.Parse`) or a
  value (`tok.Valid`, promoted `w.ID` → `Base.ID`). Don't decide "interface call" from `Selections[sel].Recv()`:
  through an embedded interface field (`s.Get` on `struct{ auth.Store }`) the receiver is the struct. Ask whether
  the method object's own receiver is an interface (`extract.how`).
- `ast.Inspect(body)` misses most comments inside a function body: only those attached to a node it visits
  (a local type's field doc) are reached. All of them are in `ast.File.Comments`; select those by position
  range (`extract.bodyWords`).
- `ast.Inspect` on a typed nil (`*ast.BlockStmt` of an assembly func, a nil `*ast.FieldList`) panics; an `ast.Node`
  holding one is not `== nil`. Check the field before passing it.
- Analyzer objects (`types.Object`) are new on every load. Never keep one as an identity; build the string ID.
- Methods with pointer receivers belong to `*T`, not `T`. Check `types.Implements` with both.
- `types.NewMethodSet` never returns on a type that embeds a growing instance of itself
  (`type Node[T any] struct{ *Node[[]T] }`), and go/types may not report the type as an error. Check the embedding
  chain first (`link.expandsForever`).
- Every undefined type is the same invalid type, so `types.Implements` matches `M(MissingA)` with `M(MissingB)`.
  Skip interfaces whose methods mention an invalid type, checking each method: an interface's own string names
  an embedded interface without showing its methods.
- `types.Implements` accepts a type that embeds an undefined type (`struct{ Missing }`) even when its methods'
  signatures differ (`M(string)` for `M(int)`). Confirm each method with `types.Identical`.
- Without `NeedDeps`, `go list -export` compiles every package, and the compiler re-reports our own parse and
  type errors as unpositioned `ListError`s beginning `# <pkgpath>`. Don't treat a `ListError` as "failed to
  load" when the package has syntax trees; status rules are in `internal/load`.
- A missing import puts its "not found" `ListError` on the placeholder package in `pkg.Imports`, not on the
  importer, which gets only a `TypeError` ("could not import ...").
- Broken code leaves holes: a name with no `Uses` entry is skipped, not an error. Errors in one package spread to
  its importers. A method on an undefined type has no ID, and a method declared twice gets two objects but only
  the first is attached to its type: build IDs only for methods `declaredOn` their type.
- go/packages keeps no source bytes. `load` sets `Config.ParseFile` to capture them; the hook must parse with the
  default mode (`parser.AllErrors|parser.ParseComments`) and is called from several goroutines at once.
- `token.File.Line` follows `//line` directives (goyacc and cgo output use them), so a line can belong to
  another file. Use `PositionFor(pos, false)` when the line must match the file being read.

## SQLite and FTS5

- Binding 32,767 file paths in one `IN` list failed with `too many SQL variables` in the bundled driver.
  `Reader.ReadFiles` batches paths within one read transaction so every batch sees the same index version.

- The default tokenizer does not split identifiers: `HandleLogin` is one word. Store a pre-split copy
  (`handle login`).
- Space-separated query terms are combined with AND. Build the query ourselves: lowercase, drop stopwords, join
  with OR.
- `bm25()` returns lower numbers for better matches: sort ascending.
- `bm25()` takes one weight per declared column, **`UNINDEXED` columns included**. For
  `fts5(id UNINDEXED, name_words, doc)`, "name 5×, doc 1×" is `bm25(t, 0.0, 5.0, 1.0)`. Leaving out the slot for
  `id` silently shifts every weight one column left.
- `modernc.org/sqlite` has FTS5 and the porter tokenizer built in: no build tag or DSN option
  (`internal/store/fts5_test.go`).
- Never rename or delete a database that readers may hold open: journal and WAL files are found by name, so old
  and new connections share `-wal`/`-shm` and can corrupt it (sqlite.org/howtocorrupt.html § 2.5). `store`
  updates `index.db` in place instead, and drops tables rather than the file on a schema change.
- Keep read transactions short: a checkpoint cannot pass a reader's open snapshot, so the `-wal` file grows until
  it closes. One read transaction per query (`Dump`'s queries share one, to see one version; so does a Snapshot build
  through `store.Reader`, ~70 ms on x/tools and ~3.5 s at 50×, closed as soon as the build ends).
- The system `sqlite3` on macOS cannot open the index read-only (`-readonly` or `file:…?mode=ro`) once the
  writer has closed and SQLite has removed `-wal`/`-shm`; the same `mode=ro` through `modernc.org/sqlite`, as
  compass's readers use, can. Query it by hand with plain `sqlite3`.
- `modernc.org/sqlite` cuts a plain file name at its first `?` and drops SQLite's URI parameters (`mode`,
  `immutable`) from it: open every database through `store`'s `fileURI`, which builds a `file:` URI.
- Writers need `_txlock=immediate` (with `_busy_timeout`): a default deferred transaction takes the write lock
  only at its first write, and two that both read first fail with SQLITE_BUSY instead of waiting.
- Dropping an FTS5 table drops its shadow tables (`<name>_data`, `_idx`, `_content`, `_docsize`, `_config`),
  which `sqlite_master` also lists: drop with `IF EXISTS` when dropping every table.
- Each new connection to `":memory:"` is a separate, empty database. In tests, `db.SetMaxOpenConns(1)`.
- A contentless FTS5 table (`content=''`) returns NULL for every column, and accepts `DELETE` only when made
  with `contentless_delete=1`. To see what it holds, read an `fts5vocab(main, <table>, instance)` table: term,
  rowid, column and offset of every token, stemmed. `Dump` creates one in `temp` inside its read transaction;
  that works on a read-only connection.
- `VACUUM` may renumber the implicit rowid of a table that has no `INTEGER PRIMARY KEY`. Anything that links to
  rows by rowid (as `symbols_fts` does) needs an explicit `INTEGER PRIMARY KEY`, which is the rowid and is kept.

## MCP

- Over stdio, stdout is the protocol channel. One stray `fmt.Println` corrupts the session. Log to stderr.
- Tool descriptions are what the model reads to decide when to call a tool; treat them as part of the interface.
