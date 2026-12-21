# M1 step 7 — Explore

**Status: done 2026-12-20.** Approved 2026-12-16 by the owner, all decisions as recommended, with two changes: `symbols` gets an
explicit integer key for the search table to link to (decision 3), and porter stemming is recorded as decision 9.

## Goal

Find code from a vague description, from the terminal:

```
compass explore "expired token"        → auth#Token.Valid first
```

The step's check (docs/design.md § Step 7): `explore "expired token"` ranks `Token.Valid` first. The same query
function backs the MCP tool in step 8 and is what the eval scores in step 9. M1's `explore` is keyword search
only (FTS5, BM25); M2 adds vectors and graph expansion behind the same function.

## What was built

| Where | What |
|---|---|
| `internal/words` (new) | `Split` (moved from `extract.splitWords`) and `Query`: the words of a search text, stopwords dropped. A leaf package, so `extract` and `query` split text by the same rule |
| `internal/model` | `SearchDoc`; `PackageFacts.Docs` |
| `internal/extract` | Builds each package's search documents from its symbols (pure, no I/O) |
| `internal/store` | Schema 3: `symbols.num` and the `symbols_fts` table; `Write` and `replacePackage` keep it in step with `symbols`; `Dump` prints it; `Search` runs one ranked query; `ReadFiles` reads file facts for the stale check |
| `internal/query` | `Explore`: prepare the text, search, mark stale results, read source for the top few. `Symbol` gets the same stale mark |
| `internal/render` | `Explore`: best-first text within a token budget |
| `cmd/compass` | `compass explore [-repo dir] [-index path] [-n 20] [-budget 2000] "<text>"` |

### Search documents (extract)

One document per symbol worth reading on its own: func, method, struct, interface, type, var, const. Fields and
interface methods get none; their names and comments are folded into their parent's `doc`, which is always in the
same package, so a document depends on its own package only (design rule 2).

```
SearchDoc { ID; NameWords; PathWords; Signature; Doc; BodyWords }

auth#Token.Valid   name_words  token valid
                   path_words  auth token                  (package dir + file base name)
                   signature   func t token valid now int64 bool
                   doc         valid reports whether the token has not expired
                   body_words  now expires
auth#Token         doc         token is a parsed login token expires int64 unix seconds user id string
```

`Symbol.BodyWords` stays where step 3 put it; the document copies it. Splitting is `words.Split` throughout,
signature and doc included, so a camel-case name written in a doc comment (`HandleLogin`) is found by
`handle login`; FTS5's own tokenizer would keep it as one word `handlelogin`.

### The search table (store)

```sql
CREATE VIRTUAL TABLE symbols_fts USING fts5(
    name_words, path_words, signature, doc, body_words,
    tokenize = 'porter unicode61', content = '', contentless_delete = 1
);
```

- **Contentless:** the table keeps only the inverted index, not a second copy of the text. Nothing is ever
  displayed from it: signature and doc come from `symbols`, source from disk.
- **Row link:** `symbols` gets an explicit integer key, and a document's `rowid` is its symbol's `num`, so a
  search joins straight to the symbol row. No ID column (a contentless table returns NULL for every column
  anyway).

  ```sql
  CREATE TABLE symbols (
      num INTEGER PRIMARY KEY,      -- storage only: the rowid symbols_fts links to
      id  TEXT NOT NULL UNIQUE,     -- was: id TEXT PRIMARY KEY
      ...
  ```

  The implicit rowid of a table whose key is `id TEXT` is not safe to link to: SQLite documents that `VACUUM`
  may renumber rowids when there is no `INTEGER PRIMARY KEY`, and decisions.md allows an occasional `VACUUM`.
  An `INTEGER PRIMARY KEY` is the rowid, and `VACUUM` keeps it. A test on SQLite 3.54.0 did not
  renumber, so this prevents a bug rather than fixes one seen. `UNIQUE` on `id` builds the same index the text
  primary key did, so the table is no larger. `num` is assigned by SQLite on insert and never leaves `store`:
  `model.Symbol` has no such field, a re-inserted package gets new numbers, and `Dump` leaves it out (it lists
  documents by symbol ID), so a partial update and a full rebuild still dump the same text.
- **Per-package update (M3):** `replacePackage` deletes `symbols_fts` rows by the `num` of the package's
  symbols, then the symbols, then inserts both again. `contentless_delete = 1` is what allows a plain `DELETE`
  on a contentless table; checked on the driver's SQLite (3.54.1).
- **Dump:** a contentless table cannot be read back as text, so `Dump` prints what is searchable: each
  document's tokens per column, in order, from an `fts5vocab(symbols_fts, instance)` table created for the dump.
  The index goldens then show the stemmed tokens (`expir`, `report`), which is exactly what a query matches.
- The schema version goes to 3. Before the bump, the schema doc is generated from `store/schema.go` with a
  check that it matches (the tech-debt item whose condition is "before step 7 bumps the schema").

### Explore (query)

```
Explore(s *graph.Snapshot, text string, opts ExploreOptions) (Explored, error)

1. prepare  words.Query(text): split like identifiers, lowercase, drop stopwords, drop repeats
            "Login fails when the token is expired" → login fails token expired
            "HandleLogin" → handle login
            Each word is quoted and joined with OR. If every word is a stopword, all of them are used.
2. find     store.Reader.Search: MATCH, ORDER BY bm25(symbols_fts, 5, 1, 2, 3, 1), then ID; top Limit (default 20).
            Returns each hit's full symbol row and score in one statement (join by rowid).
3. combine  pass-through (M2)
4. expand   pass-through (M2)
5. finish   mark stale hits; read source from disk for the top few fresh hits (default 3)
```

`Explored { Terms []string; Hits []ExploreHit }`, `ExploreHit { Symbol model.Symbol; Score float64; Stale bool;
Source []string }`. The Snapshot is passed for `IndexPath` and `Root` now and for M2's expansion later; nothing
new is loaded into it (body words stay in SQLite, decisions.md 2026-12-14).

**Freshness.** `Explore` checks each distinct hit file once (up to 20 by default).
It and `Symbol` verify the bytes used for source
against the indexed file hash. For other files, matching size and known mtime skip the read. Otherwise
the hash decides. A missing file, failed check or hash mismatch marks a hit stale. It keeps its signature
and doc but loses source because the line numbers may have changed.

### Output (render)

The original sketch below shows rank order and the fallback to summaries. The exact output is in
`testdata/shop.queries.golden`.

```
$ compass explore "expired token"
explore: expired token

auth#Token.Valid (method, auth/token.go:36-38)
  // Valid reports whether the token has not expired.
  36  func (t *Token) Valid(now int64) bool {
  37  	return now < t.Expires
  38  }

auth#Token (struct, auth/token.go:11-14)
  // Token is a parsed login token.
  ...

auth#Parse        func    auth/token.go:23   func Parse(s string) (*Token, error)
                          // Parse turns "user:expiry" into a Token.
auth#ErrNotFound  var     auth/token.go:20   [stale]  var ErrNotFound error
  … 3 more
```

The budget (default 2,000 tokens, estimated as characters ÷ 4) is spent in rank order: a hit whose source does
not fit drops to its one-line form, and when lines no longer fit the rest are counted (`… N more`).
The heading can give way to the count. If even the count cannot fit, the output is just `…`.

## Measured before planning

A throwaway prototype (not kept) built the documents and the table as designed:

| | shop | x/tools v0.52.0 |
|---|---|---|
| Documents | 14 | 6,662 (of 9,428 symbols) |
| Body words | | 2.0 MB |
| Table size, contentless / with content | | 1.9 MB / 6.1 MB (the index is 25 MB today) |
| Insert | 1 ms | ~50 ms (a full write is ~200 ms today) |
| One OR query, top 6 | ~0.1 ms | 0.2–2.2 ms |

- **The check passes with the design's weights, but narrowly:** `Token.Valid` −2.01, the `Token` struct −1.95
  (lower is better). Without the porter stemmer the margin is wide (−3.45 against 0), but then `expired` no longer
  matches `Expires`. The plan keeps porter; the weights stay "starting points; the eval decides".
- Stopwords matter: without dropping them, "login fails when the token is expired" ranks `ErrNotFound` first
  (its doc says "is returned when a token is not stored").

## Cost at scale

At 10–50× x/tools (~67k–330k documents):

| Part | x/tools | 10× | 50× |
|---|---|---|---|
| `symbols_fts` on disk (contentless) | 1.9 MB | ~19 MB | ~95 MB (with content it would be ~305 MB) |
| Extra index time | ~55 ms | ~0.55 s | ~2.75 s |
| Documents in memory during indexing | 3.24 MB of text (body words shared) | ~32 MB | ~162 MB, freed after the write |
| One query | 1.17–3.05 ms | ~12–31 ms | ~59–153 ms for common words |

- An OR query scores every row that holds any of its words, so its time grows with how common the words are, not
  with the result count. Stopwords are the main defence; if 50× proves slow, the next step is dropping words that
  appear in most documents at query time. Measured on x/tools in commit 4 (see log); the large-repo run before step 8
  (m1.md § Open items) gives the real number.
- The Snapshot does not grow. `Explore` opens the index per call, as `Symbol` does; `serve` (step 8) will want one
  long-lived read handle, noted there.

## Decisions

Each needs the owner's yes; the recommendation is first.

1. **A new leaf package `internal/words`** for `Split` and the query words. `query` may not import `extract`,
   and both must split text the same way or a search for `HandleLogin` misses `handle login`. Rejected: putting
   the splitter in `model` (it holds data only); copying it (two rules drift).
2. **Documents are built in `extract`** and travel in `PackageFacts.Docs`, so M3 rebuilds a package's documents
   with its other facts. Rejected: building them in `store` at write time (logic in storage, and it needs the
   splitter).
3. **Contentless FTS5 with `contentless_delete`, rowid = `symbols.num`**, a new `INTEGER PRIMARY KEY` on
   `symbols` (`id` becomes `TEXT NOT NULL UNIQUE`). A third of the size, and M3 can still delete a package's
   rows. Rejected: a normal FTS5 table with an ID column (3× the size, text stored twice); external content
   pointing at `symbols` (its columns are not the document's); linking to the implicit rowid (the owner's
   change: `VACUUM` may renumber it).
4. **`type` symbols get a document too** (design.md lists func, method, struct, interface, var, const): a named
   func type or alias is something an agent looks for. Nothing folds into it: only structs have fields and
   only interfaces have interface methods, and a type's methods have documents of their own.
5. **Results stay in rank order; no grouping by file.** design.md says "grouped by file", but grouping reorders
   the ranking the eval measures, and 20 results rarely share files. Rejected: grouping by file with files
   ordered by their best hit (saves a few path tokens, hides the order).
6. **Verify the bytes used for source.** The metadata shortcut applies only to files that need no source.
   A timestamp change alone cannot establish that the file changed, since a `touch` preserves its contents.
7. **Generate `docs/generated/schema.md` from `schema.go`** now, with a check, as tech-debt.md asks before this
   schema bump. Rejected: bumping first and leaving the hand-written schema in design.md to drift again.
8. **Stopwords are a small fixed English list** in `words` (the, a, is, when, of, to, in, …), applied to the
   query only: documents keep every word, so the list can change without re-indexing. Keeping them in the
   documents costs about 0.27 MB on x/tools (2.00 against 1.73 MB, measured on an approximation of the
   documents with a ~70-word list).
9. **Stemming is `porter unicode61`** (added by the owner). `explore` takes plain-English descriptions, where
   word forms vary (`expired` must find `Expires`), and porter is built into SQLite. Known costs: it merges
   generate / generic / general, and it misses expiry / expired and handler / handle. Rejected: no stemming
   (`expired` misses `Expires`); trigram (bigger and noisier, and agents have grep for substrings); Snowball or
   a lemmatizer (not built into SQLite). It is applied at index time, so changing it means rebuilding the search
   table. Step 9's eval can compare it with no stemming.

## Tests

| Test | Checks |
|---|---|
| `words` | `Split`'s existing cases (moved); `Query` drops stopwords and repeats, splits identifiers, keeps all words when every one is a stopword |
| `extract`: documents | shop's 14 documents; `Token`'s doc holds its fields; fields and interface methods have none; var body words are the initializer's |
| `store`: table | after `Write`, `Search` finds a word in each column; weights change the order; `replacePackage` leaves no document of the old package and no orphan; documents still join to their symbols after `VACUUM`; `Dump` prints tokens per column, deterministically |
| `store`: schema doc | `docs/generated/schema.md` matches `schema.go` (`make golden` rewrites it) |
| index goldens | `testdata/{shop,kinds}.index.golden` gain the `symbols_fts` section (reviewed as a diff) |
| `query`: the check | `Explore("expired token")` on shop puts `auth#Token.Valid` first |
| `query`: prepare and limits | stopwords change the top hit as measured above; no match gives no hits and no error; `Limit` caps |
| `query`: stale | on a copy of shop: an edited file marks its hits stale and gives no source; a touched file does not; a deleted file does; `Symbol` reports the same |
| `render`: goldens | `explore` outputs on shop in `testdata/shop.queries.golden`; a small budget drops source, then lines, and counts the rest |

## Commit structure

| # | Contents | Logic size | Check on its own | Why the cut is here |
|---|---|---|---|---|
| 0 | This plan; decisions.md entry; design.md § Search documents, § Step 5 and § Step 7 updated per the decisions | docs only | `make check` | Settles shapes before code |
| 1 | `words` (Split moved, `Query`) with its `doc.go` and ARCHITECTURE.md rows (the repo check refuses a listed package that does not exist yet); `model.SearchDoc`; `extract` builds documents; their tests | ~150 | words and extract tests | Pure data, no storage: what a document is, reviewed alone |
| 2 | `store`: generated schema doc and its check; schema 3 with `symbols_fts`; `Write`, `replacePackage`, `Dump`, `Search`, `ReadFiles`; index goldens | ~200 | store tests and the golden diff | Everything SQL in one diff; the goldens show the stored tokens |
| 3 | `query.Explore` and the stale mark on `Symbol`; tests incl. the check | ~150 | query tests | The meaning, tested on data, before any text |
| 4 | `render.Explore` with the budget; `compass explore`; goldens; x/tools timings replacing the estimates; close-out | ~150 | the step check from the terminal | Output and wiring last |

Step 6's commits ran about twice their estimates; these are sized with that in mind, and commit 2 is the one
most likely to need a split (schema doc first, table second).

## Not in this step

- Vectors, RRF and graph expansion (M2); the MCP tool and reloading (step 8); the eval and weight tuning (step 9).
- Prefix or fuzzy matching, phrase queries, and query-time dropping of very common words.
- The large-repo measurement (before step 8).

## Log

- 2026-12-16: plan drafted, after a prototype measured the table and the check on shop and x/tools.
- 2026-12-16: approved by the owner with two changes (explicit `symbols.num` for the row link; porter recorded
  as decision 9). Commit 0 written.
- 2026-12-18: commit 1 built: `words`, `model.SearchDoc`, documents in `extract`. Signature and doc are split by
  `words.Split` too, as "throughout" said; the plan's example showed them raw.
- 2026-12-19: commits 0 and 1 reviewed (Codex and Opus) and committed. Commit 2 built in two parts: the
  generated schema doc with its check, then schema 3 (`symbols.num`, `symbols_fts`), `Search`, `ReadFiles` and
  the `Dump` section. On shop with split signatures and docs the check still passes narrowly: `Token.Valid`
  −2.046, `Token` −1.944.
- 2026-12-20: commit 3 built and reviewed (Sol and Opus). `Explore` and `Symbol` read declarations and file
  facts through one `store.Reader` so a reindex cannot mix versions. They verify the bytes used for source
  and keep the size/mtime shortcut for other hits. On shop, "expired token" ranks `Token.Valid` first
  (−2.046), then `Token` (−1.944). The terminal check belongs to commit 4.
- 2026-12-20: commit 4 built. The CLI prints full source, then one-line summaries and the omitted count.
  The heading, separators and count all use the budget. The shop golden includes the default, a 90-token
  budget and no matches. The terminal output matched the golden and `make check` passed.

- The Sol review reproduced a failure when 32,767 file paths were bound in one statement.
  `ReadFiles` now batches large lookups in the same transaction. A regression test checks both ends of the list.

### Terminal check on shop (first hit)

```
$ compass explore "expired token"
explore: expired token

auth#Token.Valid (method, auth/token.go:36-38)
  // Valid reports whether the token has not expired.
  36  func (t *Token) Valid(now int64) bool {
  37  	return now < t.Expires
  38  }
```

### x/tools v0.52.0 measurements

A temporary Go test timed warm runs on 216 packages, 9,428 symbols and 6,662 documents. Medians of five
runs after warmup were 607 ms for indexing and 63 ms for loading the Snapshot. Writing the same facts to
fresh databases with and without documents took 265 and 210 ms respectively (26,423,296 and 24,547,328
bytes). The difference includes inserting documents, while both databases have the same schema. Document
columns totaled 3,236,962 bytes of text, including shared body words. This is not a heap measurement.

Median `query.Explore` times over 31 runs per query after warmup, including file checks and source reads,
with the Snapshot already loaded and the default 20 hits (all four returned 20):

| Query | Time |
|---|---:|
| expired token | 1.17 ms |
| parse package | 1.87 ms |
| type | 3.05 ms |
| ssa interpreter | 1.99 ms |

The terminal also loads the Snapshot on each invocation. The 10× and 50× columns above are extrapolations.
