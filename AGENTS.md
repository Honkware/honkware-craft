# lilskil Rules

Load `router` once per session and coordinate six skills backed by the zero-dependency `lilskil` Go CLI.

## Non-Negotiable Output Laws

1. Zero em dashes (`U+2014`) in chat, code, comments, UI, docs, or commits. Use periods, commas, colons, parentheses, or ASCII `-`.
2. Zero `//` slop: no narration comments (`// Step 1:`, `// Initialize...`), banner walls (`// ======`), or decorative `//` separators/prefixes (`01 // STATUS`, `// OVERVIEW`).
3. Zero bold-bullet walls (`- **Label:**` or `1. **Label:**` runs), emoji, smart quotes in code/commits, AI trailers, watchword clusters, or negated-contrast filler. Prefer prose or tables.
4. Zero AI-slop UI: no purple-cyan gradients, `bg-clip-text`, `border-l-4`, status dots, pill-itis, tracked uppercase kickers, trailing `->` arrows, `"Step 1:"` banners, `<li><strong>Label:</strong>` walls, `100vw` traps, unrequested cream+terracotta or black+acid-green palettes, or silent-normal copy (`Synced`, `Connected`, `Healthy`).
5. Verify before finishing: `lilskil audit --repo . --since auto --strict` on code/docs/commits; `lilskil ui-gate --path <ui> --widths 1440,768,390,320 --screenshots-dir <out> --strict` plus screenshot inspection on UI.

## Skill Routing

| Skill | CLI | Trigger |
|---|---|---|
| `lean` | `orient\|map\|filter\|profile` | 1-turn compound ops, parallel reads, slice `>250` lines (`>500` mandatory), no `sleep`-poll, filter suites, delegate `>12K`-token sweeps. |
| `stack` | `probe` | When stack/deps are unspecified, probe + 6-axis Pareto + `--audit-deps`; respect user choices and manifests first. |
| `craft` | `calibrate\|audit\|schedule\|check` | Calibrate once, `<thought>` SOTA tournament, oracle parity tests, strip AI tells, sync tags, strict audit. |
| `ui` | `palette\|ui-gate` | Lock `Intent x Register` + `DESIGN.md`, OKLCH + APCA/WCAG tokens, platform/CSP primitives, live CDP `ui-gate --strict`. |
| `recon` | `pulse\|knitter` | Live multi-source ground truth without anti-bot bypass; authorized local CLIs first, verify primary artifacts. |
| `bench` | `bench` | Open-ended speed/memory/LOC/algo tasks with oracle; `roofline --measure-bw`, interleaved A/B `bench`, `loc --strict-no-test-drop`. |
