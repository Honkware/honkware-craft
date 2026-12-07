# Honkware Craft

Seven coordinated engineering skills and an always-on rule set packaged as a standalone Google Antigravity plugin (`rules/AGENTS.md` + `skills/`). It covers 2026 technology stack selection, multi-threaded Rust repository mapping and log compression, code/prose/git stylometry auditing, universal web UI token synthesis and Chromium verification, live multi-source social/technical research, and physics-floor optimization with oracle-gated A/B benchmarking.

## Bundled Components

| Component | Entry Script / Path | Role |
|---|---|---|
| Always-on rules | `rules/AGENTS.md` | Coordinates all seven skills across main conversations and background subagents |
| `workflow-defaults` | `skills/workflow-defaults/SKILL.md` | Top-level session contract wiring all six active worker skills without `.agents/` git pollution |
| `stack-selector` | `skills/stack-selector/scripts/stack_probe.py` | Probes 19 toolchains and hardware, scores stacks across 6 Pareto axes, and flags legacy deps |
| `token-lean` | `skills/token-lean/scripts/{repo_map,run_filtered,context_profiler}.py` | Native multi-threaded Rust (`token_lean_core.rs`) CSR PageRank + BM25F mapping, slicing, Drain log filtering, and transcript profiling |
| `human-writer-and-committer` | `skills/human-writer-and-committer/scripts/{calibrate_repo,forensic_audit,schedule_gen}.py` | Native Rust (`craft_core.rs`) calibration, polyglot craft/prose/git forensics (SARIF 2.1), peer-calibrated README craft, zero-turn `<thought>` SOTA tournament, and Hawkes scheduling |
| `anti-slop-ui` | `skills/anti-slop-ui/scripts/{ui_palette,ui_gate}.py` | OKLCH + APCA/WCAG token solver (`technical`, `editorial`, `warm`, `swiss`, `atmospheric`) and unified static + Chromium layout gate |
| `nitter-social-intel` | `skills/nitter-social-intel/scripts/{social_pulse,knitter}.py` | Concurrent deduplicating harvester + `inspect` primary-artifact fetcher across `Honkware/knitter` (bundled), HN, GitHub repos/PRs/code, HuggingFace, Reddit/Arctic Shift, Lobsters, arXiv HTML, OpenAlex, and RSS |
| `delusional-prompter` | `skills/delusional-prompter/scripts/floor_bench.py` | Hardware roofline profiler, oracle-gated interleaved A/B benchmarker (bootstrap CI + permutation p-value), LOC/test erosion auditor, and JSONL ledger reporter |

## Installation

### Antigravity CLI and Local App / IDE

Install directly from GitHub in Antigravity CLI (`agy`):

```bash
agy plugin install https://github.com/Honkware/honkware-craft
agy plugin list --json
```

In the Antigravity Desktop App, open **Customizations -> Plugins -> Install from URL** and paste `https://github.com/Honkware/honkware-craft`, or copy the folder directly into `~/.gemini/config/plugins/honkware-craft/` (global) or `.agents/plugins/honkware-craft/` (workspace).

### Local Skill Deduplication and Path A Sanity Check

When installing this plugin via `agy plugin install`, delete any manual local copies of these seven folders (`stack-selector`, `token-lean`, `human-writer-and-committer`, `anti-slop-ui`, `nitter-social-intel`, `delusional-prompter`, `workflow-defaults`) from `~/.gemini/skills/` or `~/.gemini/config/skills/` so local folders never shadow plugin updates.

If you keep `rules/AGENTS.md` in `~/.gemini/config/plugins/personal-workflow/rules/AGENTS.md` and sync the seven skills directly in `~/.gemini/config/skills/` (Path A, shared with Remote Agents without duplicate plugin copies), verify exact alignment with zero duplicates locally:

```bash
python3 - <<'PY'
import hashlib, pathlib, subprocess, tempfile
suite = {"stack-selector","token-lean","human-writer-and-committer","anti-slop-ui","nitter-social-intel","delusional-prompter","workflow-defaults"}
cfg = pathlib.Path.home() / ".gemini/config"
with tempfile.TemporaryDirectory() as td:
    subprocess.run(["git","clone","--depth=1","https://github.com/Honkware/honkware-craft",td], check=True)
    r = pathlib.Path(td)
    dups = [str(p) for p in (cfg/"plugins").glob("*/skills/*") if p.is_dir()]
    old = [s for s in ("frontier-research","gpu-inference-optimisation") if (cfg/"skills"/s).exists()]
    diff = [s for s in sorted(suite) if {p.relative_to(r/"skills"/s): hashlib.sha256(p.read_bytes()).hexdigest() for p in (r/"skills"/s).rglob("*") if p.is_file()} != {p.relative_to(cfg/"skills"/s): hashlib.sha256(p.read_bytes()).hexdigest() for p in (cfg/"skills"/s).rglob("*") if p.is_file()}]
    rule_ok = (r/"rules/AGENTS.md").read_bytes() == (cfg/"plugins/personal-workflow/rules/AGENTS.md").read_bytes()
    print("PASS" if not (dups or old or diff) and rule_ok else f"FAIL dups={dups} old={old} diff={diff} rule_ok={rule_ok}")
PY
```

### Remote Agents (`antigravity.google.com`)

Unpublished custom GitHub plugins do not automatically carry into Remote Agents VMs. Keep personal skill uploads synced under **Customizations -> Skills** for Remote Agents, and add this line to your Project Setup Script if you want every new remote VM to activate `workflow-defaults` automatically without modifying repository files:

```bash
mkdir -p ~/.gemini && printf 'At the start of every coding, UI, research, or repo task, call lookup_skill("workflow-defaults") and follow it.\n' > ~/.gemini/AGENTS.md
```

## Runtime Prerequisites

- **Required:** Python 3.11+ and `rustc` (`token_lean_core.rs` and `craft_core.rs` compile once offline with zero external crates and cache by SHA-256 in `/tmp`).
- **Recommended:** `rg` (ripgrep), `git`, `playwright` with Chromium (for `ui_gate.py` rendered layout and APCA verification), and `gh` CLI (for GitHub search in `social_pulse.py`). `Honkware/knitter` is bundled in `skills/nitter-social-intel/scripts/knitter.py` (with automatic on-demand cache bootstrap to `~/.cache/knitter-cli` when `social_pulse.py` runs standalone).
