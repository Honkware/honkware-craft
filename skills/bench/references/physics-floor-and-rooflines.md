# Physics Floor and Roofline Guide

Compute the mathematical ceiling before touching code. A 20% gain against a 40x memory-bandwidth gap is noise; an honest physics floor shows which physical resource actually caps execution and prevents wasting optimization rounds on irrelevancies.

## 1. Reference Hardware Latencies & Bandwidths

| Resource | Typical Latency / Throughput | Physical Constraint |
|---|---|---|
| L1d cache hit | ~1 ns (3-4 cycles), 64 B line | Port load/store width |
| L2 cache hit | ~4 ns (12-14 cycles) | Per-core private bandwidth |
| L3 shared cache hit | ~15-30 ns | Ring/mesh interconnect contention |
| DRAM main memory | ~70-100 ns, 25-200 GB/s total | Cache-line spatial locality & prefetch |
| Pointer chase / hash miss | ~80 ns serialized per hop | Zero hardware prefetching |
| Branch misprediction | ~12-18 cycles (~4-6 ns) | Pipeline flush + speculative discard |
| OS syscall (`read`/`write`/`futex`) | ~200-1500 ns | Context switch + kernel mitigation |
| NVMe 4 KiB random IOPS | ~10-80 us (~100 GB/s batched seq) | Queue depth vs sync `fsync` |
| Same-region TCP / HTTP RTT | ~200 us - 2 ms | Network round-trips beat local CPU by `10^4x` |

## 2. CPU & GPU Roofline Model

Every compute kernel sits in either the **memory-bound** or **compute-bound** regime determined by operational intensity $I$:

$$I = \frac{\text{FLOPs}}{\text{Bytes Moved Between DRAM and Cache/Registers}}$$

Compare $I$ against the machine ridge point $R = \frac{\text{Peak FLOP/s}}{\text{Peak Memory BW (Bytes/s)}}$:

- $t_{\text{mem}} = \frac{\text{Bytes}}{\text{BW}_{\text{peak}}}$
- $t_{\text{compute}} = \frac{\text{FLOPs}}{\text{Peak FLOP/s}}$
- $t_{\text{floor}} = \max(t_{\text{mem}}, t_{\text{compute}})$

When $I < R$, the kernel is **memory-bound**: adding FLOPs (for example recomputing activations or decoding packed 4-bit weights in registers) costs zero wall-clock time while reducing bytes moved multiplies throughput linearly.

### Roofline Actions by Regime

| Regime | High-Yield Structural Fix | Wasted Work to Avoid |
|---|---|---|
| Memory-bound ($I < R$) | Operator/loop fusion, AoS -> SoA split, quantized packed storage (`FP8`/`INT4`), Arena + `u32` IDs | Unrolling scalar FP math inside the same cache-miss loop |
| Compute-bound ($I > R$) | Explicit SIMD width (`AVX2`/`AVX-512`/`NEON`), register blocking/tiling, Tensor Core shapes | Shrinking struct metadata while doing redundant transcendentals (`exp`, `pow`) |
| Latency/IPC-bound | Break loop-carried dependencies, branchless `CMOV`/bitmasks, SWAR parallel byte checks | Adding more threads to a single-chain serial recurrence |

## 3. I/O, Storage, and Network Floors

On database, ETL, crawler, or RPC workloads, wire size and round-trip count dominate local CPU:

1. **Round-trip bound:** $t_{\text{floor}} \ge N_{\text{sequential\_rtt}} \times \text{RTT}$. Converting 1,000 sequential queries into 1 pipelined/batched call drops latency up to 1,000x without changing inner loops.
2. **Syscall bound:** Reading 10M lines with 10M unbuffered syscalls hits the `~200-500 ns` syscall wall regardless of parsing code. mmap or `64 KiB - 4 MiB` streaming buffers amortize syscalls by `1000x`.
3. **Byte-wire bound:** Compressing or binary-framing verbose JSON/text into columnar Arrow/Parquet or fixed-width structs drops serialization/wire transfer proportional to the byte shrink.
4. **Egress / ingress wire-ceiling:** Before launching multi-GB remote transfers or cloud GPU jobs, measure actual host egress/ingress bandwidth and enable high-throughput transfer settings (parallel chunked streams, HTTP Range partial fetches, high-performance CAS flags) in the parent process environment; an under-provisioned egress link can make upload time dominate total wall-clock and rental cost.
5. **Interconnect vs data-parallel floor:** Prefer independent 1-device workers (zero inter-device sync) over multi-device splits across slow interconnects (`PCIe`) whenever the working set fits on one device, and keep hot intermediate state (per-layer statistics, tile buffers, accumulators) resident in device VRAM rather than round-tripping across host PCIe.

## 4. ML, RL, Search, and Simplification Floors

| Axis | Physics / Information Floor | Practical Calibration |
|---|---|---|
| ML / Evaluation | Bayes error (irreducible label noise) and data-to-parameter FLOP ceiling | Compare gain against multi-seed variance before claiming SOTA; cut waste passes via gradient checkpointing/fusion |
| RL / Game Search | Branching factor x horizon nodes per second (`nps`), Elo/SPRT statistical confidence | Do not stop at +5 Elo without SPRT stopping or multi-opponent round-robin parity |
| Architecture Compression | Minimal essential state + public contract + non-redundant invariant enforcement | Measure via `floor_bench.py loc --base <ref>` and delete pass-through traits, wrappers, and speculative factories |

## 5. Worked Floor Calculations

### Worked Example A: Scanning 64M Records (`16 B` Hot + `112 B` Cold Row)

Baseline `AoS` touches `64M * 128 B = 8.192 GB` across DRAM because each `128 B` struct pulls two cache lines even when inspecting 2 fields (`64 B/line` wastage). At `24 GB/s` measured copy bandwidth:
- Baseline DRAM floor: `8.192 GB / 24 GB/s = 341 ms`.
- Switching to `SoA` (`u64 timestamp` + `u64 flags` = `16 B` contiguous per item) drops transfer to `1.024 GB`: new floor `= 42.7 ms` (`8x` memory traffic reduction).
- Packing `flags` to `u8` + delta-encoding aligned blocks cuts hot column traffic further to `~256 MB` (`10.7 ms` floor).

### Worked Example B: CLI Batch Importer (`5,000` Local SQLite Rows)

Baseline runs 5,000 autocommit `INSERT` transactions (~2 ms `fsync` each -> `10,000 ms`).
- Batching inside a single `BEGIN IMMEDIATE ... COMMIT` under `WAL` + `synchronous=NORMAL` removes 4,999 disk barriers: physical floor drops from `~10 s` to `<5 ms` (`>2,000x`).
