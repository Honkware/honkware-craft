---
name: recon
description: Concurrent multi-source technical, social, and frontier research triangulation with primary-artifact verification. Use before non-trivial architecture, fast-moving SDK, quantization, algorithm, or visual UI scouting across HN, GitHub, HuggingFace, Reddit, Lobsters, arXiv, OpenAlex, RSS, and Nitter.
license: MIT
metadata:
  author: Honkware
  version: "4.0.0"
---
# Multi-Source Social & Frontier Technical Intel

Gather live ground truth across developer feeds, papers, unmerged PRs, and visual artifacts in **1 concurrent command**, then verify primary sources before adopting claims.

## Core Rules

| Rule | Requirement |
|---|---|
| Zero anti-bot evasion | Never solve, click through, wait out, or bypass CAPTCHAs, proof-of-work gates, or 403/429 limits; skip blocked sources cleanly. |
| Authorized local CLIs first | When the user references an authorized local CLI, bot, or API for a gated community or internal source, locate and run it (passing credentials via env/files without echoing tokens) before falling back to browser flows. |
| Token-lean isolation | Bound `--limit 8..15`; delegate broad sweeps (`>12K` tokens) to a read-only subagent returning 3–5 lines: current SOTA, bottleneck, proposed approach, and primary citations. |
| Verify primary artifacts | Inspect primary commits, PR diffs, `config.json`/`quantization_config.json`, tensor shapes, VRAM vs CPU-RAM splits, side-model bitrates, and arXiv HTML tables before citing claims. |
| Local archive first | Use `lilskil knitter --local` before hitting live Nitter mirrors when checking recent X topic history. |

## CLI Reference (`lilskil` / `scripts/lilskil.sh`)

```bash
# Concurrent deduplicated multi-source pulse (HN, GitHub, HF, Reddit/Arctic Shift, Lobsters, arXiv, OpenAlex, RSS)
lilskil pulse --query "<terms>" [--sources auto|all|hn,github,hf,reddit,lobsters,arxiv,openalex,rss] \
  [--subreddits "<csv>"] [--repo owner/repo] [--rss "<urls>"] [--days 14] [--limit 15] [--format md|json]

# Inspect primary artifacts directly
lilskil pulse inspect gh-prs owner/repo
lilskil pulse inspect arxiv <arxiv-id>
lilskil pulse inspect cites "<paper-title-or-doi>"
lilskil pulse inspect hf <model-or-dataset-id>
lilskil pulse inspect reddit <post-url-or-id>
lilskil pulse inspect rss <feed-url>

# Polite Nitter RSS reader with boolean filtering & local JSONL archive
lilskil knitter -u <handle> -n 15 [--new] [--local] [--images <dir>] [--probe] [--format text|json] ["<boolean query>"]
```

## Deep References (Load on Demand)

- [Domain Playbooks](references/domain-playbooks.md): targeted queries and verification checklists for ML/quantization, systems, web/UI, and security.
- [Knitter CLI & Archive](references/knitter-cli-and-sqlite.md): instance probing, boolean query grammar, and local archive workflows.