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
- Never rename a new database over an open one in WAL mode: journal and WAL files are found by name, so old and
  new readers share `-wal`/`-shm` and can corrupt it (sqlite.org/howtocorrupt.html § 2.5). Write a temp file with
  the rollback journal, rename it, and open readers read-only with `immutable=1`.
- Each new connection to `":memory:"` is a separate, empty database. In tests, `db.SetMaxOpenConns(1)`.

## MCP

- Over stdio, stdout is the protocol channel. One stray `fmt.Println` corrupts the session. Log to stderr.
- Tool descriptions are what the model reads to decide when to call a tool; treat them as part of the interface.
