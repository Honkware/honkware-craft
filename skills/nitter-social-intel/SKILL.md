---
name: nitter-social-intel
description: Gather live social, visual, and frontier technical ground truth across X (Honkware/knitter polite RSS and image pulling), Hacker News, GitHub (repos, unmerged PRs, code), HuggingFace (models, spaces, discussions, daily papers, README), Reddit (Arctic Shift fallback and comments), Lobsters, arXiv (Atom API and HTML full text), OpenAlex forward citations, and RSS/Atom feeds with cross-source deduplication and bounded token digests.
---
# Live Social, Visual, and Frontier Technical Intelligence

Gather current ground truth from builder feeds, visual artifacts, unmerged upstream PRs, and primary papers before locking an architecture, algorithm, or library choice. This skill pairs `Honkware/knitter` (`4dfc776`, polite Nitter RSS reader with endpoint cooldowns, `--probe`, and `--images`) with concurrent triangulation and Layer 2 primary-artifact inspection via `scripts/social_pulse.py`.

## When to Trigger vs Skip

| Situation | Action |
|---|---|
| Non-trivial design, architecture, quantization, kernel, fast-moving SDK, or UI visual scouting | Run a bounded `social_pulse.py` sweep (`--limit 10..15`), then inspect primary leads before coding. |
| Visual UI/UX craft, charts, or layout verification | Pass `--pull-images <dir>` (or `knitter --images <dir>`), inspect PNG/WebP files with `view_file`, and pair with `anti-slop-ui`. |
| Routine bugfixes, small local refactors, renames, or CI tweaks | Skip external research and keep edits `token-lean`. |

## Evidence-Gated SOTA Synthesis Rules

| Rule | Requirement |
|---|---|
| Pure query-driven | Choose exact queries, repos (`--repo`), subreddits (`--subreddits`), X handles, and RSS URLs fresh for the task rather than static watchlists. |
| Social posts are leads, never proof | Treat X, Reddit, and HN posts strictly as pointers; verify claims against source code, PR diffs, arXiv HTML equations/tables, or measured A/B benchmarks via `inspect` or `gh`. |
| Zero anti-bot evasion | Never solve, click through, wait out, or bypass CAPTCHAs, proof-of-work gates, or 403/429 limits. `knitter` checks `robots.txt` and cools down failing endpoints; `social_pulse.py` skips blocked sources cleanly and notes `OPENALEX_API_KEY` or `--subreddits` hints. |
| Token-lean context isolation | Bound `--limit 8..15` and `--max-lines`; delegate broad sweeps (`>12K` tokens) to a subagent and synthesize in 3 to 5 lines: current SOTA, bottleneck, proposed approach, and primary citations. |
| Local archive first | Run `knitter --local` before hitting live Nitter mirrors when checking recent X topic history (`~/.cache/knitter/knitter.db`). |
| Authorized local CLIs/bots first | When the user references an authorized local CLI, bot, or API for a gated community or internal source, locate and run it (passing credentials via env or files without ever echoing tokens) rather than falling back to interactive browser login or scraping. |

## Bootstrap and Upgrade (`Honkware/knitter` `4dfc776`)

`scripts/knitter.py` (`4dfc776`, MIT) is bundled directly beside `scripts/social_pulse.py` so X/Nitter queries work on fresh VMs with zero manual cloning. If `social_pulse.py` is run standalone without its sibling `knitter.py`, it auto-bootstraps `Honkware/knitter` into `~/.cache/knitter-cli` on first run (`KNITTER_NO_AUTO_INSTALL=1` disables this). Optional manual upgrade against upstream:

```bash
git clone https://github.com/Honkware/knitter ~/.cache/knitter-cli || git -C ~/.cache/knitter-cli pull --ff-only
```

## Layer 1: Multi-Source Pulse (`scripts/social_pulse.py`)

Default `--sources auto` queries `knitter`, `hn`, `github`, `hf`, `reddit` (with Arctic Shift fallback when `--subreddits` is supplied), `lobsters`, and `arxiv` concurrently, adding `github_prs` when `--repo` is passed and `rss` when `--rss` is passed (`--sources all` includes `openalex` too). URL canonicalization merges `arxiv.org/abs|pdf|html`, `doi.org/10.48550/arXiv.*`, `huggingface.co/papers/*`, and per-PR `github.com/<owner>/<repo>/pull/<n>` clusters under `<800`-token Markdown or `--format json`.

```bash
# Default pulse across reachable platforms
python3 "<SKILL_DIR>/scripts/social_pulse.py" --query "(rust OR zig) allocator" --days 14 --limit 12

# Rival inference / kernel check including unmerged GitHub PRs and Reddit archive
python3 "<SKILL_DIR>/scripts/social_pulse.py" --query "kv cache mxfp4" \
  --repo vllm-project/vllm,sgl-project/sglang --subreddits LocalLLaMA --days 21 --limit 12

# Visual UI/UX sweep pulling X screenshots into /tmp/ui_refs for view_file inspection
python3 "<SKILL_DIR>/scripts/social_pulse.py" --query "design system oklch" \
  --knitter-handles emilkowalski_,shadcn --pull-images /tmp/ui_refs --days 21 --limit 10

# Full sweep including OpenAlex works and project RSS releases
python3 "<SKILL_DIR>/scripts/social_pulse.py" --query "speculative decoding" \
  --sources all --rss https://vllm.ai/feed.xml --days 30 --limit 12 --format json
```

## Layer 2: Primary Artifact Inspection (`social_pulse.py inspect`)

Drill straight into primary evidence from any pulse cluster without raw HTML/JSON bloat:

```bash
# Unmerged GitHub PRs, single PR body, and code symbol lookup
python3 "<SKILL_DIR>/scripts/social_pulse.py" inspect gh-prs "kv cache" --repo vllm-project/vllm -n 10
python3 "<SKILL_DIR>/scripts/social_pulse.py" inspect gh-prs --pr vllm-project/vllm#64358
python3 "<SKILL_DIR>/scripts/social_pulse.py" inspect gh-prs "fused_moe" --code --repo sgl-project/sglang -n 10

# arXiv HTML full-text grep (equations/ablations without PDF parsing)
python3 "<SKILL_DIR>/scripts/social_pulse.py" inspect arxiv 2501.01234 --grep "ablation|table|throughput" -n 8

# OpenAlex search and forward citations (supports optional OPENALEX_API_KEY env var)
python3 "<SKILL_DIR>/scripts/social_pulse.py" inspect cites "Gated Delta Networks" -n 10
python3 "<SKILL_DIR>/scripts/social_pulse.py" inspect cites --cited-by "W4401234567" -n 10

# HuggingFace daily papers, model discussions, or truncated README.md
python3 "<SKILL_DIR>/scripts/social_pulse.py" inspect hf --daily-papers -n 12
python3 "<SKILL_DIR>/scripts/social_pulse.py" inspect hf "<owner>/<repo>" --discussions -n 10
python3 "<SKILL_DIR>/scripts/social_pulse.py" inspect hf "<owner>/<repo>" --readme --max-lines 120

# Reddit thread comment benchmarks via Arctic Shift, and arbitrary RSS/Atom feeds
python3 "<SKILL_DIR>/scripts/social_pulse.py" inspect reddit <post_id_or_url> -n 15
python3 "<SKILL_DIR>/scripts/social_pulse.py" inspect rss "https://<feed-url>" --query "<filter>" -n 10
```

## Direct `knitter` (`4dfc776`) Capabilities

```bash
# Probe healthy status.d420.de mirrors for user vs search RSS endpoints
python3 -B "<SKILL_DIR>/scripts/knitter.py" --probe --json

# Boolean X search with image downloads and incremental --new tracking
python3 -B "<SKILL_DIR>/scripts/knitter.py" --new --images /tmp/x_imgs --json -n 15 \
  '(tok/s OR llamaperf) AND (NVFP4 OR Qwen OR 5090)'

# Pull specific handles and query the local SQLite archive offline
python3 -B "<SKILL_DIR>/scripts/knitter.py" -u karpathy -u sama -n 15 --images /tmp/x_imgs
python3 -B "<SKILL_DIR>/scripts/knitter.py" --local -n 25 'Qwen AND tok/s'
```

## References

1. Inspect `references/knitter-cli-and-sqlite.md` for full `knitter` flags, environment variables (`KNITTER_DB`, `KNITTER_INSTANCES`, `KNITTER_DELAY`, `OPENALEX_API_KEY`), endpoint cooldown keys, and SQLite queries.
2. Inspect `references/domain-playbooks.md` for ready-to-run `social_pulse.py` pulse and `inspect` playbooks across UI/UX (`anti-slop-ui`), AI/local inference, systems/compilers, quant/prediction markets, security/CVEs, and launch pain-point audits.
3. Pair `nitter-social-intel` primary evidence directly with `stack-selector` and `human-writer-and-committer` (and `anti-slop-ui` for UI work).