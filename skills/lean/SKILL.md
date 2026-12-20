---
name: lean
description: Minimize agent token burn and turn count without losing accuracy. Use when exploring unfamiliar repositories, reading large files, running verbose test or build suites, reviewing diffs, auditing transcripts, or managing long sessions across any coding agent.
license: MIT
metadata:
  author: Honkware
  version: "4.1.0"
---
# Token-Lean Engineering

Across $T$ turns, agent spend scales as $O(T^2)$ because prior tokens carry forward in the KV-cache prefix $P_t$. Never trade turns for bytes: adding 3 tiny exploration turns often costs more than 1 surgical compound read. The goal is **equal or fewer turns AND 80–95% fewer tokens**.

## Core Execution Laws

| Law | Rule |
|---|---|
| 1-turn compound reads | Prefer `lilskil orient` (1-turn `probe + calibrate + map`), `lilskil map --bundle "<query>"` (ranked symbols + verbatim bodies + callers in 1 call), `--slices "a:Sym,b:L10-L40"` (multi-file batch slice), and `--diff-impact [base]` (PR blast radius in 1 call) over sequential `map -> outline -> slice -> impact` chains. |
| Parallel DAG batching | Issue independent reads, searches, and checks in one turn; serialize only when step $k+1$ depends on step $k$. |
| Bounded reads & searches | On files `>250` lines (`>500` mandatory), slice by symbol or line range; after `>= 3` reads of the same file, pin one `--outline`. Never run unbounded recursive `rg`/`find` over `$HOME`, `Downloads`, `node_modules`, `dist/`, or lockfiles. |
| Cheapest-first + 1-turn verify | Run fast static check -> targeted test -> `lilskil filter -- <full_suite>` (or `lilskil check` for unified audit + validate + UI gate in 1 turn). |
| Reactive wakeup (zero polling) | Never run `sleep` loops or repeated status polls on background jobs, subagents, or CI. For GitHub Actions, run `timeout 480 gh run watch <id> --exit-status --interval 30` (falling back to `gh run list --workflow <file>` when `gh pr checks` returns GraphQL 403). |
| Subagent context firewall | Delegate broad sweeps (`>12K` expected tokens, `>=4` remaining turns) to a read-only subagent returning `file:Lstart-Lend` citations and verbatim signatures. Keep 1–2 known file lookups inline. |
| Prefix stability & anti-rot | Keep early turns, system rules, and tool sets immutable. Load `router` once per session (skip re-reading after compaction). At ~40–50 turns, task boundaries, or `>= 2` compactions, write a `<=15`-line handoff (or 4-block table for multi-PR ops) and start fresh. |
| Swarm & remote discipline | Cap concurrent write workers at `3-4` on disjoint scopes (up to `4-6` strictly disjoint read-only specialists), pin models upfront, batch multi-step SSH jobs into one detached idempotent script with JSON output, pass bounded timeouts on cloud CLIs, and never stop pre-existing unnamed cloud sessions. |

## Bundled Zero-Dependency Go CLI (`lilskil` / `scripts/lilskil.sh`)

```bash
# 1-turn cold-start repo onboarding (toolchains + voice + ranked map)
lilskil orient --repo .

# 1-turn compound context pack, multi-file batch slice, or PR diff blast radius
lilskil map --root . --bundle "<query>" [--max-tokens 2000]
lilskil map --root . --slices "a.go:Foo,b.go:L10-L45"
lilskil map --root . --diff-impact [origin/main]

# Ranked repo map, symbol outline, single slice, or blast-radius impact
lilskil map --root . [--focus "<dir>"] [--query "<terms>"] [--max-tokens 1500] [--format json]
lilskil map --outline "<file>"
lilskil map --slice "<file>:<symbol_or_Lstart-Lend>"
lilskil map --impact "<symbol_or_path>" --root .

# Failure-preserving Drain + Unicode progress-bar log filter (command or --stdin hook mode)
lilskil filter [--max-lines 80] [--raw-log "<path>"] -- <command...>
<noisy_cmd> 2>&1 | lilskil filter --stdin --max-lines 80

# Multi-harness JSONL transcript & BPE file profiler (Antigravity, Claude Code, Codex, Cursor, OpenCode)
lilskil profile --files "<paths...>" [--top 10] [--turns 20] [--format json]
lilskil profile --transcript "<session.jsonl>" [--top 10] [--format json]
```

## Native Quiet Flags

| Tool | Quiet invocation |
|---|---|
| `go` | `go vet ./...`, then `go test -run <Regex> ./pkg/...` |
| `cargo` | `cargo check -q`, `cargo test -q -p <crate> <filter>`, or `lilskil filter -- cargo test` |
| `pytest` | `pytest -q --tb=short -x <path>` |
| `vitest` / `jest` | `npx vitest run --reporter=minimal <file>` or `npx jest --silent <file>` |
| `rg` / `git` | `rg -l <pat>` or `rg -n --max-count 5 <pat>`; `git diff --stat` then `git diff -U2 -- <file>` |

## Deep References (Load on Demand)

- [Cache & Context Physics](references/cache-and-context-physics.md): per-provider KV-cache mechanics, observation masking, subagent math, 40-turn handoffs.
- [Localization & Edit Patterns](references/localization-and-edit-patterns.md): monorepo ranking, surgical slicing, quiet flags, Drain log filtering, transcript audits.