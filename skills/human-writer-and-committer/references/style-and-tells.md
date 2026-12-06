# Stylometry, Structural Tells, and Prose Craft

Modern machine-authorship detectors combine token cross-perplexity (`Binoculars`, `Ghostbuster`), rewrite-edit invariance (`Raidar`, where text already sitting at an LLM's modal phrasing incurs near-zero LLM edit distance), frozen-encoder + stylometric adapters (`PAN-2026 RADAR-EF` on `RAID`), and polyglot AST/CFG structural fingerprints (`SemEval-2026 Task 13`, `CSFS` / `arXiv:2506.17323`). Shallow synonym swaps fail against all four. Authentic engineering artifacts pass because their AST depth, comment entropy, error-handling topology, and prose burstiness reflect real domain invariants rather than alignment-tuned templates.

## 1. Six-Signal Author Calibration Pass

Before editing an existing codebase, run `scripts/calibrate_repo.py --repo .` and inspect 3-5 representative modules plus recent commits. Lock onto six local signals:

| Signal | What to Match | Anti-Pattern to Avoid |
|---|---|---|
| **Identifier shape** | Short contextual bindings (`cfg`, `idx`, `buf`, `dst`, `out`) vs domain compounds, plus exact `snake_case` / `camelCase` ratio. | Injecting `DataProcessingManager` or verbose Java nouns into a terse systems crate. |
| **Module cohesion** | Repo median file LOC (often 150-500 LOC) and symbol grouping. | Shattering a 200-line feature into `types.py`, `constants.py`, `helpers.py`, and `service.py`. |
| **Control-flow topology** | Guard-clause early returns, pattern matching, iterator pipelines, or flat indexed loops. | Rightward-drifting nested `if/else` pyramids or 4-deep comprehensions. |
| **Comment entropy** | Repo median comment ratio (`0.01-0.08` in tight systems code) and docstring sparsity. | Adding templated docstrings to private functions when neighbours document only public contracts. |
| **Error topology** | Neighbour failure contracts (`?` + typed enum, `(val, err)` wrapping, narrow exceptions, assertions). | Wrapping internal invariants in defensive `try/catch` blocks that log and return `None`. |
| **Commit cadence & voice** | Imperative mood, `subject_words_median`, conventional vs scoped vs bare prefixes, and body frequency. | Writing 18-word `feat: implement comprehensive ...` subjects in a repo of 6-word lowercase commits. |

## 2. Structural and AST Code Tells (Ranked by Forensic Weight)

Fix items 1-7 on a single occurrence; fix items 8-11 whenever two or more cluster in a module. `scripts/forensic_audit.py` deterministically enforces the core polyglot craft rules across `.rs`, `.py`, `.ts`, `.tsx`, `.js`, `.jsx`, `.go`, `.c`, `.cpp`, and `.mojo`.

1. **Uniform docstring and comment texture (`UNIFORM_DOCSTRING_TEXTURE`):** Stamping `Args:` / `Returns:` / `@param` blocks onto `>80%` of functions in a file (`>= 5` functions), or slicing modules with `# ======== Section ========` ASCII banners. Document non-obvious contracts and invariants; leave obvious signatures bare.
2. **Step-by-step narration (`NARRATION_COMMENT`):** Tutorial comments restating the next statement (`# Step 1: Initialize buffer`, `// Loop through items`, `// Return the result`). Delete narration; comment only *why* a layout, ordering, or threshold exists.
3. **Single-implementation abstractions (`SINGLE_IMPL_ABSTRACTION`):** Defining a Python `ABC`/`Protocol`, TypeScript `interface`/`abstract class`, Rust `trait`, or producer-side Go `interface` backed by only one concrete type and zero external consumers. Build concrete types first; extract a trait on concrete implementation `#2`.
4. **Swallowed errors and superficial safety (`SWALLOWED_EXCEPTION`):** Python broad `except:` / `except Exception:` returning `None`/`False`/`{}` or only logging, JS/TS empty or `console.*`-only `catch` blocks, Rust `let _ = fallible_call()`, or Go `_ = call()` without an explicit `# ignore: <reason>` / `// ignore: <reason>` note (infallible formatting like Rust `let _ = write!(buf, ...)` is fine). Validate at boundaries and trust internal types.
5. **Fragmented micro-helpers (`FRAGMENTED_TINY_HELPERS`):** Decomposing a linear 25-line routine into `>= 4` single-caller `<= 7`-line private helpers (`_validate_input`, `_build_key`, `_run_step`, `_format_out`) inside one file. Inline single-caller fragments so data flow stays visible on one screen.
6. **Generic process naming (`PROCESS_NAMING_SLOP`):** Naming modules `utils.py` / `helpers.ts` or symbols `process_data`, `handle_request`, `*Manager`, `*Orchestrator`. Name types after the state they own (` RingCursor`, `WalSegment`, `LeaseTable`) and functions after the transformation they compute (`pack_varint`, `evict_cold`, `compact_runs`).
7. **Comment watchwords and teacher voice (`COMMENT_WATCHWORD`):** Alignment filler inside code comments (`gracefully`, `seamlessly`, `robustly`, `Note:`, `Important:`). State the exact behavior (`clamp negative clock skew to 0`).
8. **Hot-path algorithmic priors:** `O(n^2)` `list` membership inside loops, per-row SQL/HTTP round-trips (`await` inside `for` when batching or bounded concurrency applies), `.splitlines()` substring churn on multi-megabyte buffers, or cloning collections to appease borrow/type checks.
9. **Lower-triangular dependency violations:** Low-level data or codec modules importing upward from CLI, HTTP router, or orchestrator layers, or erasing hot-loop types (`Any`, `void*`, `Box<dyn Any>`) without boundary schema checks.
10. **Unasked configuration surface:** Inventing `--dry-run`, `--format yaml`, env-var fallbacks, or retry knobs nobody requested.
11. **Synthetic placeholder fixtures:** Using `foo`, `bar`, `test_user_123`, or `John Doe` in tests when realistic domain values (`symbol="BTC-USD"`, `seq=42`, `ttl_ms=250`) take the same keystrokes.

## 3. Prose Burstiness and Register Matrix

Alignment-tuned prose exhibits flat sentence length (`16-22` words per sentence), predictable rhetorical framing, and symmetrical formatting rules. Human technical writing compresses simple facts into 5-word clauses and spends 30 words unpacking a non-obvious failure mode.

| Surface | Principal Register | Synthetic Tell to Cut |
|---|---|---|
| **README** | 1-2 sentence factual opener (what it does + runtime/platform), 30s quickstart + parity command, measured table, explicit non-goals/limits, flat `docs/` links. | Above-the-fold "faster than X" boasts, badge walls, emoji headers, `"Welcome to..."`, 120-line install troubleshooting dumps, closing sales paragraphs. |
| **Specs / ADRs / Docs** | Problem + hard constraints, chosen data layout and complexity, 1-2 sentence trade-offs on rejected options. End on the last technical fact. | Rhetorical transitions (`"So how does this work?"`), section previews (`"In this document we explore..."`), summary tails (`"Together, these pieces..."`). |
| **Commit Messages** | Imperative subject (`5-14` words); body (`1-3` lines) only when explaining non-obvious root causes, invariants, or benchmark deltas. | `"Implement comprehensive X"`, file-by-file diff narration, identical multi-paragraph templates on trivial commits. |
| **PR Descriptions** | Direct 1-2 sentence change + cause summary, exact test/benchmark commands run, explicit note on untested edges. | `"This PR introduces..."`, four-header boilerplate on a 15-line fix, checkbox theater. |
| **CLI / Logs / Errors** | Unit-bearing facts (`indexed 14,200 symbols in 8.4 ms`); `op <target>: <cause>` single-line errors (`open config.toml: permission denied`). | Cheerleading (`"Done!"`, `"Ready to go!"`), chatty apologies (`"Oops, something went wrong"`), exclamation marks. |

### High-Signal Prose Tells Enforced or Flagged in Review

1. **Negated-contrast and staging bookends (`NEGATED_CONTRAST_BOOKEND`):** Constructions like `` `not just X, it's Y` ``, `` `not about X; it's about Y` ``, `` `isn't merely X - it's Y` ``, openers like `` `At its core,` `` / `` `In today's fast-paced...` ``, and mic-drop closers (`` `That's the real unlock.` ``). State `Y` directly.
2. **AI watchword clusters (`AI_WATCHWORD`):** `` `delve` ``, `` `crucial` ``, `` `pivotal` ``, `` `showcase` ``, `` `tapestry` ``, `` `landscape` ``, `` `testament` ``, `` `underscore` ``, `` `vibrant` ``, `` `foster` ``, `` `enhance` ``, `` `leverage` ``, `` `multifaceted` ``, `` `robust` ``, `` `seamless` ``, `` `comprehensive` ``, `` `streamline` ``, `` `empower` ``, `` `elevate` ``, `` `harness` ``, `` `unlock` ``, `` `cutting-edge` ``, `` `next-generation` ``, `` `game-changer` ``, `` `battle-tested` ``. Rewrite from the underlying mechanism (`use`, `measure`, `bound`, `isolate`) rather than swapping `leverage` -> `utilize`.
3. **Bold-bullet walls (`BOLD_BULLET_WALL`) and rule-driven formatting:** Four or more consecutive `- **Bold Label:** ...` bullets, headings echoed verbatim in sentence 1, decorative mid-sentence bolding, em dashes (`U+2014`), or `---` dividers between short paragraphs. Use compact tables for structured comparisons, prose paragraphs for causal explanations, and ragged plain bullets for short lists.
4. **Assistant residue (`CHAT_LEFTOVER`):** `` `Great question!` ``, `` `Certainly!` ``, `` `I hope this helps` ``, `` `Simply run...` ``, stacked hedges (`` `could potentially` ``).

## 4. Falsifiable Tests and Benchmark Hygiene

1. **Behavior-named tests:** Name tests after the exact property under check (`test_s3fifo_evicts_one_hit_scan_before_promoted_main`, `test_gcra_rejects_burst_above_tau`).
2. **Reference-oracle parity over mocks:** Prefer a 15-line naive oracle (`oracle_*`), exact algebraic identities (round-trip decode, idempotence, associativity), or real SQLite/tempdir fixtures over `MagicMock` assertions that test your own wiring. Every test must fail if the production branch is inverted or deleted.
3. **Reproducible benchmarks:** Disclose CPU/GPU model, OS, compiler/runtime flags, dataset shape, and warmup/iteration counts. Report both throughput/latency (`p50`/`p99`) and accuracy/memory, bold the true winner in every column (including columns where baselines win), keep named competitor comparisons inside `## Benchmarks`, and ship the exact CLI command that reproduces the table.
