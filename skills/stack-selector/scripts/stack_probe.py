#!/usr/bin/env python3
"""Probe VM toolchains, hardware, and repo manifests, score 2026 stacks across 6 Pareto axes, and audit dependencies."""
from __future__ import annotations

import argparse
import concurrent.futures
import json
import os
import re
import subprocess
import sys
import time
try:
    import tomllib
except ModuleNotFoundError:
    try:
        import tomli as tomllib  # type: ignore[no-redef]
    except ModuleNotFoundError:
        tomllib = None  # type: ignore[assignment]
from pathlib import Path

SKIP_DIRS = {
    ".git", ".hg", ".svn", "node_modules", "vendor", "dist", "build",
    "target", ".venv", "venv", "__pycache__", ".mypy_cache", ".pytest_cache",
    ".ruff_cache", ".next", ".nuxt", "coverage",
}

# Ordered slowest-first so tail subprocesses launch immediately in the worker pool.
TOOLCHAIN_SPECS: list[tuple[str, list[str]]] = [
    ("gh", ["--version"]),
    ("rustc", ["--version"]),
    ("clang", ["--version"]),
    ("docker", ["--version"]),
    ("uv", ["--version"]),
    ("cargo", ["--version"]),
    ("ruff", ["--version"]),
    ("node", ["--version"]),
    ("go", ["version"]),
    ("rg", ["--version"]),
    ("python3", ["--version"]),
    ("bun", ["--version"]),
    ("sqlite3", ["--version"]),
    ("gcc", ["--version"]),
    ("mojo", ["--version"]),
    ("zig", ["version"]),
    ("duckdb", ["--version"]),
    ("pnpm", ["--version"]),
    ("npm", ["--version"]),
]

VERSION_RE = re.compile(r"(\d+\.\d+(?:\.\d+)?)")
PEP508_SPLIT_RE = re.compile(r"^([A-Za-z0-9][A-Za-z0-9._-]*)(?:\[[^\]]*\])?(.*)$")
GO_MOD_VER_RE = re.compile(r"^go\s+(\S+)", re.MULTILINE)
GO_REQ_LINE_RE = re.compile(r"^\s*(?:require\s+)?([^\s/]+(?:/[^\s]+)+)\s+(v\S+)", re.MULTILINE)
PY_LEGACY_V1_RE = re.compile(r"(?:<\s*2(?:\.0+)?\b|==\s*1(?:\.\d+)*\b|~~?=\s*1\.|<=\s*1(?:\.\d+)*\b)")

VALID_CONSTRAINTS = {
    "offline",
    "low-latency",
    "single-binary",
    "zero-deps",
    "high-throughput",
    "rapid-prototype",
    "gpu",
    "strict-csp",
    "edge-deploy",
}

JS_DEPRECATED_DEPS: dict[str, tuple[str, str]] = {
    "moment": (
        "Legacy mutable date library in maintenance mode with large bundle footprint",
        "Intl.DateTimeFormat / Temporal (or date-fns v4 only for calendar arithmetic)",
    ),
    "moment-timezone": (
        "Heavy timezone bundle superseded by built-in IANA Intl support",
        "Intl.DateTimeFormat(..., { timeZone }) / Temporal.ZonedDateTime",
    ),
    "lodash": (
        "Redundant utility bundle superseded by ES2024+ built-ins",
        "Object.groupBy, structuredClone, Array.toSorted, Set methods",
    ),
    "lodash-es": (
        "Redundant utility dependency for primitives covered by stdlib JS",
        "Object.groupBy, structuredClone, Array.toSorted, Set methods",
    ),
    "underscore": (
        "Legacy utility library superseded by standard JavaScript array/object methods",
        "Native Array, Object.groupBy, and Map/Set primitives",
    ),
    "axios": (
        "Redundant HTTP wrapper now covered by native fetch and AbortSignal",
        "Native fetch + AbortSignal.any([sig, AbortSignal.timeout(ms)])",
    ),
    "node-fetch": (
        "Unneeded polyfill in Node 22+ and modern runtimes with built-in fetch",
        "Native global fetch",
    ),
    "isomorphic-fetch": (
        "Legacy universal fetch shim superseded by standard fetch across runtimes",
        "Native global fetch",
    ),
    "request": (
        "Deprecated unmaintained HTTP client with known security/maintenance risk",
        "Native fetch + AbortSignal.timeout(ms)",
    ),
    "react-scripts": (
        "Unmaintained Create React App toolchain locked to legacy Webpack configs",
        "Vite 6+ (SPA), Astro 5+ (static/marketing), or Next 15+/TanStack Start (SSR)",
    ),
    "create-react-app": (
        "Deprecated scaffolding package that should not be added to dependencies",
        "Vite 6+ (SPA), Astro 5+ (static/marketing), or Next 15+/TanStack Start (SSR)",
    ),
    "webpack": (
        "Heavy legacy bundler configuration superseded by Vite/Rolldown or Bun",
        "Vite 6+, esbuild, Bun bundler (or Rspack for Webpack migrations)",
    ),
    "webpack-cli": (
        "Legacy Webpack CLI bundler overhead",
        "Vite 6+ or Bun bundler",
    ),
    "webpack-dev-server": (
        "Legacy Webpack dev server replaced by native ESM dev servers",
        "Vite dev server or Bun dev server",
    ),
    "jest": (
        "Slow CJS/Babel transform test runner compared to native Node/Bun/Vitest",
        "node --test (node:test), bun test, or Vitest",
    ),
    "ts-jest": (
        "Slow TypeScript transpilation layer over Jest",
        "node --test --experimental-strip-types, bun test, or Vitest",
    ),
    "babel-jest": (
        "Legacy Babel test transform pipeline",
        "Vitest or native node:test / bun test",
    ),
    "enzyme": (
        "Unmaintained React 16/17 test renderer incompatible with React 19",
        "@testing-library/react, Vitest Browser Mode, or Playwright",
    ),
    "uuid": (
        "Extra dependency for RFC 4122 v4 UUID generation built into Web Crypto",
        "crypto.randomUUID()",
    ),
    "dotenv": (
        "Unneeded dependency on Node 20.12+/22+ and Bun with native .env loading",
        "node --env-file=.env / process.loadEnvFile() or native Bun .env",
    ),
}

PY_DEPRECATED_DEPS: dict[str, tuple[str, str]] = {
    "requests": (
        "Sync-only HTTP client lacking native async TaskGroup / HTTP2 support",
        "httpx (async + strict timeouts) or stdlib urllib.request for zero-dep scripts",
    ),
    "poetry": (
        "Slow Python-based solver replaced by single-binary uv + PEP 621 lockfiles",
        "uv + PEP 621 pyproject.toml + uv.lock",
    ),
    "poetry-core": (
        "Poetry build backend tied to legacy Poetry workflow",
        "uv + hatchling (or maturin for Rust extensions)",
    ),
    "black": (
        "Separate Python formatter superseded by unified ruff format",
        "ruff format",
    ),
    "flake8": (
        "Slow plugin-heavy linter superseded by ruff check",
        "ruff check",
    ),
    "isort": (
        "Separate import sorter superseded by ruff check --select I",
        "ruff check --select I",
    ),
    "pylint": (
        "Slow legacy linter with high false-positive ceremony",
        "ruff check + pyright/mypy/ty",
    ),
    "pkg-resources": (
        "Deprecated setuptools runtime resource lookup with heavy import overhead",
        "stdlib importlib.metadata",
    ),
    "tomli": (
        "Backport TOML parser unnecessary on Python 3.11+",
        "stdlib tomllib",
    ),
    "toml": (
        "Unmaintained legacy TOML package",
        "stdlib tomllib (read) / tomli-w (write)",
    ),
    "nose": (
        "Unmaintained Python test runner broken on modern Python",
        "pytest",
    ),
    "nose2": (
        "Legacy unittest wrapper superseded by pytest",
        "pytest",
    ),
}

RUST_DEPRECATED_DEPS: dict[str, tuple[str, str]] = {
    "lazy_static": (
        "Macro-based global init superseded by Rust 1.80+ stdlib LazyLock",
        "std::sync::LazyLock / std::sync::OnceLock",
    ),
    "once_cell": (
        "Mostly superseded by stdlib OnceLock / LazyLock in Rust 2024",
        "std::sync::OnceLock / std::sync::LazyLock",
    ),
    "structopt": (
        "Deprecated CLI derive crate merged into clap v4",
        "clap v4 (derive) or flat std::env::args_os() loop",
    ),
    "failure": (
        "Deprecated error crate with broken backtrace ergonomics",
        "thiserror v2 (libraries) / anyhow (binaries)",
    ),
    "error-chain": (
        "Deprecated macro error boilerplate crate",
        "thiserror v2 (libraries) / anyhow (binaries)",
    ),
    "atty": (
        "Unmaintained TTY check crate (RUSTSEC-2021-0145)",
        "std::io::IsTerminal",
    ),
    "ansi_term": (
        "Unmaintained ANSI styling crate",
        "anstream or inline ANSI escapes",
    ),
    "tempdir": (
        "Deprecated temporary directory crate",
        "tempfile",
    ),
}

GO_DEPRECATED_DEPS: dict[str, tuple[str, str]] = {
    "github.com/gorilla/mux": (
        "Third-party router superseded by Go 1.22+ stdlib ServeMux path/method patterns",
        "stdlib net/http.ServeMux ('GET /items/{id}', r.PathValue)",
    ),
    "github.com/pkg/errors": (
        "Archived error wrapper superseded by Go stdlib errors and fmt %w",
        "stdlib errors.Join / errors.Is / errors.As / fmt.Errorf('%w', err)",
    ),
    "github.com/dgrijalva/jwt-go": (
        "Unmaintained JWT library with unresolved security advisories",
        "github.com/golang-jwt/jwt/v5",
    ),
    "github.com/satori/go.uuid": (
        "Archived UUID package",
        "github.com/google/uuid or stdlib crypto/rand",
    ),
}

CANDIDATE_STACKS: list[dict[str, object]] = [
    {
        "id": "rust-systems",
        "name": "Rust (2024 Edition) Low-Latency Systems Core",
        "language": "rust",
        "edition_or_runtime": "Rust 2024 (edition = \"2024\")",
        "archetypes": ["low_latency_systems", "high_concurrency_apis", "data_etl_analytics"],
        "required_tools": ["rustc", "cargo"],
        "base_axes": {
            "workload_latency_concurrency": 9.8,
            "deployment_simplicity": 9.2,
            "invariant_tightness": 9.9,
            "ecosystem_minimalism": 9.0,
            "team_ergonomics": 7.0,
        },
        "minimal_libraries": ["bytemuck", "zerocopy", "memmap2", "crossbeam / mio or tokio-tungstenite", "blake3"],
        "storage": "mmap WAL / flat SoA arena / SQLite WAL STRICT",
        "ui_layer": None,
        "rejected_legacy_traps": [
            "Python asyncio or Node.js event loops on microsecond tail-latency paths",
            "lazy_static! + Arc<Mutex<HashMap>> coarse locking across I/O",
            "Heap-boxed Box<Node> pointer graphs instead of contiguous index arenas",
        ],
        "handoff_notes": "Lock Rust 2024 edition in Cargo.toml, keep hot datapaths zero-alloc with flat arenas and SPSC/sharded queues, and pair core parsers/engines with a 15-line brute-force oracle test.",
    },
    {
        "id": "cpp-zig-systems",
        "name": "C++23 / Zig (0.14+) Systems Kernel",
        "language": "cpp",
        "edition_or_runtime": "C++23 (clang/gcc) or Zig 0.14+",
        "archetypes": ["low_latency_systems", "gpu_cuda_mojo_compute"],
        "required_tools": ["clang", "gcc"],
        "base_axes": {
            "workload_latency_concurrency": 9.6,
            "deployment_simplicity": 8.6,
            "invariant_tightness": 7.6,
            "ecosystem_minimalism": 8.3,
            "team_ergonomics": 6.8,
        },
        "minimal_libraries": ["std::span", "std::expected", "io_uring / epoll (or Zig MultiArrayList)"],
        "storage": "mmap ring / flat arena",
        "ui_layer": None,
        "rejected_legacy_traps": [
            "Deep OOP virtual hierarchies and shared_ptr ownership webs",
            "Raw (const T*, size_t) pointer pairs instead of std::span",
        ],
        "handoff_notes": "Use std::span, std::string_view, std::expected, and contiguous arena allocators, validating custom lock-free or SIMD code against a naive oracle.",
    },
    {
        "id": "rust-cli",
        "name": "Rust (2024 Edition) Single-Binary CLI",
        "language": "rust",
        "edition_or_runtime": "Rust 2024 (edition = \"2024\")",
        "archetypes": ["cli_devtools"],
        "required_tools": ["rustc", "cargo"],
        "base_axes": {
            "workload_latency_concurrency": 9.6,
            "deployment_simplicity": 9.8,
            "invariant_tightness": 9.8,
            "ecosystem_minimalism": 9.5,
            "team_ergonomics": 7.6,
        },
        "minimal_libraries": ["std::env::args_os() (0-dep) or clap v4", "memchr"],
        "storage": "Streaming zero-copy &[u8] / mmap / stdout NDJSON",
        "ui_layer": None,
        "rejected_legacy_traps": [
            "Next.js or Electron/Node CLI wrappers pulling 200MB node_modules",
            "Python poetry + click + pkg_resources startup tax for single-binary utilities",
            "structopt or lazy_static! legacy crates",
        ],
        "handoff_notes": "Keep cold CLI arg/config parsing flat in 15-25 lines of std::env::args_os() (or clap derive if multi-subcommand) and scan logs zero-copy over &[u8] slices or memmap2.",
    },
    {
        "id": "go-service",
        "name": "Go (1.24+) High-Concurrency Service & Single Binary",
        "language": "go",
        "edition_or_runtime": "Go 1.24+",
        "archetypes": ["high_concurrency_apis", "cli_devtools", "local_first_sqlite_desktop"],
        "required_tools": ["go"],
        "base_axes": {
            "workload_latency_concurrency": 8.8,
            "deployment_simplicity": 9.7,
            "invariant_tightness": 8.2,
            "ecosystem_minimalism": 9.6,
            "team_ergonomics": 9.3,
        },
        "minimal_libraries": ["stdlib net/http ServeMux", "log/slog", "golang.org/x/sync/errgroup", "pgx or modernc.org/sqlite"],
        "storage": "Postgres (pgx/sqlc) or SQLite WAL STRICT",
        "ui_layer": None,
        "rejected_legacy_traps": [
            "github.com/gorilla/mux instead of Go 1.22+ stdlib ServeMux patterns",
            "github.com/pkg/errors instead of errors.Join / fmt.Errorf %w",
            "Producer-side single-impl service interfaces and reflection DI containers",
        ],
        "handoff_notes": "Pin go 1.24+ in go.mod, use stdlib net/http ServeMux method+path patterns, json:',omitzero' value structs, and consumer-side 1-2 method interfaces.",
    },
    {
        "id": "rust-embedded-ui",
        "name": "Rust (2024) Server + Zero-Build Vanilla HTML/CSS/JS UI",
        "language": "rust+web",
        "edition_or_runtime": "Rust 2024 + Interop 2026 Vanilla HTML5/CSS/ESM",
        "archetypes": ["embedded_binary_ui"],
        "required_tools": ["rustc", "cargo"],
        "base_axes": {
            "workload_latency_concurrency": 9.5,
            "deployment_simplicity": 9.9,
            "invariant_tightness": 9.4,
            "ecosystem_minimalism": 9.8,
            "team_ergonomics": 8.4,
        },
        "minimal_libraries": ["axum or tiny_http", "include_str! / rust-embed", "Vanilla @layer CSS + fetch + EventSource (SSE)"],
        "storage": "In-memory ring buffer / SQLite WAL STRICT",
        "ui_layer": "Zero-build Vanilla HTML5/CSS/JS embedded at compile time (strict style-src 'self' CSP)",
        "rejected_legacy_traps": [
            "Bundling Electron or a Webpack/CRA React SPA inside a Rust server binary",
            "Inline HTML style= attributes breaking Content-Security-Policy: style-src 'self'",
            "Installing node_modules just to render telemetry tables and SSE streams",
        ],
        "handoff_notes": "Embed static HTML/CSS/ESM via include_str! or rust-embed, serve strict CSP headers (default-src 'self'; style-src 'self'), and pass UI specs into anti-slop-ui (Operate x Precision Technical).",
    },
    {
        "id": "go-embedded-ui",
        "name": "Go (1.24+) Server + Zero-Build Vanilla HTML/CSS/JS UI",
        "language": "go+web",
        "edition_or_runtime": "Go 1.24+ + Interop 2026 Vanilla HTML5/CSS/ESM",
        "archetypes": ["embedded_binary_ui"],
        "required_tools": ["go"],
        "base_axes": {
            "workload_latency_concurrency": 8.6,
            "deployment_simplicity": 9.9,
            "invariant_tightness": 8.2,
            "ecosystem_minimalism": 9.8,
            "team_ergonomics": 9.2,
        },
        "minimal_libraries": ["stdlib net/http", "embed.FS", "Vanilla @layer CSS + fetch + EventSource (SSE)"],
        "storage": "SQLite WAL STRICT (modernc.org/sqlite) or ring buffer",
        "ui_layer": "Zero-build Vanilla HTML5/CSS/JS via embed.FS (strict style-src 'self' CSP)",
        "rejected_legacy_traps": [
            "Shipping Webpack/Node build pipelines for an internal Go admin console",
            "gorilla/mux or inline style= strings violating strict CSP",
        ],
        "handoff_notes": "Serve embedded assets via go:embed FS with net/http.ServeMux and SSE streams, handing UI tokens and CSP layout to anti-slop-ui.",
    },
    {
        "id": "ts-fullstack-ssr",
        "name": "TypeScript (5.8+) Full-Stack SSR Web Stack",
        "language": "typescript",
        "edition_or_runtime": "TypeScript 5.8+ / Node 22+ or Bun 1.2+ / React 19",
        "archetypes": ["fullstack_web", "ai_llm_agents_inference"],
        "required_tools": ["node", "pnpm", "bun"],
        "base_axes": {
            "workload_latency_concurrency": 8.9,
            "deployment_simplicity": 8.2,
            "invariant_tightness": 8.8,
            "ecosystem_minimalism": 8.8,
            "team_ergonomics": 9.2,
        },
        "minimal_libraries": ["Next.js 15+ or TanStack Start / React Router 7", "React 19", "@base-ui/react", "Tailwind v4 @theme", "zod"],
        "storage": "Postgres (Drizzle / parameterized SQL) or SQLite WAL",
        "ui_layer": "SSR HTML + hydrated interactive islands + Tailwind v4 OKLCH tokens",
        "rejected_legacy_traps": [
            "create-react-app (react-scripts) or custom Webpack 5 configs",
            "moment + lodash + axios + enzyme bloat",
            "Client-only price/checkout totals without server validation",
        ],
        "handoff_notes": "Use erasable TS 5.8 types + zod edge validation, drop moment/lodash/axios in favor of Intl/native fetch, and hand Transact/Operate surface design to anti-slop-ui.",
    },
    {
        "id": "astro-static",
        "name": "Astro (5+) Static-First & Islands Architecture",
        "language": "typescript",
        "edition_or_runtime": "Astro 5+ / TypeScript 5.8+ / Tailwind v4",
        "archetypes": ["static_docs_marketing", "fullstack_web"],
        "required_tools": ["node", "pnpm", "bun"],
        "base_axes": {
            "workload_latency_concurrency": 8.8,
            "deployment_simplicity": 9.2,
            "invariant_tightness": 8.4,
            "ecosystem_minimalism": 9.1,
            "team_ergonomics": 9.0,
        },
        "minimal_libraries": ["astro", "@tailwindcss/vite", "native <dialog> + popover='auto'"],
        "storage": "Content Collections / Markdown / Edge KV (if hybrid SSR)",
        "ui_layer": "Zero-JS static HTML with client:visible islands",
        "rejected_legacy_traps": [
            "Heavy SSR Node servers or Gatsby pipelines for mostly static marketing/docs",
            "jQuery, Bootstrap, or un-tree-shaken SPA routers for landing pages",
        ],
        "handoff_notes": "Keep pages zero-JS by default, hydrate only interactive configurators/carts with client:visible, and verify visual craft with anti-slop-ui.",
    },
    {
        "id": "python-data-etl",
        "name": "Python (3.12+) Columnar Data & Analytics Stack",
        "language": "python",
        "edition_or_runtime": "Python 3.12+ (uv + ruff)",
        "archetypes": ["data_etl_analytics"],
        "required_tools": ["python3", "uv", "ruff"],
        "base_axes": {
            "workload_latency_concurrency": 9.2,
            "deployment_simplicity": 8.2,
            "invariant_tightness": 8.1,
            "ecosystem_minimalism": 9.4,
            "team_ergonomics": 9.5,
        },
        "minimal_libraries": ["polars", "duckdb", "pyarrow", "msgspec or pydantic>=2"],
        "storage": "Parquet / Arrow IPC / DuckDB / SQLite WAL STRICT",
        "ui_layer": None,
        "rejected_legacy_traps": [
            "pandas .iterrows() or Python element loops over multi-GB Parquet/CSV",
            "poetry + setup.py + black + flake8 + isort + pydantic<2 + requests",
        ],
        "handoff_notes": "Pin uv + PEP 621 pyproject.toml + ruff, push scans/joins into Polars lazy frames or DuckDB SQL pushdown, and verify vectorized transforms against a small naive oracle.",
    },
    {
        "id": "python-ai-agent",
        "name": "Python (3.12+) AI & LLM Orchestration Stack",
        "language": "python",
        "edition_or_runtime": "Python 3.12+ (uv + ruff)",
        "archetypes": ["ai_llm_agents_inference"],
        "required_tools": ["python3", "uv", "ruff"],
        "base_axes": {
            "workload_latency_concurrency": 8.8,
            "deployment_simplicity": 8.0,
            "invariant_tightness": 8.3,
            "ecosystem_minimalism": 9.0,
            "team_ergonomics": 9.2,
        },
        "minimal_libraries": ["httpx", "msgspec or pydantic>=2", "asyncio.TaskGroup", "vllm/sglang/llama.cpp APIs"],
        "storage": "SQLite WAL STRICT (state/traces) / JSONL",
        "ui_layer": "Optional AG-UI / SSE / MCP ui:// client bridge",
        "rejected_legacy_traps": [
            "20-layer agent wrapper frameworks hiding 40 lines of streaming HTTP",
            "pydantic v1 (.dict()/@validator) or blocking requests inside async def",
        ],
        "handoff_notes": "Use asyncio.TaskGroup + asyncio.timeout + httpx + msgspec/Pydantic v2 TypeAdapter at boundaries, keeping agent state transitions as closed tagged unions.",
    },
    {
        "id": "ts-realtime-canvas",
        "name": "TypeScript (5.8+) Canvas/WebGL + WebSocket/CRDT Stack",
        "language": "typescript",
        "edition_or_runtime": "TypeScript 5.8+ / HTML5 Canvas2D or WebGL2 / WebSocket",
        "archetypes": ["realtime_multiplayer"],
        "required_tools": ["node", "bun", "pnpm"],
        "base_axes": {
            "workload_latency_concurrency": 9.3,
            "deployment_simplicity": 8.6,
            "invariant_tightness": 8.7,
            "ecosystem_minimalism": 9.1,
            "team_ergonomics": 9.0,
        },
        "minimal_libraries": ["HTML5 Canvas / WebGL2 / WebGPU", "native WebSocket (Uint8Array frames)", "yjs or loro-crdt", "Bun.serve (or Rust axum WS)"],
        "storage": "In-memory CRDT log + SQLite WAL snapshot / IndexedDB",
        "ui_layer": "100dvh viewport-locked Canvas/WebGL stage + floating 1px tool rails",
        "rejected_legacy_traps": [
            "Rendering 60fps collaborative cursors/shapes as React DOM <div> trees",
            "Full-state JSON HTTP polling or socket.io + lodash deep clones per tick",
        ],
        "handoff_notes": "Separate the 60fps Canvas/WebGL render loop and binary WebSocket/CRDT delta transport from React/DOM inspector chrome, handing canvas layout rules to anti-slop-ui (Create intent).",
    },
    {
        "id": "rust-wasm-realtime",
        "name": "Rust WASM / Authoritative WS Core + TypeScript Canvas Shell",
        "language": "rust+web",
        "edition_or_runtime": "Rust 2024 (wasm32 + axum WS) + TypeScript Canvas View",
        "archetypes": ["realtime_multiplayer"],
        "required_tools": ["rustc", "cargo", "node"],
        "base_axes": {
            "workload_latency_concurrency": 8.8,
            "deployment_simplicity": 7.6,
            "invariant_tightness": 9.4,
            "ecosystem_minimalism": 8.3,
            "team_ergonomics": 7.4,
        },
        "minimal_libraries": ["wasm32-unknown-unknown + Uint8Array linear memory", "axum WebSocket", "loro-crdt"],
        "storage": "CRDT delta log / SQLite WAL",
        "ui_layer": "HTML5 Canvas / WebGPU stage driven by flat typed-array state",
        "rejected_legacy_traps": [
            "Per-frame wasm-bindgen string/object marshaling across JS/WASM boundary",
            "Duplicate prediction logic drifting between server and browser",
        ],
        "handoff_notes": "Keep deterministic simulation in Rust shared across server and WASM, exchanging flat Uint8Array buffers off the main thread via Web Worker.",
    },
    {
        "id": "local-first-sqlite",
        "name": "SQLite WAL STRICT + Rust/Web Local-First Stack",
        "language": "rust+sqlite",
        "edition_or_runtime": "SQLite WAL STRICT + Rust 2024 (Tauri 2 / ratatui) or Web OPFS",
        "archetypes": ["local_first_sqlite_desktop"],
        "required_tools": ["sqlite3", "rustc", "cargo"],
        "base_axes": {
            "workload_latency_concurrency": 9.1,
            "deployment_simplicity": 9.2,
            "invariant_tightness": 9.4,
            "ecosystem_minimalism": 9.3,
            "team_ergonomics": 8.2,
        },
        "minimal_libraries": ["rusqlite (bundled WAL STRICT)", "loro-crdt (if sync)", "ratatui or Tauri 2"],
        "storage": "SQLite (PRAGMA journal_mode=WAL; synchronous=NORMAL; STRICT; WITHOUT ROWID)",
        "ui_layer": "Native TUI (ratatui) or WebView/OPFS shell",
        "rejected_legacy_traps": [
            "Electron bundling 150MB Chromium + Node just for local SQLite storage",
            "Rewriting full JSON files on save or LIMIT/OFFSET without keyset cursors",
        ],
        "handoff_notes": "Enable WAL, synchronous=NORMAL, foreign_keys=ON, and STRICT tables from schema line 1, using keyset cursors and batched transactions.",
    },
    {
        "id": "mojo-cuda-gpu",
        "name": "Mojo / CUDA Kernel + Python Harness Stack",
        "language": "mojo+cuda",
        "edition_or_runtime": "Mojo / MAX or CUDA C++20 / Triton + Python 3.12 (uv)",
        "archetypes": ["gpu_cuda_mojo_compute"],
        "required_tools": ["mojo", "python3", "uv"],
        "base_axes": {
            "workload_latency_concurrency": 9.9,
            "deployment_simplicity": 6.4,
            "invariant_tightness": 8.8,
            "ecosystem_minimalism": 8.5,
            "team_ergonomics": 7.1,
        },
        "minimal_libraries": ["mojo (LayoutTensor, SIMD) or torch + triton", "uv test harness"],
        "storage": "Contiguous pinned host/device tensors (Safetensors / Arrow)",
        "ui_layer": None,
        "rejected_legacy_traps": [
            "Pure Python element loops or un-tiled naive global-memory GPU kernels",
            "Legacy raw-pointer C++03 nvcc boilerplate without FP32 reference oracles",
        ],
        "handoff_notes": "Verify GPU hardware availability first; keep tile constants comptime, coalesce shared-memory loads, and validate every kernel against a naive FP32 reference oracle.",
    },
    {
        "id": "ts-pwa-mobile",
        "name": "TypeScript (5.8+) Offline-Ready PWA / Expo Stack",
        "language": "typescript",
        "edition_or_runtime": "TypeScript 5.8+ + Service Worker / OPFS (or Expo New Arch)",
        "archetypes": ["mobile_pwa", "local_first_sqlite_desktop"],
        "required_tools": ["node", "pnpm", "bun"],
        "base_axes": {
            "workload_latency_concurrency": 8.4,
            "deployment_simplicity": 8.9,
            "invariant_tightness": 8.5,
            "ecosystem_minimalism": 9.1,
            "team_ergonomics": 9.0,
        },
        "minimal_libraries": ["Service Worker + OPFS/IndexedDB", "Interop 2026 CSS (or expo + reanimated for native)"],
        "storage": "OPFS / IndexedDB / SQLite WASM",
        "ui_layer": "Touch-first PWA (>=44px pointer targets, >=16px inputs, dvh layout)",
        "rejected_legacy_traps": [
            "Cordova/Ionic legacy WebView shims or old React Native bridge architectures",
            "Mobile inputs under 16px triggering iOS zoom and hover-only actions",
        ],
        "handoff_notes": "Default to zero-wrapper PWA with OPFS + Service Worker unless App Store sensors require Expo New Architecture, handing mobile geometry checks to anti-slop-ui.",
    },
]


def build_path_index() -> dict[str, str]:
    index: dict[str, str] = {}
    for raw_dir in os.environ.get("PATH", "").split(os.pathsep):
        if not raw_dir:
            continue
        try:
            with os.scandir(raw_dir) as it:
                for entry in it:
                    name = entry.name
                    if name not in index and entry.is_file() and os.access(entry.path, os.X_OK):
                        index[name] = entry.path
        except OSError:
            continue
    return index


def node_cli_pkg_version(cmd: str, bin_path: str) -> str | None:
    resolved = Path(bin_path).resolve()
    for parent in resolved.parents:
        pkg = parent / "package.json"
        if pkg.is_file():
            try:
                data = json.loads(pkg.read_text(encoding="utf-8"))
                if data.get("name") == cmd and isinstance(data.get("version"), str):
                    return data["version"]
            except (OSError, json.JSONDecodeError, UnicodeDecodeError):
                return None
            break
    return None


def probe_single_tool(spec: tuple[str, list[str]], path_index: dict[str, str]) -> tuple[str, dict[str, object]]:
    cmd, args = spec
    path = path_index.get(cmd)
    if not path:
        return cmd, {"installed": False, "version": None, "path": None, "raw": None}

    if cmd in ("npm", "pnpm"):
        fast_ver = node_cli_pkg_version(cmd, path)
        if fast_ver:
            return cmd, {"installed": True, "version": fast_ver, "path": path, "raw": f"{cmd} {fast_ver}"}

    if cmd == "python3" and ("/pyenv/shims/" in path or Path(path).resolve() == Path(sys.executable).resolve()):
        ver = f"{sys.version_info.major}.{sys.version_info.minor}.{sys.version_info.micro}"
        return cmd, {"installed": True, "version": ver, "path": path, "raw": f"Python {ver}"}

    try:
        res = subprocess.run([path, *args], capture_output=True, text=True, timeout=2.0, check=False)
    except OSError as exc:
        if exc.errno == 8:
            try:
                res = subprocess.run(["/bin/sh", path, *args], capture_output=True, text=True, timeout=2.0, check=False)
            except (OSError, subprocess.SubprocessError):
                return cmd, {"installed": False, "version": None, "path": path, "raw": None}
        else:
            return cmd, {"installed": False, "version": None, "path": path, "raw": None}
    except subprocess.SubprocessError:
        return cmd, {"installed": False, "version": None, "path": path, "raw": None}

    raw_out = (res.stdout or res.stderr or "").strip()
    first_line = raw_out.splitlines()[0].strip() if raw_out else ""
    m = VERSION_RE.search(first_line)
    version = m.group(1) if m else (first_line or None)
    return cmd, {
        "installed": res.returncode == 0 or bool(first_line),
        "version": version,
        "path": path,
        "raw": first_line or None,
    }


def probe_hardware_gpu(path_index: dict[str, str]) -> dict[str, object]:
    nvidia_devs = sorted(str(p) for p in Path("/dev").glob("nvidia*") if p.name != "nvidiactl")
    gpus: list[dict[str, object]] = []
    smi_path = path_index.get("nvidia-smi")
    if smi_path:
        try:
            res = subprocess.run(
                [smi_path, "--query-gpu=name,memory.total", "--format=csv,noheader,nounits"],
                capture_output=True,
                text=True,
                timeout=1.5,
                check=False,
            )
            if res.returncode == 0:
                for line in res.stdout.splitlines():
                    parts = [p.strip() for p in line.split(",")]
                    if parts and parts[0]:
                        vram_mb = int(parts[1]) if len(parts) > 1 and parts[1].isdigit() else None
                        gpus.append({"name": parts[0], "vram_mb": vram_mb})
        except (OSError, subprocess.SubprocessError):
            pass

    mem_total_kb = 0
    mem_avail_kb = 0
    meminfo = Path("/proc/meminfo")
    if meminfo.is_file():
        try:
            for line in meminfo.read_text(encoding="utf-8").splitlines():
                if line.startswith("MemTotal:"):
                    mem_total_kb = int(line.split()[1])
                elif line.startswith("MemAvailable:"):
                    mem_avail_kb = int(line.split()[1])
        except (OSError, ValueError):
            pass

    return {
        "arch": os.uname().machine,
        "cpu_cores": os.cpu_count() or 1,
        "ram_total_gb": round(mem_total_kb / (1024 * 1024), 2) if mem_total_kb else None,
        "ram_available_gb": round(mem_avail_kb / (1024 * 1024), 2) if mem_avail_kb else None,
        "gpu_present": bool(gpus or nvidia_devs),
        "gpus": gpus,
    }


def probe_environment(repo_dir: Path | None = None) -> tuple[dict[str, object], dict[str, object] | None]:
    t0 = time.perf_counter()
    path_index = build_path_index()
    toolchains: dict[str, dict[str, object]] = {}
    with concurrent.futures.ThreadPoolExecutor(max_workers=len(TOOLCHAIN_SPECS) + 2) as pool:
        hw_future = pool.submit(probe_hardware_gpu, path_index)
        repo_future = pool.submit(inspect_repo, repo_dir) if repo_dir is not None else None
        tool_futures = [pool.submit(probe_single_tool, spec, path_index) for spec in TOOLCHAIN_SPECS]
        hardware = hw_future.result()
        repo_info = repo_future.result() if repo_future is not None else None
        for fut in tool_futures:
            cmd, info = fut.result()
            toolchains[cmd] = info
    elapsed_ms = round((time.perf_counter() - t0) * 1000.0, 2)
    env = {
        "probe_duration_ms": elapsed_ms,
        "hardware": hardware,
        "toolchains": toolchains,
    }
    return env, repo_info


def collect_search_dirs(root: Path) -> list[Path]:
    dirs: list[Path] = [root]
    lvl1: list[Path] = []
    try:
        for entry in sorted(root.iterdir()):
            if entry.is_dir() and entry.name not in SKIP_DIRS and not entry.name.startswith("."):
                lvl1.append(entry)
                dirs.append(entry)
    except OSError:
        return dirs
    for d1 in lvl1:
        try:
            for entry in sorted(d1.iterdir()):
                if entry.is_dir() and entry.name not in SKIP_DIRS and not entry.name.startswith("."):
                    dirs.append(entry)
        except OSError:
            continue
    return dirs


def parse_toml_safe(path: Path) -> dict[str, object]:
    if tomllib is None:
        return {}
    try:
        data = tomllib.loads(path.read_text(encoding="utf-8"))
        return data if isinstance(data, dict) else {}
    except (OSError, UnicodeDecodeError, tomllib.TOMLDecodeError):
        return {}


def parse_json_safe(path: Path) -> dict[str, object]:
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
        return data if isinstance(data, dict) else {}
    except (OSError, UnicodeDecodeError, json.JSONDecodeError):
        return {}


def parse_pep508_entries(entries: object) -> dict[str, str]:
    out: dict[str, str] = {}
    if not isinstance(entries, list):
        return out
    for raw in entries:
        if not isinstance(raw, str):
            continue
        cleaned = raw.split("#", 1)[0].split(";", 1)[0].strip()
        if not cleaned or cleaned.startswith("-"):
            continue
        m = PEP508_SPLIT_RE.match(cleaned)
        if m:
            pkg = m.group(1).lower().replace("_", "-")
            spec = m.group(2).strip() or "*"
            out[pkg] = spec
    return out


def inspect_repo(repo_dir: Path) -> dict[str, object]:
    search_dirs = collect_search_dirs(repo_dir)
    manifests: dict[str, dict[str, object]] = {}

    cargo_dir = next((d for d in search_dirs if (d / "Cargo.toml").is_file()), None)
    if cargo_dir is not None:
        cdata = parse_toml_safe(cargo_dir / "Cargo.toml")
        pkg = cdata.get("package") if isinstance(cdata.get("package"), dict) else {}
        ws = cdata.get("workspace") if isinstance(cdata.get("workspace"), dict) else {}
        ws_pkg = ws.get("package") if isinstance(ws.get("package"), dict) else {}
        edition = pkg.get("edition") or ws_pkg.get("edition")
        msrv = pkg.get("rust-version") or ws_pkg.get("rust-version")
        rs_info: dict[str, object] = {
            "manifest": (cargo_dir / "Cargo.toml").relative_to(repo_dir).as_posix(),
            "edition": edition if isinstance(edition, str) else None,
            "rust_version": msrv if isinstance(msrv, str) else None,
        }
        for ldir in (cargo_dir, repo_dir):
            if (ldir / "Cargo.lock").is_file():
                rs_info["lockfile"] = (ldir / "Cargo.lock").relative_to(repo_dir).as_posix()
                break
        members = ws.get("members") if isinstance(ws.get("members"), list) else []
        if members:
            rs_info["workspace_members"] = len(members)
        deps: dict[str, str] = {}
        for sec in (cdata.get("dependencies"), ws.get("dependencies")):
            if isinstance(sec, dict):
                for k, v in sec.items():
                    if len(deps) >= 35:
                        break
                    if isinstance(v, dict):
                        deps[k] = str(v.get("version", v.get("path", v.get("git", "*"))))
                    else:
                        deps[k] = str(v)
        if deps:
            rs_info["dependencies"] = deps
        manifests["rust"] = rs_info

    py_dir = next((d for d in search_dirs if (d / "pyproject.toml").is_file()), None)
    req_dir = next((d for d in search_dirs if (d / "requirements.txt").is_file()), None)
    if py_dir is not None or req_dir is not None:
        base_py = py_dir or req_dir
        assert base_py is not None
        py_info: dict[str, object] = {}
        py_deps: dict[str, str] = {}
        if py_dir is not None:
            pdata = parse_toml_safe(py_dir / "pyproject.toml")
            py_info["manifest"] = (py_dir / "pyproject.toml").relative_to(repo_dir).as_posix()
            proj = pdata.get("project") if isinstance(pdata.get("project"), dict) else {}
            if isinstance(proj.get("requires-python"), str):
                py_info["requires_python"] = proj["requires-python"]
            py_deps.update(parse_pep508_entries(proj.get("dependencies")))
            tool = pdata.get("tool") if isinstance(pdata.get("tool"), dict) else {}
            if "maturin" in tool:
                py_info["has_maturin"] = True
            if "poetry" in tool:
                py_info["poetry_config"] = True
        if req_dir is not None:
            req_path = req_dir / "requirements.txt"
            py_info.setdefault("manifest", req_path.relative_to(repo_dir).as_posix())
            try:
                lines = req_path.read_text(encoding="utf-8").splitlines()
                py_deps.update(parse_pep508_entries(lines))
            except (OSError, UnicodeDecodeError):
                pass
        for ldir in (base_py, repo_dir):
            for lf in ("uv.lock", "poetry.lock"):
                if (ldir / lf).is_file():
                    py_info["lockfile"] = (ldir / lf).relative_to(repo_dir).as_posix()
                    break
            if "lockfile" in py_info:
                break
        if py_deps:
            py_info["dependencies"] = dict(list(py_deps.items())[:35])
        manifests["python"] = py_info

    js_dir = next((d for d in search_dirs if (d / "package.json").is_file()), None)
    if js_dir is not None:
        pj = parse_json_safe(js_dir / "package.json")
        js_info: dict[str, object] = {
            "manifest": (js_dir / "package.json").relative_to(repo_dir).as_posix(),
        }
        for key in ("type", "packageManager"):
            if key in pj:
                js_info[key] = pj[key]
        if (js_dir / "tsconfig.json").is_file() or (repo_dir / "tsconfig.json").is_file():
            js_info["typescript"] = True
        for ldir in (js_dir, repo_dir):
            for lf in ("pnpm-lock.yaml", "bun.lock", "bun.lockb", "package-lock.json", "yarn.lock"):
                if (ldir / lf).is_file():
                    js_info["lockfile"] = (ldir / lf).relative_to(repo_dir).as_posix()
                    break
            if "lockfile" in js_info:
                break
        js_deps: dict[str, str] = {}
        for sec in ("dependencies", "devDependencies"):
            block = pj.get(sec)
            if isinstance(block, dict):
                for k, v in block.items():
                    if len(js_deps) < 35:
                        js_deps[str(k)] = str(v)
        if js_deps:
            js_info["dependencies"] = js_deps
        manifests["js_ts"] = js_info

    go_dir = next((d for d in search_dirs if (d / "go.mod").is_file()), None)
    if go_dir is not None:
        go_mod = go_dir / "go.mod"
        go_info: dict[str, object] = {"manifest": go_mod.relative_to(repo_dir).as_posix()}
        try:
            raw_mod = go_mod.read_text(encoding="utf-8")
            mv = GO_MOD_VER_RE.search(raw_mod)
            if mv:
                go_info["go_version"] = mv.group(1)
            for ln in raw_mod.splitlines():
                if ln.startswith("module "):
                    go_info["module"] = ln.split(None, 1)[1].strip()
                    break
        except (OSError, UnicodeDecodeError):
            pass
        if (go_dir / "go.sum").is_file():
            go_info["lockfile"] = (go_dir / "go.sum").relative_to(repo_dir).as_posix()
        manifests["go"] = go_info

    pixi_dir = next(
        (d for d in search_dirs if (d / "pixi.toml").is_file() or (d / "mojoproject.toml").is_file()),
        None,
    )
    if pixi_dir is not None:
        pname = "pixi.toml" if (pixi_dir / "pixi.toml").is_file() else "mojoproject.toml"
        px_info: dict[str, object] = {"manifest": (pixi_dir / pname).relative_to(repo_dir).as_posix()}
        if (pixi_dir / "pixi.lock").is_file():
            px_info["lockfile"] = (pixi_dir / "pixi.lock").relative_to(repo_dir).as_posix()
        manifests["pixi_mojo"] = px_info

    ecosystems = list(manifests.keys())
    has_maturin = bool(manifests.get("python", {}).get("has_maturin"))
    if not ecosystems:
        classification = "greenfield"
    elif len(ecosystems) >= 2 or has_maturin:
        classification = "hybrid"
    else:
        classification = "brownfield"

    primary_stack = ecosystems[0] if ecosystems else None
    summary_bits: list[str] = [classification]
    if primary_stack:
        summary_bits.append(primary_stack)
        ed = manifests[primary_stack].get("edition") or manifests[primary_stack].get("go_version")
        if ed:
            summary_bits.append(f"edition/ver {ed}")
        lf = manifests[primary_stack].get("lockfile")
        if lf:
            summary_bits.append(str(lf))

    return {
        "repo": str(repo_dir),
        "classification": classification,
        "primary_stack": primary_stack,
        "manifests": manifests,
        "summary": " ".join(summary_bits),
    }


def classify_workload(query: str, constraints: set[str]) -> tuple[str, dict[str, float], str | None, bool]:
    q = query.lower()
    explicit_lang: str | None = None
    if re.search(r"\bmojo\b|\bcuda\b|\btriton\b", q):
        explicit_lang = "mojo+cuda"
    elif re.search(r"\brust\b", q):
        explicit_lang = "rust"
    elif re.search(r"\bgo\b|\bgolang\b", q):
        explicit_lang = "go"
    elif re.search(r"\bpython\b", q):
        explicit_lang = "python"
    elif re.search(r"\btypescript\b|\bnext\.?js\b|\bastro\b|\bsvelte\b", q):
        explicit_lang = "typescript"

    transactional_ssr = bool(re.search(r"\b(e-commerce|ecommerce|storefront|checkout|cart|ssr|saas|marketplace|billing|auth)\b", q))

    scores: dict[str, float] = {
        "cli_devtools": 0.0,
        "low_latency_systems": 0.0,
        "high_concurrency_apis": 0.0,
        "fullstack_web": 0.0,
        "static_docs_marketing": 0.0,
        "embedded_binary_ui": 0.0,
        "local_first_sqlite_desktop": 0.0,
        "data_etl_analytics": 0.0,
        "ai_llm_agents_inference": 0.0,
        "gpu_cuda_mojo_compute": 0.0,
        "mobile_pwa": 0.0,
        "realtime_multiplayer": 0.0,
    }

    rules: list[tuple[str, str, float]] = [
        ("low_latency_systems", r"\b(hft|arbitrage|orderbook|order book|matching engine|low-latency|low latency|microsecond|nanosecond|sub-ms|zero-alloc|lock-free|ring buffer|mmap|packet)\b", 4.2),
        ("low_latency_systems", r"\b(daemon|engine|parser|websocket)\b", 1.3),
        ("cli_devtools", r"\b(cli|subcommand|command-line|command line|terminal|tui|linter|formatter|log parser|grep|scanner)\b", 4.0),
        ("cli_devtools", r"\b(single binary|zero-dep|zero dep|tool|utility)\b", 1.8),
        ("embedded_binary_ui", r"\b(embedded.*ui|ui inside|inspector ui|admin ui|telemetry inspector|inside a rust|inside rust|inside a go|inside go|zero-build)\b", 5.5),
        ("embedded_binary_ui", r"\b(telemetry|inspector|strict csp|csp)\b", 2.0),
        ("fullstack_web", r"\b(e-commerce|ecommerce|storefront|checkout|saas|marketplace|booking|ssr|cart|billing|portal)\b", 4.5),
        ("fullstack_web", r"\b(web app|dashboard|auth|form)\b", 1.6),
        ("static_docs_marketing", r"\b(static site|documentation|docs site|marketing|landing page|blog|portfolio|changelog)\b", 4.5),
        ("data_etl_analytics", r"\b(etl|tabular|parquet|polars|duckdb|pyarrow|dataframe|data pipeline|warehouse|analytics|columnar|csv)\b", 4.4),
        ("ai_llm_agents_inference", r"\b(llm|agent|agentic|rag|inference|vllm|sglang|llama\.cpp|copilot|mcp|embedding|prompt)\b", 4.5),
        ("gpu_cuda_mojo_compute", r"\b(cuda|mojo|triton|tensor core|ptx|sm_90|sm_120|nvfp4|fp8|gemm|gpu kernel|wgpu|compute shader)\b", 5.0),
        ("local_first_sqlite_desktop", r"\b(local-first|local first|offline-first|sqlite|tauri|opfs|desktop app)\b", 4.5),
        ("mobile_pwa", r"\b(mobile|pwa|ios|android|react native|expo|touch|home screen)\b", 4.5),
        ("realtime_multiplayer", r"\b(multiplayer|collaborative|whiteboard|canvas|crdt|yjs|loro|presence|shared board|webgl|realtime)\b", 4.2),
        ("high_concurrency_apis", r"\b(api|microservice|gateway|grpc|rest|webhook|proxy|rate limiter|http server|backend service)\b", 3.8),
    ]
    for arch, pattern, weight in rules:
        hits = len(re.findall(pattern, q))
        if hits:
            scores[arch] += weight + min(hits - 1, 3) * 1.4

    if "strict-csp" in constraints:
        scores["embedded_binary_ui"] += 2.2
    if "single-binary" in constraints:
        scores["cli_devtools"] += 1.5
        scores["embedded_binary_ui"] += 1.2
        scores["high_concurrency_apis"] += 0.6
    if "low-latency" in constraints:
        scores["low_latency_systems"] += 2.0
    if "gpu" in constraints:
        scores["gpu_cuda_mojo_compute"] += 3.5

    top_arch = max(scores.items(), key=lambda item: item[1])[0]
    if scores[top_arch] == 0.0:
        top_arch = "fullstack_web" if "rapid-prototype" in constraints else "high_concurrency_apis"
    return top_arch, scores, explicit_lang, transactional_ssr


def score_candidate(
    cand: dict[str, object],
    top_arch: str,
    arch_scores: dict[str, float],
    explicit_lang: str | None,
    transactional_ssr: bool,
    constraints: set[str],
    env: dict[str, object],
    repo_info: dict[str, object] | None,
) -> dict[str, object]:
    base = cand["base_axes"]
    assert isinstance(base, dict)
    cand_id = str(cand["id"])
    cand_lang = str(cand["language"])
    cand_archs = list(cand["archetypes"])  # type: ignore[arg-type]

    # Axis 1 & Axis 4 reflect domain fit so unrelated stacks never climb into runner-up slots.
    in_primary_arch = top_arch == cand_archs[0]
    in_secondary_arch = top_arch in cand_archs[1:]
    matched = in_primary_arch or in_secondary_arch

    if in_primary_arch:
        workload_fit = float(base["workload_latency_concurrency"])
        ecosystem = float(base["ecosystem_minimalism"])
    elif in_secondary_arch:
        workload_fit = max(5.5, float(base["workload_latency_concurrency"]) - 1.5)
        ecosystem = max(5.5, float(base["ecosystem_minimalism"]) - 1.2)
    else:
        best_secondary = max((arch_scores.get(a, 0.0) for a in cand_archs), default=0.0)
        if best_secondary >= 3.5:
            workload_fit = min(float(base["workload_latency_concurrency"]), 6.8)
            ecosystem = min(float(base["ecosystem_minimalism"]), 7.2)
        else:
            workload_fit = min(float(base["workload_latency_concurrency"]) * 0.30, 3.0)
            ecosystem = min(float(base["ecosystem_minimalism"]) * 0.45, 4.2)

    if top_arch == "fullstack_web" and transactional_ssr:
        if cand_id == "ts-fullstack-ssr":
            workload_fit = min(10.0, workload_fit + 1.0)
            ecosystem = min(10.0, ecosystem + 0.5)
        elif cand_id == "astro-static":
            workload_fit = max(4.5, workload_fit - 1.3)
            ecosystem = max(5.0, ecosystem - 0.8)

    if explicit_lang and explicit_lang in cand_lang:
        workload_fit = min(10.0, workload_fit + 1.4)
    elif explicit_lang and explicit_lang not in cand_lang and matched:
        workload_fit = max(0.0, workload_fit - 1.2)

    if "low-latency" in constraints and cand_lang.startswith(("rust", "cpp", "mojo")):
        workload_fit = min(10.0, workload_fit + 0.4)
    if "low-latency" in constraints and cand_lang == "python":
        workload_fit = max(0.0, workload_fit - 1.5)
    if "high-throughput" in constraints and cand_lang in ("rust", "go", "rust+web", "python", "cpp"):
        workload_fit = min(10.0, workload_fit + 0.3)

    # Axis 2: Deployment & Runtime Simplicity
    deploy = float(base["deployment_simplicity"])
    if not matched:
        deploy = min(deploy, 6.0)
    if "single-binary" in constraints:
        if cand_lang in ("rust", "go", "rust+web", "go+web", "rust+sqlite", "cpp"):
            deploy = min(10.0, deploy + 0.6)
        else:
            deploy = max(0.0, deploy - 3.0)
    if "offline" in constraints and cand_id in ("rust-cli", "go-service", "rust-embedded-ui", "go-embedded-ui", "local-first-sqlite", "ts-pwa-mobile"):
        deploy = min(10.0, deploy + 0.5)
    if "strict-csp" in constraints:
        if cand_id in ("rust-embedded-ui", "go-embedded-ui", "astro-static"):
            deploy = min(10.0, deploy + 0.8)
        elif cand_id == "ts-fullstack-ssr":
            deploy = max(0.0, deploy - 0.8)
    if "edge-deploy" in constraints:
        if cand_id in ("astro-static", "ts-fullstack-ssr", "go-service", "rust-cli"):
            deploy = min(10.0, deploy + 0.4)
        elif cand_id in ("python-data-etl", "mojo-cuda-gpu"):
            deploy = max(0.0, deploy - 2.5)

    # Axis 3: Compile/Parse-Time Invariant Tightness
    invariants = float(base["invariant_tightness"])
    if "zero-deps" in constraints:
        if cand_id in ("rust-cli", "go-service", "rust-embedded-ui", "go-embedded-ui"):
            invariants = min(10.0, invariants + 0.2)
            ecosystem = min(10.0, ecosystem + 0.6)
        elif cand_id in ("ts-fullstack-ssr", "python-data-etl", "python-ai-agent"):
            ecosystem = max(0.0, ecosystem - 2.0)

    # Axis 5: Local Environment & Hardware Readiness (live probe)
    toolchains = env["toolchains"]
    assert isinstance(toolchains, dict)
    hardware = env["hardware"]
    assert isinstance(hardware, dict)
    req_tools = list(cand["required_tools"])  # type: ignore[arg-type]
    found = sum(1 for t in req_tools if toolchains.get(t, {}).get("installed"))
    env_score = 3.5 + 6.0 * (found / max(len(req_tools), 1))
    if top_arch == "gpu_cuda_mojo_compute" and not hardware.get("gpu_present"):
        env_score = max(2.0, env_score - 3.5)
    elif cand_id == "mojo-cuda-gpu" and not hardware.get("gpu_present"):
        env_score = max(2.0, env_score - 3.5)
    elif hardware.get("ram_total_gb") and float(hardware["ram_total_gb"]) >= 4.0:
        env_score = min(10.0, env_score + 0.3)

    # Axis 6: Team/Maintenance Ergonomics
    ergonomics = float(base["team_ergonomics"])
    if "rapid-prototype" in constraints:
        if cand_lang in ("python", "typescript", "go", "go+web"):
            ergonomics = min(10.0, ergonomics + 0.9)
        elif cand_lang.startswith(("rust", "cpp")):
            ergonomics = max(0.0, ergonomics - 0.8)

    if repo_info and repo_info.get("classification") in ("brownfield", "hybrid"):
        existing_primary = str(repo_info.get("primary_stack") or "")
        if existing_primary:
            if existing_primary == cand_lang or existing_primary in cand_lang.split("+"):
                ergonomics = min(10.0, ergonomics + 2.5)
                deploy = min(10.0, deploy + 1.0)
                workload_fit = min(10.0, workload_fit + 1.5)
            elif repo_info.get("classification") == "brownfield" and not explicit_lang:
                ergonomics = max(0.5, ergonomics - 2.5)
                deploy = max(0.5, deploy - 2.0)

    axes = {
        "workload_latency_concurrency": round(workload_fit, 2),
        "deployment_simplicity": round(deploy, 2),
        "invariant_tightness": round(invariants, 2),
        "ecosystem_minimalism": round(ecosystem, 2),
        "environment_readiness": round(env_score, 2),
        "team_ergonomics": round(ergonomics, 2),
    }
    total_score = round(sum(axes.values()), 2)
    return {
        "id": cand_id,
        "name": cand["name"],
        "language": cand_lang,
        "edition_or_runtime": cand["edition_or_runtime"],
        "total_score": total_score,
        "max_score": 60.0,
        "axes": axes,
        "minimal_libraries": cand["minimal_libraries"],
        "storage": cand["storage"],
        "ui_layer": cand["ui_layer"],
        "rejected_legacy_traps": cand["rejected_legacy_traps"],
        "handoff_notes": cand["handoff_notes"],
    }


def recommend_stack(
    query: str,
    constraints_raw: str | None,
    repo_dir: Path | None,
) -> dict[str, object]:
    constraints: set[str] = set()
    unknown_constraints: list[str] = []
    if constraints_raw:
        for tok in constraints_raw.split(","):
            norm = tok.strip().lower().replace("_", "-")
            if not norm:
                continue
            if norm in VALID_CONSTRAINTS:
                constraints.add(norm)
            else:
                unknown_constraints.append(norm)

    env, repo_info = probe_environment(repo_dir)
    top_arch, arch_scores, explicit_lang, transactional_ssr = classify_workload(query, constraints)

    ranked = [
        score_candidate(
            cand, top_arch, arch_scores, explicit_lang, transactional_ssr, constraints, env, repo_info
        )
        for cand in CANDIDATE_STACKS
    ]
    ranked.sort(key=lambda item: (-float(item["total_score"]), -float(item["axes"]["workload_latency_concurrency"])))

    winner = ranked[0]
    runner_up = ranked[1]

    anti_slop_target = None
    if winner["ui_layer"]:
        anti_slop_target = f"Lock UI surface and CSP ({winner['ui_layer']}) inside anti-slop-ui before editing markup/CSS."

    nitter_target = None
    if top_arch in ("ai_llm_agents_inference", "gpu_cuda_mojo_compute", "realtime_multiplayer"):
        nitter_target = "Optional: check recent builder benchmarks via nitter-social-intel before pinning fast-moving inference/compute runtimes."

    precedence_note = "Greenfield selection: no existing manifest lockfile constrains the runtime."
    if repo_info and repo_info["classification"] != "greenfield":
        precedence_note = (
            f"Repo classifies as {repo_info['classification']} ({repo_info['summary']}); "
            "preserve existing toolchain/manifests unless building a justified polyglot boundary."
        )

    return {
        "query": query,
        "archetype": top_arch,
        "constraints": sorted(constraints),
        "unknown_constraints": unknown_constraints,
        "precedence_note": precedence_note,
        "repo_context": repo_info,
        "probe_duration_ms": env["probe_duration_ms"],
        "hardware": env["hardware"],
        "optimal_stack": winner,
        "runner_up": runner_up,
        "rejected_legacy_traps": winner["rejected_legacy_traps"],
        "handoff": {
            "human_writer_and_committer": winner["handoff_notes"],
            "anti_slop_ui": anti_slop_target,
            "nitter_social_intel": nitter_target,
        },
    }


def collect_audit_manifests(target: Path) -> list[Path]:
    manifest_names = {"package.json", "pyproject.toml", "Cargo.toml", "go.mod"}
    if target.is_file():
        return [target]

    found: list[Path] = []
    seen: set[Path] = set()

    def add_if_file(p: Path) -> None:
        rp = p.resolve()
        if p.is_file() and rp not in seen:
            seen.add(rp)
            found.append(p)

    for root, dirs, files in os.walk(target):
        rel_depth = len(Path(root).relative_to(target).parts)
        dirs[:] = sorted(d for d in dirs if d not in SKIP_DIRS and not d.startswith("."))
        if rel_depth > 3:
            dirs[:] = []
            continue
        for fn in sorted(files):
            if fn in manifest_names or (fn.startswith("requirements") and fn.endswith(".txt")):
                add_if_file(Path(root) / fn)

    root_cargo = target / "Cargo.toml"
    if root_cargo.is_file():
        cdata = parse_toml_safe(root_cargo)
        ws = cdata.get("workspace") if isinstance(cdata.get("workspace"), dict) else {}
        members = ws.get("members") if isinstance(ws.get("members"), list) else []
        for pat in members:
            if isinstance(pat, str):
                for match in sorted(target.glob(pat)):
                    add_if_file(match / "Cargo.toml")
    return found


def audit_single_manifest(path: Path, base: Path) -> list[dict[str, str]]:
    rel = path.relative_to(base).as_posix() if path != base else path.name
    name = path.name
    findings: list[dict[str, str]] = []

    if name == "package.json":
        pj = parse_json_safe(path)
        for sec in ("dependencies", "devDependencies", "peerDependencies", "optionalDependencies"):
            block = pj.get(sec)
            if not isinstance(block, dict):
                continue
            for pkg, spec in block.items():
                pkg_low = str(pkg).strip().lower()
                hit = JS_DEPRECATED_DEPS.get(pkg_low)
                if hit is None and pkg_low.startswith("enzyme-adapter-"):
                    hit = JS_DEPRECATED_DEPS["enzyme"]
                if hit:
                    findings.append({
                        "manifest": rel,
                        "ecosystem": "js_ts",
                        "package": str(pkg),
                        "spec": str(spec),
                        "section": sec,
                        "reason": hit[0],
                        "replacement": hit[1],
                    })

    elif name == "pyproject.toml":
        pdata = parse_toml_safe(path)
        proj = pdata.get("project") if isinstance(pdata.get("project"), dict) else {}
        sections: list[tuple[str, dict[str, str]]] = [
            ("project.dependencies", parse_pep508_entries(proj.get("dependencies"))),
        ]
        opt = proj.get("optional-dependencies")
        if isinstance(opt, dict):
            for grp, items in opt.items():
                sections.append((f"project.optional-dependencies.{grp}", parse_pep508_entries(items)))
        dep_groups = pdata.get("dependency-groups")
        if isinstance(dep_groups, dict):
            for grp, items in dep_groups.items():
                sections.append((f"dependency-groups.{grp}", parse_pep508_entries(items)))
        bs = pdata.get("build-system") if isinstance(pdata.get("build-system"), dict) else {}
        sections.append(("build-system.requires", parse_pep508_entries(bs.get("requires"))))

        tool = pdata.get("tool") if isinstance(pdata.get("tool"), dict) else {}
        poetry = tool.get("poetry") if isinstance(tool.get("poetry"), dict) else {}
        if poetry:
            findings.append({
                "manifest": rel,
                "ecosystem": "python",
                "package": "poetry",
                "spec": "[tool.poetry]",
                "section": "tool.poetry",
                "reason": PY_DEPRECATED_DEPS["poetry"][0],
                "replacement": PY_DEPRECATED_DEPS["poetry"][1],
            })
            p_deps = poetry.get("dependencies")
            if isinstance(p_deps, dict):
                mapped = {
                    str(k).lower().replace("_", "-"): str(v.get("version", "*")) if isinstance(v, dict) else str(v)
                    for k, v in p_deps.items()
                    if str(k).lower() != "python"
                }
                sections.append(("tool.poetry.dependencies", mapped))

        for sec_name, deps_map in sections:
            for pkg, spec in deps_map.items():
                if pkg == "pydantic" and PY_LEGACY_V1_RE.search(spec):
                    findings.append({
                        "manifest": rel,
                        "ecosystem": "python",
                        "package": "pydantic",
                        "spec": spec,
                        "section": sec_name,
                        "reason": "Pydantic v1 is EOL and orders of magnitude slower than Pydantic v2 / msgspec",
                        "replacement": "pydantic>=2 (TypeAdapter, model_validate_json) or msgspec.Struct",
                    })
                elif pkg in PY_DEPRECATED_DEPS:
                    reason, repl = PY_DEPRECATED_DEPS[pkg]
                    findings.append({
                        "manifest": rel,
                        "ecosystem": "python",
                        "package": pkg,
                        "spec": spec,
                        "section": sec_name,
                        "reason": reason,
                        "replacement": repl,
                    })

    elif name.startswith("requirements") and name.endswith(".txt"):
        try:
            lines = path.read_text(encoding="utf-8").splitlines()
        except (OSError, UnicodeDecodeError):
            lines = []
        deps_map = parse_pep508_entries(lines)
        for pkg, spec in deps_map.items():
            if pkg == "pydantic" and PY_LEGACY_V1_RE.search(spec):
                findings.append({
                    "manifest": rel,
                    "ecosystem": "python",
                    "package": "pydantic",
                    "spec": spec,
                    "section": "requirements",
                    "reason": "Pydantic v1 is EOL and orders of magnitude slower than Pydantic v2 / msgspec",
                    "replacement": "pydantic>=2 (TypeAdapter, model_validate_json) or msgspec.Struct",
                })
            elif pkg in PY_DEPRECATED_DEPS:
                reason, repl = PY_DEPRECATED_DEPS[pkg]
                findings.append({
                    "manifest": rel,
                    "ecosystem": "python",
                    "package": pkg,
                    "spec": spec,
                    "section": "requirements",
                    "reason": reason,
                    "replacement": repl,
                })

    elif name == "Cargo.toml":
        cdata = parse_toml_safe(path)
        ws = cdata.get("workspace") if isinstance(cdata.get("workspace"), dict) else {}
        sec_pairs = [
            ("dependencies", cdata.get("dependencies")),
            ("dev-dependencies", cdata.get("dev-dependencies")),
            ("build-dependencies", cdata.get("build-dependencies")),
            ("workspace.dependencies", ws.get("dependencies")),
        ]
        for sec_name, block in sec_pairs:
            if not isinstance(block, dict):
                continue
            for k, v in block.items():
                pkg_name = str(v.get("package", k)) if isinstance(v, dict) else str(k)
                hit = RUST_DEPRECATED_DEPS.get(pkg_name)
                if hit:
                    spec = str(v.get("version", "*")) if isinstance(v, dict) else str(v)
                    findings.append({
                        "manifest": rel,
                        "ecosystem": "rust",
                        "package": pkg_name,
                        "spec": spec,
                        "section": sec_name,
                        "reason": hit[0],
                        "replacement": hit[1],
                    })

    elif name == "go.mod":
        try:
            raw_mod = path.read_text(encoding="utf-8")
        except (OSError, UnicodeDecodeError):
            raw_mod = ""
        for m in GO_REQ_LINE_RE.finditer(raw_mod):
            mod_path, ver = m.group(1), m.group(2)
            hit = GO_DEPRECATED_DEPS.get(mod_path)
            if hit:
                findings.append({
                    "manifest": rel,
                    "ecosystem": "go",
                    "package": mod_path,
                    "spec": ver,
                    "section": "require",
                    "reason": hit[0],
                    "replacement": hit[1],
                })
    return findings


def audit_dependencies(target: Path) -> dict[str, object]:
    manifests = collect_audit_manifests(target)
    base = target.parent if target.is_file() else target
    findings: list[dict[str, str]] = []
    for manifest in manifests:
        findings.extend(audit_single_manifest(manifest, base))
    if target.is_dir() and (target / "setup.py").is_file():
        findings.append({
            "manifest": "setup.py",
            "ecosystem": "python",
            "package": "setup.py",
            "spec": "legacy script",
            "section": "packaging",
            "reason": "Imperative setup.py build script superseded by declarative PEP 621 pyproject.toml",
            "replacement": "pyproject.toml + uv + hatchling (or maturin)",
        })
    return {
        "target": str(target),
        "manifests_scanned": [m.relative_to(base).as_posix() if m != base else m.name for m in manifests],
        "findings_count": len(findings),
        "findings": findings,
    }


def format_probe_md(payload: dict[str, object]) -> str:
    hw = payload["hardware"]
    assert isinstance(hw, dict)
    tools = payload["toolchains"]
    assert isinstance(tools, dict)
    installed = [f"`{k} {v['version']}`" for k, v in tools.items() if v.get("installed")]
    missing = [f"`{k}`" for k, v in tools.items() if not v.get("installed")]
    lines = [
        f"## Stack Probe: `{payload['classification']}` ({payload['probe_duration_ms']}ms)",
        f"- Repo: `{payload['repo']}`",
        f"- Summary: {payload['summary']}",
        f"- Hardware: {hw['arch']}, {hw['cpu_cores']} cores, {hw['ram_total_gb']} GB RAM, GPU={hw['gpu_present']}",
        f"- Installed toolchains: {', '.join(installed) if installed else 'none'}",
        f"- Missing toolchains: {', '.join(missing) if missing else 'none'}",
    ]
    return "\n".join(lines)


def format_recommend_md(payload: dict[str, object]) -> str:
    win = payload["optimal_stack"]
    run = payload["runner_up"]
    assert isinstance(win, dict) and isinstance(run, dict)
    axes = win["axes"]
    assert isinstance(axes, dict)
    lines = [
        f"## Stack Recommendation (`{payload['archetype']}`)",
        f"- Optimal Stack: **{win['name']}** (`{win['total_score']}/{win['max_score']}`)",
        f"- Runtime / Edition: `{win['edition_or_runtime']}`",
        f"- Runner-Up: {run['name']} (`{run['total_score']}/{run['max_score']}`)",
        f"- Precedence: {payload['precedence_note']}",
        "",
        "| Axis | Score (0-10) |",
        "|---|---|",
    ]
    for k, v in axes.items():
        lines.append(f"| `{k}` | {v} |")
    libs = ", ".join(f"`{x}`" for x in win["minimal_libraries"])  # type: ignore[arg-type]
    traps = "; ".join(str(x) for x in payload["rejected_legacy_traps"])  # type: ignore[arg-type]
    lines.extend([
        "",
        f"- Minimal Libraries: {libs}",
        f"- Storage: {win['storage']}",
        f"- Rejected Legacy Traps: {traps}",
        f"- Hand-Off (`human-writer-and-committer`): {payload['handoff']['human_writer_and_committer']}",  # type: ignore[index]
    ])
    if payload["handoff"]["anti_slop_ui"]:  # type: ignore[index]
        lines.append(f"- Hand-Off (`anti-slop-ui`): {payload['handoff']['anti_slop_ui']}")  # type: ignore[index]
    return "\n".join(lines)


def format_audit_md(payload: dict[str, object]) -> str:
    findings = payload["findings"]
    assert isinstance(findings, list)
    if not findings:
        return f"OK: 0 deprecated or bloated dependencies found across {len(payload['manifests_scanned'])} manifests in `{payload['target']}`."  # type: ignore[arg-type]
    lines = [
        f"## Dependency Audit ({payload['findings_count']} findings in `{payload['target']}`)",
        "",
        "| Manifest | Package | Spec | Replacement |",
        "|---|---|---|---|",
    ]
    for item in findings:
        lines.append(f"| `{item['manifest']}` | `{item['package']}` | `{item['spec']}` | {item['replacement']} |")
    return "\n".join(lines)


def main() -> None:
    parser = argparse.ArgumentParser(
        description="Probe local toolchains/manifests, run 6-axis Pareto stack selection, and audit dependencies."
    )
    parser.add_argument("--repo", default=".", help="Repository directory to inspect (default: .)")
    parser.add_argument("--recommend", default=None, help="Project description for 6-axis Pareto stack recommendation")
    parser.add_argument("--constraints", default=None, help="Comma-separated constraints (e.g. offline,low-latency,single-binary)")
    parser.add_argument("--audit-deps", default=None, help="Repo directory or manifest file to audit for deprecated bloat")
    parser.add_argument("--format", choices=("md", "json"), default="md", help="Output format (md or json)")
    args = parser.parse_args()

    if args.audit_deps is not None:
        target = Path(args.audit_deps).resolve()
        if not target.exists():
            print(f"ERROR: path does not exist: {target}", file=sys.stderr)
            sys.exit(2)
        payload = audit_dependencies(target)
        print(json.dumps(payload, indent=2) if args.format == "json" else format_audit_md(payload))
        return

    repo_dir = Path(args.repo).resolve()
    if not repo_dir.exists():
        print(f"ERROR: repo directory does not exist: {repo_dir}", file=sys.stderr)
        sys.exit(2)

    if args.recommend is not None:
        explicit_repo = "--repo" in sys.argv
        repo_check = repo_dir if explicit_repo else None
        payload = recommend_stack(args.recommend, args.constraints, repo_check)
        print(json.dumps(payload, indent=2) if args.format == "json" else format_recommend_md(payload))
        return

    env, repo_info = probe_environment(repo_dir)
    assert repo_info is not None
    payload = {
        **repo_info,
        "probe_duration_ms": env["probe_duration_ms"],
        "hardware": env["hardware"],
        "toolchains": env["toolchains"],
    }
    print(json.dumps(payload, indent=2) if args.format == "json" else format_probe_md(payload))


if __name__ == "__main__":
    main()
