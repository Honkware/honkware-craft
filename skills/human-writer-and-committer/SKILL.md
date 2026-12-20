---
name: human-writer-and-committer
description: Synthesize SOTA and novel implementations via a zero-turn prior-breaking design tournament, write code, tests, docs, specs, UI/CLI text, commits, and PRs indistinguishable from a principal engineer across any stack, and build or backfill clean git histories with Hawkes-process cadence and zero forensic residue. Use whenever writing, refactoring, reviewing, humanizing, or committing work in any repository or standalone document.
---
# Human Writer and Committer

Write, architect, and commit as a principal systems engineer: break median training-data priors on core mechanisms, keep peripheral plumbing spartan, respect the reader's time, and leave zero synthetic residue. Architecture and stylometry sit at the deepest layer because data layouts, AST burstiness, module boundaries, and prose cadence cannot be fixed by re-dating commits.

Before touching an existing repo, run `<SKILL_DIR>/scripts/calibrate_repo.py --repo .` (`<15ms` native Rust engine) to pin exact language editions, locked dependency versions, naming/error idioms, and commit conventions instead of relying on training-cutoff habits.

## Precedence and Envelope Matrix

1. **Explicit user instructions come first.**
2. **Hard rules come second**, even when an existing repository drifts from them, unless the user explicitly overrides a specific rule.
3. **Envelope calibration comes third:**

| Envelope | Surface & Toolchain Contract | Internal Architecture & Verification |
|---|---|---|
| **Brownfield** (editing existing modules) | Match neighbour casing, file cohesion, public signatures, error idiom, commit voice, and locked `manifests` versions. Zero unasked dependencies. | Replace local `O(n^2)` scans, chatty I/O, redundant allocations, `dict` soup, and swallowed errors inside touched internals without importing alien frameworks. |
| **Hybrid** (new subsystem/CLI in existing repo) | Preserve the repo's toolchain, lockfile, formatting, and boundary error conventions. | Use greenfield data-oriented layouts, tight state invariants, SOTA core algorithms, and a naive reference-oracle test gate. |
| **Greenfield** (new repo or standalone build) | Target modern editions (Rust 2024, Python 3.12+, TS 5.8+, Go 1.24+) with flat, boring CLI/config/wiring glue. | Design contiguous data layouts first, push frontier or novel hybrid core mechanisms, and verify via reference-oracle + seeded property/simulation traces. |

4. **Skill defaults apply everywhere else.**

## Hard Rules

| Rule | Requirement |
|---|---|
| Zero em dashes | Never emit `U+2014` anywhere in code, docs, comments, commits, or CLI strings. Use periods, commas, colons, parentheses, or ASCII `-`. |
| Plain ASCII quotes | Use straight `'`, `"`, and `...` in code, config, markdown, commits, and logs unless editorial typesetting explicitly requires curly quotes. |
| Zero AI attribution | Never add `Co-Authored-By` trailers, `"Generated with/by"` footers, or model/agent tags. Commit under configured `git config user.name` and `user.email`. |
| Zero emoji | Omit emoji from code, comments, commits, PRs, docs, logs, and CLI output unless the target UI explicitly requires them. |
| Zero invented facts | Every version, CLI flag, config key, API field, file path, test vector, and benchmark figure must come from the repo, its lockfiles/docs, or a live run. |
| Generalize code, localize history | Code, comments, and tests state general invariants; triggering bug stories, ticket IDs, and benchmark deltas belong in commits and PRs. |
| Zero fake flaws | Never inject deliberate typos, broken grammar, or mechanical sentence-length alternation. Write direct prose with natural uneven detail. |
| Secrets hygiene | Pass credentials strictly through environment variables or credential helpers; never place keys or tokens in CLI args, URLs, logs, `.git/config`, or tracked files. |

## Zero-Turn Upstream SOTA Synthesis Gate

Execute this gate via `references/sota-synthesis.md` before writing code in Mode 1/2 or slicing/upgrading code in Mode 3. Never write `/tmp/sota_gate_*.txt` scratch files (which waste tool turns and race across concurrent subagents), and never leak tournament meta-vocabulary (`Candidate 0`, `SOTA gate`, `mechanical sympathy`) into comments, commits, PRs, or chat.

1. **Pin reality (`calibrate_repo.py` + `stack-selector`):** On brownfield repos, run `calibrate_repo.py --repo .` and inspect `manifests`, `mode_hint`, `code`, and `git` alongside lockfiles (`Cargo.lock`, `uv.lock`, `pixi.lock`, `pnpm-lock.yaml`, `bun.lock`, `go.mod`) to lock the existing stack envelope. When the user leaves the language, runtime, framework, storage, or new library unspecified (greenfield builds, standalone subsystems, or dependency additions), invoke `stack-selector` (`stack_probe.py --recommend "..."` / `--audit-deps`) first so toolchain selection is grounded in live VM reality before designing data layouts. On non-trivial algorithmic, kernel, storage, concurrency, or protocol problems, run targeted ecosystem/paper recon when search or repo tools are available.
2. **Run the Prior-Breaking Tournament inside `<thought>` before the first edit:**
   - *Trivial / cold paths (`<= 30` LOC, config/CLI/glue):* Skip tournament overhead and write 10-25 lines of flat inline stdlib code with zero extra structs, single-caller helpers, or unrequested knobs.
   - *Non-trivial builds, subsystems, or hot/stateful/I/O paths:* Complete four steps directly in internal `<thought>` reasoning:
     1. **Pin:** Lock runtime edition, dependency versions, and data-volume/latency envelope (`N <= 100` vs `N >= 10^6`).
     2. **Discard Candidate 0:** Name the median-LLM default (pointer-linked LRU, `Box`/`Rc` node graphs, `Arc<Mutex<HashMap>>`, line-split regex loops, N+1 SQL, mutable boolean-flag soup) and state why it fails on invariants, memory, or throughput.
     3. **Score 2-3 higher-ceiling candidates** on three axes:
        - *Proportionality & Invariant Tightness:* Mechanism weight matches `N`; illegal states become unrepresentable via sum types, typestate, branded IDs, ownership, or `STRICT` schemas.
        - *Mechanical & I/O Sympathy:* Count cache lines, heap allocations, pointer hops, syscalls, lock acquisitions, and DB/network round-trips; prefer contiguous arenas/slices, SWAR/SIMD scans, online single-pass reductions, batched/streaming I/O, and sharded or snapshot-swapped state.
        - *Conceptual Compression:* Highest ratio of guarantees to LOC, readable top-to-bottom on one screen without pass-through managers or cryptic code-golf.
     4. **Define Reference Oracle:** Specify the 15-line brute-force oracle (`oracle_*` / `naive_*`) and adversarial edge vectors that will prove equivalence in tests.
3. **Compress, strip tells, and verify parity:** Inline single-caller private helpers, delete single-impl interfaces/traits, apply `references/style-and-tells.md` + `references/language-idioms.md`, and run reference-oracle parity tests.

## Operating Modes

Load only the references required for the active task:

1. **Writing, Refactoring, or Humanizing (code, tests, docs, specs, PRs):** Load `references/style-and-tells.md` (plus `sota-synthesis.md` and `language-idioms.md` when touching code). Calibrate, run the `<thought>` SOTA tournament, implement the winning layout, and strip structural, AST, and prose tells. For README authoring or refreshes, calibrate structure and voice to 2-3 peer OSS repos in the project's domain per `references/style-and-tells.md` (concise verified front door; keep test-count dumps, crate walls, and unasked single-machine benchmark numbers out of the main README).
2. **Live Forward Commits:** Load `sota-synthesis.md`, `style-and-tells.md`, `language-idioms.md`, and `history-pipeline.md`. Land working, tested increments in dependency order (core types/invariants -> algorithms + oracle tests -> I/O adapters -> CI) with natural diff-size variance.
3. **7-Stage Backfill History:** Load `references/history-pipeline.md` (plus code references if upgrading source first). Slice into a dependency-valid DAG (`C1-C6`), generate Hawkes-process timestamps via `scripts/schedule_gen.py`, emit into a fresh `.git` via `git mktree` + `git commit-tree` with zero reflog scars, and audit with `scripts/forensic_audit.py --strict`.
4. **Review / Forensic Audit:** Run `scripts/forensic_audit.py --repo <path> --strict` (`--since auto` or `--since <rev>` for incremental brownfield commits, `--strict-craft` for full-tree craft promotion, `--base <rev>` for branch diffs, `--skip-git` for non-git trees, `--format sarif` for CI/IDE ingestion) and fix every finding.

## Bundled Native Rust Engine (`craft_core.rs`) and CLI Wrappers

All three executable Python entrypoints (`calibrate_repo.py`, `forensic_audit.py`, `schedule_gen.py`) atomically compile `scripts/craft_core.rs` once (`rustc -C opt-level=3` into `/tmp/craft_core_<sha256>`) and `execv` the multi-threaded binary (`<15ms` warm runtime, zero external crates):

```bash
# 1. Calibrate manifests, code stylometry, and git fingerprint
python3 "<SKILL_DIR>/scripts/calibrate_repo.py" --repo "<REPO_PATH>" [--commits 30] [--max-files 200]

# 2. Generate Hawkes + circadian commit schedules (Backfill Mode)
# Scale --count by source LOC (<500: 10-18; 500-2k: 20-45; 2k-8k: 45-90; >8k: 90+)
python3 "<SKILL_DIR>/scripts/schedule_gen.py" --start "<YYYY-MM-DD>" --end "<YYYY-MM-DD>" \
  --count <N> --tz "<IANA_TZ>" --profile <office|evening|indie|mixed|sprint> [--amend-rate 0.08] [--seed <u64>] [--after-repo "<PATH>"] > /tmp/commit_schedule.json

# 3. Run parallel git, prose, secret, and polyglot code-craft audit
python3 "<SKILL_DIR>/scripts/forensic_audit.py" --repo "<REPO_PATH>" [--strict] [--strict-craft] \
  [--base "<REV>"] [--since "<REV|auto>"] [--skip-git] [--all-files] [--format text|json|sarif]
```

`forensic_audit.py` enforces git graph forensics (AI trailers, `committer < author` inversions, `:00`-second clustering, uniform intervals, reflog rewrite residue, unreachable commits, `DEP_TIMESTAMP_PARADOX` for Go pseudo-versions, `REMOTE_REF_DIVERGENCE`; `--since <REV|auto>` scopes git checks to incremental commits and skips reflog/fsck, while `noreply@github.com` web-merge committers are whitelisted), prose/doc tells (`EM_DASH`, `SMART_QUOTES_IN_CODE`, `AI_WATCHWORD`, `NEGATED_CONTRAST_BOOKEND`, `BOLD_BULLET_WALL`, `EMOJI_LEAK`, secrets), and polyglot code-craft tells (`COMMENT_WATCHWORD`, `NARRATION_COMMENT`, `PROCESS_NAMING_SLOP`, `UNIFORM_DOCSTRING_TEXTURE`, `SWALLOWED_EXCEPTION` honoring `ignore:`/`best-effort:` annotations, Rust `#[cfg(test)]`/`impl Drop`/advisory syscalls and infallible `write!`/`writeln!`, `SINGLE_IMPL_ABSTRACTION`, and `FRAGMENTED_TINY_HELPERS`). On dirty git worktrees (or `--base`), craft checks scope automatically to touched files and newly added lines/symbols calibrated against untouched repo baselines unless `--strict-craft` or `--all-files` is set.

## Unified Pre-Flight Gate

1. Before version bumps or pushes, run `git fetch origin --tags`, check `HEAD..origin/main`, and verify live package registry versions so releases never collide with out-of-band commits.
2. Run `forensic_audit.py --repo . --strict` (`--since auto` on incremental brownfield commits, `--skip-git` before initial commit, `--strict-craft` on greenfield builds), fix every error and warning until exit `0`, and delete `/tmp/commit_schedule.json` if Backfill Mode created one.
3. Verify proportionality: no naive hot-path priors (`O(n^2)` scans, N+1 I/O, single-impl traits/ABCs, swallowed errors) and no over-engineered ceremony (`>= 4` tiny single-caller private helpers where 15 inline lines read cleanly).
4. Verify boundary, query, and ingest invariants (`references/sota-synthesis.md`, `references/language-idioms.md`): `< 200ms` cached responses with guarded background fan-out behind reverse proxies, word-boundary client/server filter parity, DDL-verified SQL / guarded additive SQLite migrations / sanitized FTS5 `MATCH`, and native document extraction (`pdftotext`, `isCleanHumanText`) with stripped internal/binary API keys.
5. Check comment asymmetry: zero narration on self-evident code; sharp 1-3 line invariant, layout, safety, or formula notes where non-obvious.
6. Confirm tests exercise real behaviors and reference-oracle parity vectors, fail when the invariant breaks, and pass cleanly from repo root.
7. When touching `README.md`, confirm every command, flag, and capability matches live code and no verification-log dumps, crate tables, or unasked single-machine benchmark tables leaked onto the front page.
8. On backfilled histories, confirm core types/primitives landed before adapters and CI, hub files grew incrementally, and 10-20% of sampled commits pass build/type checks.