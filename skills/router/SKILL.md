---
name: router
description: Top-level routing, precedence, and multi-agent coordination contract for lilskil. Load once per session to synchronize lean, stack, craft, ui, recon, and bench across any coding agent harness without duplicating skill rules.
license: MIT
metadata:
  author: Honkware
  version: "4.0.0"
---
# Global Workflow Defaults

`router` is the **routing and coordination layer** for lilskil. Each worker skill's `SKILL.md` is the sole owner of its detailed rules and CLI flags; load this skill once per session (skip re-reading after compaction if already summarized in context).

All tools run via the single zero-dependency `lilskil` Go CLI (`lilskil --help`, or `scripts/lilskil.sh <cmd>` inside any standalone skill install).

## 1. Activation & Routing Matrix

| Task Trigger | Activate Skill | Primary `lilskil` Command(s) |
|---|---|---|
| Every session (exploration, edits, tests, CI, long runs) | `lean` | `lilskil map`, `lilskil filter`, `lilskil profile` |
| Greenfield build, new subsystem, or dependency choice | `stack` | `lilskil probe --repo . [--recommend ... --audit-deps ...]` |
| Writing/refactoring code, docs, README, commits, PR review | `craft` | `lilskil calibrate`, `lilskil audit --strict`, `lilskil schedule` |
| Web UI/UX design, styling, tokens, or layout review | `ui` | `lilskil palette`, `lilskil ui-gate --strict` |
| Non-trivial architecture, fast-moving SDK, or visual recon | `recon` | `lilskil pulse`, `lilskil knitter` |
| Open-ended speed, latency, memory, LOC, or algorithm optimization | `bench` | `lilskil bench roofline|bench|loc|report` |

## 2. Cross-Skill Handoff Pipeline

1. **Orient (`lean`)** -> Map unfamiliar repos (`>15` files) and slice large files before editing.
2. **Scout & Lock (`recon` -> `stack`)** -> Gather primary-source ground truth when needed, then probe toolchains and lock the stack contract before coding.
3. **Design & Build (`craft` + `ui`)** -> Calibrate repo voice, run the zero-turn `<thought>` Prior-Breaking Tournament, pair non-trivial code with reference-oracle tests, and lock UI tokens before touching markup/CSS.
4. **Optimize (`bench`)** -> When measurable objectives and an oracle exist, compute hardware rooflines and verify improvements with interleaved A/B benchmarks and `--strict-no-test-drop`.
5. **Verify & Ship (`craft` + `lean`)** -> Run release preflight (`git fetch origin --tags`), wrap full suites in `lilskil filter`, and pass `lilskil audit --repo . --strict` (`--since auto` on brownfield commits) + `lilskil ui-gate --strict` (for UI).

## 3. Multi-Agent, Rollout & Repo Hygiene

1. Every subagent or parallel worker brief MUST propagate the relevant active skill contracts (`lean` + task-specific skills) and copy non-negotiable safety/durability/oracle guardrails verbatim.
2. Partition parallel workers into strictly disjoint file or subsystem scopes: cap active concurrent write workers at `3-4` (up to `4-6` read-only specialists only when scopes are strictly orthogonal), pin worker models upfront, require compact handoff digests (`<=5` lines or `finding | file:line | evidence | severity | fix | non-goal`), park via reactive wakeup rather than polling status, and stop/kill idle workers immediately on user finish cues.
3. Before falling back to interactive browser logins or rebuilding utilities from scratch, check standard local directories for existing authorized user CLIs, bots, or scripts (bounded search, never echoing credentials).
4. Serialize GPU or hardware-contending test suites (CUDA/Metal) with `--test-threads=1`, and live-probe external URLs/model IDs and CLI flags before handing off remote or benchmark scripts.
5. For long-running remote GPU or large-artifact pipelines: persist completed per-item outputs in a resumable workdir, delete downloaded source blobs immediately after transformation to avoid `ENOSPC`, commit remote uploads before evicting local shards, and tear down rented cloud instances and ephemeral SSH keys on completion (`ACTIVE_INSTANCES == 0`).
6. Follow the rollout and soak contract on live services: branch and PR -> green CI (`timeout 480 gh run watch <id> --exit-status --interval 30`, falling back to `gh run list --workflow <file>` if `gh pr checks` hits GraphQL 403) -> squash-merge -> deploy -> immediate health check -> hold a real soak window before judging noisy latency, error-rate, throughput, or business metrics. Never push directly to `main` or cancel active CI/deploy runs unless asked.
7. Never commit `.agents/` or personal workflow rule files to any repository unless explicitly requested; if creating local rules, add `.agents/` to `.git/info/exclude`.