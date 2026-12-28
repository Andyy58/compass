# Tech debt

One line each: what the shortcut is, and what would retire it. Remove the line when it is paid.

- The schema is written up by hand in docs/design.md, not generated from `store/schema.go` → generate
  `docs/generated/schema.md` from it, with a check that the file matches, before step 7 bumps the schema.
- The repo-rule check finds stdout writes by name (`fmt.Print*`, `os.Stdout`), not by flow: output passed through
  an `io.Writer` that happens to be stdout is not caught → tighten if one slips through.
- cgo packages are not handled: their syntax trees are parsed from cgo's generated files in the build cache, so
  their rows get an absolute, machine-specific `File` and about a dozen generated symbols (`_Cfunc_*`, some IDs
  with a build hash) → map those files back to the package's `GoFiles` through their `//line` directives and drop
  what has no source there, if a target repo needs cgo.
- Import cycles, and packages whose files declare different package names but still return syntax trees, may be
  given `ok`/`type_errors` instead of `load_failed` (their errors still show with `-v`) → add a fixture and a
  rule if a real repo hits one.
- Generic interfaces (`Getter[T]`) get no implements or dispatch rows, and a generic type implements a plain
  interface only when its declared methods already match (`*List[T]`'s `Len() int` does; `Box[T]`'s `Get() T`
  does not match `Get() int`, though `Box[int]` would): both match nothing until instantiated → instantiate
  against candidate signatures (as gopls over-matches generics, then confirms), if a target repo leans on them.
- `link.expandsForever` calls an embedding chain endless once it holds 8 different instances of one generic
  type, so a finite but longer chain loses its implements rows → replace the bound with gopls-style stored method
  sets (M3), which never expand embedded generics.
- At depth > 1, a hit reached from two predecessors in one level keeps only the first route's path and sites; the
  other routes' sites are dropped (the set of hits is still complete) → check in step 9's eval whether agents
  need the other routes; a cheap fix is an "also via N other paths" count on the hit.
- No fixture reaches `load_failed` (Go 1.26 returns syntax trees for every failing package it lists); only a unit
  test on the status function covers it → add a fixture if a Go version or a mid-edit state (M3/M4) produces one.
