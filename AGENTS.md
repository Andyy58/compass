# compass — guide for agents

compass indexes one Go repository into a graph of facts (symbols, uses, implements) and serves it to coding
agents over MCP: `explore` finds code from a vague description, and `callers` / `callees` / `implementations`
follow structure grep can't see, including calls through interfaces. Go, SQLite (FTS5), the MCP Go SDK. macOS.

The owner (Andy) makes the design decisions and reviews every step; agents write the code. This file is a map.
Read the document that covers what you are about to touch before you touch it.

| Read this | When |
| --- | --- |
| [ARCHITECTURE.md](ARCHITECTURE.md) | Before adding or moving code: packages, import rules, data on disk, testing |
| [docs/design.md](docs/design.md) | Before changing what is indexed, stored, searched or returned |
| [docs/decisions.md](docs/decisions.md) | To learn why something is the way it is; add to it when something is decided |
| [docs/plans/](docs/plans/) | The milestone tracker and the plan for the step being worked on |
| [docs/references/gotchas.md](docs/references/gotchas.md) | Before using go/packages, SQLite/FTS5 or the MCP SDK: traps already found |
| [docs/tech-debt.md](docs/tech-debt.md) | Known shortcuts; add one line when you take one |
| A package's `doc.go` | Before changing that package: what it owns, what it never does, notes for working there |
| [.claude/agents/](.claude/agents/) | Before opening a pull request: the reviewers to run (see Review before the PR) |

## Commands

```
make check    # gofmt, vet, staticcheck, repo rules, tests with -race — must pass before every commit
make fmt      # format all Go files
make test     # tests only
make golden   # rewrite golden files after an intended output change (review the diff)
make setup    # once per clone: install the pre-commit hook
go run ./cmd/compass <subcommand>
```

When `make check` fails, its message says which rule was broken and how to fix it. Fix the cause. Never weaken,
skip or delete a check to get past it; if a rule seems wrong, say so and propose the change to the owner.

## Hard rules (enforced by `make check`)

1. **Imports follow the table** in ARCHITECTURE.md § Layers. In particular: `extract` never touches storage,
   `query` never formats text, and only `indexer` knows the order of the pipeline.
2. **IDs are full-path strings** (`example.com/shop/auth#Token.Valid`). `model` never imports `go/types`;
   analyzer objects never leave `extract` and `link`.
3. **Stdout belongs to MCP.** Only `cmd/compass` and `internal/mcpserver` write to it. Log with `log/slog` to stderr.
4. **SQLite only in `store`.** No other package imports `database/sql` or the driver.
5. **No package-level state in `graph` or `query`.** Queries take a `Snapshot` argument.
6. **Every package has a `doc.go`** and appears in ARCHITECTURE.md's tables.
7. **Files stay under 500 lines** (tests excepted). Split by responsibility, not by line count.
8. **Docs stay a usable map:** this file stays under 100 lines, and every relative link in the docs resolves.

## Working agreements

- **Plan, then build.** Each milestone step gets a plan, `docs/plans/m<N>-step-<n>-<name>.md` (goal, approach,
  open questions, commit structure, progress log), that the owner approves before code is written. The commit
  structure orders the step into self-contained commits of about 100–200 lines of logic, each with its contents,
  size, own check and why the cut falls there. Build one commit at a time; the owner reviews each before the next. When the step's check passes,
  move it to `docs/plans/done/` and tick it in the milestone tracker (`docs/plans/m<N>.md`). Small changes need
  no plan file.
- **Stop at decisions.** When a choice is not settled by the docs (a schema change, a new dependency, a new rule,
  an output format), stop and ask the owner. Bring a recommendation and the alternatives.
- **Record decisions.** When the owner settles a question, add a dated entry to `docs/decisions.md` in the same
  change, and update `docs/design.md` or ARCHITECTURE.md if a rule changed. Rewrite what a new decision replaces
  rather than leaving both.
- **Each step ends at its check.** docs/design.md gives every M1 step a check; run it and show the output before
  calling the step done.
- **Keep output deterministic.** Sort before writing; never depend on map order.
- **Offer rules to the harness.** If something the owner says, or a mistake you made, looks like it should be a
  standing rule or check, ask the owner whether to add it. Do not add checks silently.
- **New dependencies need a decision entry** saying why it was not written by hand. Prefer the standard library
  and `golang.org/x`.
- **Design for repositories much larger than x/tools.** A plan states its design's memory and time cost at 10–50×
  x/tools' size, and the step measures on x/tools what it can.
- **Library docs:** use the Context7 MCP server for current go/packages, SQLite and MCP SDK docs rather than memory.
- **Never commit.** Leave every change uncommitted for the owner to review. Work on one branch per milestone
  step (`m<N>-step-<n>-<name>`); after review the owner commits, or asks you to, and a pull request is opened.
- **Claude Code reviews.** From the repo root, launch each reviewer in a separate session with
  `claude --agent <reviewer-name> -p "<review input>"` so Claude Code loads its definition. This also applies
  to ad hoc reviews. Inherit the full tool set, including Bash. Leave `tools` out of reviewer frontmatter
  and omit `--tools`. Allow Git inspection and focused tests as needed under normal permissions. Reviewers
  leave repository files untouched. If a command is blocked, report it and retry with the needed permission.
- **Review before the PR.** Once per pull request, not per commit: when the work is ready and `make check` passes,
  spawn `review-correctness`, `review-scope` and `review-harness` ([.claude/agents/](.claude/agents/)) in
  parallel, each as a fresh subagent with no conversation history. Give each only the base
  (`git merge-base main HEAD`), the plan file (or "none") and one line on what the change is for. Docs-only
  changes need only `review-harness`. Check every finding against the code before acting on it. Fix the
  blockers and shoulds you agree with. Then give the owner one list: what you fixed, what you disagree with and
  why, and the nits (for awareness only; they need no fix).
