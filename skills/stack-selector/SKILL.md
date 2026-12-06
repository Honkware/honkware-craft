---
name: stack-selector
description: Select 2026 technology stacks and minimal libraries before writing code using live environment probing, strict greenfield/brownfield precedence, a 6-axis Pareto protocol, dependency bloat audits, and direct hand-offs to human-writer-and-committer and anti-slop-ui.
---
# Stack Selector (2026)

Pick the simplest technology stack that hits the required latency ceiling, invariant tightness, and deployment footprint. Probe the actual machine and repository manifests before choosing languages or libraries so decisions rest on live toolchain reality instead of stale training defaults.

## Strict Precedence

Apply these three precedence tiers in strict order before creating files or adding dependencies:

1. **Explicit user stack choices always win.** When the user specifies a language, framework, runtime, or library, lock that choice and only fill unspecified sub-layers (testing, linting, storage, build flags) with minimal 2026 defaults.
2. **Existing brownfield manifests and lockfiles win on brownfield edits.** When editing an existing repo (`Cargo.toml`, `pyproject.toml`, `package.json`, `go.mod`, `pixi.toml`), preserve its language, edition, package manager, and dependency budget. Never inject alien frameworks or dual toolchains into an existing single-stack repo unless creating a justified polyglot boundary.
3. **Run `scripts/stack_probe.py` and the 6-Axis Pareto Selection Protocol when unspecified.** On greenfield builds, new standalone subsystems, or new library choices, probe installed toolchains and score candidate stacks before writing implementation code.

## Live Environment & Recommendation CLI (`scripts/stack_probe.py`)

Run `scripts/stack_probe.py` (Python 3.12 stdlib only, parallel `ThreadPoolExecutor` toolchain probe) against the target directory:

```bash
# 1. Probe installed toolchains, CPU/RAM/GPU hardware, and repo manifests -> greenfield | brownfield | hybrid
python3 "<SKILL_DIR>/scripts/stack_probe.py" --repo "<DIR>" --format json

# 2. Run the 6-axis Pareto stack selector with optional constraints
python3 "<SKILL_DIR>/scripts/stack_probe.py" \
  --recommend "<project description>" \
  [--repo "<DIR>"] \
  [--constraints "offline,low-latency,single-binary,zero-deps,high-throughput,rapid-prototype,gpu,strict-csp,edge-deploy"] \
  [--format md|json]

# 3. Audit existing manifests for deprecated or bloated dependencies and suggest 2026 replacements
python3 "<SKILL_DIR>/scripts/stack_probe.py" --audit-deps "<REPO_OR_MANIFEST>" --format md|json
```

When `--audit-deps` flags deprecated packages (`moment`, `axios`, `react-scripts`, `pydantic<2`, `requests`, `lazy_static`, `structopt`, `gorilla/mux`), consult `references/library-replacements.md` before writing code that extends legacy patterns.

## 6-Axis Pareto Selection Protocol

Score 2-3 viable candidate stacks across all 6 axes (`0-10` each, `60` total) using workload classification, active constraints, and live probe output. Reject any candidate dominated on active constraints or anchored to deprecated boilerplate.

| Axis | Evaluation Criteria | Disqualifying Failure Mode |
|---|---|---|
| 1. Workload Latency & Concurrency | P99 latency target, throughput ceiling, CPU vs I/O bound profile, memory/GC jitter tolerance | Python/Node hot loops on sub-ms datapaths; heavy thread-per-conn stacks on C100k I/O |
| 2. Deployment & Runtime Simplicity | Single static binary vs runtime container, zero-build assets, offline resilience, cold-start time | Bundling Chromium/Electron or 300MB `node_modules` for a CLI or embedded daemon UI |
| 3. Compile/Parse-Time Invariant Tightness | Sum types, ownership/lifetimes, static types, `STRICT` SQL schemas, edge schema parsing | Stringly-typed dicts, runtime `any`, unvalidated client state, untyped JSON blobs |
| 4. 2026 Ecosystem Health & Minimal Footprint | Active maintenance, stdlib/web-platform first, lockfile hygiene, shallow dependency tree | Legacy packages (`moment`, `axios`, `CRA`, `poetry`, `pydantic v1`, `lazy_static`, `gorilla/mux`) |
| 5. Local Environment & Hardware Readiness | Live `stack_probe.py` results: installed compilers, package managers, CPU cores, RAM GB, GPU/CUDA | Selecting Mojo/CUDA when `nvidia-smi` and `mojo` are absent without a remote GPU plan |
| 6. Team & Maintenance Ergonomics | Build speed, test loop latency, single-language cohesion, onboarding clarity | Adding FFI or a second runtime when single-language vectorized/async code fits comfortably |

### Constraint Modifiers & Minimalism Rules

Apply these constraint shifts and stdlib-first defaults before locking the winner:

| Constraint / Rule | Selection Effect |
|---|---|
| `single-binary` / `offline` | Prioritize Rust 2024 or Go 1.24 static binaries with embedded assets (`include_str!` / `embed.FS`) and local SQLite `WAL` `STRICT`. |
| `low-latency` / `high-throughput` | Disqualify GC/dynamic event loops on microsecond paths; route hot cores to Rust 2024 (or C++23 / Zig 0.14). |
| `strict-csp` (`style-src 'self'`) | Default embedded binary UIs to zero-build Vanilla HTML5 + `@layer` CSS + ESM with zero inline `style=` attributes. |
| `zero-deps` | Prefer stdlib primitives (`std::env::args_os`, `LazyLock`, `net/http.ServeMux`, `tomllib`, `fetch`, `Intl`, `<dialog>`, `popover`). |
| `rapid-prototype` / `edge-deploy` | Favor `uv` Python (`polars`/`duckdb`), Go stdlib, Bun, or Astro/Hono Workers (`<1 MB` edge bundle); skip multi-service splits. |
| `gpu` | Verify GPU presence in `stack_probe.py`; if local GPU is absent, keep target arch pinned (`sm_90`/`sm_120`) for remote dispatch. |
| Anti-polyglot discipline | Keep one language until measured CPU/FFI profiling, browser WASM/WebGPU needs, or an existing data/ML boundary pays for the split. |

## Direct Hand-Off Gate

Lock the winning stack in one short specification, then pass exact parameters directly into downstream skills without re-litigating the choice:

| Downstream Skill | Exact Contract Handed Off | Trigger Condition |
|---|---|---|
| `human-writer-and-committer` | Locked language + edition (`Rust 2024`, `Python 3.12+`, `Go 1.24+`, `TS 5.8+`), package manager (`uv`, `cargo`, `pnpm`/`bun`), storage (`SQLite WAL STRICT`, `DuckDB`, `Polars`), minimal dependency list, and `greenfield`/`brownfield`/`hybrid` envelope | Always; feeds step 1 (`Pin`) of the Zero-Turn `<thought>` Prior-Breaking Tournament |
| `anti-slop-ui` | Locked UI host model (zero-build Vanilla embedded asset vs Astro islands vs React 19 + `@base-ui/react` + Tailwind v4 vs Canvas/WebGPU), CSP boundary (`style-src 'self'`), and transport (`SSE`, `WebSocket`, REST) | Whenever the project renders HTML, CSS, Canvas, or interactive web views |
| `nitter-social-intel` | Candidate frontier libraries or inference/compiler runtimes to cross-check against recent builder benchmarks and community ground truth | Optional when choosing fast-moving LLM inference engines, compilers, or frontier packages |

### 12-Archetype Quick Dispatch

| Archetype | Default 2026 Winner | Runner-Up |
|---|---|---|
| CLI & DevTools | Rust 2024 (`std::env::args_os` / `clap` v4) | Go 1.24 (`flag` / `os`) |
| Low-Latency Systems / HFT | Rust 2024 (`bytemuck`, `memmap2`, zero-alloc) | C++23 / Zig 0.14 |
| High-Concurrency APIs | Go 1.24 (`net/http` `ServeMux`, `errgroup`) | Rust 2024 (`axum`) / Bun Hono |
| Full-Stack Web & Storefronts | TS 5.8 (`Next.js` 15+ / `TanStack Start` + React 19) | SvelteKit 2 / Astro Islands |
| Static, Docs & Marketing | Astro 5+ (zero-JS islands + Tailwind v4) | Vanilla HTML5 + `@layer` CSS |
| Embedded Rust/Go Binary UI | Rust/Go + Zero-Build Vanilla HTML/CSS/ESM (`strict-csp`) | Rust/Go + Vite/Preact `embed` |
| Local-First / SQLite / Desktop | SQLite `WAL` `STRICT` + Rust (`Tauri` 2 / `ratatui`) | OPFS / Go + `modernc/sqlite` |
| Data, ETL & Analytics | Python 3.12 (`uv` + `polars` + `duckdb`) | Rust (`polars` / `datafusion`) |
| AI / LLM Agents & Inference | Python 3.12 (`uv` + `httpx` + `msgspec`/`pydantic>=2`) | TS (`@ag-ui/core`) / Rust |
| GPU, CUDA & Mojo Compute | Mojo (`LayoutTensor`, `SIMD`) or CUDA/Triton | Rust (`wgpu` / `cudarc`) |
| Mobile & Cross-Platform PWAs | TS 5.8 PWA (`Service Worker` + `OPFS` + CSS `dvh`) | Expo / React Native (New Arch) |
| Realtime & Multiplayer | TS 5.8 Canvas/WebGL2 + WebSocket + `Yjs`/`Loro` | Rust WASM + `axum` WS |

### Canonical Hand-Off Examples

1. **Embedded daemon console:** Lock `Rust 2024 (axum + include_str!) + Vanilla @layer CSS/ESM + SSE` -> hand `brownfield/greenfield Rust 2024` to `human-writer-and-committer` and `Operate x Precision Technical + style-src 'self'` to `anti-slop-ui`.
2. **Tabular analytics pipeline:** Lock `Python 3.12+ (uv + polars + duckdb + ruff)` -> hand locked deps and Parquet storage to `human-writer-and-committer` (skip `anti-slop-ui` when CLI/batch only).
3. **E-commerce storefront:** Lock `TypeScript 5.8+ (Next.js 15+ / TanStack Start + React 19 + @base-ui/react + Tailwind v4 + zod)` -> hand typed schema contract to `human-writer-and-committer` and `Transact` surface craft to `anti-slop-ui`.
4. **Brownfield workspace extension:** When `stack_probe.py --repo` returns `brownfield` (`Cargo.toml` Rust 2024 or `pyproject.toml`), lock the existing edition/package manager and only audit/replace deprecated dependencies on touched modules.

## Deep References

1. [references/stack-matrix.md](references/stack-matrix.md) - 2026 workload-to-stack matrix across all 12 archetypes (Primary, Runner-Up, Rejected Legacy Traps, Minimal Libraries).
2. [references/library-replacements.md](references/library-replacements.md) - 2026 "Use This, Not That" minimalism catalog across TS/JS, Python, Rust, Go, C++/Zig, and Web Platform.
3. [references/polyglot-boundaries.md](references/polyglot-boundaries.md) - Hybrid interface contracts (`PyO3`/Arrow, Rust/Go + Vanilla UI, TS + typed RPC/SSE, WASM/WebGPU) and criteria against adding a second language.
4. Ground all stack selections and hand-offs in measured `stack_probe.py` outputs rather than training-cutoff assumptions.
5. Re-run `stack_probe.py --audit-deps` whenever adding or upgrading third-party dependencies in any manifest.