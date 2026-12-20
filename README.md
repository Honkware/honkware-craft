# lilskil

Seven coordinated engineering skills and a zero-dependency Go CLI (`lilskil`) built for maximum compatibility across AI coding agents (`agentskills.io`, `AGENTS.md`, Google Antigravity, Claude Code, OpenAI Codex, Cursor, GitHub Copilot, Gemini CLI, and OpenCode).

## What It Replaces

Instead of separate Python and Rust scripts requiring `rustc`, Python 3.11+, and `pip`, lilskil v4.0 ships a single `CGO_ENABLED=0` static Go binary (`lilskil`) paired with self-contained, harness-neutral `SKILL.md` folders and multi-host plugin manifests.

| Skill | `lilskil` Commands | Role |
|---|---|---|
| `router` | `orient`, `check` | Pure routing layer, precedence rules, and 1-turn compound onboarding/preflight |
| `lean` | `map`, `filter`, `profile` | 1-turn `--bundle`/`--slices`/`--diff-impact`, CSR PageRank + BM25F map, Drain + Unicode progress-bar log filter (`--stdin` hook mode), multi-harness JSONL profiler |
| `stack` | `probe` | Parallel toolchain/hardware probe, 6-axis Pareto recommender, legacy dep auditor |
| `craft` | `calibrate`, `audit`, `schedule` | Repo calibration, scoped AST + prose/secret/git forensics (SARIF 2.1, `--since`, C6 Go pseudo-versions), Hawkes scheduler (`--after-repo`) |
| `ui` | `palette`, `ui-gate` | Perceptual OKLCH + APCA/WCAG token solver (6 registers) and static + optional Chromium anti-slop gate |
| `recon` | `pulse`, `knitter` | Concurrent multi-source technical/social pulse + `inspect` primary-artifact fetcher + polite Nitter RSS reader |
| `bench` | `bench` | Native Go STREAM roofline, oracle-gated interleaved A/B benchmarker (peak RSS, bootstrap CI, permutation p-value), LOC guard, JSONL ledger report |

## Installation

### Universal Skills CLI (`npx skills` / `skills.sh`, 78+ agents)

```bash
npx skills add Honkware/lilskil
```

### GitHub CLI (`gh skill`, GitHub CLI 2.90+)

```bash
gh skill install Honkware/lilskil lean
```

### Google Antigravity (`agy`)

```bash
agy plugin install https://github.com/Honkware/lilskil
```

### Claude Code

```bash
claude plugin marketplace add Honkware/lilskil
claude plugin install lilskil@lilskil
```

### Cursor & Gemini CLI

- **Cursor:** Add `https://github.com/Honkware/lilskil` via `.cursor-plugin/marketplace.json` or install skills into `.cursor/skills/`.
- **Gemini CLI:** `gemini extensions install https://github.com/Honkware/lilskil`

### Standalone `lilskil` Binary

Download a prebuilt static binary (`linux`/`darwin`/`windows`, `amd64`/`arm64`) from GitHub Releases, or build from source with Go 1.24+:

```bash
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ~/.local/bin/lilskil ./cmd/lilskil
lilskil --version
```

Each skill also bundles `scripts/lilskil.sh`, which uses `lilskil` on `PATH`, builds locally if inside a checkout with Go, or fetches the matching static release binary automatically.

## Quick Usage

```bash
# 1-turn cold-start repo onboarding (toolchains + voice + ranked map)
lilskil orient --repo .

# 1-turn surgical context pack or PR diff blast radius
lilskil map --root . --bundle "auth token refresh" --max-tokens 2000
lilskil map --root . --diff-impact origin/main

# 1-turn unified preflight (forensic audit + manifest/skill validation)
lilskil check --repo . --strict
```

## Development & Tests

```bash
go vet ./...
go test -race -count=1 ./...
lilskil validate --repo . --strict
lilskil audit --repo . --since origin/main --strict
```

## License

MIT
