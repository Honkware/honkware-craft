# 2026 Library Replacements & Stdlib-First Catalog

Every dependency carries supply-chain risk, cold-start latency, and upgrade drag. Replace legacy or bloated packages with native language stdlib, Interop 2026 browser primitives, or minimal modern replacements.

## TypeScript & JavaScript

| Legacy / Bloated Package (Drop) | 2026 Native / Minimal Replacement | Migration Notes |
|---|---|---|
| `moment`, `moment-timezone` | `Intl.DateTimeFormat`, `Intl.RelativeTimeFormat`, `Temporal` (or `date-fns` v4) | Native `Intl` covers formatting and timezones with zero bundle weight; import `date-fns` tree-shaken functions only for complex calendar math. |
| `lodash`, `lodash-es`, `underscore` | Native ES2024+ (`Object.groupBy`, `structuredClone`, `Array.toSorted`, `Set` methods, `Iterator` helpers) | Built-in methods eliminate ~25-70KB gzipped utilities. |
| `axios`, `node-fetch`, `isomorphic-fetch`, `request` | Native `fetch` + `AbortSignal.any([sig, AbortSignal.timeout(ms)])` | Built into Node 22+, Bun, Deno, and all browsers with streaming `ReadableStream` and cancellation. |
| `create-react-app`, `react-scripts` | **Vite 6+** (SPAs), **Astro 5+** (content/marketing), **Next 15+ / TanStack Start** (SSR) | `react-scripts` is unmaintained with outdated Webpack plugins and slow cold starts. |
| `webpack`, `webpack-cli`, `parcel` | **Vite** (Rolldown/Rollup), **esbuild**, **Bun bundler**, or **Rspack** | Use Rspack only when migrating a large legacy Webpack loader graph; otherwise Vite or Bun. |
| `jest`, `ts-jest`, `babel-jest` | `node --test` (`node:test` + `--experimental-strip-types`), `bun test`, or **Vitest** | Zero Babel transform pipelines; native ESM and TS stripping run milliseconds faster. |
| `enzyme`, `enzyme-adapter-react-*` | `@testing-library/react`, **Vitest Browser Mode**, or **Playwright** | Enzyme relies on internal React 16/17 fiber APIs incompatible with React 19. |
| `uuid` | `crypto.randomUUID()` | Native Web Crypto API works across browsers, Node 22+, Bun, and edge workers. |
| `dotenv` | `node --env-file=.env` / `process.loadEnvFile()` / native Bun `.env` | Zero-dependency built-in env loading since Node 20.12 / 22. |
| `tailwind.config.js` (JS HSL config) | **Tailwind CSS v4** CSS-first `@theme` + `oklch()` variables | Removes PostCSS/JS config indirection and keeps design tokens directly in CSS. |

## Python (3.12 / 3.13+)

| Legacy / Bloated Package (Drop) | 2026 Native / Minimal Replacement | Migration Notes |
|---|---|---|
| `poetry`, `setup.py`, `pip-tools`, `pipenv` | **`uv`** + PEP 621 `pyproject.toml` + `uv.lock` | Sub-second resolution, PEP 723 inline script metadata, and single lockfile for apps and workspaces. |
| `pydantic` v1 (`pydantic<2`, `.dict()`, `@validator`) | **Pydantic v2** (`model_validate_json`, `TypeAdapter`) or **`msgspec.Struct`** or `@dataclass(slots=True, frozen=True)` | Pydantic v2 runs Rust validation (`pydantic-core`); `msgspec` validates JSON/msgpack at C speed for hot APIs; frozen slotted dataclasses need zero deps internally. |
| `requests`, `urllib3` boilerplate | **`httpx`** (async, HTTP/2, strict timeouts) or stdlib `urllib.request` | Always enforce explicit connect/read timeouts; never call blocking `requests` inside `async def`. |
| `black` + `flake8` + `isort` + `pylint` | **`ruff`** (`ruff format` + `ruff check`) + `pyright`/`mypy`/`ty` | One Rust binary replaces 4-5 Python linters/formatters with consistent rule config in `pyproject.toml`. |
| `pandas` (for large ETL / Parquet / CSV) | **`polars`** + **`duckdb`** + `pyarrow` | Columnar vectorized pushdown avoids Python GIL loops and multi-GB memory blowups. |
| `toml`, `tomli` (on Python >=3.11) | Stdlib **`tomllib`** | Built into Python since 3.11 for read-only TOML parsing. |
| `pkg_resources` | Stdlib **`importlib.metadata`** | `pkg_resources` slows import startup by hundreds of ms and was removed from modern `setuptools`. |

## Rust (2024 Edition / `rustc 1.85+`)

| Legacy / Bloated Crate (Drop) | 2026 Native / Minimal Replacement | Migration Notes |
|---|---|---|
| `lazy_static`, `once_cell` | Stdlib **`std::sync::LazyLock`** / **`std::sync::OnceLock`** | Stabilized in `std::sync` (Rust 1.80) and included in clean Rust 2024 designs. |
| `structopt` | **`clap` v4** (`derive`) or `lexopt` or flat `std::env::args_os()` | `structopt` merged into `clap` v3/v4 years ago; small CLIs need zero arg-parser crates. |
| `failure`, `error-chain` | **`thiserror` v2** (libraries) / **`anyhow`** (binaries) or closed enums | Avoid dynamic error boxes inside hot loops; use typed enums at crate boundaries. |
| `atty`, `ansi_term` | Stdlib **`std::io::IsTerminal`** and **`anstream`** / raw ANSI escapes | `atty` and `ansi_term` are unmaintained; `IsTerminal` is stdlib since Rust 1.70. |
| `tempdir` | **`tempfile`** (or deterministic `std::env::temp_dir()` test dirs) | `tempdir` was deprecated in favor of `tempfile::TempDir`. |
| `serde_json` + `reqwest` + `tokio` inside HFT hot crates | `bytemuck` / `zerocopy`, fixed ring buffers, `ureq` v3 (cold sync HTTP) | Isolate blocking/allocating crates to control-plane crates; keep hot datapaths allocation-free. |

## Go (1.24+)

| Legacy / Bloated Package (Drop) | 2026 Native / Minimal Replacement | Migration Notes |
|---|---|---|
| `github.com/gorilla/mux` | Stdlib **`net/http.ServeMux`** (`"GET /items/{id}"`, `r.PathValue("id")`) | Method + path wildcard routing landed in Go 1.22 stdlib with zero external routers needed for most APIs. |
| `github.com/pkg/errors` | Stdlib **`errors.Join`**, `errors.Is`, `errors.As`, `fmt.Errorf("...: %w", err)` | Full error wrapping and multi-error aggregation exist natively in stdlib `errors`. |
| `io/ioutil` | Stdlib **`os.ReadFile`**, `os.WriteFile`, `io.ReadAll`, `io.Discard` | `io/ioutil` was deprecated in Go 1.16. |
| Pointer fields solely for JSON `omitempty` | Go 1.24 **`json:",omitzero"`** tag on value structs and `time.Time` | Avoids heap pointer indirection and nil dereference boilerplate. |
| `github.com/dgrijalva/jwt-go` | **`github.com/golang-jwt/jwt/v5`** | Original `dgrijalva/jwt-go` is unmaintained and vulnerable to CVEs. |

## C++ (C++20/23) & Zig (0.14+)

| Legacy Pattern (Drop) | 2026 Native / Minimal Replacement | Migration Notes |
|---|---|---|
| Raw `(const T*, size_t)` pairs, `std::shared_ptr` ownership graphs | **`std::span<const T>`**, **`std::string_view`**, **`std::unique_ptr`**, flat index arenas | Pass non-owning views at interfaces; keep single owners in contiguous `std::vector` arenas. |
| `boost::optional`, `boost::variant`, `boost::filesystem` | **`std::expected`**, `std::optional`, `std::variant`, `std::filesystem`, `std::format`/`std::print` | Standard C++20/23 replaces heavyweight Boost core headers. |
| Implicit global heap allocators in Zig | Explicit **`std.mem.Allocator`** (`ArenaAllocator`, `FixedBufferAllocator`), **`std.MultiArrayList`** (`SoA`) | Pair allocations with immediate `defer` / `errdefer` and validate struct layouts at `comptime`. |

## Web Platform (Interop 2026)

| Legacy JS/CSS Pattern (Drop) | Native Browser Platform Replacement | Migration Notes |
|---|---|---|
| Portal `<div>` + `z-index: 9999` + manual focus trap | **`<dialog>`** + `.showModal()` + `::backdrop` + `dialog:not([open]) { display: none; }` | Native top-layer stacking, automatic background `inert`, `Esc` handling, and focus restoration. |
| Popper / Floating UI for menus & tooltips | **`popover="auto"`** + CSS Anchor Positioning (`@supports (anchor-name: --a)`) | Declarative `popovertarget` light-dismiss without JS positioning bundles. |
| JS `scrollHeight` textarea resizing | CSS **`field-sizing: content`** | Single CSS rule auto-expands textareas between `min-height` and `max-height`. |
| Custom JS touched/dirty validation flags | CSS **`:user-invalid`** + **`:has()`** | Highlights errors only after user interaction or submit without JS class toggling. |
| Sass/LESS preprocessor nesting & mixins | Native CSS **`@layer`**, **CSS nesting**, **`oklch()`**, **`@container`** queries | Zero CSS build step required for strict-CSP apps and embedded UIs. |
