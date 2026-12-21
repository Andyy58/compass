# Decisions

What has been decided and why, dated, newest last. One entry per decision that still stands. When a decision is
replaced, its entry is rewritten or removed (git keeps the history) so nothing here contradicts the rules. If a
decision changes a rule, the rule's home (`design.md`, `ARCHITECTURE.md` or `AGENTS.md`) is updated in the same
change.

Entries dated 2026-12-09 record what was settled in the planning conversations before this repo existed.

## 2026-12-09 — One goal: v1, built in milestones

v1 is "functionally like Cursor's indexing, and it works": indexes automatically, fresh within seconds of edits,
survives broken code, and adds a type-resolved call/interface graph. It is built as M1 (thin slice) → M2 (ranking)
→ M3 (incremental) → M4 (daemon) → M5 (agent eval). There is no separate throwaway version: incremental indexing
depends on schema and ID choices made in M1, so M1 is designed for it from the start.

## 2026-12-09 — Name: compass

Module `github.com/andyy58/compass`, binary `compass`. The working name `ci` was dropped because it reads as
"continuous integration".

## 2026-12-09 — macOS only for now

Packages are loaded with the default `go list` behaviour on a Mac. If the eval ever runs on Linux, pin
`GOOS=darwin GOARCH=arm64` so file selection matches.

## 2026-12-09 — Analysis off the shelf, the translation ours

`go/packages` + `go/types` parse and type-check; we don't reimplement them. The adapter from their output to our
rows (`extract`, `link`) is ours, about a week of work. Not used as the extractor: scip-go (whole-module batch
runs, no per-package rerun, which conflicts with M3) and gopls (keeps only its own state fresh; internals not
importable). scip-go is used as a test oracle: diff its definitions and references against ours on real repos.
SCIP symbol names are not used as IDs (they include a version component).

## 2026-12-09 — Interface calls resolved by CHA

An interface call may reach the method of every type that implements the interface. Over-approximates, never
misses within what it covers (M1 leaves out generic interfaces and generic types that implement only once
instantiated: docs/tech-debt.md), needs no `main` and works per package. RTA, VTA and pointer analysis need the whole program and break
incremental indexing.

## 2026-12-09 — What is a symbol, and its ID

Symbols: top-level funcs, types, vars, consts; methods; interface methods; struct fields. Not: locals, params,
receivers, anonymous functions, imports. IDs are `<import path>#<Name>`, `#<Type>.<Method>` (no `*`),
`#<Interface>.<Method>`, `#<Type>.<Field>`. Generics normalised with `Origin()`; multiple `init` per package still
open (design.md § M1 open decisions).

## 2026-12-09 — M1 facts: symbols, uses, implements

Uses carry `how` ∈ {`call`, `iface_call`, `other`}, with file and line, one row per use. The Snapshot keeps one
edge per use it loads (calls, interface calls, value references; step 6); counts per pair, such as M2's edge
weights, are counted from them, not stored.
`implements` and `dispatches_to` are computed in a global pass with `types.Implements`; empty interfaces are
skipped. Calls into the standard library and dependencies are dropped and counted. Test files are not indexed in
M1 (`Tests: false`).

## 2026-12-09 — Storage: one SQLite file, outside the repo

SQLite is the source of truth and the full-text search engine (FTS5, BM25). Driver `modernc.org/sqlite` (pure Go,
no cgo), pending a check that its FTS5 works. Writes update `index.db` in place, in WAL mode, one transaction each
(see Save, M1 step 5, 2026-12-14). The file lives in `~/Library/Caches/compass/`, not in the repo. A
schema-version mismatch means rebuild; there are no migrations.

## 2026-12-09 — Repo layout and import rules

Packages and the allowed imports are in ARCHITECTURE.md. `query` returns data and `render` makes text; `render`
imports `query` (for the types), never the reverse, so the eval scores data and never depends on formatting.

## 2026-12-09 — Deterministic output

All rows are sorted before writing, so the same code gives the same `store.Dump` text (which leaves out the root,
the time indexed and file modification times; the database file itself differs in those). This makes golden
tests possible now and turns M3's "incremental == full rebuild" test into a text comparison.

## 2026-12-09 — The harness

Modelled on OpenAI's "harness engineering" write-up, cut down for a repo where the owner decides and reviews every
step: a short `AGENTS.md` map, `ARCHITECTURE.md`, decisions, plans, references and tech debt in `docs/`,
per-package `doc.go` contracts, and rules enforced by code with messages that say how to fix them. Left out:
quality grades, background doc-gardening agents and auto-merge. Agent review runs once before each pull request
(see 2026-12-13 below).

There is no `CLAUDE.md`: Claude Code reads `AGENTS.md` directly when none exists (v2.1.277 or later). There are no
nested per-package agent files either; notes for working in a package go in its `doc.go`, which AGENTS.md tells
agents to read first.

Checks are our own Go test (`internal/repocheck`) plus `gofmt`, `go vet` and `staticcheck`, all behind
`make check`. golangci-lint was considered and not used: the custom rules need project-specific messages, and the
remaining standard checks are covered by vet and staticcheck. staticcheck is pinned as a Go tool in `go.mod`. The
import table is parsed from ARCHITECTURE.md so the doc and the check cannot disagree.

`make check` runs in the pre-commit hook and in CI (GitHub Actions, macOS). A Claude Code hook formats each Go
file after it is edited. Library docs come from the Context7 MCP server rather than copies in the repo.

## 2026-12-09 — Workflow

One plan per milestone step in `docs/plans/`, approved before code; steps within a milestone are the right
granularity for now. One branch and pull request per step. Agents never commit code changes: everything stays
uncommitted until the owner has reviewed it (the initial harness commit was the exception). Revisit if the
branch-per-step overhead becomes too much.

## 2026-12-10 — Step plans include a commit structure

Every step plan has a "Commit structure" section, written and approved before any code: self-contained commits
of about 100–200 lines of logic (tests and fixtures not counted), each with its contents, rough size, how to check
it on its own, and why the cut falls there. A subagent builds one commit, the lead agent reviews it against the
plan and the harness rules, and the owner reviews it before the next starts.

## 2026-12-10 — Loading (M1 step 1)

- The folder given to `compass index` must contain `go.mod`. No `go.work` workspaces or subfolders in M1.
- `compass index` prints a one-line summary; `-v` adds each package's status, files and errors.
- `modernc.org/sqlite` is added in step 1 so FTS5 is confirmed before `store` is designed.
- Packages list `GoFiles` (what people wrote), not `CompiledGoFiles`; cgo is out of scope for M1 (tech-debt.md).
- Dependencies are loaded as compiled type summaries (no `NeedDeps`); every package of ours is a root, so all of
  ours are type-checked from source. Loading from source was about 3× slower warm and bypasses the build cache.
- A package's status says how complete its facts are: `load_failed` (no syntax trees and a list error),
  `parse_error`, `type_errors`, else `ok`. It never depends on error text. Having syntax trees means the files
  were found, so the facts exist; `load_failed` is a safety net no real folder reaches on Go 1.26 (whole-repo
  failures make `packages.Load` itself fail), covered by a unit test. The compiler's block of errors is dropped
  from display when the package has parse or type errors of its own, and kept when it is the only clue; all
  other errors show with `-v`. Statuses drive the index summary,
  warnings on results from incomplete packages and flags on eval tasks; in M3, keep-last-good
  (`ok`/`type_errors` replace facts; `parse_error`/`load_failed` keep the last good ones and mark them stale).

## 2026-12-11 — Symbol rows (M1 step 2)

- Signatures are the declaration as written, minus its body; types show only their header, since fields have
  rows of their own. They are for an agent to read, so plain beats fully qualified. A const's signature also
  shows its value, worked out by go/types (`const Warn Level = 3`); added 2026-12-12.
- Doc is the comment directly above; fields, vars and consts also take their end-of-line comment (vars and
  consts added 2026-12-12, so `Debug Level = iota // most detail` keeps its note).
- Hash: SHA-256 of the declaration's source including its doc comment, first 16 hex characters.
- `init` functions: `<pkg>#init@<file>`, then `#2`, `#3` in the same file. Unique, deterministic and readable,
  not stable; safe because nothing references an `init` (design.md § Symbols). Hashing the body was rejected.
- Named types that are neither struct nor interface (including aliases) get kind `type`.
- Method lists for the implements pass are left to step 4.
- Extraction runs in parallel (`errgroup`, one goroutine per CPU); `extract` is pure, and `-race` checks it.
  To keep it pure, `load` keeps the bytes each file was parsed from (`Package.Sources`) for signatures and hashes.
- Types from other packages print with their package name, as written (`var Client *http.Client`); float
  constants print in decimal (`= 0.75`). Lines ignore `//line` directives, so they always match `File`.
  (2026-12-13, from review.)

## 2026-12-11 — Direction for the implements pass (M1 step 4, M3)

Storing method sets is where this ends up; step 4's measurements decide when to switch, not whether.

- **What implements needs:** each interface's full method set (embedded interfaces included); each type's full
  method set for both `T` and `*T`, including methods promoted from embedded types, which may live in other
  packages; signatures fully resolved so they compare across packages (`auth`'s `(*Token, error)` equals `db`'s
  `(*auth.Token, error)`). No bodies.
- **What can flip a pair:** an interface's methods change; a type's methods change; an embedded type's methods
  change while the type's own package is untouched; types or interfaces are added or deleted.
- **Options.** A: `types.Implements` on the loaded packages (M1). B: store full method sets with comparable
  signature fingerprints, computed with go/types at extract time; staleness through embedding relies on M3's
  exported-API-hash cutoff re-extracting importers. C: on each M3 update, load every package's type summaries in
  one `packages.Load` call and use `types.Implements`. Types from separate `Load` calls cannot be mixed, so
  keeping old packages in memory and reloading only the changed ones is ruled out.
- **Evidence:** gopls moved from C-like to B-like, with a method-set index whose signatures are reduced to
  comparable fingerprints; generics are over-matched, then confirmed by the type checker. We can't import it,
  but we can follow its design.
- **Step 4's plan:** use A (or C) in M1; measure C's summaries-only load on a large repo; test B against
  `types.Implements` as the oracle.
- **Shape of B** (2026-12-13): follow gopls's global implementations index
  (`golang.org/x/tools/gopls/internal/cache/methodsets`). Each method gets a fingerprint, a string of its name
  and full type such that equal fingerprints mean identical method types. Each fingerprint is hashed to one bit
  of a `uint64`, and a method set's mask is the OR of its bits. "Could T implement I" is then a subset check
  (`I_mask & T_mask == I_mask`) followed by an exact fingerprint comparison. Its design notes (go.dev/cl/452060)
  say one 64-bit mask is already effective. `types.Implements` stays the test oracle.
- **Measured in step 4** (2026-12-13, x/tools v0.52.0, 216 packages, warm): option A's pass takes 2.6 ms
  (50 interfaces, 796 types; the method-Id index cuts 39,800 pairs to 341 candidates). Option C's load of type
  summaries only (`NeedName|NeedTypes`) takes 240–270 ms against 285 ms for the full load, since `go list
  -export` dominates both, and gives 688 rows instead of 1,020: each package's export data brings its own copies
  of the types it imports, so matches across packages are missed. C is neither cheap nor complete as written;
  M3 should go to B.

## 2026-12-13 — Specialist reviewers before each pull request

Three read-only reviewers in `.claude/agents/` run once per pull request, not per commit, after `make check`
passes: `review-correctness` (bugs, spec mismatches, nondeterminism, broken design rules), `review-scope`
(over-engineering, work outside the plan, unneeded abstraction, dependencies without a decision) and
`review-harness` (docs, contracts and decisions still matching the code; agent legibility). Each starts as a
fresh subagent with only the base commit, the plan and one line on the change's purpose, so it judges the change
rather than the conversation that produced it. They never re-check what `make check` covers.

Reviews are kept light: each reads only the docs it needs, reports at most 5–6 findings, and "no findings" is a
valid answer. Findings are rated blocker / should / nit. A bug that only an extremely unlikely input triggers is
a nit, reported for awareness and not fixed, unless it points to a larger underlying problem or its fix is tiny
and helps beyond that case. The lead agent checks every finding against the code, fixes what it agrees with and
gives the owner one list. Correctness runs on Opus, the other two on Sonnet. Findings that keep coming back are
offered to the owner as `internal/repocheck` rules.

## 2026-12-13 — Uses and body words (M1 step 3)

- Uses come from bodies and initializers, and also from the types named in signatures, fields, interface methods
  and type declarations (`func Parse(...) (*Token, error)` uses `Token`); receivers are excluded. This extends
  design.md's "walk the body", so "who uses `Token`" finds functions that only take or return one. They are
  `other`: a separate `type_ref` kind changes no M1 answer, since callers and callees never read a type mention
  (of the `other` uses they read only value references to funcs and methods, step 6). Revisit if step 9's eval
  shows agents need it.
- `iface_call` is decided from the called method object (declared in an interface, or a type parameter's
  constraint), not from `Selections[sel].Recv()`: through an embedded interface field (`s.Get` on
  `struct{ auth.Store }`) the receiver is the struct, but the call dispatches through the interface.
- In `var a, b = f(), g()` value *i* belongs to name *i*; a single multi-value call belongs to every name it has
  a value for; uses under a blank var or const name `_` are dropped, since there is no symbol to own them. A
  blank struct field (`_ noCopy`) has no row either, so its type's uses belong to the struct.
- One row per occurrence, duplicates allowed: M2 uses the counts as edge weights.
- Uses of symbols outside the module are dropped and counted per package; the index summary shows the count. "In
  the module" means a package of the module (`load.Result.InModule`, which lists all of them even after loading
  only some), not the module path as a prefix: a nested module with its own go.mod is a dependency.
- Body words are a field on `Symbol`, written to the search table, not the symbols table; step 5 deferred that
  table to step 7, so until then they stay in memory.
- One splitter for identifiers, string literals and comments: on anything not a letter or digit, then on case
  changes (`"JSONDecoder failed"` → `json decoder failed`). The plan first split literals and comments on
  punctuation only; one rule is simpler and finds camel-case names quoted in messages and comments.
- Goldens become one per fixture (`*.facts.golden`), each symbol's block listing its uses and body words.
  Replaced in step 5 by goldens of the whole index (`*.index.golden`).

## 2026-12-13 — Implements and dispatch (M1 step 4)

- `link` imports `extract` and uses its exported ID builder, so dispatch targets get exactly the IDs `extract`
  gave the methods (promotion, `Origin`, duplicate declarations). Rejected: a separate ID package, which would be
  one more package allowed to hold analyzer objects.
- Only module interfaces and module types. Skipped: empty interfaces, constraint interfaces (not method sets),
  generic interfaces (they match nothing until instantiated; tech debt), aliases (they repeat their target).
  Generic types are kept. Interfaces from outside the module are left out: calls to them are dropped in step 3,
  so their dispatch rows would join nothing.
- A dispatch row starts from the interface method object's ID (the interface that declares the method, as
  calls resolve in step 3) and ends at the method that runs, promoted or not. A method whose target is itself an
  interface method (it comes from an interface the struct embeds) gets no dispatch row; the struct's own methods
  still do. Targets outside the module are dropped and
  counted. Rows are de-duplicated.
- No flag for "only `*T` implements". One row type, `model.Implements{Rel, From, To}`, for both kinds.
- Candidates come from a method-name index built from the start, as in x/tools' CHA
  (`go/callgraph/internal/chautil`): each type's `*T` method set keyed by `types.Func.Id()` (unexported names
  carry their package, so they never collide), then `types.Implements` confirms.
- `link` has its own goldens (`*.links.golden`): goldens belong to the producing package, and `extract`'s tests
  cannot import `link`. Replaced in step 5 by the index goldens in `indexer`.

## 2026-12-14 — Save (M1 step 5)

- **In-place updates with WAL** (owner, 2026-12-14; replaces this step's first plan, a temp file renamed over
  `index.db` with the rollback journal). `store` updates `index.db` itself, in WAL mode, in one transaction:
  readers see the old index or the new one, never a mix, and a failure rolls back. A full write drops the
  tables and recreates them, inserts, and builds the indexes last, so a schema version mismatch needs nothing
  more; a file with tables but no `meta.schema_version` is refused, not emptied (`--index` may name any file). M3
  replaces only the changed packages' rows (`replacePackage`: symbols by `pkg`, uses by `owner_pkg`, their search
  rows from step 7) and rewrites the global `implements` rows. The file is never deleted or renamed: renaming or unlinking a database that readers hold open is
  undefined, because journal and WAL files are found by name (sqlite.org/howtocorrupt.html § 2.5). Readers open
  read-only (no `immutable=1`, since the file changes) and use one short read transaction per query, so
  checkpoints are not held back; an occasional VACUUM or full rebuild reclaims space.
  - *Why:* the write cost follows the change, not the repo (a full write of x/tools is ~200 ms and 25 MB and
    grows with the repo, which works against M4's live freshness); the schema already supports it (`owner_pkg`,
    `pkg`, now indexed); one file keeps queries and FTS5's BM25 statistics whole. Done in M1, not M3, so step
    6's readers are built against the final storage. Cost: a full write is ~55 ms slower than by rename on
    x/tools (WAL writes each page twice; two more indexes).
  - *Rejected:* rename-replace of the whole file (every write costs the whole repo, and WAL is unsafe with it);
    one SQLite file per package, as clangd's per-file shards and Zoekt's shards do: queries would span many files
    but ATTACH allows 10 by default and 125 at most (x/tools has 216 packages), and each file's FTS5 table keeps
    its own BM25 statistics, so scores would not compare across files (Lucene merges them across segments).
- Edge columns are `from_id` / `to_id`, not `from` / `to`, which are SQL keywords.
- The search table and search documents come in step 7, with the schema version bumped then. Until then body
  words are extracted but not stored.
- `implements` has no `owner_pkg` column: the table is always rewritten whole, so being in it marks a row global.
- File facts (hash, size, modification time) are recorded by `load`, which already reads each file.
- Goldens are of `store.Dump`, per fixture, in `indexer` (`*.index.golden`), replacing extract's and link's
  goldens; their targeted tests stay.
- The index lives at `~/Library/Caches/compass/<first 16 hex of SHA-256 of the absolute root>/index.db`;
  `--index` overrides it.
- One symbol row per ID. Code that does not compile can declare one ID twice (a field and a method of one name,
  common while a field becomes a getter; an interface method written twice); `extract` keeps the first in file
  order and drops the second with its uses, rather than failing the whole index on the uniqueness of `symbols.id`.
- A file's modification time is recorded only when it is older than the start of the load; otherwise it is 0
  (unknown). go/packages reads the bytes before compass can stat the file, so a save in between would pair a new
  time with old bytes, and M3 would take the file as unchanged. A file go/packages did not parse is stat'ed and
  then read, under the same rule. Size is the length of the bytes hashed.
- In code that does not compile, a use of the dropped declaration of a duplicated ID points at the kept row
  (a call to the method `F.Get` reaches the field `F.Get`): the ID is all a use records, and other packages'
  uses cannot tell the two apart. Accepted for code mid-edit; the next clean index corrects it.
- `store` opens every database through a `file:` URI: the driver cuts a plain file name at its first `?`, and
  drops SQLite's URI parameters from it.

## 2026-12-14 — Design for repositories much larger than x/tools

The owner: "never assume small codebases for this project." x/tools (~9k symbols, ~58k uses) is the largest
repo measured so far, not the target. Every plan states its design's memory and time cost at 10–50× x/tools'
size, and the step that builds it measures what it can on x/tools to replace the estimates. Added to AGENTS.md's
working agreements.

## 2026-12-14 — Structural queries (M1 step 6)

- `store` streams rows to callbacks, in a fixed order, and `graph` builds the Snapshot as they arrive. The whole
  row list and the Snapshot never exist together; signatures, docs and (from step 7) body words stay in SQLite
  and are read for the one symbol that needs them.
  - *Rejected:* `store.Read` returning a whole `model.Index` (every row and string in memory at build time, ~2×
    the Snapshot).
- Edges are CSR from the start: one flat array per direction with offsets, about 16 bytes an edge (`other`,
  `file`, `line` as int32, `how` as a byte), file paths interned. Implements and dispatch are CSR too. Only the
  edges queries read are loaded: calls, interface calls, and value references to funcs and methods.
  - *Rejected:* `[][]Edge` with a string file per edge (~2× the memory at scale; would be rewritten later).
- Every ID a kept edge or a symbol's parent names gets a node, with or without a symbol row (`HasRow`), so edges
  into packages that failed to load are kept. An `other` use whose target has no row is dropped with no node:
  its kind is unknown, so it cannot be shown to be a value reference.
- Names resolve in five exact, case-sensitive tiers, most specific first: full ID, ID without the module,
  `pkgname.Rest`, the part after `#`, the last name. The first tier with any match decides: one match is the
  answer, several return the candidates. It never falls through to a vaguer tier to find a unique match.
- `callers` includes value references (an `other` use whose target is a func or method, such as
  `mux.HandleFunc("/login", s.HandleLogin)`) by default, marked "as value"; `-calls-only` leaves them out.
  `callees` includes them only with `-values`. A value reference to an interface method (`i.M`) is treated like
  an interface call: callees follow its dispatch, and it is a caller (as value, via `I.M`) of each method it
  dispatches to. Field reads and type mentions are in neither; general references remain an open M1 decision.
- Callers or callees of something that is not a func or method is an error suggesting `symbol` /
  `implementations`.
- Depth has no maximum: the walk is breadth-first and stops at the 50-result cap; default depth 1; a visited set
  stops cycles; paths are shown at depth > 1.
- (Amended 2026-12-15.) The walk finishes the level that reaches the cap (it must be whole to sort by ID) and
  stops there, rather than walking every level to count what was cut: at 50× x/tools a deep walk from a hub
  would visit most of the graph to print one number. "… N more" counts what that level cut and is exact when no
  level remains (depth reached or an empty frontier). Otherwise the next level is probed up to its first new
  hit; finding one adds it to N and prints "… N+ more". A "+" appears only when more hits are known to exist.
  A level with no new hit ends the walk, since the walk only goes on from new hits.
- `render` gets its first code in this step. `symbol` reads source from disk under the freshness rule below
  (2026-12-16).
- Output (settled in commit 3, the goldens show it): IDs without the module path; callers and callees as a tree,
  each deeper result under the one it was reached from (and, under an interface call, naming the
  implementation it was reached through); sites grouped by file; the cap as "… N more" / "… N+ more". The MCP
  form and its budgets remain open (step 8).

## 2026-12-16 — Explore (M1 step 7)

- The word splitter moves to a new leaf package, `internal/words`, with the query's word list beside it. `query`
  may not import `extract`, and both must split text by one rule, or a search for `HandleLogin` misses
  `handle login`.
  - *Rejected:* the splitter in `model` (it holds data only); a copy in `query` (two rules drift).
- Search documents are built in `extract` and travel in `PackageFacts.Docs`, so M3 rebuilds a package's documents
  with its other facts.
  - *Rejected:* building them in `store` at write time (logic in storage).
- `type` symbols (other named types and aliases) get a document too. Nothing folds into it: only structs have
  fields and only interfaces have interface methods, and a type's methods have documents of their own.
- Every document column is `words.Split` output, signature and doc included, so `HandleLogin` written in a
  comment is found by `handle login`. A field's or interface method's signature (name and type) and comment
  are added to its parent's doc.
  - *Rejected:* FTS5's tokenizer on the raw text (it indexes `HandleLogin` as one word, `handlelogin`).
- `symbols_fts` is a contentless FTS5 table with `contentless_delete=1`: the inverted index only, a third of the
  size (1.9 MB against 6.1 MB on x/tools), and a package's rows can still be deleted for M3. Nothing is displayed
  from it. `Dump` prints each document's stored tokens from an `fts5vocab` instance table, so the goldens show
  stemmed tokens (`expir`), which is what a query matches.
  - *Rejected:* a normal FTS5 table with an ID column (text stored twice); external content pointing at
    `symbols` (its columns are not the document's).
- A document's rowid is `symbols.num`, a new `INTEGER PRIMARY KEY`; `id` becomes `TEXT NOT NULL UNIQUE`. `num`
  is assigned by SQLite, never leaves `store`, and is left out of `Dump`.
  - *Rejected:* linking to the implicit rowid of `symbols`. SQLite documents that `VACUUM` may renumber rowids
    of a table with no `INTEGER PRIMARY KEY`, and an occasional `VACUUM` is allowed (2026-12-14). A test on
    SQLite 3.54.0 did not renumber, so this is prevention, not a bug seen.
- Stemming is `porter unicode61`: `explore` takes plain-English descriptions where word forms vary (`expired`
  must find `Expires`), and it is built into SQLite. Known costs: it merges generate / generic / general, and
  misses expiry / expired and handler / handle. It is applied at index time, so changing it rebuilds the search
  table. Step 9's eval can compare it with no stemming.
  - *Rejected:* no stemming (`expired` misses `Expires`); trigram (bigger and noisier; agents have grep for
    substrings); Snowball or a lemmatizer (not built into SQLite).
- Stopwords are a small fixed English list in `words`, applied to the query only. Documents keep every word
  (about 0.27 MB on x/tools), so the list can change without re-indexing. Without it, "login fails when the
  token is expired" ranks `ErrNotFound` first on `shop`. Repeated query words are dropped, keeping the order
  they first appear in. A query of only stopwords uses all its words, still without repeats.
- Results are in rank order, not grouped by file as the design first said: grouping reorders the ranking the
  eval measures, and 20 results rarely share files.
- The terminal takes up to 20 hits (`-n`) and budgets 2,000 estimated tokens (`-budget`) by default.
  Each token allows four Unicode characters, including the heading, separators and omitted count.
  A hit whose source does not fit gets one line. When a line no longer fits, "… N more" counts the rest.
  Omit the heading if necessary to fit the count. If the count itself cannot fit, print "…".
- `symbol` and `explore` hash the bytes they use for source so an editor save between checking and reading
  cannot substitute different lines. For files without source in the result, matching size and known mtime
  skip the read. Otherwise the hash decides. Missing files, failed checks and hash mismatches mark hits
  stale and suppress source.
  - *Rejected:* mtime alone (a checkout or `touch` marks everything stale) and reading every hit's file
    even when metadata suffices.
- The schema doc is generated from `store/schema.go` with a check, before the schema version goes to 3.

## 2026-12-20 — Launch Claude Code reviewers with their named agents

Use `claude --agent <reviewer-name>` for each Claude Code review, including ad hoc reviews. Each session
loads its own instructions and inherits the available tools. A fixed tool list previously excluded Bash,
preventing reviewers from inspecting the diff or running focused tests. Normal permissions still apply,
and reviewers leave repository files untouched.
