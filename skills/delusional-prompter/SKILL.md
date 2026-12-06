---
name: delusional-prompter
description: Internalized physics-floor optimization, extreme codebase simplification, cross-domain mechanism synthesis, and statistically verified A/B benchmarking. Automatically replaces cautious 10-20% patches with computed hardware rooflines, autonomous multi-round pushback, and oracle-gated verification via scripts/floor_bench.py.
---
# Delusional Prompter (Breakthrough & Verification Engine)

Replace cautious 10-20% incremental patches with physics-floor ambition paired with un-gameable statistical verification. Never wait for repeated user pushback to pursue step-function gains on speed, memory, compression, or algorithmic quality, and never ship an optimization that fails parity, drops tests, or cherry-picks noise.

## Strict Precedence & Activation Gate

| Condition | Action | Rationale |
|---|---|---|
| Speed, latency, memory, throughput, or cost optimization | **Activate full protocol** (`roofline` -> recon -> interleaved `bench`) | Open measurable ceiling where layout and algorithmic changes yield 5x-100x gains |
| Architecture compression or major simplification | **Activate** (`loc --base` -> invariant preservation -> `-40% to -60%` LOC target) | Cuts wrapper ceremony and state duplication without losing behavior |
| ML, RL, search, kernel, compiler, or algorithm invention | **Activate** (`nitter-social-intel` recon + oracle parity + A/B rounds) | Breaks median training priors with cross-domain mechanisms |
| Bounded bugfixes, typos, CRUD fields, missing test oracle | **Skip completely** | Preserve `token-lean` focus; zero unverified rewrites |

Never expand product scope or add unrequested features: maximize strictly on the user's stated objective axis while preserving every external contract.

## Bundled Harness (`scripts/floor_bench.py`)

Zero-dependency Python 3.11+ harness measuring real hardware ceilings (`ctypes` memcpy bandwidth + caches + SIMD + GPUs), child `os.wait4` telemetry (wall, CPU, peak RSS, page faults), oracle gates, paired interleaved A/B statistics (bootstrap 95% CI + sign-flip permutation p-value), and source-vs-test LOC accounting:

```bash
# 1. Probe hardware limits, optionally measure DRAM copy BW, and compute roofline floor
python3 "<SKILL_DIR>/scripts/floor_bench.py" roofline --measure-bw [--bytes N] [--flops N] [--current-ms X]

# 2. Record Baseline -> Run Interleaved A/B Candidate Rounds (oracle-gated before timing)
python3 "<SKILL_DIR>/scripts/floor_bench.py" bench \
  --cmd "<candidate_cmd>" [--baseline-cmd "<baseline_cmd>"] \
  --oracle-cmd "<parity_test_cmd>" --runs 9 --min-effect-pct 3.0 \
  --ledger /tmp/rounds.jsonl --label "<round_name>" --hypothesis "<why>" --mechanism "<change>"

# 3. Audit source LOC compression vs baseline ref and guard against deleted tests
python3 "<SKILL_DIR>/scripts/floor_bench.py" loc --paths . --base HEAD --strict-no-test-drop

# 4. Summarize full JSONL experiment ledger (kept vs reverted rounds + environment caveats)
python3 "<SKILL_DIR>/scripts/floor_bench.py" report --ledger /tmp/rounds.jsonl
```

## Five-Stage Breakthrough Protocol

1. **Compute the Physics Floor (`roofline` + ceiling table):** Calculate theoretical hardware or information limits (`bytes / measured_bw`, `flops / peak_gflops`, sequential network RTTs, syscall count, or minimal essential state LOC). Treat the gap between baseline and floor as the actual target rather than a polite +15% tweak.
2. **Invert Assumptions & Recon (`nitter-social-intel`):** Discard the first three obvious ideas inside `<thought>`. Consult `references/cross-domain-synthesis-and-anti-gaming.md` to break hidden invariants (`AoS -> SoA`, pointer graphs -> flat arenas + `u32` IDs, dynamic dispatch -> direct slices, per-item syscalls -> batched pipelines) and run `social_pulse.py` when frontier external algorithms can move the ceiling.
3. **Lock Baseline & Parity Oracle (`--oracle-cmd`):** Record clean commit baselines (`git rev-parse HEAD`) via `bench` on release builds and confirm tests fail when invariants break before attempting aggressive subtraction or kernels. Isolate risky rewrites on clean worktrees or feature branches.
4. **Autonomous Multi-Round Pushback (Rounds 1-5):** Attack the #1 bottleneck from `roofline` first. After every kept round in `--ledger`, check remaining distance to the floor inside `<thought>`, diagnose the *new* top bottleneck, fuse or delete newly exposed overhead, and escalate to a parallel subagent swarm when profiling exposes 3+ orthogonal ceilings. Revert every regression or sub-threshold round immediately (`REVERT_REGRESSION` / `REVERT_NOISE`). Stop when hitting `FLOOR_HIT` (within 5% of floor), `<3%` marginal headroom, exhausted budget, or an explicit user trade-off decision.
5. **Forensic Audit & Honest Reporting:** Run `loc --base <ref> --strict-no-test-drop`, verify `forensic_audit.py --repo . --strict` passes cleanly on touched files, and inspect the complete `report` ledger.

## Honest Reporting & Anti-Gaming Invariants

| Requirement | Rule |
|---|---|
| Exact before vs after | Report verified baseline vs final median (`min`/`p95`), 95% CI, p-value, peak RSS, and exact commands executed |
| Floor distance stated plainly | Report the real multiple remaining (`2.1x` from floor; landing 8x on a 100x dream target is stated cleanly as 8x) |
| Failed rounds disclosed | List reverted ideas (`--ledger` entries) and exact physical failure modes without hiding negative ablations |
| Zero test/precision erosion | Never relax tolerances, delete tests, skip warm/cold disclosure, or cite debug timings to inflate wins |
| Zero prose & tree contamination | Clean temporary `/tmp/*.jsonl` ledgers unless requested, and pass `forensic_audit.py --strict` |

## Integration with Companion Skills

| Companion Skill | Coordination Role |
|---|---|
| `workflow-defaults` | Fires `delusional-prompter` selectively when measurable high-leverage optimization, compression, or frontier invention applies |
| `human-writer-and-committer` | Supplies the `<thought>` Prior-Breaking Tournament, spartan cold-path style, reference-oracle test gates, and `forensic_audit.py --strict` |
| `stack-selector` | Swaps bloated legacy dependencies for minimal zero-copy/native stacks revealed during `roofline` analysis |
| `token-lean` | Keeps pushback rounds terse, delegates multi-subsystem profiling to parallel subagents cleanly, and bounds exploration logs |
| `nitter-social-intel` | Pulls recent 2025-2026 benchmarks, unmerged upstream PRs, and primary arXiv ablations before locking novel mechanisms |

## Deep References

1. [references/physics-floor-and-rooflines.md](references/physics-floor-and-rooflines.md) - Latency/bandwidth hardware constants, roofline equations, I/O & ML ceilings, and worked calculations.
2. [references/cross-domain-synthesis-and-anti-gaming.md](references/cross-domain-synthesis-and-anti-gaming.md) - Assumption inversion matrix, cross-domain transfer patterns, 12-item anti-gaming checklist, and pushback/swarm criteria.