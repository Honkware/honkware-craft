---
name: token-lean
description: Minimize agent token usage, quota burn, and turn count without losing accuracy. Use when exploring unfamiliar repositories, reading large files, running verbose test or build suites, auditing context or transcripts, managing long sessions, or when asked to save tokens or work lean.
---
# Token-lean engineering

Across $T$ turns, agent billing follows prefix-cache physics:

$$C = \sum_{t=1}^{T} \left( c_{\text{hit}} P_t^{\text{cached}} + c_{\text{miss}} \Delta_t + c_{\text{out}} O_t \right)$$

Here $P_t^{\text{cached}}$ is the byte-identical prefix served from the KV cache (~0.1x base input cost), $\Delta_t$ is newly appended or post-divergence uncached input (`1.0x-1.25x`), and $O_t$ is generated output. Because ingested tokens carry forward into $P_{t+1..T}$, session spend scales as $O(T^2)$ with turn count $T$. Real savings come from cutting wasted turns, preserving the prefix cache, and keeping reads dense, never from blind edits or skipping verification.

## Core execution laws

| Law | Rule |
|---|---|
| Never trade turns for bytes | Read needed invariants and verify edits; one retry turn from a blind edit costs more than 10K cached input tokens. |
| Parallel DAG batching | Issue independent searches, file slices, and checks in one turn. Serialize only when step $k+1$ requires step $k$'s output. |
| Map -> Rank -> Slice | Run `repo_map.py` once on repos >15 files. On files >250 lines (`>500` lines mandatory), run `--outline` (or `rg -n`) then `--slice` or `view_file` `StartLine..EndLine`. After reading the same file `>= 3` times in a session, stop re-slicing blindly and pin one `--outline` symbol index. Never dump lockfiles, `dist/`, minified assets, or raw DOMs. |
| FlowPlan (>=4 files / shared contract) | Run `--impact` + parallel `--slice` reads, lock exact signatures and file ownership in a 5-10 line plan, apply edits in parallel, and do not re-read edited files or re-run `git diff` repeatedly. |
| Cheapest-first verifier ladder | (1) Fast static/type check (`cargo check -q`, `tsc --noEmit`, `ruff check --quiet`), (2) targeted test (`pytest -q -x <file>`, `cargo test -q <filter>`), (3) full suite once at handoff via `run_filtered.py`. |
| Subagent context firewall | Delegate exploration to a read-only subagent when expected exploration $E > 12\text{K}$ tokens and remaining parent turns $R \ge 4$, returning `file:Lstart-Lend` citations and verbatim signatures. Keep 1-2 file lookups inline. |
| Reactive wakeup (zero polling) | Never run `sleep` loops or repeated status polls (`manage_task status`, `swarm status`, or `schedule` poll timers). For GitHub Actions, run `timeout 480 gh run watch <id> --exit-status --interval 30` (re-arm once if a deploy exceeds shell timeouts); when fine-grained or app tokens return GraphQL 403 on `gh pr checks`, resolve the run ID via `gh run list --workflow <file> --limit 5 --json databaseId,status,conclusion,headBranch` and inspect with `gh run view <id>`. Otherwise stop calling tools so reactive wakeup resumes on completion. |
| Prefix stability and anti-rot | Keep system text, tool schemas, and early turns immutable. Load `workflow-defaults` once per session (skip re-reading after compaction if already summarized in context). Avoid mid-session model switches or eager unused MCP tools. At ~40-50 turns, task boundaries, or `>= 2` context compactions, write a `<=15`-line handoff (or a compact 4-block table for multi-PR ops sessions) and start fresh. |
| Bounded filesystem search | Never run unbounded recursive `rg` or `find` across `$HOME`, `Downloads`, or trees containing `node_modules` or large binaries without `--maxdepth` or ignore globs. |
| Swarm & parallel-agent cap | Cap active concurrent write workers at `3-4` on strictly disjoint scopes (up to `4-6` read-only specialists only when scopes are strictly orthogonal), pin worker models upfront (no mid-flight model thrash), and kill idle or overlapping workers immediately to converge linearly when the user signals to finish. |
| Remote / SSH & cloud safety | Pass explicit bounded timeouts on cloud/remote CLI calls; prefer direct non-interactive SSH (`-- CMD`) over long-lived notebook/websocket `exec` channels; batch multi-step remote jobs into one self-contained idempotent detached script with structured JSON and exit-status output; and never stop or unassign pre-existing or unnamed cloud sessions not created by the current run without user confirmation. |

## Bundled native tools (`0` source tokens read; compiled once to `/tmp`)

All three Python shims compile `scripts/token_lean_core.rs` (`rustc -C opt-level=3 --edition 2021`) on first invocation, cache by SHA-256 in `/tmp/token_lean_core_<sha16>`, and `os.execv` directly.

### 1. Repo map, outline, slice, and blast-radius (`repo_map.py`)
```bash
# Ranked CSR Personalized PageRank + BM25F overview (replaces ls/find tours)
python3 "<SKILL_DIR>/scripts/repo_map.py" --root "<REPO>" [--focus "<subdir>"] [--query "<terms>"] [--max-tokens 1500] [--no-dirty-boost] [--json]

# Exact Lstart-Lend symbol outline of a large file
python3 "<SKILL_DIR>/scripts/repo_map.py" --outline "<file>"

# Exact line-numbered slice by symbol, Type::method, or Lstart-Lend range
python3 "<SKILL_DIR>/scripts/repo_map.py" --slice "<file>:<symbol_or_Lstart-Lend>"

# Blast radius: definitions, PPR-ranked importers, prod vs [test] usage sites
python3 "<SKILL_DIR>/scripts/repo_map.py" --impact "<symbol_or_path>" --root "<REPO>" [--max-tokens 1500]
```

### 2. Failure-preserving Drain log filter (`run_filtered.py`)
```bash
python3 "<SKILL_DIR>/scripts/run_filtered.py" [--max-lines 80] [--raw-log "<path>"] -- <command...>
```
Use only for verbose test/build suites (run short commands like `git status` or `ruff` directly). Saves full raw output to `/tmp/run_filtered_<pid>.log` (or `--raw-log`), preserves exact child exit codes, strips ANSI and `\r` spinners, collapses passing tests and vendor stack frames, clusters repeated lines via Drain templates, and preserves workspace failure blocks verbatim.

### 3. BPE file and JSONL transcript profiler (`context_profiler.py`)
```bash
# Audit large files and 20-turn carry cost (flags SLICE_CANDIDATE >250L, DENSE_BLOB)
python3 "<SKILL_DIR>/scripts/context_profiler.py" --files "<paths...>" [--top 10] [--turns 20] [--json]

# Audit a JSONL transcript for carry cost, duplicate full reads, reread_thrash, sleep/orchestrator status polls, model switches, and retries
python3 "<SKILL_DIR>/scripts/context_profiler.py" --transcript "<session.jsonl>" [--top 10] [--json]
```

## Native quiet flags and anti-backfire rules

| Tool | Quiet invocation |
|---|---|
| `pytest` | `pytest -q --tb=short -x <path>` |
| `vitest` / `jest` | `npx vitest run --reporter=minimal <file>` or `npx jest --silent <file>` |
| `cargo` | `cargo check -q`, `cargo test -q -p <crate> <filter>`, or `run_filtered.py -- cargo test -p <crate> --lib` at handoff |
| `go` | `go test -run <Regex> ./pkg/...` (skip `-v` unless debugging) |
| `rg` | `rg -l <pat>` (files only) or `rg -n --max-count 5 <pat>` |
| `git` | `git diff --stat` then `git diff -U2 -- <file>`; `git log -n 10 --oneline` |

Never replace exact code reads with lossy prose summaries, which spike hallucinated symbol names. Never wrap short commands in `run_filtered.py` or force LSP-first when `rg` locates strings, comments, and identifiers faster. Keep error tracebacks, flags, and file paths verbatim in working memory.

## Deep references (load on demand)

- `references/cache-and-context-physics.md`: KV-cache prefix traps, JetBrains observation masking vs. summarization, subagent break-even math, MCP/rule hygiene, 40+ turn handoffs.
- `references/localization-and-edit-patterns.md`: Monorepo ranking recipes, surgical `--slice`/`--impact` workflows, `rg`/`git` flags, quiet test flags, Drain and transcript audits.