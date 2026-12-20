# Localization, quiet verification, and log-audit recipes

Use these concrete patterns to locate definitions fast, edit across files in one pass, bound test/build output, and audit context burn.

## 1. Monorepo navigation with `repo_map.py`

`repo_map.py` launches `token_lean_core.rs` (zero external crates, parallel `std::thread::scope` byte lexer across 8 language families: Rust, Python, TypeScript/JavaScript/Svelte/Vue, Go, C/C++, Java/Kotlin, Mojo, and Shell). It builds a directed CSR dependency graph from resolved imports (`3.0x`) and IDF-weighted identifier references, then scores files by combining BM25F (`k1=1.2`, `b=0.5`) with teleportation-conserving Personalized PageRank (`alpha=0.85`, test files downweighted `0.15x`, git-dirty files boosted by default).

```bash
# Cold entry on an unfamiliar repository (>15 files): budget 1500 tokens
python3 "<SKILL_DIR>/scripts/repo_map.py" --root "." --max-tokens 1500

# Scope to one package/crate and bias PageRank toward matching symbols/paths
python3 "<SKILL_DIR>/scripts/repo_map.py" --root "." --focus "crates/primal-exec" --query "LiveArmingGuard arm"

# Pure architectural centrality ignoring uncommitted working-tree edits
python3 "<SKILL_DIR>/scripts/repo_map.py" --root "." --no-dirty-boost --max-tokens 1200

# Machine-readable graph output (file_count, edge_count, ppr_sum, ranked entries)
python3 "<SKILL_DIR>/scripts/repo_map.py" --root "." --json
```

## 2. Surgical `--outline`, `--slice`, and `--impact` edits

Never dump a 400-line file when editing a single function or struct. Run `--outline` once, slice only the needed symbol or line span, and run `--impact` before altering shared contracts.

```bash
# 1. Inspect every symbol and exact Lstart-Lend span in a large file
python3 "<SKILL_DIR>/scripts/repo_map.py" --outline "crates/primal-exec/src/mode.rs"

# 2. Extract only the target method/type (supports Type::method, Type.method, or Lstart-Lend)
python3 "<SKILL_DIR>/scripts/repo_map.py" --slice "crates/primal-exec/src/mode.rs:LiveArmingGuard::arm"
python3 "<SKILL_DIR>/scripts/repo_map.py" --slice "crates/primal-exec/src/mode.rs:L154-L210"

# 3. Blast-radius scan before renaming or changing a signature (separates prod vs [test] sites)
python3 "<SKILL_DIR>/scripts/repo_map.py" --impact "LiveArmingGuard" --root "." --max-tokens 1500
```

Multi-file `FlowPlan` sequence:

1. Batch `--impact` plus parallel `--slice` or bounded `view_file` reads in one turn.
2. Write a 5-10 line edit plan locking exact signatures, invariant checks, and per-file ownership.
3. Apply independent file edits in parallel without re-reading edited files afterward.
4. Run the cheapest-first verifier once all edits land.

## 3. `rg` and `git` flag discipline

Prefer `rg` for exact string literals, error text, comments, and single-token grep; prefer `repo_map.py` for unfamiliar layout, cross-file importance, symbol spans, and caller topology.

| Task | Lean command | Avoid |
|---|---|---|
| Find matching files | `rg -l "<pattern>"` | Dumping full line matches across 50 files |
| Bounded line grep | `rg -n --max-count 5 "<pattern>" src/` | Unbounded `rg` hitting `dist/` or logs |
| Search home or download trees | `find <dir> -maxdepth 3 -not -path '*/node_modules*'` or `rg --glob '!node_modules'` | Unbounded recursive `rg` or `find` across `$HOME`, `Downloads`, or binary trees |
| Inspect pending changes | `git diff --stat` then `git diff -U2 -- <file>` | Full `git diff` across generated/lock files |
| Recent history context | `git log -n 10 --oneline` | Multi-screen `git log -p` |
| Commit inspection | `git show --stat <sha>` then slice file | Printing whole patch blobs blindly |

## 4. Multi-ecosystem quiet flags and verifier ladder

Always verify cheapest-first: fast static/type check, targeted test file or filter, then full suite once before handoff.

| Ecosystem | Fast check (rung 1) | Targeted test (rung 2) | Full suite / CI (rung 3) |
|---|---|---|---|
| Python | `ruff check --quiet` | `pytest -q --tb=short -x <path>::<test>` | `pytest -q --tb=short` |
| JS / TS | `npx tsc --noEmit` | `npx vitest run --reporter=minimal <file>` or `npx jest --silent <file>` | Wrap full runner in `run_filtered.py` |
| Rust | `cargo check -q` | `cargo test -q -p <crate> <filter>` | `run_filtered.py -- cargo test` |
| Go | `go vet ./...` | `go test -run <Regex> ./pkg/...` | `run_filtered.py -- go test ./...` |
| C / C++ | `cmake --build build -j` | `ctest --test-dir build -R <pat> --output-on-failure` | `run_filtered.py -- ctest --test-dir build` |
| GitHub CI | `gh pr checks` | `gh run view <id> --log-failed \| tail -n 80` | `gh run watch <id>` (no sleep loops) |

## 5. Drain log compression with `run_filtered.py`

Run short commands (`git status`, `ruff check`, `tsc --noEmit`, targeted 1-test runs) directly. Wrap noisy builds, full test suites, or compiler error storms in `run_filtered.py`:

```bash
python3 "<SKILL_DIR>/scripts/run_filtered.py" --max-lines 80 --raw-log "/tmp/cargo_test.log" -- cargo test
```

Behavior guarantees:

- Saves full combined stdout and stderr verbatim to `--raw-log` (default `/tmp/run_filtered_<pid>.log`) for follow-up `rg` or bounded inspection.
- Preserves the child process exit code exactly (including `128 + signal` on Unix signals).
- Strips ANSI CSI/OSC sequences, collapses `\r` progress spinners, drops passing test noise (`ok`, `PASS`, `✓`), and elides third-party vendor frames (`node_modules/`, `site-packages/`, `.cargo/registry/`, `go/pkg/mod/`).
- Clusters repeated non-error log lines by Drain-style `<HEX>`/`<UUID>`/`<NUM>` templates (`[xN] exemplar`) while retaining verbatim workspace errors (`Traceback`, `error[E...]`, `--- FAIL:`, `panic:`, `AssertionError`, `error TS`) with surrounding lines.

For remote/SSH jobs and multi-GPU or cloud benchmarks, upload one self-contained idempotent script, launch it detached (`nohup`/`tmux`) writing structured JSON and an exit-status marker, and fetch results once (wrapping noisy builds or benchmark logs in `run_filtered.py`) instead of iterating dozens of inline SSH commands.

## 6. Footprint and transcript audits with `context_profiler.py`

Audit large directories before reading them or diagnose wasted turns in JSONL session transcripts:

```bash
# Rank files by BPE-calibrated token footprint and 20-turn carry cost
python3 "<SKILL_DIR>/scripts/context_profiler.py" --files "crates/primal-core/src" --top 10 --turns 20

# Audit a JSONL transcript for duplicate reads, sleep polls, and unbatched read runs
python3 "<SKILL_DIR>/scripts/context_profiler.py" --transcript "/path/to/transcript.jsonl" --top 10
```

`--files` flags `SLICE_CANDIDATE` (`>250` lines) and `DENSE_BLOB` (`>22` tokens/line and `>400` tokens). `--transcript` ranks turns by `tokens * remaining_turns`, separates sliced reads from full duplicate file reads, and flags consecutive error retry streaks and `sleep`/status polling loops.
