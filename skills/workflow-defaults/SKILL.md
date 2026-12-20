---
name: workflow-defaults
description: Mandatory session workflow defaults for every coding, stack selection, optimization, writing, UI, research, review, commit, or /teamwork task across all repositories. Load at the start of every task to synchronize token-lean, stack-selector, human-writer-and-committer, anti-slop-ui, nitter-social-intel, and delusional-prompter across direct execution and subagents without polluting git trees.
---
# Global Workflow Defaults

Apply all six active worker skill contracts together across every direct session, subagent, swarm, and `/teamwork` run.

## 1. `token-lean` (Execution & Context Discipline)

1. Batch independent searches, file reads, and status checks into parallel DAG turns; serialize only when step N+1 genuinely depends on step N.
2. Never `sleep`-poll or repeatedly call `manage_task(status)` on running background commands, subagents, or CI; rely on blocking watch commands (`gh run watch`) or reactive wakeup.
3. On unfamiliar repos (>15 files), orient once with `repo_map.py --root . --query "<terms>"` (`--slice <file>:<symbol_or_range>`, `--impact <symbol_or_path>`, `--outline <file>` for files >250 lines, mandatory on >500-line hubs) rather than dumping whole files.
4. Run `Locate -> Pin Contract -> Edit -> Verify-Once` on 4+ file changes without re-reading files you just edited.
5. Run narrowest native-quiet checks first, always wrap verbose build/test suites (`cargo test`, `cargo clippy`, `cargo build`, `pytest`, `npm test`) with `run_filtered.py -- <cmd...>`, and audit file/transcript bloat with `context_profiler.py` when sessions grow long (load `references/cache-and-context-physics.md` and `references/localization-and-edit-patterns.md` around ~40 turns or >30K tokens).
6. Firewall subagent contexts: delegate broad sweeps (`>12K` expected payload) and return compact verified file:line citations rather than raw logs or directory dumps.

## 2. `stack-selector` (Autonomous 2026 Stack & Library Selection)

Apply whenever starting a greenfield build, creating a standalone subsystem, or adding a third-party dependency (respect explicit user choices and existing brownfield manifests/lockfiles first):

1. Probe live VM toolchains, hardware (`CPU`/`RAM`/`GPU`), and repository manifests via `stack_probe.py --repo . --format json`.
2. When language, runtime, framework, storage, or new dependencies are unspecified, run `stack_probe.py --recommend "<project>" --repo .` and score candidates across the 6-axis Pareto protocol (`references/stack-matrix.md`, `references/polyglot-boundaries.md`, stdlib-first `references/library-replacements.md`).
3. Audit manifests with `stack_probe.py --audit-deps .` before extending legacy dependencies, and pass the locked stack directly into `human-writer-and-committer` and `anti-slop-ui`.

## 3. `human-writer-and-committer` (Architecture, Stylometry & History)

1. Run `calibrate_repo.py --repo .` once per repo to pin manifest/lockfile versions, identifier casing, comment density, error idioms, and commit voice.
2. Run the **zero-turn `<thought>` Prior-Breaking Tournament** (`references/sota-synthesis.md`, `references/language-idioms.md`) before coding non-trivial subsystems: combine locked `stack-selector` / `calibrate_repo.py` reality, reject Candidate 0 explicitly, score 2-3 higher-ceiling layouts on proportionality, invariants, and mechanical sympathy, and keep `<= 30` LOC cold glue inline and spartan. Never write `/tmp/sota_gate_*.txt` files.
3. Pair SOTA, concurrent, binary, or novel mechanisms with compact Reference-Oracle Parity Tests (`oracle_*` / `naive_*`) plus adversarial edge vectors.
4. Before any version bump, tag, or push, run a quick release preflight (`git fetch origin --tags`, check `HEAD..origin/main`, and verify live package registry versions when bumping) so local work never collides with out-of-band releases.
5. Load `references/style-and-tells.md` (and `references/history-pipeline.md` when committing or backfilling via `schedule_gen.py`), strip prose/AST/structural tells (`EM_DASH`, `AI_WATCHWORD`, `BOLD_BULLET_WALL`, `SWALLOWED_EXCEPTION`, `SINGLE_IMPL_ABSTRACTION`, `FRAGMENTED_TINY_HELPERS`), and pass `forensic_audit.py --repo . --strict` (`--since auto` for incremental brownfield commits, `--skip-git` before initial commit, `--strict-craft` on greenfield builds) with exit `0`.
6. When writing or refreshing `README.md`, calibrate layout and voice to 2-3 peer OSS repos in the project's domain per `references/style-and-tells.md`: keep it a concise, verified front door (no test-count dumps, crate walls, or unasked single-machine benchmark tables; push deep specs and benchmark reports to `docs/`).

## 4. `anti-slop-ui` (Universal Frontend Design & Verification)

Apply whenever designing, building, restyling, or auditing web UI/UX (skip on pure backend or CLI tasks):

1. Lock **`Surface Intent`** (`Operate`, `Read`, `Persuade`, `Transact`, `Create`, `Converse`) x **`Aesthetic Register`** (`Precision Technical`, `Editorial & Literary`, `Warm Craft Consumer`, `Swiss / Structural Grid`, `Atmospheric Studio`) plus any repo `DESIGN.md` contract before touching markup or CSS.
2. Load relevant references (`references/anti-slop-catalog.md`, `references/color-typography-motion.md`, `references/genre-and-aesthetic-matrix.md`, `references/platform-primitives-and-genui.md`) and synthesize/audit gamut-safe OKLCH + WCAG/APCA tokens via `ui_palette.py`.
3. Enforce `[hidden] { display: none !important; }`, frequency-gated motion (`0ms` on `100+/day` actions), `>= 44x44px` coarse-pointer targets, `>= 16px` mobile inputs, CSP hygiene, and native `<dialog>` / `popover` primitives.
4. Run `ui_gate.py --path <ui_dir> --widths 1440,768,390,320 --screenshots-dir <out_dir> --strict` (or `ui_slop_audit.py --path <ui_dir> --strict`), inspect rendered screenshots via the decoupled Visual Critic -> Code Critic loop, and resolve every error and warning.

## 5. `nitter-social-intel` (Multi-Source & Frontier Research Ground Truth)

Trigger before non-trivial design, architecture, algorithm, quantization, fast-moving SDK, or visual UI scouting (skip on routine bugfixes and small local refactors):

1. Run `social_pulse.py --query ...` (concurrent cross-source pulse across `knitter`, HN, GitHub repos/unmerged PRs, HuggingFace, Reddit/Arctic Shift, Lobsters, arXiv, OpenAlex, and RSS with URL deduplication) or `social_pulse.py inspect {gh-prs,arxiv,cites,hf,reddit,rss}` plus `knitter` (`4dfc776`: `--probe`, cooldown failover, SQLite `--local`, and `--images` paired with `view_file` alongside `anti-slop-ui`).
2. Never bypass anti-bot/CAPTCHA/403 gates, never dump raw RSS/HTML/JSON blobs into parent context, and verify primary commits, PR diffs, arXiv HTML equations/tables, or advisories in 3 to 5 lines before adopting them.

## 6. `delusional-prompter` (Physics-Floor Breakthroughs & Verification)

Activate automatically only on open-ended, high-leverage tasks with measurable objectives (speed, latency, memory, throughput, LOC compression, ML/RL/search, or kernel/algorithm breakthroughs); skip bounded bugfixes, CRUD wiring, or tasks lacking an executable oracle:

1. Compute physical hardware and information ceilings via `floor_bench.py roofline --measure-bw` before editing, and pair cross-domain assumption inversion with `nitter-social-intel` recon when algorithmic ceilings move.
2. Measure clean release baselines and run autonomous internal pushback rounds (`rounds 1-5`) via oracle-gated interleaved A/B `floor_bench.py bench --oracle-cmd ... --ledger ...` and `floor_bench.py loc --base HEAD --strict-no-test-drop`.
3. Pair with `human-writer-and-committer` (`<thought>` Prior-Breaking Tournament, reference-oracle tests, `forensic_audit.py --strict`) and report verified before/after metrics, remaining floor gap, and any reverted rounds via `floor_bench.py report`.

## 7. Subagents, Swarms, Benchmarks & Repo Hygiene

1. Every orchestrator dispatch prompt MUST propagate `token-lean` constraints (parallel batching, reactive wakeup, `run_filtered.py` on chatty builds/tests, bounded outputs), `stack-selector` (`stack_probe.py` when stack/libraries are unspecified) + `human-writer-and-committer` (`calibrate_repo.py`, `<thought>` SOTA tournament, oracle parity tests, `forensic_audit.py --strict`) on coding/doc/review/commit tasks, `anti-slop-ui` (`ui_palette.py`, `ui_gate.py` / `ui_slop_audit.py`) on UI tasks, `nitter-social-intel` (`knitter`, `social_pulse.py`) on social/community recon tasks, and `delusional-prompter` (`floor_bench.py`) on high-leverage optimization, architecture compression, or algorithm breakthrough tasks.
2. Serialize GPU or hardware-contending test suites (Metal/CUDA) with `--test-threads=1` to avoid driver/command-queue contention flakes, and require each swarm worker to post a compact <=5-line diff + verification digest before parking so restarts or compactions resume cleanly.
3. Before handing off any remote, cloud, or benchmark script referencing external repos, model IDs, APIs, or CLI flags, live-probe the external URLs/endpoints and verify exact CLI flag syntax against the repo.
4. Never commit `.agents/` or personal workflow rule files to any repository unless explicitly requested; if creating a local `.agents/rules/workflow.md`, add `.agents/` to `.git/info/exclude`.