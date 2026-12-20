---
name: craft
description: Write idiomatic, high-craft code, documentation, READMEs, and clean git histories with zero AI prose/AST/git tells. Use when writing or refactoring code, authoring READMEs or specs, reviewing PRs, or committing and releasing changes.
license: MIT
metadata:
  author: Honkware
  version: "4.0.0"
---
# Human Writer & Committer

Produce clean, proportional systems code, peer-calibrated documentation, and forensically clean git histories across any language or agent harness.

## Modes of Operation

1. **Calibrate Once:** Run `lilskil calibrate --repo .` (or `lilskil orient --repo .`) to pin manifest versions, identifier casing, comment density, and commit voice.
2. **Design (Zero-Turn `<thought>` Prior-Breaking Tournament):** Before implementing non-trivial subsystems, reject the naive Candidate 0 layout internally, compare 2–3 higher-ceiling designs on proportionality, invariants, and mechanical sympathy ([SOTA Synthesis](references/sota-synthesis.md), [Language Idioms](references/language-idioms.md)), and keep `<= 30` LOC cold glue inline and spartan. Never write `/tmp/sota_gate_*.txt` files.
3. **Reference-Oracle Parity Tests:** Pair concurrent, binary, algorithmic, or parser code with compact `oracle_*` / `naive_*` parity tests plus adversarial edge vectors.
4. **README & Release Craft** ([Style & Tells](references/style-and-tells.md)): Calibrate `README.md` to 2–3 peer OSS repos: state clearly whether the tool replaces or wraps X, strip internal verification jargon (`parity`, `golden`, `reference-oracle`) and unasked single-machine benchmark dumps, and ship static release binaries (`--version`, `release.yml`, `SHA256SUMS.txt`) for cross-ecosystem CLIs.
5. **Clean History & Release Preflight** ([History Pipeline](references/history-pipeline.md)): Before version bumps, tags, or pushes, run `git fetch origin --tags` and verify `HEAD..origin/main` + live registries. Enforce `C1–C6` causality (including `C6` dependency timestamp causality via `--after-repo`). Re-prune reflogs/gc after force-pushes.
6. **1-Turn Pre-Flight Gate:** Pass `lilskil audit --repo . --strict` (`--since auto` on incremental brownfield commits, `--skip-git` before initial commit, `--strict-craft` on greenfield builds): or `lilskil check --repo . --strict` for combined audit + manifest validation.

## CLI Reference (`lilskil` / `scripts/lilskil.sh`)

```bash
# 1. Calibrate repo voice, manifests, and coding idioms
lilskil calibrate --repo . [--commits 30] [--max-files 200] [--format text|json]

# 2. Generate Hawkes + circadian commit schedules (Backfill Mode)
lilskil schedule --start "2026-10-12" --end "2026-12-04" \
  --count 32 --tz "UTC" --profile indie [--amend-rate 0.08] [--after-repo ../dep]

# 3. Run parallel git, prose, secret, and scoped AST code-craft audit
lilskil audit --repo . [--strict] [--strict-craft] [--base "<REV>"] \
  [--since "<REV|auto>"] [--skip-git] [--all-files] [--format text|json|sarif]
```

`lilskil audit` enforces git forensics (AI trailers, `committer < author`, `:00`-second clustering, uniform intervals, reflog/unreachable residue, `DEP_TIMESTAMP_PARADOX` across all 3 Go pseudo-version forms, `REMOTE_REF_DIVERGENCE`; `--since <REV|auto>` scopes to incremental commits and whitelists `noreply@github.com`), prose/secret tells (`EM_DASH`, `SMART_QUOTES_IN_CODE`, `AI_WATCHWORD`, `BOLD_BULLET_WALL`, `EMOJI_LEAK`, secrets), and scoped polyglot craft tells (`SWALLOWED_EXCEPTION` with balanced `#[cfg(test)]` & `impl Drop` skipping, advisory `libc::*` syscalls, `ignore:`/`best-effort:` comments on current or preceding line; `SINGLE_IMPL_ABSTRACTION`; `FRAGMENTED_TINY_HELPERS`).

## Deep References (Load on Demand)

- [SOTA Synthesis](references/sota-synthesis.md): prior-breaking tournament patterns, DDL/registry checks, remote SSH/CI hygiene.
- [Language Idioms](references/language-idioms.md): idiomatic Rust, Go, Python, TypeScript, and C/C++ craft.
- [Style & Tells](references/style-and-tells.md): prose/README/model-card calibration and anti-slop tells.
- [History Pipeline](references/history-pipeline.md): `C1–C6` invariants, Hawkes scheduling, clean plumbing emission.