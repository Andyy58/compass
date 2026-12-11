# Gotchas

Traps already found in the libraries we use. Add one when you hit a new one; keep each to a few lines with what
to do instead.

## go/packages and go/types

- `x.Name` resolves through two different tables. If `x` is a package name (`auth.Parse`), look up the `Name`
  identifier in `TypesInfo.Uses`. If `x` is a value (`tok.Valid`, `s.Store.Get`), look up the whole selector in
  `TypesInfo.Selections`; its receiver type says whether it is an interface call.
- Analyzer objects (`types.Object`) are new on every load. Never keep one as an identity; build the string ID.
- Methods with pointer receivers belong to `*T`, not `T`. Check `types.Implements` with both.
- Broken code leaves holes: a name with no `Uses` entry is skipped, not an error. Errors in one package spread to
  its importers.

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
- Each new connection to `":memory:"` is a separate, empty database. In tests, `db.SetMaxOpenConns(1)`.

## MCP

- Over stdio, stdout is the protocol channel. One stray `fmt.Println` corrupts the session. Log to stderr.
- Tool descriptions are what the model reads to decide when to call a tool; treat them as part of the interface.
