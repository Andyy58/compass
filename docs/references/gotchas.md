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
- `modernc.org/sqlite` is expected to include FTS5; confirm with a `CREATE VIRTUAL TABLE ... USING fts5` test
  before depending on it.

## MCP

- Over stdio, stdout is the protocol channel. One stray `fmt.Println` corrupts the session. Log to stderr.
- Tool descriptions are what the model reads to decide when to call a tool; treat them as part of the interface.
