---
name: recon
description: Concurrent multi-source technical, social, and frontier research triangulation with primary-artifact verification. Use before non-trivial architecture, fast-moving SDK, quantization, algorithm, or visual UI scouting across HN, GitHub, HuggingFace, Reddit, Lobsters, arXiv, OpenAlex, RSS, and Nitter.
license: MIT
metadata:
  author: Honkware
  version: "4.1.0"
---
# Multi-Source Social and Frontier Technical Intel

Gather live ground truth across developer feeds, papers, unmerged PRs, and visual artifacts in one concurrent command, then verify primary sources before adopting claims.

## When to Trigger vs Skip

Trigger `recon` for fast-moving SDKs, local LLM/quantization recipes, compiler/kernel optimizations, UI reference scouting, unmerged upstream bugfixes, security advisories, or competing library trade-offs. Skip `recon` for local brownfield bugfixes, deterministic refactors, or well-settled stdlib tasks where the codebase already contains ground truth.

## Evidence-Gated SOTA Synthesis Rules

| Rule | Requirement |
|---|---|
| Zero anti-bot evasion | Never solve, click through, wait out, or bypass CAPTCHAs, proof-of-work gates, or 403/429 limits; skip blocked sources cleanly and report the block. |
| Authorized local CLIs first | When the user references an authorized local CLI, bot, or API for a gated community or internal source, locate and run it (credentials via env/files, never echoed) before falling back to browser flows. |
| Token-lean isolation | Bound `--limit 8..15`; delegate broad sweeps (`>12K` tokens) to a read-only subagent returning 3-5 lines: current SOTA, bottleneck, proposed approach, and primary citations. |
| Verify primary artifacts | Inspect primary commits, PR diffs, `config.json`/`quantization_config.json`, tensor shapes, VRAM vs CPU-RAM splits, side-model bitrates, and arXiv HTML tables before citing claims. |
| Distinguish claim vs measurement | Separate vendor/thread anecdotes from reproducible primary measurements, noting exact hardware, flags, commit SHA, and version dates. |
| Local archive first | Use `lilskil knitter --local` before hitting live Nitter mirrors when checking recent X topic history, and inspect pulled visual assets directly when relevant. |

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

Pair verified primary citations directly with `stack`, `craft`, `ui`, or `bench` before locking architecture or design contracts.

## Deep References (Load on Demand)

1. [Domain Playbooks](references/domain-playbooks.md) for targeted queries and verification checklists across ML/quantization, systems, web/UI, and security.
2. [Knitter CLI & Archive](references/knitter-cli-and-sqlite.md) for instance probing, boolean query grammar, and local archive workflows.