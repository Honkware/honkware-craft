# Language and Stack Idioms (2025-2026 Principal Baselines)

Pin strictly to `manifests` and lockfile versions reported by `calibrate_repo.py` first. When manifests leave idioms unconstrained (greenfield or modern toolchains), replace stale training-cutoff boilerplate with current native patterns.

## Rust (2024 Edition / `rustc` 1.85+)

| Median-LLM Habit (Discard) | Principal Rust 2024 Idiom |
|---|---|
| Nested `if let` pyramids or temporary bool flags | Edition 2024 **`let` chains** (`if let Some(hdr) = pkt.header() && hdr.len > 0 { ... }`) and `let Some(x) = ... else { return ...; };` |
| `\|x\| async move { ... }` workarounds that cannot borrow captures, or manual `Iterator` state structs | Native **`async \|x\| { ... }` closures** (`AsyncFn` / `AsyncFnMut` in prelude), RPIT precise capture `+ use<'a, T>`, and `gen` blocks where supported |
| `.clone()` sprinkled to appease borrow checker; `String` / `Vec<T>` parameters on read-only paths | Borrow `&str`, `&[T]`, `Cow<'_, str>`, `impl AsRef<Path>`; hold contiguous backing storage in one owner (`Vec<Node>` + `struct NodeId(u32)`) |
| `lazy_static!`, `Arc<Mutex<HashMap<K, V>>>` across `.await`, bare `extern "C"` blocks | Stdlib `LazyLock` / `OnceLock` (in 2024 prelude), sharded single-writer tasks or `ArcSwap` snapshots, mandatory **`unsafe extern "C"`** with `// SAFETY:` proofs |
| Single-struct `trait Foo` + `Box<dyn Foo>`, or `let _ = io_call()` discarding `Result` | Concrete structs or closed `enum` dispatch; propagate via `?` (`thiserror` enums at library boundaries, `anyhow::Context` in binaries; `let _ = write!` into `String` is fine) |

## Python (3.12 / 3.13+ Greenfield Default)

| Median-LLM Habit (Discard) | Principal Python 3.12 / 3.13+ Idiom |
|---|---|
| `from typing import Optional, List, Dict, TypeVar` | PEP 695 **`typeSpan = tuple[int, int]`**, generic **`def top_k[T](xs: Sequence[T]) -> list[T]:`**, native `X \| None` |
| Unconstrained `dict[str, Any]` payloads, plain `@dataclass`, or Pydantic v1 `.dict()` / `@validator` | `@dataclass(slots=True, frozen=True)` for internal values; `msgspec.Struct` or Pydantic v2 `TypeAdapter` / `model_validate_json` at I/O edges |
| `asyncio.gather(..., return_exceptions=True)` + ad-hoc cancel plumbing | Structured **`async with asyncio.TaskGroup() as tg:`** + **`async with asyncio.timeout(sec):`** + `asyncio.Semaphore` |
| `df.iterrows()`, Python element loops over arrays/CSVs, manual chunk slicing | Vectorized **Polars** lazy frames, **DuckDB** SQL pushdown, NumPy/PyTorch buffers, `memoryview`, `itertools.batched(it, n)` |
| `setup.py`, `pkg_resources`, third-party `toml` reads, broad `except Exception: return None` | `pyproject.toml` (`uv` + `ruff`), `importlib.metadata`, stdlib `tomllib.loads`, narrow exception handling that preserves tracebacks (`raise ... from err`) |

Keep shared globals immutable or explicitly synchronized so C extensions and pure-Python workers remain safe under Python 3.13+ free-threaded (`3.13t`) execution.

## TypeScript and JavaScript (TS 5.8+ and Modern Web Platform)

| Median-LLM Habit (Discard) | Principal TypeScript 5.8+ / Web Idiom |
|---|---|
| Runtime TS `enum`, `namespace`, class parameter properties (`constructor(public x: number)`) | **`--erasableSyntaxOnly` + `--verbatimModuleSyntax`** clean types (`export type`), `as const satisfies Config`, zero non-ECMAScript runtime emit (runs directly under Node `--experimental-strip-types` / Bun / Deno) |
| Deprecated `import data from "./x.json" assert { type: "json" }` | Standard **import attributes**: `import data from "./x.json" with { type: "json" }` |
| Optional-bag state `{ loading?: boolean; data?: T; error?: string }`, `any`, `IFooService` | Closed **discriminated unions** with exhaustive `satisfies never` switches and branded scalar IDs (`type OrderId = string & { readonly __brand: unique symbol }`) |
| `Axios` / `Lodash` / `Moment` for basic ops; manual event/listener teardown leaks | Native `fetch`, `AbortSignal.any([sig, AbortSignal.timeout(ms)])`, `Object.groupBy`, `structuredClone`, `Intl`, explicit resource management **`using`** (`Symbol.dispose`) |
| Plain `{}` objects for dynamic maps or binary protocols; React `useEffect` syncing derived state | `Map<K, V>` / `Set<T>` for dynamic keys, `Uint8Array` / `Float64Array` / `DataView` for binary frames, inline render derivation in React |
| Blocking HTTP handlers awaiting multi-API fan-out, external boards, or local LLM/embedding inference behind 30-60s proxies; exposing `*_base64` / `setting_*` keys in JSON | Return local/cached state in **`< 200ms`**, dispatch background fan-out with idempotent per-key guards + client refresh hooks, and strip internal/binary keys (`*_base64`, `setting_*`) at the API boundary |
| Naive `.includes()` on 2-letter codes (`UT`, `OR`, `IN`) or short exclusions (`intern`) false-matching `Stuttgart` / `New York` / `Internal Tools`; `.split(',')` breaking `City, ST` | **Delimiter/word-boundary regexes**, pair-preserving comma splitting (`City, ST` vs `City1, City2`), and identical server-SQL / client-JS filter predicates with adversarial negative-match unit tests |

## Go (1.24+)

| Median-LLM Habit (Discard) | Principal Go 1.24+ Idiom |
|---|---|
| Pointer fields `*time.Time` / `*Struct` solely to omit zero values in JSON | Go 1.24 **`json:"field,omitzero"`** tag on value structs and `time.Time` |
| Producer-side `type UserRepo interface` next to one concrete `userRepo` struct | Export concrete structs (`*Repo`); declare 1-2 method interfaces strictly in the consumer package |
| `_ = w.Close()` blank error discards or bare `return err` without call context | Wrap boundary errors with `fmt.Errorf("flush wal %d: %w", seg, err)` and combine close/cleanup errors via `errors.Join` |
| Flaky `time.Sleep(100 * time.Millisecond)` concurrency tests; slice-allocating custom iterators | Deterministic virtual-clock concurrency tests (`testing/synctest` where enabled), `iter.Seq[V]` / `iter.Seq2[K, V]` range-over-func iterators, `weak.Pointer` caches, `errgroup.WithContext` |

## C, C++ (C++20/23), and Zig

| Median-LLM Habit (Discard) | Principal Systems Idiom |
|---|---|
| Deep OOP `virtual` hierarchies, `std::shared_ptr` ownership webs, `(const T*, size_t)` pairs | Flat value structs, arena/slab lifetimes, `std::span<const T>`, `std::string_view`, `std::expected<T, E>`, `std::unique_ptr` |
| Hidden global allocators or unchecked pointer arithmetic in Zig | Thread explicit `std.mem.Allocator` (`ArenaAllocator` per pass/request), pair every acquire with immediate `defer`/`errdefer`, use `std.MultiArrayList` (`SoA`) + `comptime` layout assertions |

## SQL, DuckDB, and SQLite

| Median-LLM Habit (Discard) | Principal Storage / Analytical Idiom |
|---|---|
| Application `for` loop issuing `SELECT` / `INSERT` per item (`N+1`) | Single set-based statement via `UNNEST($1::bigint[], $2::text[])`, prepared batch transactions, `INSERT ... ON CONFLICT DO UPDATE ... RETURNING`, or Arrow/`COPY` ingest |
| `LIMIT 50 OFFSET 20000` pagination; `SELECT *` + application filtering | **Keyset cursor** `WHERE (ts, id) < ($1, $2) ORDER BY ts DESC, id DESC LIMIT 50`; push projections, `FILTER (WHERE ...)`, and window functions (`ROW_NUMBER`, `LAG`) into SQL |
| Default-mode untyped SQLite files; loading multi-GB CSV/Parquet into Pandas | SQLite `PRAGMA journal_mode=WAL; PRAGMA synchronous=NORMAL; PRAGMA foreign_keys=ON; PRAGMA busy_timeout=5000;` + **`CREATE TABLE ... STRICT`** (`WITHOUT ROWID` on compound PKs); **DuckDB** direct Parquet/JSON vectorized scans |
| Guessing SQL column names from memory; unguarded `ALTER TABLE ADD COLUMN` migrations or dynamic defaults | Verify every query against live table DDL / **`PRAGMA table_info`** and cover every query path in tests; guard additive `ALTER TABLE ADD COLUMN` with `PRAGMA table_info` checks + constant defaults, then backfill dynamic values afterward |
| Raw user search terms in SQLite FTS5 `MATCH` (`C++`, `node.js`, `-flag` syntax errors) or `LIKE '%code%'` on short codes (`UT`, `OR`, `IN`) | **Sanitize/quote FTS5 `MATCH` terms** before querying so punctuation never raises syntax errors; match short codes/exclusions with delimiter/word-boundary logic identical to client JS and verify with negative-match tests |

## Mojo

Keep compute kernels in `fn` (or strongly typed `def`) parameterized by `comptime` tile constants (`SIMD[dtype, width]`, `LayoutTensor`, `InlineArray`), hoist bounds/alignment `debug_assert` checks outside inner vector loops, document shared-memory stride or register budgets in 1-2 factual lines, and test every custom kernel against a naive FP32 reference oracle.

## Shell, Docker, and CI

| Median-LLM Habit (Discard) | Principal Infra / Script Idiom |
|---|---|
| `for f in $(ls *.py)`, unquoted `$var`, `cat f \| grep p \| awk '{print $1}'`, leaked `/tmp/foo` | `for f in ./*.py; do [ -e "$f" ] \|\| continue`, NUL-safe `git ls-files -z \| xargs -0`, single-pass `awk` / `jq -e`, `tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT` |
| Single-stage root `Dockerfile` copying `.` before installing dependencies | Multi-stage build, pinned base image, BuildKit `--mount=type=cache`, lockfile-frozen install layer (`uv sync --frozen`, `cargo chef` / dep stub) before `COPY src/`, non-root `USER` |
| `permissions: write-all` and `echo "=== Step 1 ==="` CI noise | Minimal `permissions: contents: read`, `concurrency` cancel-in-progress groups, lockfile-hashed cache keys |
