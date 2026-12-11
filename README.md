# compass (WIP)

Graph-based codebase context engine for coding agents, served over MCP. Builds a type-resolved symbol graph of
a Go repository and retrieves over it with BM25 + vector search, re-ranked by Personalized PageRank over the call
graph. An incremental indexer and background daemon keep it fresh within seconds of edits. Evaluated on SWE-bench
Go tasks.

Design: [docs/design.md](docs/design.md). Progress: [docs/plans/m1.md](docs/plans/m1.md).

## Development

```
make setup   # once: install the pre-commit hook
make check   # the gate: formatting, vet, staticcheck, repo rules, tests
```

Contributors and agents: start at [AGENTS.md](AGENTS.md).
