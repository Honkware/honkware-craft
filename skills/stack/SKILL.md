---
name: stack
description: Autonomous 2026 technology stack, language, framework, storage, and dependency selection. Use when starting greenfield projects, adding standalone subsystems, auditing legacy dependencies, or when the user leaves the stack unspecified.
license: MIT
metadata:
  author: Honkware
  version: "4.0.0"
---
# Autonomous Stack Selector

Select high-leverage, low-bloat 2026 technology stacks grounded in live host toolchains and hardware rather than outdated defaults. Always respect explicit user choices and existing brownfield manifests first.

## Workflow (1-Turn Probe + Lock)

1. **Probe in 1 call:** Run `lilskil probe --repo . --recommend "<project description>" [--constraints "<csv>"] [--audit-deps .]` (or `lilskil orient --repo .` at session start).
2. **Score on 6 Pareto axes** ([Stack Matrix](references/stack-matrix.md)): cold-start & binary portability, runtime throughput, ecosystem fit, maintenance complexity, memory footprint, and agent-friendliness.
3. **Prefer stdlib and zero-bloat replacements** ([Library Replacements](references/library-replacements.md)): avoid pulling heavyweight dependencies when stdlib (`net/http`, `encoding/json`, `fetch`, `tomllib`) or a single modern tool (`ruff`, `biome`, `vite`, `uv`) replaces 3–5 legacy packages.
4. **Engineer polyglot boundaries cleanly** ([Polyglot Boundaries](references/polyglot-boundaries.md)): keep crossings coarse-grained, derive schemas from one source of truth, propagate cancellation end-to-end, and diff upstream contracts line-by-line for drop-in replacements (including `CGO_ENABLED=0` static binaries when compiled CLIs target another runtime ecosystem).
5. **Hand off the locked contract** into `craft` and `ui` before writing code.

## CLI Reference (`lilskil probe` / `scripts/lilskil.sh probe`)

```bash
# Probe local toolchains, CPU/RAM/GPU hardware, and repo manifests
lilskil probe --repo . [--format md|json]

# 6-axis Pareto recommendation with constraints (single-binary, offline, low-latency, web-ui, ml, cli)
lilskil probe --repo . --recommend "<project>" --constraints "single-binary,low-latency"

# Audit existing manifests for deprecated or bloated dependencies
lilskil probe --audit-deps . [--format md|json]
```

## Deep References (Load on Demand)

- [Stack Matrix](references/stack-matrix.md): 6-axis Pareto protocol and 2026 language/runtime/storage tiers.
- [Polyglot Boundaries](references/polyglot-boundaries.md): compiled control plane + thin worker, WASM/WebGPU, FFI/IPC rules.
- [Library Replacements](references/library-replacements.md): stdlib-first and modern consolidated tool replacements.