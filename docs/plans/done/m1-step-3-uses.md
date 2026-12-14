# M1 step 3 — Uses and body words

**Status: done 2026-12-13.**

## Goal

For each symbol, record what it uses (`from → to`, file, line, how) and the words in its body, so later steps
can answer "who calls X" (step 6) and score keyword search on bodies (step 7). Nothing is stored yet (step 5).

Check (from docs/design.md § Step 3): `HandleLogin` produces exactly these 7 uses:

```
→ auth#Parse          handler.go:16  call
→ auth#Token.Valid    handler.go:20  call
→ auth#ErrMalformed   handler.go:21  other
→ api#Server.Store    handler.go:23  other
→ auth#Store.Get      handler.go:23  iface_call
→ auth#Token.UserID   handler.go:23  other
→ auth#Token.UserID   handler.go:27  other
```

## What gets built

| Where | What |
|---|---|
| `internal/model` | `Use{From, To SymbolID; File string; Line int; How How}` with `How` ∈ `call`, `iface_call`, `other`. `PackageFacts` gains `Uses []Use` and `ExternalUses int`; `Symbol` gains `BodyWords` (decision 6) |
| `internal/extract` | a second walk over each symbol's body (and, per decision 1, its signature or type), reading `TypesInfo.Uses`; a word splitter for body words |
| `internal/indexer`, `cmd/compass` | the summary line counts uses and the external uses dropped |
| `testdata/kinds` | a `uses` package with one of every use shape (below) |

### How uses are found

For each symbol, walk its node (see decision 1 for which node) and look up every identifier in `TypesInfo.Uses`:

```
object resolves to an ID (extract's existing objectID)?
    no  → skip (locals, parameters, builtins, package names, unresolved names in broken code)
    in the module?
        no  → count it as external, no row
        yes → row: (symbol being walked) → (ID), file:line of the identifier, how
```

`how` (checked against go/types, 2026-12-13):

- `call`: the object is a function or method and the identifier is the callee. The callee is the call's
  function expression with parentheses, generic instantiation (`Gen[T](x)`) and the selector (`a.b.F`)
  unwrapped down to one identifier.
- `iface_call`: as `call`, and the method's receiver is an interface. This also covers a method called on a
  type parameter (`v.String()` with `v S`, `S Stringer`), which go/types resolves to the constraint's method.
  The test is on the method object, not on `Selections[sel].Recv()`: the two differ for an embedded
  interface (`type Server struct{ auth.Store }`, then `s.Get(id)`), where `Recv()` is `*Server`, a struct,
  but the method is `Store.Get`, declared in an interface (decision 5).
- `other`: everything else. That includes a conversion (`ID(3)`, a type in callee position), a method value
  with no call (`f := tok.Valid`), a struct literal key (`Token{UserID: u}`, which resolves to the field), a
  promoted field (`w.ID` resolves to `Base.ID`), and a func-typed var or field being called (the use is of the
  var, and the call has no target we can name).

Anonymous functions are walked as part of their enclosing symbol. Rows are sorted by (from, file, line, to, how).

### Body words

Words come from every identifier in the body (resolved or not, locals included), every string literal and
every comment inside the body. All three are split by one splitter: on anything that is not a letter or digit,
then on case changes, with digits kept with their word (`HandleLogin` → `handle login`, `HTTPServer` → `http
server`, `sha256Sum` → `sha256 sum`, `"JSONDecoder failed"` → `json decoder failed`). All lowercased. Dropped: `err`, `nil`, `true`,
`false`, single letters and digit-only tokens. Repeats kept, in source order, space-joined (design.md § Search
documents). The splitter is the one step 7 will use for `name_words`.

Which symbols have a body: functions and methods (their block), vars and consts (their initializer). Types,
fields and interface methods have none.

### What `testdata/kinds/uses` covers

A direct call, a method call, an interface call, a call through an embedded interface field, a call on a type parameter, a generic call `Gen[T](x)`, a
conversion, a method value, a struct literal with keys, a promoted field, a closure, a func-typed var called, a
call into the standard library (dropped, counted), an `init` using something, a multi-name `var a, b = f(), g()`,
a blank `var _ I = (*T)(nil)`, and a body with a string literal and a comment.

## Decisions

1. **Where uses come from: bodies and initializers only, or also signatures and type declarations?** The
   design says bodies. But types named in a signature or a declaration are uses too: `func Parse(s string)
   (*Token, error)` uses `Token`; field `Server.Store auth.Store` uses `Store`; `type Handler func(*Token)`
   uses `Token`. Without them, "who uses `Token`" misses every function that only takes or returns one.
   Recommendation: also record them, as `other`, from the func, field, interface method or type that names
   them. Receivers are excluded, or every method would "use" its own type. The `HandleLogin` check doesn't
   change (its signature names no module types). About 15 lines.
   **Settled: record them as `other`.** A separate kind (`type_ref`) was considered: callers and callees only
   read `call`/`iface_call`, so it changes no M1 answer. Revisit if step 9's eval shows agents need it.
2. **`from` for var and const initializers.** In `var a, b = f(), g()`, value *i* belongs to name *i*. A single
   multi-value call `var a, b = f()` belongs to every name. A blank name (`var _ Store = (*MemStore)(nil)`, the
   usual "implements" assertion) has no symbol, so its uses are dropped. **Settled: as written.**
3. **One row per occurrence.** `tok.UserID` used twice on line 23 gives two identical rows: the counts become
   edge weights in M2's PageRank. There is no column number, so identical rows are allowed (step 5's table
   has no unique key on uses). **Settled: yes.**
4. **External uses: dropped and counted, per package.** "External" means the object resolves to an ID outside
   the module (standard library, dependencies). Locals and builtins aren't counted: they aren't symbols
   anywhere. The count shows in the summary: `…, 20 symbols, N uses (M external dropped) in …`.
   **Settled: yes.**
5. **`how` from the object, not from `Selections`.** The two do not always agree. Through an embedded
   interface (`type Server struct{ auth.Store }`, `s.Get(id)`), `Selections[s.Get].Recv()` is `*Server`, so a
   receiver check says `call`; the object is `Store.Get`, declared in an interface, so it says `iface_call`,
   which is right. The object also covers type parameters with no second lookup. The `uses` fixture has the
   embedded case so the choice is tested. **Settled: yes.**
6. **Where body words live: a field on `Symbol` (`BodyWords string`) or a separate list.** A field keeps a
   symbol's search text in one place for step 7 and costs nothing for symbols without a body (empty). A
   separate list keeps `Symbol` matching the symbols table exactly. **Settled: field on `Symbol`**; step 5
   writes it to the search table, not the symbols table.
7. **One golden per fixture.** Rename `shop.symbols.golden` / `kinds.symbols.golden` to `shop.facts.golden` /
   `kinds.facts.golden`, and add each symbol's uses and body words to its block:
   ```
   example.com/shop/api#Server.HandleLogin
     kind method  parent example.com/shop/api#Server
     ...
     use  → example.com/shop/auth#Parse  api/handler.go:16  call
     use  → ...
     body tok auth parse raw ...
   ```
   Everything about a symbol is reviewed in one place, and step 5's `store.Dump` replaces it later.
   **Settled: yes.**

## Tests

| Test | Checks |
|---|---|
| `extract`: HandleLogin | exactly the 7 uses above (the design's check, written out) |
| `extract`: goldens | shop and kinds, now with uses and body words |
| `extract`: targets exist | every use's `To` is a symbol row of the same module (catches ID drift between the two walks) |
| `extract`: splitter | a table: `HandleLogin`, `HTTPServer`, `userID`, `sha256Sum`, `ErrNotFound`, a literal with punctuation |
| `extract`: broken code | `TestBrokenCode` also checks uses: no panic, no row whose `From` or `To` is empty |
| `indexer` | shop's use count |

## Commit structure

Each commit is self-contained, about 100–200 lines of logic (tests and fixtures not counted), and left
uncommitted for the owner to review before the next one starts.

| # | Contents | Logic size | Check on its own | Why the cut is here |
|---|---|---|---|---|
| 0 | This plan, its decisions entry, design.md updates per the decisions | docs only | `make check` | Settles what is built before any code |
| 1 | `model.Use`; the uses walk with `how`, external counting, decisions 1–2; `testdata/kinds/uses`; goldens renamed and gaining `use` lines; the HandleLogin, targets-exist and broken-code tests | ~170 | HandleLogin test, and the goldens read by the owner | Uses are what step 6 answers from, and the goldens show every shape in one diff |
| 2 | The splitter and body words (identifiers, literals, comments, noise); goldens gain `body` lines; the splitter table test | ~110 | the splitter test and the golden diff | Separate concern, only for search; its review is about words, not graph edges |
| 3 | Indexer summary counts uses and external drops; runs on this repo and x/tools (timings against step 2); tick step 3; move this plan to `done/` | ~30 | the step check plus timed runs | Scale, as in step 2 |

## Not in this step

Implements and dispatch (step 4); storing anything (step 5); search documents and `name_words` (step 7, which
reuses the splitter); finer `how` roles (read/write/type mention, deferred by the design); test files.

## Log

- 2026-12-13: pre-PR review (Codex gpt-6.3-astra and Claude Opus, all three reviewers each): module
  membership no longer depends on which patterns were loaded, plural acronyms split as one word (`IDs` → `ids`),
  a multi-value initializer is shared only with names it has a value for, blank-field and embedded-member uses
  moved into `field`/`ifaceMethod`, docs updated.
- 2026-12-13: commit 3 built; step done. `compass index testdata/shop` prints `example.com/shop: 4 packages (4 ok),
  20 symbols, 32 uses (7 external dropped)`, and the HandleLogin test passes. x/tools v0.52.0: 9,428 symbols,
  57,579 uses (27,001 external dropped) in ~315 ms warm (step 2: 287 ms). Extraction alone went from 2–4 ms to
  24–30 ms in parallel; loading still dominates. This repo: 158 symbols, 447 uses.
- 2026-12-13: commit 2 reviewed (Codex, gpt-6.3-astra): unresolved names tested in body words, the splitter
  rule recorded in decisions.md, docs brought up to date.
- 2026-12-13: commit 2 (body words) built. Literals and comments are also split on case changes (one splitter
  for everything), a small widening of the rule above.
- 2026-12-13: commit 1 (uses) built: HandleLogin check passes; goldens renamed to `*.facts.golden`.
- 2026-12-13: reviewed (Codex, gpt-6.3-astra): module membership by package not prefix, blank fields, arity
  in broken specs, parenthesized types, typeUses folded into typeSpec.
- 2026-12-13: plan drafted. Decisions 1–7 settled with the owner; decision 5's reasoning corrected (embedded
  interface) and that case added to the fixture.
