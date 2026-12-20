---
name: bench
description: Physics-floor breakthrough optimization, memory/latency/LOC compression, and oracle-gated interleaved A/B benchmarking. Activate on open-ended performance, memory, throughput, ML/RL/search, or algorithm tasks that have an executable verification oracle.
license: MIT
metadata:
  author: Honkware
  version: "4.0.0"
---
# Physics-Floor Breakthrough Optimization

Push hot paths toward their physical hardware and information-theoretic ceilings using measured rooflines, oracle-gated interleaved A/B benchmarks, and strict anti-gaming verification. Skip bounded bugfixes or tasks without an executable oracle.

## Optimization Loop

1. **Compute Hardware Floors First:** Run `lilskil bench roofline --measure-bw` to measure live host DRAM bandwidth and analytical compute/I/O/egress ceilings ([Physics Floors & Rooflines](references/physics-floor-and-rooflines.md)).
2. **Invert Assumptions & Scout:** Pair cross-domain assumption inversion with `recon` when algorithmic ceilings can move ([Cross-Domain Synthesis & Anti-Gaming](references/cross-domain-synthesis-and-anti-gaming.md)).
3. **Measure Clean Baseline & Iterate (Rounds 1–5):** Gate every candidate with `--oracle-cmd` before timing, run interleaved A/B/B/A trials (`median`, `min`, `p95`, IQR/MAD, 95% bootstrap CI, permutation p-value, peak RSS), and enforce `--strict-no-test-drop` on LOC compression.
4. **Report Honestly:** Summarize verified before/after deltas, remaining headroom to the physics floor, and any reverted rounds via `lilskil bench report`.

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

- [Physics Floors & Rooflines](references/physics-floor-and-rooflines.md): DRAM, cache, syscall, egress/ingress, interconnect, and ML/search floors.
- [Cross-Domain Synthesis & Anti-Gaming](references/cross-domain-synthesis-and-anti-gaming.md): 14 anti-gaming guards and multi-round pushback tree.