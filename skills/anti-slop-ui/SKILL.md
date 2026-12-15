---
name: anti-slop-ui
description: Universal web UI/UX design, frontend engineering, OKLCH + WCAG/APCA token synthesis, and unified structural + headless Chromium verification across marketing, editorial, e-commerce, SaaS, creative studios, GenUI apps, and dense operational consoles.
---
# Universal Anti-Slop UI Engineering

Design, build, restyle, and verify web interfaces that look and behave like intentional human product craft rather than distributional LLM averages. High-craft UI comes from domain-calibrated `Surface Intent x Aesthetic Register` selection, perceptual OKLCH surface math, native platform primitives, interaction-frequency motion budgets, and closed-loop verification against rendered pixels.

Before editing an existing frontend, read the project `DESIGN.md` (if present), CSS token layer, layout shell, and 2-3 representative routes so changes fit the live system rather than pasting generic defaults. Before designing or restyling any surface, run **Reference-Site Calibration** ("rip" discipline): inspect 2-3 high-craft real products in the target genre for typography scale, spacing rhythm, corner-radius restraint, button/badge restraint, and motion cadence instead of averaging generic templates.

## Precedence

1. **Explicit user instructions and repo `DESIGN.md` contracts come first.**
2. **Hard anti-slop, contrast, geometry, and verification invariants come second.**
3. **Existing stack, routing, and CSP boundaries come third.**
4. **Calibrated `Surface Intent x Aesthetic Register` defaults apply elsewhere.**

## 1. Orthogonal 2-Axis Calibration (`Surface Intent` x `Aesthetic Register`)

Classify every task along **two independent axes** before picking colors, fonts, or layout chrome. Separating *what the user is doing* (Intent) from *how the brand speaks* (Register) prevents pasting dark-obsidian terminal chrome onto a bakery storefront and prevents pasting warm cream-terracotta serifs onto a packet debugger.

### Axis A: 6 Universal Surface Intents

| Surface Intent | Typical Products | Layout Skeleton & Above-the-Fold Anchor | Motion & Density Posture |
|---|---|---|---|
| **Operate** | B2B/consumer SaaS workspaces, admin, devtools, observability, trading/ops | Inverted-L or centered `1040-1280px` workspace, `1px` hairlines, direct filter/table controls, single KPI anchor | Compact (`28-34px` desktop controls), `tabular-nums`, `0ms` on `100+/day` actions, zero hero ornament |
| **Read** | Docs, technical blogs, research essays, changelogs, legal/spec hubs | Quiet TOC rail + `60-70ch` prose column + optional on-page outline, generous vertical rhythm | High ink contrast (`|Lc| >= 85`), fluid type, zero competing cards or sticky CTA banners |
| **Persuade** | Product launches, marketing sites, brand campaigns, agency/design portfolios | Asymmetric or editorial hero with live interactive product proof or real artifact capture above the fold | Deliberate entrance choreography (`180-280ms` / scroll-driven), strong focal hierarchy, one primary CTA |
| **Transact** | Storefronts, marketplaces, pricing/checkout, booking, configurators | Aspect-locked media gallery + sticky variant/price buy box, transparent shipping/tax breakdown, guest-first checkout | Instant variant/cart state updates, `:user-invalid` inline recovery, crisp `>= 3:1` input borders |
| **Create** | Vector/photo canvases, DAW/video timelines, 3D/CAD studios, node graphs | `100dvh` viewport-filling primary stage (`overflow: hidden`) flanked by collapsible `1px` tool/inspector rails | Direct pointer/gesture manipulation, `0ms` tool switches, floating anchored popovers |
| **Converse** | AI chat, streaming GenUI workspaces, multiplayer review threads, copilots | Grounded composer (`field-sizing: content`) + `65ch` thread column + split artifact/preview pane | Streaming skeleton stability (zero layout jump), strict read-only GenUI vs deterministic action boundary |

### Axis B: 6 Aesthetic Registers (Light & Dark Polarities)

| Register | Surface & Chroma Signature | Typography & Shape | Canonical `Intent x Register` Fits |
|---|---|---|---|
| **Precision Technical** | Cool/neutral slate (`C <= 0.008`), crisp `1px` seams, single high-signal accent | Neo-grotesque sans + `tabular-nums` + mono IDs; `4-6px` radii | `Operate` devtools/consoles, `Read` API docs, `Persuade` infra launches |
| **Editorial & Literary** | Warm paper (`L ~ 0.98, C ~ 0.010`) or deep ink (`L ~ 0.16`), high contrast | High-contrast serif display + clean serif/humanist body; `0-4px` radii | `Read` essays/monographs, `Persuade` research labs, `Transact` book/luxury goods |
| **Warm Craft Consumer** | Sunlit stone/oat or warm espresso (`C ~ 0.012-0.016`), tactile subtle tints | Humanist sans or rounded geometric + approachable scale; `8-12px` radii | `Transact` storefronts/food/hospitality, `Operate` consumer planners, `Converse` companions |
| **Swiss / Structural Grid** | Near-achromatic (`C <= 0.003`), exposed `1px` structural grid lines, stark ink | Tightly tracked grotesque display, tabular metadata, `0-2px` sharp corners | `Persuade` architecture/design studios, `Transact` transparent B2B pricing, `Read` specs |
| **Atmospheric Studio** | Deep tonal obsidian/indigo or luminous mist (`C ~ 0.012`), subtle optical depth | Expressive geometric display + neutral UI sans; `6-10px` radii | `Create` media/3D tools, `Persuade` creative launches, `Transact` audio/hardware flagships |
| **Calm Daylight / Japanese Craft** | Airy neutral paper/stone/mist (`C ~ 0.005-0.008`), soft botanical or sky single-family accent, generous breathing room | Comfortable readable body (`15-16px`, never cramped `12px` defaults), crisp `6-10px` soft-rect radii (pills sparingly for compact filter chips/toggles), unified tonal badges, subtle intentional micro-motion | `Operate` consumer productivity/planners/personal tools, `Converse` calm companions, `Read` personal notebooks |

### Composable Steering Verbs

Apply explicit steering operators during iteration: **`shape`** (lock Intent x Register, Reference-Site Calibration, `DESIGN.md`, and ASCII wireframe before coding), **`distill`** (strip redundant wrappers, duplicate KPIs, and card-itis), **`critique`** (score rendered screenshots purely as pixels), **`polish`** (tighten alignment, spacing, focus states, and optical kerning), **`quieter`** (reduce chroma, glow, and competing badges), **`bolder`** (increase scale contrast, whitespace tension, and focal commitment), **`typeset`** (fix `clamp()` scale, measure, `text-wrap`, and `tabular-nums`), **`colorize`** (re-solve OKLCH surfaces and semantic tokens via `ui_palette.py`), **`choreograph`** (apply frequency-gated `@starting-style` or View Transitions), **`adapt`** (verify `1440 -> 768 -> 390 -> 320` reflow and coarse-pointer targets), and **`harden`** (audit empty/loading/error/offline states, `:user-invalid`, CSP, and keyboard traps).

## 2. Universal Hard Anti-Slop & Craft Invariants

| Domain | Non-Negotiable Invariant |
|---|---|
| **Zero 1st-order template slop** | Never ship purple/indigo-to-cyan neon gradients, glowing orbs, `bg-clip-text text-transparent` headlines, `border-l-4` callout stripes, decorative `4-10px` colored status dots, pill-itis (`rounded-full` / `9999px` on every button, tag, and badge), rainbow semantic badge soup, heavy dark drop-shadows, static card `backdrop-blur`, or pulsing live text. |
| **Zero 2nd-order AI monoculture** | Outside an explicit `DESIGN.md` contract, never default to unrequested cream `#F4F1EA` + `#D97757` terracotta + italic serif, `#0B0B0B` + `#39FF14` hacker green, fake `01 / 02 / 03` zero-padded badges on unordered items, `"WORD - fragment"` tracked eyebrows, single-word italic `<em>` H1 verbs, trailing `->` button arrows, symmetric 3-card icon-circle rows, or invented `99.9%` vanity metrics. |
| **Colour only for meaning** | Dense consoles default to neutral or slightly cool greys (`C <= 0.006`) with hierarchy carried by weight and size, one restrained cool accent for focus and selection, and red reserved for danger and irreversible or real-money modes. Never reach for orange or amber as a house accent or warning tint, never colour-code vendors or categories, and never render ordinary state as filled pills when plain text reads. |
| **Perceptual OKLCH + Dual Contrast** | Build 3 tonal surface tiers (`--bg`, `--surface`, `--raised`) in `oklch()` without pure `#000000` halation. Guarantee WCAG 2.1 AA (`>= 4.5:1` body, `>= 3.0:1` large text & control borders) AND APCA perceptual contrast (`|Lc| >= 75-85` body, `|Lc| >= 58` muted copy) on ancestor-composited colors, never opacity hacks (`text-fg/40`). |
| **Fluid & optical typography** | Scale headings with `clamp()` (`rem + vw/cqi`), negative display tracking (`-0.02em` to `-0.04em`), `text-wrap: balance` on headings, `55-72ch` prose measure (`text-wrap: pretty`), `tabular-nums` on dynamic numbers/prices/tables, zero literal `U+2014` em dashes or UI emojis, and strict CTA-to-toast verb continuity (`Save` -> `Saving...` -> `Saved`). |
| **Silent-normal console copy** | On `Operate` surfaces the normal condition renders nothing: no `Synced`, `Connected`, `Healthy`, `Up to date`, fresh-heartbeat ages, or notes that restate what a mode or build cannot do. Labels are short noun phrases plus figures, never sentences, bullets, mid-dot chains, parenthetical qualifiers (`(estimate)`, `(simulated)`), or `Label: value` narration; a simulated or estimated pane is marked once in its heading (`Paper portfolio`). Only abnormal states take space, as a short phrase with the number that matters (`Engine stalled 4m 19s`). A control with nothing to act on in the current mode is hidden, not disabled. |
| **Interaction-frequency motion** | `100+/day` actions (tabs, command palette, keyboard stepping, tool switches) run at **`0ms`**. Moderate hover/disclosure states run at **`120-160ms`** (`transform`/`opacity`/color only, never `transition: all` or layout properties). Rare `<dialog>`/drawer/page transitions run at **`180-280ms`** (`--ease-out: cubic-bezier(0.23, 1, 0.32, 1)`, `@starting-style` from `scale(0.96)`, never `scale(0)` or `ease-in`), honoring `prefers-reduced-motion`. |
| **Platform, containment & CSP** | Lock `[hidden] { display: none !important; }` in `@layer reset` and guard `<dialog>:not([open]) { display: none; }`. Use `<dialog>.showModal()` + `popover="auto"`, `min-width: 0` on flex/grid wrappers, explicit `width`/`height` or `aspect-ratio` on `<img>`, `>= 44x44px` coarse-pointer targets, `>= 16px` mobile inputs (preventing iOS zoom), visible `:focus-visible` rings, zero `position: absolute` coordinate hacks, and zero inline `style=` attributes under `style-src 'self'` CSP. |

### Product Flow & State Honesty

1. **Centered, grid-spanning embedded empty states:** Inside multi-column CSS grids, empty states must span `grid-column: 1 / -1`, sit centered, and embed directly into `--bg` without cramming into column 1 or wrapping in a heavy bordered card box.
2. **Viewport-clamped, auto-closing popovers:** Every `popover="auto"` or floating filter/action menu must enforce `max-height: calc(100dvh - 5.5rem); overflow-y: auto; overscroll-behavior: contain` so primary actions never clip off the bottom of the screen, and auto-close once a primary action succeeds.
3. **Zero nanny `"Step 1:"` banners & zero redundant controls:** Guide workflow through layout hierarchy and quiet inline cues instead of loud top `"Step 1 / Step 2"` tutorial strips; collapse overlapping controls for the same dimension into one unified multi-select control.
4. **Preset chips + custom escape hatch + removable active filter pills:** Replace blank text-input walls in setup/filtering with curated clickable presets + search + custom input, and surface active filters as a compact row of 1-click removable (`x`) pills that stays `[hidden]` when zero filters are active.
5. **Honest integration/auth state & zero internal data leaks:** Replace `"Connect <Provider>"` immediately with a persistent connected indicator + account identity + `"Disconnect"`/`"Sync"` once authenticated, allow re-running setup anytime from Settings/Profile, and filter internal/binary keys (`*_base64`, `setting_*`, raw document stream bytes) out of user-facing profile/settings tables.

## 3. Workflow, Deep References, & Unified Verification Gate

Load targeted references before building or restyling:
1. **Blueprints across all 6 Intents, 6 Registers, Reference-Site Calibration, checkout trust, & `DESIGN.md`** - read `references/genre-and-aesthetic-matrix.md`.
2. **Complete 1st/2nd-order visual, copy, product-flow, layout, & VLM code-degradation tells** - read `references/anti-slop-catalog.md`.
3. **OKLCH gamut math, APCA + WCAG pairing, fluid `clamp()` type, & motion curves** - read `references/color-typography-motion.md`.
4. **Interop 2026 HTML/CSS primitives, React 19/Base UI/Tailwind v4 `@theme`, & GenUI safety** - read `references/platform-primitives-and-genui.md`.

### Pre-Flight Synthesis & Single-Command Finish Gate

```bash
# 1. Synthesize or audit gamut-safe OKLCH + WCAG/APCA tokens (light, dark, or both)
python3 "<SKILL_DIR>/scripts/ui_palette.py" generate --hue 250 --register technical --mode both --format css
python3 "<SKILL_DIR>/scripts/ui_palette.py" audit "<CSS_OR_HTML_FILE>" --strict

# 2. Unified structural + headless Chromium gate (auto-serves static dirs with index.html; emits text/json/sarif)
python3 "<SKILL_DIR>/scripts/ui_gate.py" --path "<UI_DIR_OR_FILE>" [--url "<LIVE_SERVER_URL>"] \
  --widths 1440,768,390,320 --screenshots-dir "<OUT_DIR>" --strict
```

`scripts/ui_slop_audit.py` and `scripts/ui_render_gate.py` ship as backwards-compatible CLI wrappers delegating into `ui_gate.py`. Always execute the **Decoupled Visual Critic -> Code Critic loop**: inspect the saved `1440/768/390/320` PNG captures strictly as rendered images for hierarchy, alignment, clipping, or chart defects, fix root CSS/DOM flow, and re-run `ui_gate.py --strict` until exit `0` with `0` warnings.