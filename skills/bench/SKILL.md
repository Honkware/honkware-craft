---
name: bench
description: Physics-floor breakthrough optimization, memory/latency/LOC compression, and oracle-gated interleaved A/B benchmarking. Activate on open-ended performance, memory, throughput, ML/RL/search, or algorithm tasks that have an executable verification oracle.
license: MIT
metadata:
  author: Honkware
  version: "4.1.0"
---
# Physics-Floor Breakthrough Optimization

Replace cautious 10-20% incremental patches with physics-floor ambition paired with un-gameable statistical verification. Never wait for repeated user pushback to pursue step-function gains, and never ship an optimization that fails parity, drops tests, or cherry-picks noise.

## Strict Precedence & Activation Gate

| Condition | Action | Rationale |
|---|---|---|
| Speed, latency, memory, throughput, or cost optimization | Activate full protocol (`roofline` -> `recon` -> interleaved `bench`) | Layout and algorithmic changes yield 5x-100x gains over micro-tweaks |
| Architecture compression or major simplification | Activate (`loc --base` -> invariant preservation -> `-40%` to `-60%` target) | Cuts wrapper ceremony and state duplication without losing behavior |
| ML, RL, search, kernel, compiler, or algorithm invention | Activate (`recon` + oracle parity + A/B rounds) | Breaks median training priors with cross-domain mechanisms |
| Bounded bugfixes, typos, CRUD fields, missing test oracle | Skip completely | Preserve `lean` focus; zero unverified rewrites |

Never expand product scope or add unrequested features: maximize strictly on the user's stated objective axis while preserving every external contract.

## Five-Stage Breakthrough Protocol

1. Compute the physics floor (`roofline --measure-bw`) for DRAM bytes/BW, FLOPs, sequential network RTTs, syscall count, or minimal essential state LOC; treat the gap between baseline and floor as the actual target.
2. Invert assumptions and scout (`recon`) inside `<thought>`: discard the first three obvious ideas and break hidden structural invariants (`AoS -> SoA`, pointer graphs -> flat arenas + `uint32` IDs, dynamic dispatch -> direct slices, per-item syscalls -> batched pipelines).
3. Lock clean baselines and an executable parity oracle (`--oracle-cmd`) on release builds; verify tests fail when invariants break before attempting aggressive rewrites.
4. Run autonomous multi-round pushback (Rounds 1-5): attack the #1 bottleneck, check remaining distance to the floor after every kept round, revert regressions or sub-threshold noise immediately (`REVERT_REGRESSION` / `REVERT_NOISE`), and stop on `FLOOR_HIT` (within 5%), `<3%` marginal headroom, or budget exhaustion.
5. Pass `loc --base <ref> --strict-no-test-drop`, inspect `report`, and pass `lilskil audit --repo . --since auto --strict`.

## Honest Reporting & Anti-Gaming Invariants

| Requirement | Rule |
|---|---|
| Exact before vs after | Report verified baseline vs final median (`min`/`p95`), 95% CI, p-value, peak RSS, and exact commands executed. |
| Floor distance stated plainly | State the real multiple remaining (for example `2.1x` from floor; landing 8x on a 100x dream target is reported as 8x). |
| Failed rounds disclosed | List reverted ideas from `--ledger` and their physical failure modes without hiding negative ablations. |
| Zero test/precision erosion | Never relax tolerances, delete tests, skip warm/cold disclosure, or cite debug timings to inflate wins. |
| Clean workspace hygiene | Delete temporary `/tmp/*.jsonl` ledgers unless requested, and leave zero AI prose or narration tells. |

## CLI Reference (`lilskil bench` / `scripts/lilskil.sh bench`)

```bash
# 1. Measure host DRAM bandwidth and compute analytical roofline floors
lilskil bench roofline --measure-bw [--bytes 67108864] [--threads 4] [--format text|json]

# 2. Run oracle-gated interleaved A/B benchmark and log to JSONL ledger
lilskil bench bench --oracle-cmd "<verify_cmd>" --baseline-cmd "<old_cmd>" \
  --cmd "<new_cmd>" --runs 7 --warmup 1 --ledger /tmp/bench.jsonl --label "round-1" [--format text|json]

# 3. Audit source vs test LOC and block test deletion
lilskil bench loc --base HEAD --repo . --strict-no-test-drop [--format text|json]

# 4. Summarize all ledger rounds (baseline, best, reverted, cumulative speedup)
lilskil bench report --ledger /tmp/bench.jsonl [--format md|text|json]
```

## Deep References (Load on Demand)

1. [Physics Floors & Rooflines](references/physics-floor-and-rooflines.md) for DRAM, cache, syscall, egress/ingress, interconnect, and ML/search floors.
2. [Cross-Domain Synthesis & Anti-Gaming](references/cross-domain-synthesis-and-anti-gaming.md) for 14 anti-gaming guards and multi-round pushback criteria.