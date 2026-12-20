---
name: ui
description: Universal frontend design, perceptual OKLCH/APCA color token synthesis, and deterministic anti-slop UI verification across desktop and mobile viewports. Use when designing, building, restyling, or auditing any web UI or component.
license: MIT
metadata:
  author: Honkware
  version: "4.0.0"
---
# Anti-Slop UI Engineering

Eliminate generic AI-template aesthetics, low-contrast tokens, layout breakage, and CSP/accessibility defects across any web framework or vanilla HTML/CSS/JS app.

## Mandatory Pre-Edit Contract

1. **Lock `Surface Intent x Aesthetic Register`** ([Genre & Aesthetic Matrix](references/genre-and-aesthetic-matrix.md)) plus any repo `DESIGN.md` before editing markup or CSS:
   - *Surface Intent:* `Operate` | `Read` | `Persuade` | `Transact` | `Create` | `Converse`
   - *Aesthetic Register:* `technical` | `editorial` | `warm` | `swiss` | `atmospheric` | `daylight`
2. **Synthesize or audit perceptual tokens** ([Color, Typography & Motion](references/color-typography-motion.md)): generate gamut-safe OKLCH + APCA/WCAG tokens with `lilskil palette`.
3. **Enforce platform & a11y primitives** ([Platform Primitives](references/platform-primitives-and-genui.md)): `[hidden] { display: none !important; }`, frequency-gated motion (`0ms` on high-frequency actions, no `transition: all`), `>= 44x44px` coarse-pointer targets, `>= 16px` mobile inputs, strict CSP hygiene, and native `<dialog>` / `popover`.
4. **Pass the deterministic UI gate** ([Anti-Slop Catalog](references/anti-slop-catalog.md)): run `lilskil ui-gate --path <ui_dir> --strict` (plus `--url` when verifying rendered layout across `1440,768,390,320`) and inspect rendered screenshots when captured.

## CLI Reference (`lilskil` / `scripts/lilskil.sh`)

```bash
# Synthesize OKLCH + APCA/WCAG tokens for a register
lilskil palette --register technical|editorial|warm|swiss|atmospheric|daylight \
  --mode dark|light|both [--hue 220] [--accent-hue 210] --format css|design-md|json|text

# Audit an existing CSS/HTML token file for contrast compliance
lilskil palette --audit styles.css --strict [--format text|json]

# Run static + optional headless Chromium anti-slop UI gate
lilskil ui-gate --path <ui_dir> [--url http://localhost:3000] \
  [--widths 1440,768,390,320] [--design-md DESIGN.md] [--csp-strict] \
  [--static-only] [--format text|json|sarif] --strict
```

## Deep References (Load on Demand)

- [Anti-Slop Catalog](references/anti-slop-catalog.md): layout, contrast, copy, and visual-tell failure modes.
- [Color, Typography & Motion](references/color-typography-motion.md): OKLCH, APCA Lc, type scales, frequency-gated motion.
- [Genre & Aesthetic Matrix](references/genre-and-aesthetic-matrix.md): `Surface Intent x Aesthetic Register` contracts.
- [Platform Primitives & GenUI](references/platform-primitives-and-genui.md): `<dialog>`, `popover`, CSP, responsive touch targets.