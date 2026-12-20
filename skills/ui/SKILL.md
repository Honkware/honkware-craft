---
name: ui
description: Universal frontend design, perceptual OKLCH/APCA color token synthesis, and deterministic static plus live headless Chromium CDP anti-slop UI verification across desktop and mobile viewports. Use when designing, building, restyling, or auditing any web UI or component.
license: MIT
metadata:
  author: Honkware
  version: "4.1.0"
---
# Anti-Slop UI Engineering

Eliminate generic AI-template aesthetics, low-contrast tokens, layout breakage, and CSP/accessibility defects across any web framework or vanilla HTML/CSS/JS app.

## 1. Surface Intent x Aesthetic Register

Lock one Surface Intent (`Operate`, `Read`, `Persuade`, `Transact`, `Create`, or `Converse`) and one Aesthetic Register plus any repo `DESIGN.md` before writing markup or CSS.

| Register | Palette & Surface Character | Typography & Radius | Best-Fit Surfaces |
|---|---|---|---|
| `technical` (Precision Technical) | Cool/neutral slate (`C <= 0.008`), crisp `1px` seams, single high-signal accent | Neo-grotesque sans + `tabular-nums` + mono IDs; `4-6px` radii | `Operate` devtools/consoles, `Read` API docs, `Persuade` infra launches |
| `editorial` (Editorial & Literary) | Warm paper (`L ~ 0.98, C ~ 0.010`) or deep ink (`L ~ 0.16`), high contrast | High-contrast serif display + clean serif/humanist body; `0-4px` radii | `Read` essays/monographs, `Persuade` research labs, `Transact` book/luxury goods |
| `warm` (Warm Craft Consumer) | Sunlit stone/oat or warm espresso (`C ~ 0.012-0.016`), tactile subtle tints | Humanist sans or rounded geometric + approachable scale; `8-12px` radii | `Transact` storefronts/food/hospitality, `Operate` consumer planners, `Converse` companions |
| `swiss` (Swiss / Structural Grid) | Near-achromatic (`C <= 0.003`), exposed `1px` structural grid lines, stark ink | Tightly tracked grotesque display, tabular metadata, `0-2px` sharp corners | `Persuade` architecture/design studios, `Transact` transparent B2B pricing, `Read` specs |
| `atmospheric` (Atmospheric Studio) | Deep tonal obsidian/indigo or luminous mist (`C ~ 0.012`), subtle optical depth | Expressive geometric display + neutral UI sans; `6-10px` radii | `Create` media/3D tools, `Persuade` creative launches, `Transact` audio/hardware flagships |
| `daylight` (Calm Daylight / Japanese Craft) | Airy neutral paper/stone/mist (`C ~ 0.005-0.008`), soft botanical or sky single-family accent, generous breathing room | Comfortable readable body (`15-16px`, never cramped `12px` defaults), crisp `6-10px` soft-rect radii (pills sparingly for compact filter chips/toggles), unified tonal badges | `Operate` consumer productivity/planners/personal tools, `Converse` calm companions, `Read` personal notebooks |

Apply explicit composable steering operators during iteration: `shape` (lock Intent x Register, `DESIGN.md`, and wireframe before coding), `distill` (strip redundant wrappers, duplicate KPIs, and card-itis), `critique` (score rendered screenshots purely as pixels), `polish` (tighten alignment, spacing, focus states, optical kerning), `quieter` (reduce chroma, glow, competing badges), `bolder` (increase scale contrast and focal commitment), `typeset` (fix `clamp()` scale, measure, `text-wrap`, `tabular-nums`), `colorize` (re-solve OKLCH tokens via `lilskil palette`), `choreograph` (frequency-gated `@starting-style` / View Transitions), `adapt` (verify `1440 -> 768 -> 390 -> 320` reflow and coarse targets), and `harden` (audit empty/loading/error/offline states, `:user-invalid`, CSP, keyboard traps).

## 2. Universal Hard Anti-Slop & Craft Invariants

| Domain | Non-Negotiable Invariant |
|---|---|
| Zero 1st-order template slop | Never ship purple/indigo-to-cyan neon gradients, glowing orbs, `bg-clip-text text-transparent` headlines, `border-l-4` callout stripes, decorative `4-12px` colored status dots, pill-itis (`rounded-full` / `9999px` on every button and badge), rainbow semantic badge soup, heavy dark drop-shadows, static card `backdrop-blur`, or pulsing live text (`animate-pulse`). |
| Zero 2nd/3rd-order AI monoculture | Outside an explicit `DESIGN.md` contract, never default to unrequested cream `#F4F1EA` + `#D97757` terracotta + italic serif, `#0B0B0B` + `#39FF14` hacker green, fake `01 / 02 / 03` zero-padded badges, `"WORD - fragment"` tracked eyebrows, `"01 // STATUS"` or `"// OVERVIEW"` double-slash UI headers/eyebrows, single-word italic `<em>` H1 accents, trailing `->` button arrows, 3+ `<li><strong>Label:</strong>` UI bullet walls, symmetric 3-card icon-circle rows, or invented `99.9%` vanity metrics. |
| Colour only for meaning | Dense consoles default to neutral or slightly cool greys (`C <= 0.006`) with hierarchy carried by weight and size, one restrained cool accent for focus and selection, and red reserved for danger or irreversible modes. Never use orange/amber as a house accent, never colour-code categories unnecessarily, and never render ordinary state as filled pills when plain text reads. |
| Perceptual OKLCH + Dual Contrast | Build 3 tonal surface tiers (`--bg`, `--surface`, `--raised`) in `oklch()` without pure `#000000` halation. Guarantee WCAG 2.1 AA (`>= 4.5:1` body, `>= 3.0:1` large text & control borders) AND APCA perceptual contrast (`|Lc| >= 75-85` body, `|Lc| >= 58` muted copy) on ancestor-composited colors, never opacity hacks (`text-fg/40`, `opacity: 0.35`). |
| Fluid & optical typography | Scale headings with `clamp()`, negative display tracking (`-0.02em` to `-0.04em`), `text-wrap: balance` on headings, `55-72ch` prose measure (`text-wrap: pretty`), `tabular-nums` on dynamic numbers/tables, zero literal `U+2014` em dashes or UI emojis, and strict CTA-to-toast verb continuity (`Save` -> `Saving...` -> `Saved`). |
| Silent-normal console copy | On `Operate` surfaces the normal condition renders nothing: no `Synced`, `Connected`, `Healthy`, `Up to date`, `"Welcome back, Name!"`, `"All systems operational"`, or notes restating what a mode cannot do. Labels are short noun phrases plus figures, never sentences, bullet walls, or `Label: value` narration. Only abnormal states take space with the number that matters (`Engine stalled 4m 19s`). Hide inapplicable controls instead of disabling them. |
| Interaction-frequency motion | `100+/day` actions (tabs, command palette, keyboard stepping) run at `0ms`. Moderate hover/disclosure states run at `120-160ms` (`transform`/`opacity`/color only, never `transition: all` or layout properties). Rare `<dialog>`/drawer transitions run at `180-280ms` (`cubic-bezier(0.23, 1, 0.32, 1)`, `@starting-style` from `scale(0.96)`, never `scale(0)`, `active:scale-95`, or `ease-in`), honoring `prefers-reduced-motion`. |
| Platform, containment & CSP | Lock `[hidden] { display: none !important; }` in `@layer reset` and guard `dialog:not([open]) { display: none; }`. Use `<dialog>.showModal()` + `popover="auto"`, `min-width: 0` on flex/grid wrappers, avoid `100vw` / `w-screen` horizontal overflow traps, set explicit `width`/`height` or `aspect-ratio` on `<img>`, `>= 44x44px` coarse-pointer targets, `>= 16px` mobile inputs, visible `:focus-visible` rings, custom `summary` marker resets on `<details>`, zero `position: absolute` coordinate hacks, and zero inline `style=` attributes under `style-src 'self'` CSP. |

## 3. Product Flow & State Honesty

| Flow Rule | Requirement |
|---|---|
| Grid-spanning empty states | Inside multi-column CSS grids, empty states span `grid-column: 1 / -1`, sit centered, and embed directly on `--bg` instead of cramming into column 1 or heavy card boxes. |
| Viewport-clamped popovers | Every `popover="auto"` or floating filter/action menu enforces `max-height: calc(100dvh - 5.5rem); overflow-y: auto; overscroll-behavior: contain` and auto-closes after a primary action succeeds. |
| Zero nanny banners | Guide flow through layout hierarchy and quiet inline cues rather than top `"Step 1:"` tutorial strips; collapse overlapping controls for one dimension into one unified multi-select. |
| Presets & removable filters | Replace blank text-input walls with clickable preset chips plus search and custom input; show active filters as 1-click removable pills that stay `[hidden]` when empty. |
| Honest auth & data boundaries | Replace `"Connect <Provider>"` immediately with connected state, account identity, and Disconnect/Sync once authenticated; allow re-running setup from Settings and strip internal binary keys (`*_base64`, `setting_*`) from user-facing tables. |

## 4. Synthesis, Live CDP Gate & Decoupled Visual Critic Loop

```bash
# 1. Synthesize or audit gamut-safe OKLCH + WCAG/APCA tokens (light, dark, or both)
lilskil palette --register technical|editorial|warm|swiss|atmospheric|daylight \
  --mode dark|light|both [--hue 220] [--accent-hue 210] --format css|design-md|json|text
lilskil palette --audit styles.css --strict [--format text|json]

# 2. Static + pure-Go headless Chromium CDP gate (auto-serves static dirs with index.html)
lilskil ui-gate --path <ui_dir> [--url http://localhost:3000] \
  --widths 1440,768,390,320 [--color-schemes current|dark|light|both] \
  --screenshots-dir <out_dir> [--design-md DESIGN.md] [--csp-strict] \
  [--static-only] [--format text|json|sarif] --strict
```

Always execute the Decoupled Visual Critic -> Code Critic loop: inspect the saved `render_1440.png`, `render_768.png`, `render_390.png`, and `render_320.png` captures purely as pixels for hierarchy, alignment, clipping, overlap, or chart defects, fix root CSS/DOM flow (never environment checks like `navigator.webdriver`), and re-run `lilskil ui-gate --strict` until exit `0` with `0` warnings.

## Deep References (Load on Demand)

1. [Anti-Slop Catalog](references/anti-slop-catalog.md) for layout, contrast, copy, and visual-tell failure modes.
2. [Color, Typography & Motion](references/color-typography-motion.md) for OKLCH, APCA Lc, type scales, and frequency-gated motion.
3. [Genre & Aesthetic Matrix](references/genre-and-aesthetic-matrix.md) for `Surface Intent x Aesthetic Register` contracts and checkout trust.
4. [Platform Primitives & GenUI](references/platform-primitives-and-genui.md) for `<dialog>`, `popover`, CSP, and responsive touch targets.