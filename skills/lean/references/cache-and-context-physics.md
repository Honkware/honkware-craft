# KV-cache and context physics

Agentic coding bills primarily for re-sent prefix tokens across turns, not for tokens generated at the final step. Keeping inputs compact, append-only, and failure-preserving cuts cost and prevents context degradation without risking blind-edit retry loops.

## 1. Quadratic turn billing and KV-cache mechanics

Each model turn $t \in \{1, \dots, T\}$ sends the cached prefix $P_t^{\text{cached}}$ plus newly appended or invalidated tokens $\Delta_t$ and generates $O_t$ output tokens:

$$C = \sum_{t=1}^{T} \left( c_{\text{hit}} P_t^{\text{cached}} + c_{\text{miss}} \Delta_t + c_{\text{out}} O_t \right)$$

Under standard prompt-cache pricing across frontier APIs, $c_{\text{hit}}$ runs near `0.1x` base input cost (`0.025x-0.1x`), cache writes or cache-miss suffixes $\Delta_t$ cost `1.0x-1.25x` (`2.0x` on long 1-hour cache tiers), and output tokens $c_{\text{out}}$ cost `3x-5x` base input.

Because every ingested token $\delta$ added at turn $t$ remains in $P_{t+1..T}$ for all subsequent turns, its true session carry cost is:

$$\text{carry}(\delta, t) = \delta \cdot \left( c_{\text{miss}} + (T - t) c_{\text{hit}} \right)$$

Three consequences follow from this sum:

- Turning a 25-turn serial exploration loop into a 14-turn batched DAG cuts total prefix reads by roughly half, saving more than compressing $O_t$ alone.
- One blind edit that causes a failed test and a retry turn adds both a fresh generation $O_{t+1}$ and another full-prefix sweep across all remaining turns.
- Early turns carry the highest multiplier $(T - t)$: dumping a 6,000-token file on turn 2 gets carried across 20+ subsequent turns (`context_profiler.py` ranks steps by `tokens * remaining_turns` for this reason).

## 2. Observation masking vs. LLM summarization

In "The Complexity Trap" (Lindenbauer et al., NeurIPS 2025 DL4Code, arXiv:2508.21433), JetBrains Research evaluated SWE-agent and OpenHands trajectories on SWE-bench Verified across five model configurations:

- Raw environment observations (file reads, test logs, compiler output) accounted for 83.9% of all trajectory tokens.
- Sliding-window observation masking, keeping reasoning and actions intact while replacing tool outputs older than $M=10$ turns with short placeholders, cut per-instance cost by roughly half (52.7% reduction on Qwen3-Coder 480B, \$0.61 vs. \$1.29) while matching or beating LLM summarization solve rates (54.8% vs. 53.8% on Qwen3-Coder 480B; 41.0% vs. 36.0% on Gemini 2.5 Flash thinking).
- Recursive LLM summarization triggered trajectory elongation: condensed summaries smoothed away signals of unproductive loops, causing agents to run longer trajectories that eroded token savings.
- Combining masking with selective summarization cut cost a further 7% vs. masking alone and 11% vs. summarization alone.

### Why naive per-turn masking breaks prompt caching

Provider prefix caches match strictly by exact token sequence from offset 0 (`tools`, then `system`, then `messages`). Masking or rewriting an older tool message on every turn shifts the first divergence byte back into history, turning $P_t^{\text{cached}}$ into a cache miss billed at $c_{\text{miss}}$ across the entire modified suffix.

Use this three-tier ordering instead:

1. **Filter at ingestion:** Slice symbols (`repo_map.py --slice`), bound `view_file` ranges, and compress noisy test/build suites (`run_filtered.py`) so oversized logs never enter the prefix at all.
2. **Isolate heavy exploration:** Run broad 10+ file reconnaissance inside read-only subagents so raw reads stay out of the parent cache prefix.
3. **Compact on block boundaries:** If a harness compacts history, prune in infrequent coarse blocks or start a fresh session rather than mutating earlier turns every step.

## 3. KV-cache prefix invalidation traps

| Anti-pattern | Mechanism broken | Fix |
|---|---|---|
| Mutating early messages per turn | Diverges prefix byte hash at turn `k` | Keep prior turns append-only; compact only at checkpoints |
| Dynamic timestamps/counters in system prompt | Invalidates offset 0 across every turn | Move per-turn metadata to the newest user/tool suffix |
| Loading or removing MCP tools mid-session | Tool schemas sit ahead of messages in cache order | Fix the tool set before turn 1; keep optional MCP servers off |
| Mid-session model or thinking-mode flips | Switches provider cache namespace | Pick the right model/effort upfront or reset at a clean handoff |
| Over-spawning workers (`>4` write) or switching worker models mid-flight | Multiplies coordinator polling turns and invalidates each worker's cached prefix | Cap concurrent write workers at `3-4` on disjoint scopes (up to `4-6` strictly disjoint read-only specialists) and pin worker models once |
| Reusing one chat across unrelated tasks | Carries stale dead prefix and degrades recall | Commit, write a short handoff, and open a new session |

## 4. Subagent context firewall break-even math

Delegating exploration to a subagent avoids ingesting $E$ raw exploration tokens into the parent prefix, replacing them with a dense return digest of $S$ tokens (`file:Lstart-Lend` spans, verbatim signatures, and failing lines, typically $S \approx 1.0\text{K}-1.5\text{K}$).

Let $R = T - t$ be the remaining parent turns and $P_{\text{sub}}$ be the subagent's cold initial prefix. Comparing inline reads against firewalling:

$$C_{\text{inline}}(E, R) = \left(c_{\text{miss}} + R \cdot c_{\text{hit}}\right) E$$

$$C_{\text{firewall}}(E, S, R) \approx C_{\text{sub}}(P_{\text{sub}}, E) + \left(c_{\text{miss}} + R \cdot c_{\text{hit}}\right) S$$

At $c_{\text{hit}} = 0.1 c_{\text{miss}}$, each raw token in the parent costs $(1 + 0.1 R) c_{\text{miss}}$. When expected exploration $E > 12\text{K}$ tokens and remaining parent turns $R \ge 4$, the parent saves carrying $E - S \ge 10.5\text{K}$ tokens across $R$ turns while the subagent runs on a small prefix $P_{\text{sub}} \ll P_{\text{parent}}$. Isolation also prevents the parent from crossing the 16K-33K context-rot cliff where multi-step reasoning drops even before hard context limits.

Skip subagents when $E \le 4\text{K}$ (1-2 known files) or $R \le 2$ (final sanity check), where cold-start subagent setup ($P_{\text{sub}}$ and tool schemas) costs more than direct parent reads. Always require subagent responses to preserve verbatim identifiers and exact line ranges; lossy prose paraphrases force re-reads or broken edits in the parent.

## 5. MCP, tool-schema, and rule hygiene

Tool schemas load ahead of conversation messages and get re-billed on every turn. Eagerly attaching dozens of MCP tools adds roughly 550-1,400 tokens per tool upfront before turn 1 begins.

- Prefer standard CLIs already present in model pretraining (`rg`, `git`, `gh`, `jq`, `curl`) over redundant MCP wrappers.
- Keep optional MCP integrations disabled or lazy-loaded unless required on every turn of the active task.
- Keep always-on workspace rule files (`AGENTS.md`, `GEMINI.md`, `CLAUDE.md`) strictly to non-discoverable build/test commands, environment quirks, and hard `MUST` / `MUST NOT` constraints. Never paste directory tours or verbose coding manuals into always-on rules, which consume shared upfront token budgets (such as Antigravity's 20,000-token always-on budget and 24 KB per-file truncation limit). Move long subsystem guides into on-demand rules or skill `references/` files.

## 6. Anti-rot checkpoints at 40+ turns

Long agent trajectories suffer from lost-in-the-middle drift and instruction decay well before token limits fill, commonly after ~16K-33K tokens of accumulated tool logs or ~40-50 turns.

When approaching ~40 turns, crossing between independent milestones, or hitting `>= 2` context compactions:

1. Run `python3 "<SKILL_DIR>/scripts/context_profiler.py" --transcript "<session.jsonl>"` if diagnosing high burn.
2. Skip re-reading bootstrap skills (such as `workflow-defaults`) after compaction if their rules are already summarized in context.
3. Verify current changes pass targeted tests and leave no half-applied edits.
4. Write a compact handoff note (15 lines max for pure code tasks; for multi-PR rollout or ops sessions, use four terse blocks: live revisions/SHAs, non-negotiable `MUST` / `MUST NOT` invariants in a table, known CLI/env traps such as GraphQL 403 fallbacks, and exact `file:line` next edits with verification commands).
5. Start a fresh session with that handoff note so $P_1$ resets near zero.
