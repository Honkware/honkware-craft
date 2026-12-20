# Domain Search and Triangulation Playbooks

Ready-to-run `scripts/social_pulse.py` and `knitter` recipes across six technical domains. Run broad sweeps through a subagent or bounded script output so raw feed dumps stay out of the main context.

## 1. UI/UX Design Craft and Visual Inspiration (`anti-slop-ui` Pair)

Pull real interface screenshots and engineering write-ups rather than relying on stale visual priors.

```bash
# Multi-source UI engineering and design craft sweep + screenshot capture
python3 scripts/social_pulse.py \
  --query '(design system OR oklch OR "typography" OR "webui")' \
  --sources knitter,hn,github,lobsters \
  --pull-images /tmp/ui_refs \
  --days 21 --limit 10

# Targeted builder timelines on X with image pulling
python3 ~/.cache/knitter-cli/knitter.py \
  -u rauno -u emilkowalski_ -u shadcn -u pacocoursey \
  -n 10 --images /tmp/ui_refs --json
```

Verification workflow:
1. Open downloaded PNG/WebP artifacts in `/tmp/ui_refs` with `view_file` to inspect actual pixel hierarchy, border treatments, whitespace ratios, and tabular numeric alignment.
2. Reject template clichés (gradient text, glowing blobs, card-itis, static drop-shadows) before extracting layout skeletons or OKLCH surface polarity.
3. Feed inspected concrete mechanics into `anti-slop-ui` (`shape` and `ui_palette.py`) and clean `/tmp/ui_refs` once done.

## 2. AI, Local LLMs, Quantization, and Inference

Combine live X benchmarks, HuggingFace trending models/daily papers, `llamaperf.com` community runs, unmerged upstream PRs, HN, and arXiv.

```bash
python3 scripts/social_pulse.py \
  --query '(NVFP4 OR MXFP8 OR EXL3 OR "llama.cpp" OR vLLM OR "tok/s")' \
  --sources knitter,hn,github,github_prs,hf,arxiv,reddit \
  --repo vllm-project/vllm,sgl-project/sglang,ggml-org/llama.cpp \
  --subreddits LocalLLaMA,MachineLearning \
  --pull-images /tmp/llm_plots \
  --days 14 --limit 12
```

For targeted Layer 2 inspection into unmerged PRs, paper ablations, forward citations, and model discussions:

```bash
python3 scripts/social_pulse.py inspect gh-prs "speculative" --repo vllm-project/vllm,sgl-project/sglang -n 10
python3 scripts/social_pulse.py inspect arxiv 2501.01234 --grep "ablation|table|tok/s" -n 8
python3 scripts/social_pulse.py inspect cites --cited-by "Gated Delta Networks" -n 10
python3 scripts/social_pulse.py inspect hf "<owner>/<repo>" --discussions -n 10
python3 scripts/social_pulse.py inspect reddit <post_id> -n 15
python3 ~/.cache/knitter-cli/knitter.py -n 15 \
  '(tok/s OR "tokens/s" OR llamaperf) AND (NVFP4 OR GGUF OR EXL3 OR MTP OR DSpark OR 5090 OR "PRO 6000")'
```

Distillation checklist:
- Separate single-stream `M=1` decode from batched `B=8`/`B=64`, speculative decoding (`MTP`, `DFlash`, `DSpark`), and prefill `pp` throughput.
- Record exact model weights (native `NVFP4`/`MXFP8` vs post-training requant), context length (`32K`/`131K`), prompt workload, GPU model, and VRAM footprint.
- Verify HuggingFace model IDs, `config.json` / `quantization_config.json`, actual tensor shapes, VRAM vs CPU-RAM splits (e.g., offloaded n-gram tables or experts), side-model/drafter bitrates (`MTP`, `DFlash`, vision towers), PR diffs, and arXiv HTML tables directly before citing benchmark or speed claims.

## 3. Systems, Rust, Go, Zig, and Compilers

Prioritize HN, Lobsters (`rust`, `compilers`, `linux`, `c`, `databases`), GitHub repos and open PRs, project release feeds, and arXiv `cs.PL`/`cs.OS` papers.

```bash
python3 scripts/social_pulse.py \
  --query '(allocator OR io_uring OR SIMD OR "lock-free" OR Cranelift OR LLVM)' \
  --sources knitter,hn,github,github_prs,lobsters,arxiv \
  --repo rust-lang/rust,bytecodealliance/wasmtime \
  --days 21 --limit 12

# Drill into open PR design discussions or project release feeds
python3 scripts/social_pulse.py inspect gh-prs --pr rust-lang/rust#<num>
python3 scripts/social_pulse.py inspect rss "https://blog.rust-lang.org/feed.xml" --query "allocator" -n 8
```

What to extract:
- Confirm reproducibility flags (`cargo bench`, compiler version, CPU microarchitecture, thread pinning, warm vs cold cache).
- Inspect primary repo diffs (`inspect gh-prs` / `gh repo view <owner/repo>`) or pulled flamegraph/latency-percentile plots (`--pull-images` + `view_file`) instead of relying on headline speedup ratios.

## 4. Quant Finance, Crypto, and Prediction Markets

Cross-check orderbook design, execution latency, on-chain incidents, and prediction-market pricing mechanics across X, GitHub, arXiv `q-fin`, and HN.

```bash
python3 scripts/social_pulse.py \
  --query '(Polymarket OR Kalshi OR orderbook OR "market making" OR MEV OR microsecond)' \
  --sources knitter,hn,github,arxiv,lobsters \
  --days 14 --limit 12
```

Verification discipline:
- Distinguish live production fills (net of maker/taker fees, gas, funding, and adverse selection) from zero-slippage backtests.
- Check contract addresses, exchange API changelog dates, and rate-limit or tick-size changes against primary docs before writing execution logic.

## 5. Security Advisories, CVEs, and Postmortems

Track fresh zero-days, supply-chain compromises, and kernel/TLS advisories across X, Lobsters (`security`), HN, and GitHub.

```bash
python3 scripts/social_pulse.py \
  --query '(CVE-2026 OR RCE OR advisory OR "supply chain" OR backdoor)' \
  --sources knitter,hn,github,lobsters,reddit \
  --subreddits netsec \
  --days 7 --limit 15
```

Verification discipline:
- Corroborate every social report against primary NVD/GHSA advisories, vendor release notes, or patched commit SHAs via `gh api` before flagging vulnerable versions.
- Separate confirmed reproduction PoCs and patched version floors from unverified rumor threads.

## 6. Developer Pain-Point and Launch Audits

Diagnose real user friction, migration blockers, and competing launch positioning around a tool, SDK, or release.

```bash
# Exclude hiring/job noise and draft chatter
python3 scripts/social_pulse.py \
  --query '"<product-or-framework>" (broken OR migration OR regression OR latency OR vs) -hiring -jobs' \
  --sources knitter,hn,github,reddit,lobsters \
  --subreddits experienceddevs,webdev \
  --days 30 --limit 15

# Follow up on GitHub issues for specific friction clusters
gh search issues "<product> broken OR regression" --sort comments --limit 10 --json repository,title,commentsCount,updatedAt,url
```

Synthesis format: cluster recurring failure modes by `[HN+GH+X]` corroboration count, separate reproducible bug reports from aesthetic preferences, and link each issue back to primary commit or issue URLs.
