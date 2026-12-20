# Cross-Domain Synthesis and Anti-Gaming Verification

Breaking local optima requires questioning inherited architectural habits and blocking every false speedup channel. Never advance an optimization that only looks faster due to cache warming, dead-code elimination, precision loss, or deleted tests.

## 1. Assumption Inversion Matrix

When stuck at 10-30% incremental tweaks, invert the constraint you accepted by reflex:

| Inherited Assumption | Standard 15% Patch | Structural Inversion |
|---|---|---|
| Keep object/DOM tree of boxed nodes | Pool allocator for nodes | Flat contiguous array + `u32` typed indices; reorder by topology |
| Decode UTF-8/JSON line-by-line into strings | Precompile regex | Zero-copy byte slice scan (`memchr` / SWAR) or binary header framing |
| Mutex protects shared state table | Try `RwLock` or finer mutex | Sharded single-writer actors, SPSC rings, or immutable snapshot swap |
| Poll remote endpoint or recompute full state | Debounce timer slightly | Push deltas (`HLC` / keyset cursor / incremental dirty tracking) |
| Generalize with strategy interfaces & builders | Tidy helper names | Delete abstraction layer; inline cohesive 40-line kernel directly on arrays |
| Run full multi-pass array reductions | Vectorize loop 1 | Single-pass online fusion (`Welford`, online softmax) inside registers |

## 2. Cross-Domain Mechanism Theft

Pair internal reframing with `nitter-social-intel` (`scripts/social_pulse.py` + `inspect arxiv` / `gh-prs`) to harvest verified techniques across fields:

| Source Domain | Core Mechanism | High-Leverage Transfer Target |
|---|---|---|
| High-frequency databases | `SoA` columnar blocks, late materialization, roaring bitmaps | Entity sims, log analyzers, ML feature stores, rule graphs |
| Network packet switching | `GCRA` single-`AtomicI64` rate limiter, ring buffers, zero-copy framing | Job schedulers, streaming parsers, async worker pipelines |
| Compilers & SAT/SMT solvers | Hash-consing / e-graphs, arena interning, bitset dataflow | Static analyzers, UI virtual diffing, expression optimizers |
| GPU / ML kernels | Flash-style SRAM tiling, online rescaling, packed sub-byte quant | CPU inference, image filters, high-dimensional distance scoring |
| FoundationDB / TigerBeetle | Virtual clock + deterministic seed driving `(State, Event) -> Effects` | Testing distributed retries, consensus, trading engines without sleeps |

Run a bounded `nitter-social-intel` pulse when searching for 2025-2026 breakthroughs:

```bash
python3 "<NITTER_SKILL_DIR>/scripts/social_pulse.py" --query "<domain mechanism>" --days 30 --limit 12
```

Verify any cited technique against primary source commits, benchmarks, or equations before implementing.

## 3. Anti-Gaming Verification Catalog (14 Failure Modes)

| Failure Mode | How Speedups Fake Out Benchmarks | Required Guard in `floor_bench.py` |
|---|---|---|
| 1. Dead-code elimination (`DCE`) | Compiler folds away pure result if stdout/sink is unused | Accumulate/verify checksum or assert full output in `--oracle-cmd` |
| 2. Warm-cache vs cold-start skew | Candidate runs after baseline warms OS page cache or CPU branch predictors | Use interleaved A/B order (`--baseline-cmd` + `--cmd`) so even/odd pairs alternate order |
| 3. VM hypervisor / thermal drift | Shared vCPU throttle spikes midway through sequential A-then-B timing | Interleaved A/B + permutation p-value + CV check (`noisy_env=true` if `CV > 10%`) |
| 4. Silent accuracy / precision loss | Dropping edge checks, skipping rounding, or NaN propagation speeds up fast path | Run `--oracle-cmd` verifying reference parity BEFORE every timed benchmark round |
| 5. RSS memory blowup | Caching everything in RAM looks fast at small `N`, OOMs at production `N` | Track `median_peak_rss_kb` (`os.wait4`) and fail/note excessive resident growth |
| 6. Debug build comparison | Comparing optimized candidate against unoptimized debug baseline | Pin clean release build flags in `--baseline-cmd` and `--cmd` (`git_dirty` recorded) |
| 7. Test erosion during compression | LOC count drops 50% by deleting slow assertions or edge-case tests | Audit via `floor_bench.py loc --base HEAD --strict-no-test-drop` |
| 8. ML leakage, stale mix & upload races | Tuning on test split, comparing across mismatched splits, stale training files causing quiet-regime AUC inversions, hashing headers with payloads, or async dataset upload races | Score incumbent and candidate on the exact same frozen split; verify artifact sidecars by payload CRC32/hash; enforce max-age input filters (warn on fallback); emit `test_pos_rate` and slice-mix fractions alongside AUC/Brier; check a per-run readiness stamp before training |
| 9. Best-of-N cherry-picking | Reporting `--runs 20` minimum instead of central tendency | Default to `median` (`min`/`p95`/IQR/MAD reported together) and 95% bootstrap CI |
| 10. Timer scope cheating | Moving allocation/setup/parsing before the timer starts in candidate only | End-to-end subprocess or identical harness binary for both commands |
| 11. Undeclared thread scaling | Single-thread baseline compared against all-core candidate without disclosure | Pass `--threads` cleanly in `roofline` and match thread budget across commands |
| 12. Unexecuted mental estimates | Claiming theoretical speedup without compiling or running | Only report numbers printed by executed tools with exact commands and exit codes |
| 13. Simulator or metric softening | Relaxing simulator accounting or metric rules instead of fixing the strategy or estimator | Freeze the simulator/oracle contract; separate fixing biased proxy inputs (e.g. cold-start tail fallback when primary buckets have `0` samples) from weakening accounting honesty |
| 14. Blind golden re-blessing | Running snapshot `BLESS=1` to silence a changed digest without checking output semantics | Verify domain invariants (row/record/event counts, totals, primary KPIs, error bounds) match expectations before updating golden digests |

## 4. Autonomous Multi-Round Pushback & Escalation Tree

Execute rounds internally inside `<thought>` and against live tooling without asking the user to prompt again:

1. **Round 1 (Macro Bottleneck):** Fix the highest-cost layer revealed by `roofline` or profiling (I/O batching, DRAM traffic / layout, algorithmic asymptote). Measure with `bench` (`--oracle-cmd`, `--ledger`).
2. **Self-Pushback Check:** Compare `median` directly against `roofline` physics floor (`headroom_x`). If `headroom_x >= 1.5x` and `<5` rounds spent, diagnose the new #1 bottleneck, check if deleting another abstraction or fusing adjacent passes cuts more overhead, and run Round 2.
3. **Parallel Swarm Escalation:** If measurement reveals `3+` independent ceilings (for instance storage layout + SIMD kernel + protocol framing), launch disjoint subagents (carrying `token-lean`, `human-writer-and-committer`, and `delusional-prompter`) against separate files/components, then synthesize and A/B benchmark the combined patch.
4. **Stop Criteria:** End the optimization loop only when one condition holds:
   - Measured result lands within `5%` of the calculated physics floor (`FLOOR_HIT`) or marginal gain drops `<3%` (`REVERT_NOISE`).
   - Hard statistical wall hit with hypothesis/reversion notes logged in the ledger.
   - Next gain requires breaking a frozen public API, storage format, or product trade-off that needs explicit user approval.
