---
name: stack
description: Autonomous 2026 technology stack, language, framework, storage, and dependency selection with strict precedence, 6-axis Pareto scoring, and dependency audits. Use when starting greenfield projects, adding standalone subsystems, auditing legacy dependencies, or when the user leaves the stack unspecified.
license: MIT
metadata:
  author: Honkware
  version: "4.1.0"
---
# Autonomous Stack Selector

Select high-leverage, low-bloat 2026 technology stacks grounded in live host toolchains and hardware rather than outdated defaults.

## Strict Precedence

Apply these three tiers in order before creating files or adding dependencies. First, explicit user stack choices always win; lock the user's choice and only fill unspecified sub-layers (testing, linting, storage, build flags) with minimal defaults. Second, existing brownfield manifests and lockfiles (`Cargo.toml`, `pyproject.toml`, `package.json`, `go.mod`, `pixi.toml`) win on brownfield edits; preserve the repo's language, edition, package manager, and dependency budget without injecting alien frameworks. Third, when stack or dependencies are unspecified on greenfield builds, standalone subsystems, or new library additions, run `lilskil probe` and the 6-axis Pareto protocol before writing implementation code.

## 6-Axis Pareto Selection Protocol

Score 2-3 viable candidates across all 6 axes (`0-10` each, `60` total) using workload classification, active constraints, and live probe output.

| Axis | Evaluation Criteria | Disqualifying Failure Mode |
|---|---|---|
| 1. Workload latency & concurrency | P99 target, CPU vs I/O profile, memory/GC jitter tolerance | Python/Node hot loops on sub-ms datapaths; heavy thread-per-conn stacks on C100k I/O |
| 2. Deployment & runtime simplicity | Single static binary vs container, zero-build assets, offline resilience, cold start | Bundling Chromium/Electron or 300MB `node_modules` for a CLI or embedded daemon UI |
| 3. Compile/parse-time invariants | Sum types, ownership, static types, `STRICT` SQL schemas, edge schema parsing | Stringly-typed dicts, runtime `any`, unvalidated client state, untyped JSON blobs |
| 4. Ecosystem health & minimal footprint | Active maintenance, stdlib/web-platform first, shallow lockfile tree | Legacy packages (`moment`, `axios`, `CRA`, `poetry`, `pydantic<2`, `lazy_static`, `gorilla/mux`) |
| 5. Local environment readiness | Live `lilskil probe` output: installed compilers, RAM, CPU cores, GPU/CUDA | Selecting Mojo/CUDA when `nvidia-smi` and `mojo` are absent without a remote GPU plan |
| 6. Team & maintenance ergonomics | Build speed, test loop latency, single-language cohesion, onboarding clarity | Adding FFI or a second runtime when single-language code fits comfortably |

## Constraint Modifiers & Archetype Defaults

| Constraint / Archetype | Selection Effect |
|---|---|
| `single-binary` / `offline` / CLI | Prefer Go 1.24 (`CGO_ENABLED=0`) or Rust 2024 static binaries with embedded assets (`embed.FS` / `include_str!`) and SQLite `WAL` `STRICT`. |
| `low-latency` / `high-throughput` | Disqualify GC/dynamic event loops on microsecond paths; route hot cores to Rust 2024, C++23, or Zig. |
| `strict-csp` (`style-src 'self'`) | Default embedded binary UIs to zero-build HTML5 + `@layer` CSS + ESM with zero inline `style=` attributes. |
| `zero-deps` | Prefer stdlib primitives (`net/http.ServeMux`, `encoding/json`, `flag`, `tomllib`, `fetch`, `Intl`, `<dialog>`, `popover`). |
| Polyglot boundaries | Keep crossings coarse-grained, derive schemas from one source of truth, propagate cancellation end-to-end, and diff upstream contracts line-by-line for drop-in replacements. |

## CLI Reference (`lilskil probe` / `scripts/lilskil.sh probe`)

```bash
# Probe local toolchains, CPU/RAM/GPU hardware, and repo manifests
lilskil probe --repo . [--format md|json]

# 6-axis Pareto recommendation with constraints
lilskil probe --repo . --recommend "<project>" --constraints "single-binary,low-latency"

# Audit existing manifests for deprecated or bloated dependencies
lilskil probe --audit-deps . [--format md|json]
```

Hand the locked stack contract directly into `craft` and `ui` before writing code. When `--audit-deps` flags legacy packages, consult [Library Replacements](references/library-replacements.md) before extending old patterns.

## Deep References (Load on Demand)

1. [Stack Matrix](references/stack-matrix.md) for 6-axis Pareto tiers and 12-archetype language/runtime/storage guidance.
2. [Polyglot Boundaries](references/polyglot-boundaries.md) for compiled control plane plus thin worker, WASM/WebGPU, and FFI/IPC rules.
3. [Library Replacements](references/library-replacements.md) for stdlib-first and modern consolidated tool replacements.