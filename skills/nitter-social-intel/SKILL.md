---
name: nitter-social-intel
description: Gather live social, visual, and technical ground truth across X (Honkware/knitter polite RSS and image pulling), Hacker News, GitHub, HuggingFace, Reddit, Lobsters, and arXiv with cross-source corroboration, deduplicated ranking, and bounded token digests.
---
# Live Social, Visual, and Technical Intelligence

Gather current ground truth from builder feeds, visual artifacts, and primary engineering discussions without burning context quota. This skill combines `Honkware/knitter` (`4dfc776`, polite Nitter RSS reader with endpoint cooldowns, `--probe`, and `--images`) with parallel multi-source triangulation via `scripts/social_pulse.py` across Hacker News (`hn.algolia.com`), GitHub (`gh search`), HuggingFace (`/api/models`, `/api/spaces`, `/api/papers`, `/api/daily_papers`), Lobsters, arXiv, and Reddit.

## Hard Signal and Compliance Rules

| Rule | Requirement |
|---|---|
| Zero anti-bot evasion | Never solve, click through, wait out, or bypass CAPTCHAs, proof-of-work checks, or 403/429 gates. `knitter` checks `robots.txt` and puts failing endpoints on cooldown; `social_pulse.py` skips blocked or timed-out sources and logs why. |
| Token-lean context isolation | Run broad multi-source sweeps or raw `--json` pulls inside a subagent or bounded `--limit` script call so noisy social feeds never enter the parent conversation prefix. |
| Verify primary artifacts | Never cite social claims unverified. Confirm exact HuggingFace IDs, GitHub commits/releases, CVE ranges, or arXiv preprints via `gh`, APIs, or local inspection. |
| Visual craft over text guesses | For UI/UX inspiration, plots, or hardware charts, pass `--pull-images <dir>` (or `knitter --images <dir>`) and inspect downloaded files directly with `view_file`, pairing with `anti-slop-ui` before designing interfaces. |
| Local archive first | Pass `knitter --local` before hitting live Nitter mirrors when a related query ran recently (`~/.cache/knitter/knitter.db`). |

## Bootstrap and Upgrade (`Honkware/knitter` `4dfc776`)

Check that installed `knitter` exposes `--images` and `--probe`, or clone/upgrade `~/.cache/knitter-cli` (Python 3.11+, zero external dependencies):

```bash
if ! command -v knitter >/dev/null 2>&1 || ! knitter --help | grep -q -- '--images'; then
  if [ -d ~/.cache/knitter-cli/.git ]; then
    git -C ~/.cache/knitter-cli pull --ff-only
  else
    git clone https://github.com/Honkware/knitter ~/.cache/knitter-cli
  fi
fi
```

## Token-Lean Multi-Source Triangulation (`scripts/social_pulse.py`)

Prefer `scripts/social_pulse.py` as the primary entry point for multi-platform research. It fans out concurrently with Python 3.12 stdlib only, canonicalizes URLs (`utm_*` stripped, `arxiv.org/pdf/` normalized to `arxiv.org/abs/`, `github.com/owner/repo/...` collapsed to canonical repo keys, `huggingface.co/papers/` linked to arXiv), merges cross-posted threads into `[HN+GH+X]` corroboration clusters, scores by `corroboration * BM25 * log1p(engagement) * time_decay`, and emits a compact `<800`-token Markdown digest or JSON payload.

```bash
# Multi-source triangulation across all reachable platforms (auto skips blocked/offline sources)
python3 "<SKILL_DIR>/scripts/social_pulse.py" --query "(rust OR zig) allocator" --days 14 --limit 12

# Visual UI/UX sweep pulling X screenshots into /tmp/ui_refs for view_file inspection
python3 "<SKILL_DIR>/scripts/social_pulse.py" --query "design system oklch" \
  --knitter-handles emilkowalski_,shadcn --pull-images /tmp/ui_refs --days 21 --limit 10

# Targeted subset + JSON output for programmatic consumption
python3 "<SKILL_DIR>/scripts/social_pulse.py" --query "NVFP4 OR EXL3" \
  --sources knitter,hn,hf,arxiv --days 14 --limit 10 --format json
```

## Direct `knitter` (`4dfc776`) Capabilities

Use `knitter` directly for boolean X searches, account timelines, endpoint diagnostics, and SQLite archive queries:

```bash
# Probe healthy status.d420.de mirrors for open user vs search RSS endpoints
python3 ~/.cache/knitter-cli/knitter.py --probe --json

# Search X with boolean AST, image downloads, and incremental --new tracking
python3 ~/.cache/knitter-cli/knitter.py --new --images /tmp/x_imgs --json -n 15 \
  '(tok/s OR llamaperf) AND (NVFP4 OR Qwen OR 5090)'

# Pull specific handles (note: passing -u disables /search/rss and filters user timelines locally)
python3 ~/.cache/knitter-cli/knitter.py -u karpathy -u sama -n 15 --images /tmp/x_imgs

# Query local SQLite archive (~/.cache/knitter/knitter.db) with zero network traffic
python3 ~/.cache/knitter-cli/knitter.py --local -n 25 'Qwen AND tok/s'
```

Key `4dfc776` mechanics:
1. Endpoint-scoped cooldowns (`cd:search:<base>`, `cd:user:<base>`, `cd:media:<base>`, host `cd:<base>`): a search `404` or bot-gate puts `/search/rss` on a 1-hour (or `Retry-After`) cooldown and fails over to the next healthy host without blocking `/{handle}/rss` or `/pic/...` on the same host.
2. Polite pacing and caching: `status.d420.de` discovery caches for `3600s` (with stale fallback on `429`), feed XML caches for `900s` with `ETag`/`If-Modified-Since` `304` revalidation, and requests pace at `max(KNITTER_DELAY=1.5, robots.Crawl-delay)`.
3. Image pulling (`--images <dir>`): extracts `<img src>`, `<enclosure>`, and `media:content`/`media:thumbnail`, writes `<dir>/<sha256[:16]><ext>`, fails over `/pic/...` paths across healthy instances, and appends `local_images` paths in `--json` output.

## Workflow Summary and References

1. Narrow vs broad decision: run `social_pulse.py --limit 10` directly for quick lookups; delegate broad multi-domain audits or raw image reviews to a subagent that returns a concise summary plus verified file/URL citations.
2. Inspect `references/knitter-cli-and-sqlite.md` for full CLI flags, environment variables (`KNITTER_DB`, `KNITTER_INSTANCES`, `KNITTER_DELAY`), cooldown keys, and SQLite analytical queries.
3. Inspect `references/domain-playbooks.md` for copy-paste queries and verification rules across six domains: UI/UX visual craft (`anti-slop-ui`), AI/local LLMs (`llamaperf`), systems/Rust/compilers, quant/prediction markets, security/CVEs, and developer pain-point/launch audits.
4. Before synthesizing final conclusions, separate single-stream vs batched benchmarks, verified patches vs unconfirmed reports, and date-stamped production evidence vs speculation.