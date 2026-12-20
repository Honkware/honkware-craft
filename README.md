<div align="center">

<img src="assets/logo.svg" width="72" height="72" alt="lilskil">

<h1>lilskil</h1>

<p>Seven coordinated skills and one zero-dependency Go CLI for AI coding agents.</p>

<p>
  <a href="go.mod"><img src="https://img.shields.io/badge/go-1.24%2B-00ADD8.svg" alt="Go 1.24+"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/cgo-none-brightgreen.svg" alt="CGO none"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue.svg" alt="MIT License"></a>
</p>

<p>
  <a href="#about">About</a> |
  <a href="#how-it-works">How It Works</a> |
  <a href="#skills">Skills</a> |
  <a href="#install">Install</a> |
  <a href="#usage">Usage</a> |
  <a href="#tests">Tests</a>
</p>

</div>

## About

`lilskil` pairs seven self-contained [Agent Skills](https://agentskills.io) with a single static Go CLI (`CGO_ENABLED=0`) so AI coding agents can orient on a repository, pull exact code context, filter noisy logs, audit code and UI quality, scout primary technical sources, and run statistically grounded benchmarks through fast local commands instead of long prompt chains.

- Built as one zero-dependency Go binary that runs offline in milliseconds on Linux, macOS, and Windows with no external runtimes or package managers required.
- Designed around single-turn compound operations (`orient`, `map --bundle`, `map --slices`, `map --diff-impact`, `check`, and `filter --stdin`) so agents burn far fewer tokens while taking the same or fewer turns.
- Works across Claude Code, OpenAI Codex, Google Antigravity, Cursor, GitHub Copilot, Gemini CLI, OpenCode, and `npx skills` via standard `SKILL.md` folders, a lean root [`AGENTS.md`](AGENTS.md), and native manifests ([`plugin.json`](plugin.json), [`.claude-plugin/`](.claude-plugin/plugin.json), [`.cursor-plugin/`](.cursor-plugin/plugin.json), and [`gemini-extension.json`](gemini-extension.json)).

## How It Works

```text
AGENTS.md (thin always-on router)
  └── router ──► orient (probe + calibrate + map in 1 turn)
                   │
     ┌─────────────┼─────────────┬─────────────┐
     ▼             ▼             ▼             ▼
   lean          stack         craft           ui
 (map/filter/  (toolchains,  (calibrate,   (OKLCH/APCA
  profile)      Pareto, deps) audit, git)   tokens & gate)
     │             │             │             │
     └─────────────┴──────┬──────┴─────────────┘
                          ▼
                   recon  &  bench
              (pulse/knitter   (roofline, A/B
               live sources)    timing, LOC)
                          │
                          ▼
                  check --strict
```

Each layer has one job. Root [`AGENTS.md`](AGENTS.md) and [`router`](skills/router/SKILL.md) stay small and only decide which skill applies and how outputs hand off between stages; every worker skill owns its own rules, on-demand `references/` guides, and a bundled `scripts/lilskil.sh` launcher so standalone skill installs work cleanly anywhere.

## Skills

| Skill | Commands | What it covers |
|---|---|---|
| [`router`](skills/router/SKILL.md) | `orient`, `check` | Top-level routing, skill precedence, multi-agent coordination, and 1-turn onboarding and preflight |
| [`lean`](skills/lean/SKILL.md) | `map`, `filter`, `profile` | PageRank + BM25F context bundles, multi-file slices, PR diff blast radius, Drain log filtering, and multi-agent JSONL transcript profiling |
| [`stack`](skills/stack/SKILL.md) | `probe` | Parallel local toolchain and hardware probing, 6-axis Pareto stack scoring, and legacy dependency auditing |
| [`craft`](skills/craft/SKILL.md) | `calibrate`, `audit`, `schedule` | Repository voice calibration, scoped AST/prose/secret/git forensics (text, JSON, SARIF 2.1), and Hawkes commit scheduling |
| [`ui`](skills/ui/SKILL.md) | `palette`, `ui-gate` | Gamut-safe OKLCH + APCA/WCAG token synthesis across 6 aesthetic registers and static plus optional Chromium UI verification |
| [`recon`](skills/recon/SKILL.md) | `pulse`, `knitter` | Concurrent multi-source search across HN, GitHub, HuggingFace, Reddit, Lobsters, arXiv, OpenAlex, and RSS, plus polite Nitter archive reading |
| [`bench`](skills/bench/SKILL.md) | `bench` | Native Go STREAM memory rooflines, oracle-gated interleaved A/B timing with peak RSS and bootstrap CIs, LOC erosion checks, and ledger reports |

## Install

### Add skills to your agent

```sh
# Universal (Claude Code, Codex, Cursor, Copilot, OpenCode, 78+ agents)
npx skills add Honkware/lilskil

# GitHub CLI (2.90+)
gh skill install Honkware/lilskil lean

# Google Antigravity
agy plugin install https://github.com/Honkware/lilskil

# Claude Code plugin marketplace
claude plugin marketplace add Honkware/lilskil
claude plugin install lilskil@lilskil

# Gemini CLI extension
gemini extensions install https://github.com/Honkware/lilskil
```

For Cursor, add this repository through [`.cursor-plugin/marketplace.json`](.cursor-plugin/marketplace.json) or copy `skills/` into `.cursor/skills/`.

### Install the `lilskil` binary

Download a prebuilt static binary from [Releases](https://github.com/Honkware/lilskil/releases/latest) (Linux, macOS, and Windows for `amd64` and `arm64`, no Go required). On Linux `x86_64`:

```sh
curl -fsSL https://github.com/Honkware/lilskil/releases/latest/download/lilskil-linux-amd64 -o lilskil && chmod +x lilskil
```

Or install from source with [Go 1.24+](https://go.dev/dl/):

```sh
go install github.com/Honkware/lilskil/cmd/lilskil@latest
```

```sh
git clone https://github.com/Honkware/lilskil
cd lilskil
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o lilskil ./cmd/lilskil
```

If `lilskil` is not yet on `PATH`, each skill's bundled `scripts/lilskil.sh` resolves an existing install, compiles locally inside a checkout with Go, or downloads the matching static release binary into `~/.cache/lilskil/bin/`.

## Usage

```sh
# 1-turn onboarding: probe local toolchains, calibrate repo voice, and map top files
lilskil orient --repo .

# Pull a ranked context bundle, batch slices, or a PR diff blast radius in 1 call
lilskil map --root . --bundle "auth token refresh" --max-tokens 2000
lilskil map --root . --slices "cmd/lilskil/main.go:runOrient,internal/craft/audit.go:L1-L40"
lilskil map --root . --diff-impact origin/main

# Compress noisy build/test logs (wrapper or stdin pipe) while preserving failures verbatim
lilskil filter -- go test ./...
cargo test 2>&1 | lilskil filter --stdin --max-lines 80

# Synthesize OKLCH + APCA/WCAG UI tokens and run static/layout UI checks
lilskil palette --register technical --mode both --format css
lilskil ui-gate --path ./web --strict

# Measure hardware memory bandwidth and run oracle-gated A/B benchmarks
lilskil bench roofline --measure-bw
lilskil bench bench --oracle-cmd "go test ./..." --baseline-cmd "./old" --cmd "./new" --runs 7

# 1-turn preflight: forensic code/git audit plus cross-agent manifest validation
lilskil check --repo . --since origin/main --strict
```

## Tests

```sh
go vet ./...
go test -race -count=1 ./...
lilskil check --repo . --since origin/main --strict
```

## License

MIT.
