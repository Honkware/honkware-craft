# Bayesian Ceiling and SOTA Code Synthesis

Cleaning surface clichés only raises the floor. Left unconstrained, autoregressive next-token priors pull implementations toward the median of public training corpora: stringly-typed dictionaries, pointer-chasing class hierarchies, textbook `O(n^2)` loops or scan-polluted LRUs, coarse mutexes held across I/O, chatty per-item queries, and APIs deprecated years ago. Apply this reference during the **Zero-Turn Upstream SOTA Synthesis Gate** before writing or slicing code.

## 1. Frontier Core, Spartan Periphery, and Scale Proportionality

High-leverage systems (`SQLite`, `DuckDB`, `ripgrep`, `TigerBeetle`, `uv`, `S2`) share one structural invariant: **aggressive algorithmic and data-layout craft in the 20% core that governs throughput, tail latency, or correctness, paired with flat, inline, zero-magic stdlib code in the outer 80%.**

| Regime | Failure Pattern or Target | Engineering Rule |
|---|---|---|
| **Ceremony bloat (discard)** | Splitting a 15-line config/CLI task into `_validate()`, `_normalize()`, `_execute()`, `_format()`, a wrapper class, and 3 unasked flags (90 lines of indirection). | Inline single-caller steps so control flow fits on one screen. Never invent helper chains, traits, or config structs for cold glue. |
| **Cryptic code-golf (discard)** | Nested 4-level comprehensions, positional tuple indexing (`row[2][0][1]`), manual bit-packing on a 20-item startup list, or custom arenas where a `Vec` takes `1 us`. | Preserve plain human legibility on cold paths; never compress line count by hiding state transitions inside clever expressions. |
| **Principal balance (ship)** | 10-25 flat stdlib lines on cold `N <= 100` paths; data-oriented layouts and frontier or novel hybrid algorithms on hot, stateful, concurrent, or large-`N` paths. | Escalate mechanism sophistication strictly when cardinality, tail latency, memory footprint, concurrency, or correctness invariants justify it. |

Keep CLI parsing, env/config loading, HTTP routing, build scripts, and serialization adapters explicit and boring. Never introduce custom dependency-injection containers, plugin registries, macro DSLs, or internal event buses for routine wiring. Never leak tournament phrasing (`Candidate B`, `SOTA gate`, `prior-breaking`) into source comments, commits, PRs, or chat; state concrete invariants, complexity bounds, data layouts, or measured numbers.

## 2. Envelope Ceiling Matrix

Use `calibrate_repo.py` (`mode_hint`, `manifests`, `code`, `git`) to lock the operating envelope before running the `<thought>` tournament. When `mode_hint` is greenfield, a stack is unspecified, or a new library is being added, pair with `stack-selector` (`stack_probe.py --recommend` / `--audit-deps`) before finalizing types and dependencies.

| Dimension | Brownfield (existing module) | Hybrid (new subsystem in existing repo) | Greenfield (new repo / standalone) |
|---|---|---|---|
| **Toolchain & deps** | Lock strictly to `manifests` + lockfile versions; zero unapproved dependencies. | Match repo toolchain/lockfile; add a dependency only when justified and free of legacy bloat. | Lock optimal stack via `stack-selector` (`stack_probe.py`) targeting modern editions (Rust 2024, Python 3.12+, TS 5.8+, Go 1.24+) and minimal stdlib-first primitives. |
| **Surface stylometry** | Match neighbour casing, module length, comment ratio ceiling, and commit voice. | Match repo casing, formatting, directory structure, and commit conventions. | Crisp domain nouns, cohesive 150-400 LOC modules, uneven "why"-only comments. |
| **Boundary contracts** | Preserve public signatures, wire schemas, and caller error conventions. | Expose narrow typed entrypoints matching the repo's error idiom. | Parse once at edges; encode invariants in types so illegal states cannot be constructed. |
| **Internal data layout** | Eliminate local `dict` soup, avoidable clones, and pointer churn inside touched functions. | Design contiguous typed layouts (`slots`, `Struct`, flat `Vec` + `u32` IDs, slices) from line 1. | Full data-oriented design (`SoA`, CSR arrays, arena handles, `STRICT` schemas) before control flow. |
| **Core algorithms** | Replace local `O(n^2)` scans, N+1 queries, and sequential `await`-in-loop patterns. | Run full frontier recon + `<thought>` tournament on core compute/state/I/O paths. | Pursue paper-grade or bespoke hybrid mechanisms on hot paths with zero ceremony outside them. |
| **Verification** | Add regression and invariant tests in the existing runner. | Pair core mechanisms with a 15-line naive reference oracle + edge vectors. | Differential reference oracle, seeded property traces, and deterministic virtual-time simulation. |

## 3. Zero-Turn `<thought>` Prior-Breaking Tournament

Writing temporary `/tmp/sota_gate_*.txt` files wastes two tool turns (`~40K-80K` cached input tokens per subagent), races across shared `/tmp` directories, and verifies file deletion rather than code quality. Run the entire tournament inside internal `<thought>` reasoning immediately before your first edit call:

1. **Scope triage (`<= 30` LOC bypass):** If the change is cold config, CLI wiring, or a straightforward localized fix (`<= 30` LOC), skip candidate scoring and write 10-25 lines of direct stdlib code.
2. **Pin versions or lock greenfield stack:** Read `calibrate_repo.py` manifests and lockfiles on brownfield repos so you never emit Pydantic v1 validators in a v2 repo, React 18 patterns in React 19, or Rust 2018 idioms in Rust 2024. On greenfield builds or unspecified frameworks/libraries, lock the language, runtime, storage, and minimal deps via `stack-selector` (`stack_probe.py --recommend "..."`). For non-trivial algorithms, storage engines, concurrency primitives, or numerical kernels, run 1-2 targeted search or repo queries when available to check 2025-2026 state of the art.
3. **Reject Candidate 0 explicitly in `<thought>`:** Identify the reflexive training-distribution answer and name its concrete failure mode (cache-line pointer chasing, scan pollution, lock contention, allocation amplification, quadratic worst case, or representable invalid state).
4. **Score 2-3 higher-ceiling candidates on three axes:**
   - **Axis 1 - Proportionality & Invariant Tightness:** Does complexity match real `N`? Can invalid states be ruled out at compile or parse time via closed sum types, typestate, non-empty slices, branded IDs, or `STRICT` / `WITHOUT ROWID` tables so inner functions need zero defensive null/type checks?
   - **Axis 2 - Mechanical & I/O Sympathy:** Count heap allocations, cache misses, pointer indirections, syscalls, lock acquisitions, and DB/network round-trips per item. Prefer one contiguous pass, SIMD/SWAR word scan, zero-copy slice, or set-based batch statement.
   - **Axis 3 - Conceptual Compression:** Pick the design with the highest ratio of behavioral guarantees to lines of code that still reads top-to-bottom on a single screen without single-caller traits or wrapper structs.
5. **Lock the Reference Oracle in `<thought>`:** Before editing, decide the 10-20 line naive reference function (`oracle_*`) and boundary vectors that tests will run against the fast implementation.

## 4. 2026 Median-Prior vs. Frontier Mechanism Catalog

| Problem Domain | Median-LLM Prior (Candidate 0 - Discard) | Frontier / Principal Candidates to Evaluate |
|---|---|---|
| **Caching & eviction** | `HashMap` + global `Mutex`, or pointer-linked doubly-linked LRU vulnerable to one-hit scan pollution | **S3-FIFO** (small probationary + main + ghost FIFO rings with atomic hit bits; scan-resistant, lower miss ratio than LRU), **W-TinyLFU** (4-bit Count-Min Sketch admission), or clock-sweep bitvec |
| **Graphs, ASTs, DOMs, IRs** | Heap-boxed `Box<Node>` / `Rc<RefCell<Node>>` pointer trees + OOP visitor hierarchies | **Flat arena (`Vec<Node>`) + `u32` newtype indices (`NodeId(u32)`)**, **CSR (`offsets`, `edges`)** contiguous arrays, bitset dataflow, Pratt precedence tables, union-find / e-graphs |
| **Byte, log & text scanning** | `.splitlines()` + per-line regex/substring allocations | Zero-copy slice or `mmap` scan with **`memchr` / 64-bit SWAR word masks**, Aho-Corasick / Teddy SIMD multi-literal prefilters, trigram + **Roaring Bitmap** posting lists |
| **Token & filter matching** | Naive `.includes()` or SQL `LIKE '%code%'` on short codes (`UT`, `OR`, `IN`) or exclusions (`intern`), false-matching `Stuttgart`, `New York`, or `Internal Tools`; split client/server filter logic | **Delimiter/word-boundary regexes**, pair-preserving comma splitting (`City, ST` vs `City1, City2`), and identical filter predicates across server SQL and client JS, backed by adversarial negative-match unit tests |
| **Rate limiting & pacing** | Per-key sliding timestamp Vec/deque or background token-refill timers | **GCRA (Generic Cell Rate Algorithm)**: single `i64` theoretical arrival time (`TAT`) updated via branchless arithmetic or single `AtomicI64` CAS with zero background tasks |
| **Numerics, ML & stats** | Multi-pass materialized arrays (`exp(x)/sum(exp(x))`, two-pass variance, Python element loops) | **Single-pass online/tiled reductions**: online log-sum-exp / Flash tiling, **Welford** online mean/variance, pairwise/Kahan summation, Walsh-Hadamard rotation + SIMD bit-packing |
| **Concurrency & shared state** | Coarse `Arc<Mutex<HashMap>>` held across `.await`, unbounded channels, ad-hoc thread spawns | **Sharded single-writer actors or bounded SPSC/MPSC ring buffers**, read-mostly **`ArcSwap` / RCU** immutable snapshot swaps, structured `TaskGroup` / `JoinSet` with backpressure |
| **State machines & protocols** | 6 mutable booleans (`is_loading`, `has_error`, `retrying`, ...) checked in nested `if` trees | **Pure state-machine reducer `(State, Event) -> (State, SmallVec<Effect>)`** over closed tagged unions; deterministic step loop driven by injected virtual clock |
| **Distributed / local sync** | Wall-clock last-write-wins + full-snapshot JSON polling | **Hybrid Logical Clocks (HLC)**, append-only WAL + idempotency keys, delta-state CRDTs, content-addressed **FastCDC** gear-hash chunks + `BLAKE3` / `xxh3` Merkle trees |
| **Diffing & reconciliation** | `O(N * M)` dense DP table or naive full-list re-render/rewrite | **Myers linear-space `O((N+M)D)` diff** or **Histogram/Patience diff** anchored on low-frequency tokens |
| **Local storage & SQL** | Rewriting full JSON/YAML state files, ORM N+1 loops, `LIMIT k OFFSET 50000` | **SQLite `WAL` + `synchronous=NORMAL` + `STRICT` tables** (`WITHOUT ROWID` on natural compound PKs), batched `UNNEST`/prepared CTE upserts, **keyset `(ts, id)` cursors**, **DuckDB / Polars** vectorized pushdown |
| **Schema, migrations & registries** | Assuming SQL column names or env/feed/provider string literals from memory, unguarded `ALTER TABLE ADD COLUMN` with dynamic defaults, or raw user terms in SQLite FTS5 `MATCH` (`C++`, `node.js`, `-flag` syntax errors) | Verify SQL queries against live DDL / **`PRAGMA table_info`** and config/feed/provider names against live registry definitions; guard additive `ALTER TABLE ADD COLUMN` with `PRAGMA table_info` + constant defaults (backfill dynamic values after); **sanitize FTS5 `MATCH` terms** |
| **Timers, retries & cancel** | Bare `sleep(2 ** attempt)` thundering herds without deadlines | **Decorrelated jitter backoff**, end-to-end deadline / `AbortSignal` / `context.Context` propagation, hierarchical timing wheel or binary-heap timer queue |
| **HTTP fan-out & proxies** | Blocking HTTP handlers awaiting multiple upstream APIs, external boards, or local LLM/embedding inference behind reverse proxies (Tailscale Serve, Cloudflare, nginx, ALB; ~30-60s 504 timeouts) | Return local/cached state synchronously in **`< 200ms`** and dispatch multi-source fan-out asynchronously in the background with **idempotent per-key guards** and client refresh hooks |
| **Remote SSH & CI scripts** | Double-quoted inline `ssh host "... $VAR ..."` scripts with fragile `\$` escaping, buggy `trap ... EXIT` cleanup deleting staged artifacts early, or ignoring self-hosted runner cache ownership and disk growth | Pass scripts via single-quoted heredoc (`ssh host 'bash -s' -- "$ARG"`), verify `trap ... EXIT` only removes temp paths after transfer, and check self-hosted build cache ownership and free disk |
| **Boundary decoding** | Scattered `dict.get()` chains and `isinstance` guards deep inside domain logic | **Parse, don't validate**: decode once at I/O edges (`msgspec.Struct`, Pydantic v2 `TypeAdapter`, zero-copy `serde`, TS discriminated unions) into sealed internal types |
| **Document & upload ingest** | Regex scraping over compressed PDF/DOCX streams, persisting garbled binary noise, or exposing internal/binary keys (`*_base64`, `setting_*`) in API responses | Mature native extractors (**`pdftotext`**) over stream regexes, printable-character / word-ratio gate (**`isCleanHumanText`**) before persisting, and API-boundary stripping of `*_base64` / `setting_*` keys so raw blobs never surface in user views |

## 5. Data-First Design Protocol

Most tangled control flow is downstream of a weak data representation. Design memory layout and invariants before naming functions:

1. **Write down cardinalities, lifetimes, and access ratios first:** Pin order-of-magnitude counts (`10^1` vs `10^7`), read/write skew, ownership lifetime (request-scoped arena vs long-lived state), and cache-line stride (`64 B`) before writing signatures.
2. **Split hot columns from cold payloads (`SoA`):** When an inner scan inspects 8 bytes of metadata (`ts`, `flags`, `key_hash`) across `10^6` entries while cold formatting reads 200-byte strings on `0.1%` of hits, store hot fields in contiguous typed arrays and index cold records by `u32` handle.
3. **Amortize boundary crossings via batching:** Replace `handle_one(x)` inside I/O, FFI, lock, or SQL loops with `handle_batch(xs: &[T])` or fixed-size streaming windows (`64 KiB - 4 MiB` byte buffers, `500-5,000` row SQL batches).
4. **Push fallibility and boundary hygiene to the outer shell:** Normalize defaults, reject malformed inputs or garbled extracted text (`isCleanHumanText`), strip internal/binary keys (`*_base64`, `setting_*`) at API egress, and establish invariants in constructors/decoders so inner kernels stay branch-light and infallible.

## 6. Deterministic Simulation Testing (DST) and Reference Oracles

Whenever you implement a SOTA algorithm, concurrent state machine, custom binary layout, or novel hybrid (such as an inline `[u32; 4]` stack fast-path spilling to a sorted block, or a SIMD prefix filter feeding an exact verifier), prove correctness with TigerBeetle / FoundationDB-style discipline:

1. **Abstract time, randomness, and I/O behind thin deterministic traits/parameters** when testing stateful or concurrent engines so a single `u64` PRNG seed reproduces any interleaving, packet drop, crash/restart, or clock skew deterministically in milliseconds.
2. **Write a 15-line brute-force Reference Oracle inside tests:** Keep an unmistakably simple naive model (`BTreeMap`, `Vec` linear scan, exact FP64 accumulator) in the test module and assert parity against the optimized engine across:
   - Boundary shapes: `0`, `1`, `2`, exact block/ring capacity `-1 / 0 / +1`, all-identical keys, strictly sorted and reverse-sorted streams.
   - Domain hazards: `NaN` / `-0.0` / subnormals, multi-byte UTF-8 codepoints split across buffer boundaries, `u32`/`i64` wraparound, duplicate timestamps, partial writes, short-code negative matches (`UT`/`OR`/`IN`/`intern` against `Stuttgart`/`New York`/`Internal Tools`), and FTS5 punctuation (`C++`, `node.js`, `-flag`).
   - Seeded operation traces: `1,000-10,000` randomized `insert / get / evict / compact / step` operations asserting live structural invariants and exact oracle equivalence after every step (logging the failing `seed` on mismatch).
3. **Document only the non-obvious invariant:** Zero tutorial comments; place a 1-3 line note on the exact bit layout, memory-ordering pair (`Acquire`/`Release`), complexity bound, or paper citation a maintainer cannot reconstruct at a glance.
