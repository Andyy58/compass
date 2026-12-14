# M1 step 4 — Implements and dispatch

**Status: done 2026-12-13.**

## Goal

After every package is extracted, one global pass finds which module types implement which module interfaces,
and which concrete method each interface method can dispatch to. Step 6 joins these rows with step 3's
`iface_call` uses to answer "who calls `MemStore.Get`" through `Store.Get`. Nothing is stored yet (step 5).

Check (from docs/design.md § Step 4): `shop` gives exactly

```
implements     db#DBStore     → auth#Store
implements     auth#MemStore  → auth#Store
dispatches_to  auth#Store.Get → auth#MemStore.Get
dispatches_to  auth#Store.Get → db#DBStore.Get
```

## What gets built

| Where | What |
|---|---|
| `internal/model` | `Implements{Rel, From, To}` with `Rel` ∈ `implements` (type → interface), `dispatches_to` (interface method → concrete method) |
| `internal/extract` | exports its ID builder so `link` builds the same IDs (decision 1) |
| `internal/link` | `link.Implements(pkgs, inModule)`: the pass below, rows sorted and de-duplicated |
| `internal/indexer`, `cmd/compass` | link runs after extract; the summary counts both kinds of row |
| `testdata/kinds/impls` | one of every shape (below) |

### How the pass works (checked against go/types, 2026-12-13)

```
interfaces I = module package-level named interfaces that
               have at least one method, are a plain method set (not a constraint like ~int | ~float64),
               and are not generic
types T      = module package-level named non-interface types, not aliases; generic ones included
index        = for each T, every method in *T's method set (which holds T's too), keyed by types.Func.Id()
               (the name, plus the package for an unexported one, so same-named unexported methods of two
               packages never collide) → the types that have it
for each I:
    candidates = the types under every one of I's method Ids (start from the shortest list)
    for each candidate T:
        if types.Implements(T, I) or types.Implements(*T, I):   (confirms: names don't compare signatures)
            row: implements T → I
            for each method M in I's full method set (embedded interfaces included):
                target = the method *T actually runs (method set lookup; may be promoted)
                skip if target is itself an interface method (T embeds an interface)
                row: dispatches_to (M's ID) → (target's ID)
```

What the probe showed:

- **Pointer receivers:** `ByPtr` with `func (*ByPtr) Get` implements only through `*ByPtr`. The row says
  `ByPtr implements Getter`, no flag (decision 4).
- **Promoted methods:** `Promoted struct{ Base }` implements `Getter` through `Base.Get`; the dispatch target is
  `Base.Get`, the method that runs.
- **Embedded interface in a struct:** `EmbedsIface struct{ Getter }` implements `Getter`, but the target is
  `Getter.Get` itself, which is abstract: the implements row is kept and the dispatch row skipped.
- **Interface embedding:** `ReadCloser interface{ Reader; Close() }` has `Read` declared on `Reader`. A call
  `rc.Read()` resolves to `Reader.Read` (step 3), so the dispatch row's `From` is `Reader.Read`, the ID of the
  method object, never `ReadCloser.Read`. The same row also comes from `T implements Reader`; rows are
  de-duplicated.
- **Empty interfaces:** every type implements `interface{}`; skipped (already decided in design.md).
- **Constraint interfaces** (`~int | ~float64`): not method sets, cannot be implemented as types; skipped.
- **Generic types:** `*List[T]` with `Len() int` implements `Lener`; kept. **Generic interfaces**
  (`Getter[T]`) match nothing until instantiated; skipped, logged as tech debt (decision 2).
- **Aliases:** `type Alias = ByVal` would repeat `ByVal`'s rows under another name; skipped.

### What `testdata/kinds/impls` covers

A value-receiver and a pointer-receiver implementation, a method promoted from an embedded struct, a struct
embedding an interface, an interface embedding another (the shared method de-duplicated), a type implementing
two interfaces, an empty interface, a constraint interface, a generic type implementing a plain interface, a
generic interface, an alias, and a method promoted from a standard-library type (`struct{ *bytes.Buffer }`
satisfying a module `Writer`), whose target is outside the module.

## Decisions

1. **Where ID building lives.** `link` must build the same IDs as `extract` (a dispatch target promoted from
   `Base` is `Base.Get`; `funcID`'s `declaredOn` and `Origin` handling must match exactly, or step 6's joins
   miss). The layer table says `link → model, load`.
   - A (recommended): allow `link → extract` and export a narrow `extract.IDs` (`NewIDs()`, `(*IDs).Of(obj)`).
     One line in the layer table; extract stays pure.
   - B: move `ids.go` into a new package (`internal/symid`) used by both. Cleaner name, but one more package,
     doc.go and table rows, and design rule 1 ("objects never leave extract and link") gains a third package.
2. **Which interfaces and types.** Module interfaces only, with the skips above; module types only. Interfaces
   from the standard library and dependencies (`fmt.Stringer`, `io.Reader`) are left out: calls to them are
   dropped as external in step 3, so their dispatch rows would join nothing, and `implementations(T)` listing
   `io.Reader` is a nice-to-have for step 9's eval to argue for. Generic interfaces skipped (tech-debt line).
   Recommendation: yes.
3. **Dispatch targets outside the module** (a method promoted from an embedded `*bytes.Buffer`): dropped and
   counted, as external uses are. Keeping them would make callees show stdlib methods that `callees` never shows
   elsewhere. Recommendation: drop and count; the summary shows it.
4. **No pointer flag** on implements rows. Whether `T` or only `*T` implements matters little to "who can run
   here"; the method's own signature shows its receiver. Recommendation: no flag; add it if step 9 shows a need.
5. **Model shape:** one struct `model.Implements{Rel, From, To}` for both kinds, matching step 5's single
   `implements` table with a kind column. `link` returns one sorted slice; `PackageFacts` is untouched since the
   rows are global. Recommendation: yes.
6. **Goldens:** goldens are per producing package (ARCHITECTURE.md § Testing), and `extract`'s tests cannot
   import `link` (that would cycle). So `link` gets `testdata/shop.links.golden` and `kinds.links.golden`, one
   line per row. Recommendation: yes.
7. **M3 measurement.** decisions.md (2026-12-11) says step 4 measures option C, a summaries-only reload of every
   package, on a large repo. Commit 2 times `packages.Load` with names and types only (no syntax, no TypesInfo)
   on x/tools against the full load, and records the numbers in decisions.md. Nothing ships from it.
   Recommendation: yes.
8. **Prefilter by method name from the start** (owner's change). Build the method-name index above in commit 1,
   not only if the pass turns out slow; key it by `types.Func.Id()`. Settled.

All of 1–8 settled 2026-12-13: 1 A, 2–7 as recommended, 8 as the owner set it.

## Cost

The method-name index (decision 8) means `types.Implements` runs only for types that have every method name an
interface needs, as in x/tools' CHA (`go/callgraph/internal/chautil`). Commit 2 still counts types, interfaces
and `Implements` calls on x/tools and times the pass.

## Tests

| Test | Checks |
|---|---|
| `link`: shop | exactly the 4 rows above (the design's check) |
| `link`: goldens | shop and kinds rows, one line each |
| `link`: ends exist | every `implements` row joins two type rows, every `dispatches_to` row an interface-method row to a method row, as extracted (catches ID drift between extract and link) |
| `link`: iface calls join | every `iface_call` use in shop has a dispatch row from its `To` |
| `link`: broken code | `testdata/broken` and the step 2 temp module: no panic, packages without types skipped |
| `indexer` | shop's counts |

## Commit structure

Each commit is self-contained, about 100–200 lines of logic (tests and fixtures not counted), and left
uncommitted for the owner to review before the next one starts.

| # | Contents | Logic size | Check on its own | Why the cut is here |
|---|---|---|---|---|
| 0 | This plan, its decisions entry, design.md and ARCHITECTURE.md updates per the decisions | docs only | `make check` | Settles what is built before any code |
| 1 | `model.Implements`; exported ID builder; the link pass with its method-name index, skips and de-duplication; `testdata/kinds/impls`; link goldens; the shop, ends-exist, iface-join and broken-code tests | ~150 | the shop test, and the goldens read by the owner | The whole pass and every shape in one reviewable diff |
| 2 | Indexer runs link; summary counts rows and dropped targets; x/tools counts and timings; the summaries-only load measurement; tick step 4; move this plan to `done/` | ~40 | the step check plus timed runs | Scale and the M3 measurement, as in steps 2–3 |

## Not in this step

Storing rows (step 5); following dispatch in queries (step 6); stored method sets and fingerprints (M3, option
B); interfaces from outside the module; instantiating generic interfaces.

## Log

- 2026-12-13: pre-PR review (Codex gpt-6.3-astra and Claude Opus, all three each): `types.Implements`'s
  acceptance of types embedding an undefined type is confirmed with `types.Identical`; interfaces are checked for
  undefined types method by method; the endless-embedding guard walks unnamed structs and keeps chains that
  close (`Ring[T]` embedding `*Ring[T]`); docs brought in line.
- 2026-12-13: commit 2 built; step done. `compass index testdata/shop` prints `…, 2 implements, 2 dispatches
  (0 external dropped)`, and the shop test passes. x/tools: 317 implements, 703 dispatches; the pass takes
  2.6 ms (341 candidate pairs of 39,800), the whole run ~320 ms warm (step 3: ~315 ms). Option C measured and
  recorded in decisions.md (2026-12-11): barely faster than a full load and misses cross-package matches.
- 2026-12-13: commit 1 (link pass) built: shop gives exactly the 4 rows; kinds shows every shape in the plan.
- 2026-12-13: commit 1 reviewed (Codex, gpt-6.3-astra): types whose method sets expand forever
  (`struct{ *Node[[]T] }`) are skipped, as are interfaces naming undefined types; the method index reuses the
  method sets.
- 2026-12-13: decisions 1–7 settled as recommended; the owner added decision 8 (method-name index from the
  start) and a note for M3's stored method sets (decisions.md, 2026-12-11).
- 2026-12-13: plan drafted; go/types probed for pointer receivers, promotion, embedded interfaces, interface
  embedding, empty and constraint interfaces, generics and aliases.
