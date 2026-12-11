# Tech debt

One line each: what the shortcut is, and what would retire it. Remove the line when it is paid.

- The schema is not yet written up from code → when `store` exists, generate `docs/generated/schema.md` from it
  and add a check that the file matches.
- The repo-rule check finds stdout writes by name (`fmt.Print*`, `os.Stdout`), not by flow: output passed through
  an `io.Writer` that happens to be stdout is not caught → tighten if one slips through.
- cgo packages are not handled: `load` lists `GoFiles`, and extraction will pair syntax trees with `CompiledGoFiles`,
  which differ when cgo generates files → handle cgo if a target repo needs it.
- Import cycles, and packages whose files declare different package names but still return syntax trees, may be
  given `ok`/`type_errors` instead of `load_failed` (their errors still show with `-v`) → add a fixture and a
  rule if a real repo hits one.
- No fixture reaches `load_failed` (Go 1.26 returns syntax trees for every failing package it lists); only a unit
  test on the status function covers it → add a fixture if a Go version or a mid-edit state (M3/M4) produces one.
