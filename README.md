# compass

Graph-aware code intelligence for Go, served to coding agents over MCP.

compass indexes a Go repository into symbols, uses and interface implementations resolved by the type checker,
stores them in SQLite, and gives agents tools to find code from a description (`explore`) and follow its
structure (`callers`, `callees`, `implementations`), including calls through interfaces that text search can't see.

Status: M1 in progress. See [docs/design.md](docs/design.md) for the design and
[docs/plans/m1.md](docs/plans/m1.md) for progress.

## Development

```
make setup   # once: install the pre-commit hook
make check   # the gate: formatting, vet, staticcheck, repo rules, tests
```

Contributors and agents: start at [AGENTS.md](AGENTS.md).
