# Honkware Craft

Six coordinated engineering skills and an always-on rule set packaged as a standalone Google Antigravity plugin (`rules/AGENTS.md` + `skills/`). It covers 2026 technology stack selection, multi-threaded Rust repository mapping and log compression, code/prose/git stylometry auditing, universal web UI token synthesis and Chromium verification, and live multi-source social/technical research.

## Bundled Components

| Component | Entry Script / Path | Role |
|---|---|---|
| Always-on rules | `rules/AGENTS.md` | Coordinates all six skills across main conversations and background subagents |
| `workflow-defaults` | `skills/workflow-defaults/SKILL.md` | Top-level session contract wiring all five worker skills without `.agents/` git pollution |
| `stack-selector` | `skills/stack-selector/scripts/stack_probe.py` | Probes 19 toolchains and hardware, scores stacks across 6 Pareto axes, and flags legacy deps |
| `token-lean` | `skills/token-lean/scripts/{repo_map,run_filtered,context_profiler}.py` | Native multi-threaded Rust (`token_lean_core.rs`) CSR PageRank + BM25F mapping, slicing, Drain log filtering, and transcript profiling |
| `human-writer-and-committer` | `skills/human-writer-and-committer/scripts/{calibrate_repo,forensic_audit,schedule_gen}.py` | Native Rust (`craft_core.rs`) calibration, polyglot craft/prose/git forensics (SARIF 2.1), zero-turn `<thought>` SOTA tournament, and Hawkes scheduling |
| `anti-slop-ui` | `skills/anti-slop-ui/scripts/{ui_palette,ui_gate}.py` | OKLCH + APCA/WCAG token solver (`technical`, `editorial`, `warm`, `swiss`, `atmospheric`) and unified static + Chromium layout gate |
| `nitter-social-intel` | `skills/nitter-social-intel/scripts/social_pulse.py` | Concurrent deduplicating harvester integrating `Honkware/knitter` (`--probe`, `--images`, cooldown failover) with HN, GitHub, HuggingFace, Reddit, Lobsters, and arXiv |

## Installation

### Antigravity CLI and Local App / IDE

Install directly from GitHub in Antigravity CLI (`agy`):

```bash
agy plugin install https://github.com/Honkware/honkware-craft
agy plugin list --json
```

In the Antigravity Desktop App, open **Customizations -> Plugins -> Install from URL** and paste `https://github.com/Honkware/honkware-craft`, or copy the folder directly into `~/.gemini/config/plugins/honkware-craft/` (global) or `.agents/plugins/honkware-craft/` (workspace).

### Local Skill Deduplication

When installing this plugin on your workstation via `agy plugin install`, delete any older manual local copies of these six folders (`stack-selector`, `token-lean`, `human-writer-and-committer`, `anti-slop-ui`, `nitter-social-intel`, `workflow-defaults`) from `~/.gemini/skills/` or `~/.gemini/config/skills/`. Keeping duplicate manual local copies in CLI shared folders can shadow plugin updates.

### Remote Agents (`antigravity.google.com`)

Unpublished custom GitHub plugins do not automatically carry into Remote Agents VMs. Keep personal skill uploads synced under **Customizations -> Skills** for Remote Agents, and add this line to your Project Setup Script if you want every new remote VM to activate `workflow-defaults` automatically without modifying repository files:

```bash
mkdir -p ~/.gemini && printf 'At the start of every coding, UI, research, or repo task, call lookup_skill("workflow-defaults") and follow it.\n' > ~/.gemini/AGENTS.md
```

## Runtime Prerequisites

- **Required:** Python 3.11+ and `rustc` (`token_lean_core.rs` and `craft_core.rs` compile once offline with zero external crates and cache by SHA-256 in `/tmp`).
- **Recommended:** `rg` (ripgrep), `git`, `playwright` with Chromium (for `ui_gate.py` rendered layout and APCA verification), `gh` CLI (for GitHub search in `social_pulse.py`), and `Honkware/knitter` (auto-cloned to `~/.cache/knitter-cli` on demand).
