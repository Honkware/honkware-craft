# Git History Physics and Clean Plumbing Pipeline

Forensic commit-graph analysis spots synthetic repositories instantly when commits arrive at uniform intervals, land on `:00` minute boundaries, invert `committer_date < author_date`, slice files without respecting import dependencies, or leave `rebase` / `filter-branch` / unreachable-blob scars in `.git`. Follow this pipeline for both Backfill Mode and live Forward Mode.

## 1. Empirical Commit-Graph Physics

| Signal | Real Developer Distribution | Forensic Failure to Avoid |
|---|---|---|
| **Diff size curve** | Lognormal body + Pareto tail: mode `1-8` lines, median `15-30` lines, `~72%` small, `~20%` medium, `~8%` wide commits (initial types/scaffold, core engine, fixtures). | Chopping a 1,500-line repo into 15 equal 100-line commits (`CV < 0.20`). |
| **Session burstiness** | Self-exciting **Hawkes point process**: coding sessions cluster `2-6` commits `15-75 min` apart, separated by multi-hour or multi-day quiet intervals (`CV > 0.8`). | Metronomic `every 2 hours` spacing (`CV < 0.25`) or random uniform white noise ignoring sleep. |
| **Circadian kernel** | Multiplicative hour-of-day x day-of-week intensity matching profile (`office`, `evening`, `indie`, `mixed`, `sprint`), with rare `00:00-04:00` slots paired exclusively with small fixes. | Landing a 900-line subsystem architecture commit at `03:14` local time. |
| **Second-level entropy** | Natural seconds across `00..59` (`~1.7%` at `:00`), strictly monotonic `author_date`, and `committer_date >= author_date` (optional `+25..420s` delta on `~5-10%` of commits). | Rounding timestamps to `HH:MM:00` (`>15%` zero-second clustering) or duplicate seconds. |
| **Co-change tangling** | `6-15%` of feature commits fold in a small adjacent cleanup (unused import, doc tweak, rename); `~8%` of small fixes follow a larger commit inside the same burst. | Sterile 1-file-per-commit isolation where no file is ever revisited after creation. |
| **Message register** | `~55%` What + Why (`5-14` word imperative subject), `~28%` direct What-only, `~17%` terse `2-5` word fix notes; `1-3` line body on `~15-30%` of commits carrying non-obvious context. | Every commit starting with `"Implement..."` or carrying a 4-bullet changelog body. |

## 2. Genre Build Order (Dependency Potentials)

Order slices along the natural causal graph of the system, jittering independent branches across bursts:

| Archetype | Causal Commit Progression |
|---|---|
| **Systems / Compilers / Kernels** | Manifest + core types/arenas -> pure primitives -> reference-oracle tests -> SIMD/concurrent/GPU kernels -> I/O & FFI adapters -> benchmarks -> CLI & docs -> CI |
| **Library / SDK** | Manifest + public domain types -> internal modules bottom-up -> unit + property tests -> examples -> README/docs -> CI |
| **Backend / Data Service** | Config + health route -> `STRICT` schema/migrations -> storage queries -> domain handlers -> auth/rate-limit middleware -> integration tests -> CI |
| **Web / Desktop UI** | Scaffold + design tokens -> shell/layout grid -> core views -> state/API wiring -> keyboard/a11y/edge states -> rendered + unit tests -> CI |
| **CLI Utility** | Manifest + argument types -> core subcommands simple-to-complex -> exit codes & stderr formatting -> CLI fixture tests -> README & CI |

## 3. Seven-Stage Backfill Pipeline

1. **Synthesize & Upgrade First:** Run the Zero-Turn Upstream SOTA Synthesis Gate (`references/sota-synthesis.md`) and `forensic_audit.py --skip-git --strict` *before* slicing so core data layouts and oracle tests exist cleanly.
2. **Build the Module DAG (`D`):** Extract cross-file symbol/import edges and condense strongly connected components so mutually dependent files land in the same slice.
3. **Plan Hub Evolution:** Never dump complete `lib.rs`, `__init__.py`, `index.ts`, `Cargo.toml`, `pyproject.toml`, or route registries in commit 1 referencing modules that do not exist yet:
   - Seed manifests and lockfiles at or before the first commit importing each dependency.
   - Start hub exports with the initial 1-3 foundational modules, then append each new `pub mod` / export in the same commit that introduces the module.
   - Land SQL migrations strictly before queries touching those tables.
4. **Slice to the Lognormal-Pareto Curve:** Map `size_hint: "large"` schedule slots to foundational types or core engines, `"medium"` to feature modules + tests, `"small"` to incremental refinements/wiring, and `night_fix_slot: true` to tight 2-15 line fixes or edge-case tests.
5. **Verify Intermediate Tree Invariants (`C1-C6`):** For every planned tree `T_1 .. T_N`:
   - `C1` (Resolution): Every `import`, `use`, `#include`, and `mod` declaration in `T_k` resolves to a file already present in `T_k`.
   - `C2` (Test causality): No test file in `T_k` imports a symbol scheduled for `T_{>k}`.
   - `C3` (Manifest causality): Lockfiles land with or after their manifest and match declared dependencies.
   - `C4` (Sampled buildability): Compile/typecheck `15-25%` of intermediate trees (always including commit 1, major subsystem commits, and `T_N`).
   - `C5` (Schema causality): Migrations precede dependent SQL statements.
   - `C6` (Dependency causality): Pinned dependency timestamps (Go pseudo-versions, lockfile commits, sibling repos) never postdate the commit that introduces them. Pass `--after-repo <path>` to `schedule_gen.py` so backfilled windows start after every pinned sibling repository's tip.
6. **Generate Hawkes + Circadian Timestamps:** Never invent timestamps by hand. Run:
   ```bash
   python3 "<SKILL_DIR>/scripts/schedule_gen.py" \
     --start "2026-10-12" --end "2026-12-04T17:40:00" \
     --count 32 --tz "America/Los_Angeles" --profile indie --amend-rate 0.08 [--after-repo ../dep] > /tmp/commit_schedule.json
   ```
   Under the hood, `craft_core.rs` simulates Ogata thinning over $\lambda(t) = \mu \cdot w_{\text{hour}}(t) w_{\text{dow}}(t) \cdot \bigl(1 + \sum_{t_i < t} \alpha e^{-\beta (t - t_i)}\bigr)$ and trims excess events at session boundaries so multi-commit bursts survive intact.
7. **Clean Plumbing Emission (Zero Reflog Residue):**
   - Stage into a brand-new `.git` directory (never run `git rebase`, `git commit --amend`, `git reset`, or `git filter-branch`, which leave permanent forensic traces in `.git/logs` or unreachable objects).
   - Read `user.name` and `user.email` from `git config`; keep commit signing uniform (`100%` signed or `100%` unsigned).
   - Emit each tree `T_k` using `GIT_INDEX_FILE` + `git write-tree` (or `git mktree`) and `git commit-tree` with `GIT_AUTHOR_DATE` and `GIT_COMMITTER_DATE` read directly from `/tmp/commit_schedule.json`, then point `refs/heads/main` at the final SHA via `git update-ref` and run `git checkout -f`.
   - When rewriting an already-pushed branch, run `rm -rf .git/logs && git reflog expire --expire=now --all && git gc --prune=now` **after** `git push --force-with-lease` (not only before), because moving `origin/*` orphans the previously reachable commits and fails `UNREACHABLE_OBJECTS` on the next audit.
   - Delete `/tmp/commit_schedule.json` immediately after emission.

## 4. Live Forward Mode

During interactive feature work:
- Commit each cohesive increment once its narrowest compiler/test verifier passes.
- Keep unrelated workspace edits unstaged (`git add -p` or explicit file paths) and never stage temporary scratch artifacts.
- Match the repository's calibrated subject length, prefix style (`calibrate_repo.py` -> `git.conventional_ratio`, `scoped_prefix_ratio`, `lowercase_start_ratio`), and signing policy.

## 5. Final Audit Gate

Run before handing off any repository or branch:
```bash
python3 "<SKILL_DIR>/scripts/forensic_audit.py" --repo "<REPO_PATH>" --strict
```
Exit `0` with zero errors and zero warnings is mandatory.
