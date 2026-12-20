# Polyglot & Hybrid Architecture Boundaries

Every language boundary introduces serialization overhead, build-graph coupling, and debugging friction. Add a second language only when hardware isolation, runtime placement (browser vs server), or measured profiling proves a single-language architecture hits a hard wall.

## Canonical 2026 Hybrid Boundaries

| Pattern | Host & Kernel Split | Boundary Contract | When It Pays Off |
|---|---|---|---|
| **1. Rust (`PyO3` / `maturin`) inside Python Data/ML** | Python (`uv` + `polars`/`torch`) handles orchestration, notebooks, and HTTP; Rust crate compiles native wheel (`[tool.maturin]`) for hot parsers/simulators | Pass **Apache Arrow** buffers (`arro3` / Arrow C Data Interface) or NumPy `PyReadonlyArray` slices zero-copy; release the GIL (`py.allow_threads`) or support `3.13t` free-threading; batch inputs (`process_batch`) rather than crossing FFI per row | Tight inner loops (>10^5 iterations/call), custom binary codecs, stateful graph/orderbook kernels where vectorizing in Polars/NumPy is awkward |
| **2. Rust/Go Engine + Zero-Build Vanilla UI** | Rust (`axum`/`tiny_http`) or Go (`net/http`) owns engine, storage, auth, and serves static HTML/CSS/JS via `include_str!`/`rust-embed` or `embed.FS` | Single static binary; strict CSP `default-src 'self'; style-src 'self'` (zero inline `style=`); `@layer` CSS + ESM scripts; SSE (`EventSource`) or typed JSON/binary poll endpoints | Daemon inspectors, local developer tools, appliances, HFT/system consoles where Node toolchains and Electron bloat are unacceptable |
| **3. TypeScript Frontend + Typed RPC/SSE Backend** | TypeScript 5.8 UI (`Next.js`/`TanStack Start`/`React 19`) talks to Go, Rust, or Python service backend | Generate client types from one schema (**OpenAPI -> `openapi-typescript`**, **Protobuf/ConnectRPC**, or shared **JSON Schema -> `zod` + Pydantic v2/`serde`**); stream agent/live updates via **SSE / AG-UI**; forward `AbortSignal` to HTTP/SQL deadlines | Multi-user SaaS, storefronts, or AI copilots separating reactive browser state from backend concurrency, GPU inference, or ACID storage |
| **4. WASM / WebGPU In-Browser Kernels** | TypeScript UI shell hosts Rust (`wasm32-unknown-unknown`) or **WGSL WebGPU** compute pipelines directly inside browser/worker memory | Exchange flat `Uint8Array` / `Float32Array` chunks over linear WASM memory (`Web Worker` off main thread) instead of high-frequency `wasm-bindgen` JS string/object marshaling; gate WebGPU behind `navigator.gpu` with CPU fallback | CAD/vector studios, audio/video codecs, local cryptography, client-side physics/CRDT sync, or offline privacy tools needing 0ms network round-trips |
| **5. Compiled Control Plane (Go/Rust) + Thin Embedded Python/CUDA Worker** | Pure Go (`CGO_ENABLED=0`) or Rust owns HTTP/SSE, auth, templating, parsing, scheduling, and cancellation; a tiny embedded Python script (auto-spawned from the binary) calls the upstream ML/GPU engine directly | Local Unix domain socket with compact binary/length-prefixed frames; forward request cancellation immediately; leave upstream engine Python/CUDA orchestration untouched so library updates track automatically | High-concurrency servers wrapping fast-moving Python+CUDA engines that expose no stable C ABI, without forcing users to install Go/Rust toolchains |

## Boundary Engineering Rules

1. **Zero per-item boundary crossings:** Never invoke FFI (`PyO3`), `wasm-bindgen`, or local HTTP/IPC inside an item loop. Batch `1,000-10,000` records or contiguous byte slices per crossing so FFI/serialization overhead stays `< 1%` of compute time.
2. **One source of truth for schemas:** Never hand-maintain duplicate TypeScript interfaces alongside Rust/Go/Python structs when schemas change together. Derive types from one schema (`OpenAPI`, `Protobuf`, or build-time codegen) and validate strictly at ingress.
3. **Isolate build toolchains:** Keep Rust/Python builds unified under `uv` + `maturin` (or `pixi`), and keep embedded UIs zero-build so CI does not coordinate `cargo` + `pip` + `pnpm` unless an app genuinely requires all three.
4. **Propagate cancellation across boundaries:** Map browser `AbortController` -> HTTP disconnect -> Go `context.Context` / Rust `tokio` drop / Python `asyncio.TaskGroup` cancel -> SQL query timeout so abandoned requests stop burning server compute.
5. **Diff upstream contracts for drop-in replacements:** When replacing an existing server or CLI, compare its upstream sample config and env defaults line-by-line (including device ordering defaults such as `CUDA_DEVICE_ORDER=PCI_BUS_ID`, legacy key aliases, tilde path expansion, and venv auto-discovery), verify `CGO_ENABLED=0` cross-compilation early, and run an end-to-end CLI startup check alongside mocked unit tests.

## When NOT to Add a Second Language

Reject a polyglot split and stay single-language whenever any of these apply:

| Anti-Pattern | Why Single-Language Wins | Correct Single-Language Move |
|---|---|---|
| Adding Rust/C++ FFI to a Python script whose runtime is <100ms or I/O bound | Compilation, wheel matrix, and debug symbols cost far more than saving 20ms | Stay in Python 3.12 (`uv` + `polars`/`duckdb` vectorized SQL pushdown or `httpx` concurrency) |
| Adding a Node/Vite SPA build step inside a small Rust/Go admin tool | Introduces `node_modules`, bundler drift, and dual CI caching for 3 tables and 2 modals | Embed zero-build Vanilla HTML5 + `@layer` CSS + modular ES2024 JS directly via `include_str!` / `embed.FS` |
| Spinning up a separate Python microservice solely for basic text/regex/stats inside a Go/Rust backend | Serialization + HTTP hop + second deploy artifact destroys latency gains | Write the algorithm natively in Go/Rust (or call out only when heavy ML/PyTorch weights require Python/CUDA) |
| Introducing WASM for ordinary CRUD forms, sorting 500 table rows, or markdown rendering | WASM binary download + instantiation latency loses to native JS engines on small `N` | Keep standard JS `TypedArray` / `toSorted` / `Web Worker`; add WASM only after measuring >16ms frame drops |
| Mixing two backend web frameworks (e.g., FastAPI + Express) for one product surface | Splits auth middleware, logging, error handling, and deploy pipelines in half | Consolidate onto one primary backend stack from `references/stack-matrix.md` |
