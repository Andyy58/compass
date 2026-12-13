# M1 step 2 — Symbols

**Status: approved 2026-12-11.** Decisions 1–3 and 6 as recommended, 4 as settled by the owner; 5 (defer method lists to step 4) as recommended, settled by the owner.

## Goal

For each loaded package, produce its symbol rows: every top-level function, method, type, var and const, every
struct field and every interface method, each with a stable ID, its location, signature, doc comment and a
content hash. Nothing is stored yet (step 5); rows live in memory.

Check (from docs/design.md § Step 2): `shop` gives exactly the 20 symbols in the design.

## What gets built

| Where | What |
|---|---|
| `internal/model` | The first real types: `SymbolID`, `Kind`, `Symbol`, and `PackageFacts` holding a package's symbols (uses and search documents join it in steps 3 and 7) |
| `internal/extract` | `Package(p load.Package, module string) model.PackageFacts`: walks the package's top-level declarations and builds symbol rows. Pure: one package in, its rows out |
| `internal/indexer` | runs `extract` on every package after `load`, in parallel, and adds the facts to its result |
| `cmd/compass` | the summary line gains a symbol count |
| `testdata/kinds` | a small fixture module with one of every declaration shape (below) |

### The symbol row

```go
type Symbol struct {
	ID        SymbolID // "example.com/shop/auth#Token.Valid"
	Kind      Kind     // func, method, struct, interface, type, iface_method, field, var, const
	Name      string   // "Valid"
	Parent    SymbolID // owning type for methods, fields and interface methods; "" otherwise
	Pkg       string   // "example.com/shop/auth"
	File      string   // "auth/token.go", relative to the repo root
	StartLine int      // first line of the declaration (not its doc comment)
	EndLine   int
	Signature string   // see decision 1
	Doc       string   // see decision 2
	Hash      string   // see decision 3
}
```

`type` is a new kind next to the design's list: named types that are neither structs nor interfaces
(`type ID string`, `type Handler func(...)`, aliases).

### How extraction works

Loop over each file's top-level declarations only, never inside bodies, so locals never come up:

```
func / method         → one row. A method's ID and parent come from its receiver's type name
                        (pointer or not, type parameters dropped: List[T].Push → List.Push)
type                  → one row; then
                          struct     → one row per field (embedded fields too, named by their type)
                          interface  → one row per method written in it (embedded interfaces are not
                                       expanded: their methods belong to the other interface)
                          other      → nothing more
var / const (group)   → one row per name; the blank name _ is skipped
import                → skipped
```

The ID is built from the analyzer's object for the name (`Defs`): its package path, plus the receiver's type
name for methods. Struct fields and interface methods take their parent's ID plus `.` and their name. Only
the fields of the declared struct itself are symbols, not fields of structs nested inside a field's type.

Rows are sorted by ID.

### What `testdata/kinds` covers

One package per group, each with a comment saying what it exercises: grouped and multi-name `var`/`const`
with a blank `_`, `iota`; a generic type with a method (`List[T].Push`); an alias and a named func type;
an embedded struct field and an embedded interface; a struct field with a line comment; two `init` functions
in two files; a method on a value receiver and one on a pointer receiver.

## Tests

| Test | Checks |
|---|---|
| `extract`: shop golden | `shop`'s 20 rows rendered as text, compared with `testdata/shop.symbols.golden` |
| `extract`: kinds golden | the same for `testdata/kinds`, so every declaration shape is pinned |
| `extract`: IDs resolve | every method's and field's parent is itself a row (no dangling parents) |
| `extract`: hash | changing only a function's body changes its hash; changing nothing keeps it |
| `indexer` | indexing `shop` returns 20 symbols across its 4 packages |

Golden files are rewritten with `make golden` after an intended change and reviewed as a diff. That target
moves from `indexer` to `./internal/...` so every package's goldens update with one command.

## Done when

- The shop golden has exactly the design's 20 symbols, and the owner has read both goldens.
- `compass index testdata/shop` prints `example.com/shop: 4 packages (4 ok), 20 symbols in …`.
- It runs on this repo and on `golang.org/x/tools`; timings logged, parallel against sequential.
- `make check` passes.

## Decisions (approved 2026-12-11)

1. **Signature text: the declaration as written, minus its body.**
   - Functions and methods: `func (t *Token) Valid(now int64) bool`.
   - Fields: `UserID string`.
   - Interface methods: `Get(id string) (*Token, error)`.
   - Types: the header only, `type Token struct` / `type Store interface` / `type ID string`, because the full
     body would duplicate the field rows.
   - Vars and consts: `var ErrMalformed error`, with the type worked out by go/types (the initializer is body,
     not signature). A const also shows its value, `const Warn Level = 3` (owner, 2026-12-12: the value is
     what an agent wants from a const).

   Whitespace inside is collapsed to single spaces. The alternative is go/types' own printing
   (`func Parse(s string) (*example.com/shop/auth.Token, error)`): fully resolved, but long and unlike the code
   the agent will read. Recommendation: as written.
2. **Doc: the comment directly above; for fields, vars and consts, also the comment at the end of the line.**
   `Expires int64 // unix seconds` gets doc `unix seconds`. In a grouped `var (...)`, a name with no comment of
   its own takes the group's comment only if the group declares one name. Recommendation: yes.
3. **Hash: SHA-256 of the declaration's source including its doc comment, first 16 hex characters.**
   Including the doc means a doc-only edit changes the hash, which is right: the search text and (M2) the
   embedding change with it. 16 hex characters (64 bits) is plenty for spotting a change and keeps dumps
   readable. A struct's hash covers its fields; a field's hash covers only its own line.
   Recommendation: yes.
4. **Several `init` functions: one symbol each, `<pkg>#init@<file>`, with `#2`, `#3` for further `init`s in the
   same file** (settled by the owner 2026-12-10). A package may have any number of `init` functions, so they need
   distinct IDs, and step 3 needs them as the "from" side of uses. The reason for this form is that it is unique,
   deterministic and readable, not that it is stable: an `init`'s ID can shift when another `init` is added to
   the same file. That is safe because nothing can call or reference an `init`, so no row in another package
   holds its ID, and its own outgoing uses belong to its package and are rewritten together with it. Hashing the
   body as the ID was rejected: identical bodies collide, every edit changes it, and it is unreadable.
5. **Defer "record each type's method list" to step 4.** The design mentions it here, but whether step 4 reads
   method sets from stored rows or from the loaded packages is still an open M3 decision, and step 2 doesn't
   need them. Recommendation: defer, and decide in step 4's plan.
6. **Extraction runs in parallel from the start** (`errgroup` with a limit of one goroutine per CPU,
   `golang.org/x/sync`, already in `go.sum`). It's about 15 lines, `extract` is pure so it's safe, and the
   race detector checks it on every `make check`. Timings on x/tools will show what it buys.
   Recommendation: yes.

## Commit structure

Each commit is self-contained, about 100–200 lines of logic (tests and fixtures not counted), and left
uncommitted for the owner to review before the next one starts.

| # | Contents | Logic size | Check on its own | Why the cut is here |
|---|---|---|---|---|
| 0 | This plan, its decisions entry, the design.md updates (the `type` kind, the `init` ID, the method-list deferral) | docs only | `make check` | Settles what is built before any code |
| 1 | `model` types; `extract`'s ID function (object → `SymbolID`, including methods on generic and pointer receivers, and `init`); a unit test listing every ID in `shop` | ~80 | `go test ./internal/extract/` | IDs are the decision hardest to change later (M3 depends on them), so they are reviewed alone |
| 2 | The declaration walk: rows with kind, parent, lines, signature, doc and hash; `testdata/kinds`; both golden files; the parent and hash tests; `make golden` covers all packages | ~180 | the two goldens, read by the owner | The core of the step. The goldens are the review: every row for every declaration shape, in one readable diff |
| 3 | `indexer` runs `extract` in parallel; the summary line counts symbols; runs on this repo and x/tools (parallel vs sequential timings); tick step 2; move this plan to `done/` | ~60 | the step check plus the timed runs | The first time extraction meets real code; separate so the goldens are reviewed before scale is |

## Not in this step

Uses and body words (step 3); implements and method sets (step 4); storing anything (step 5); search
documents (step 7); test files (`Tests: false`).

## Log

- 2026-12-10: plan drafted.
- 2026-12-11: approved. Signatures as written (less is more for the agent reading them).
- 2026-12-11: commit 1 (IDs) done.
- 2026-12-12: commit 2 (the walk, `testdata/kinds`, goldens) done. Owner added: vars and consts take their
  end-of-line comment as doc, and a const's signature shows its value.
- 2026-12-12: commit 3 done. Check: `compass index testdata/shop` → `4 packages (4 ok), 20 symbols`. This repo:
  13 packages, 122 symbols in 81 ms. `testdata/broken`: 9 symbols, no crash on parse or type errors.
  x/tools v0.52.0: 216 packages, 9,428 symbols in 287 ms warm (load alone was 289 ms in step 1). Extraction
  alone is 9–10 ms sequential, 2–4 ms parallel on 18 CPUs, so loading is the whole cost for now. Step done.
