# Genre Blueprints, Aesthetic Registers, & `DESIGN.md` Matrix

Every web surface solves a concrete human task inside a specific aesthetic voice. Selecting **Surface Intent** (task mechanics) independently from **Aesthetic Register** (tonal/typographic voice) breaks AI template convergence across light and dark modes.

## 1. Architecture Blueprints by Surface Intent

### 1.1 `Operate` (B2B/Consumer SaaS, Admin, DevTools, Ops & Financial Consoles)
- **Structural skeleton** - Centered `1040-1280px` shell with inline top tabs for `<= 4` primary views, or collapsible `220px` left rail + fluid `min-width: 0` workspace for `5+` domains. Avoid stacking left rail + secondary sub-rail + top breadcrumb bar + bottom status bar simultaneously.
- **Above-the-fold anchor** - One primary posture band (single canonical KPI or live system state + 2-3 bounded secondary indicators) followed directly by the primary actionable table, queue, or inspector. Never repeat the same metric in hero, topbar, and sidebar.
- **Data density & controls** - `28-34px` desktop control height (`>= 44px` under `@media (pointer: coarse)`), `1px` internal hairlines (`--line`), right-aligned `tabular-nums` numeric columns, sticky table headers on long lists, and slide-over `<dialog>` inspector drawers (`width: min(560px, 100vw)`).
- **Empty, loading & error states** - Skeleton geometry matching exact row heights (zero layout shift), calm inline status banners (`role="alert"`) with explicit `Retry` / `Dismiss` actions, and baseline chart lines labeled `Session baseline` when `< 2` samples exist.

### 1.2 `Read` (Documentation, Technical Blogs, Research Monographs, Changelogs)
- **Structural skeleton** - 2-column (`240px` nav rail + `65ch` prose main) or 3-column (`220px` tree + `65ch` article + `180px` sticky `On this page` TOC at `>= 1280px`, collapsing cleanly to a top disclosure below `1024px`).
- **Above-the-fold anchor** - Direct category breadcrumb, high-contrast H1 (`text-wrap: balance`), publication/version metadata line, and opening lead paragraph visible immediately without full-bleed stock banner art pushing prose below the fold.
- **Code & callout discipline** - Code blocks use `--surface` background + `1px solid var(--line)` + copy button (`Copied` state reset after `1.5s`). Callouts use subtle `8-12%` semantic surface tint + `1px` full border + inline 16px SVG icon (never `border-l-4` stripes).

### 1.3 `Persuade` (Product Launches, Marketing Pages, Brand & Design Portfolios)
- **Structural skeleton** - Deliberate pacing alternating focal bands: asymmetric split hero (`7fr / 5fr`) or centered headline + full-frame interactive product proof, followed by concrete capability proof blocks, real benchmark/specification table, and focused conversion footer.
- **Above-the-fold proof** - Show the actual product working (interactive live demo slice, real syntax/output diff, or crisp aspect-locked artifact frame) within the first viewport. Never fill the hero with abstract floating purple shapes, generic 3D blobs, or unverified logo carousels.
- **Section diversity** - Never stack three identical 3-column card grids back-to-back. Alternate media-plus-annotation splits, interactive tabs, specification matrices, and editorial pull-facts. Keep exactly one primary solid accent CTA per viewport band.

### 1.4 `Transact` (E-Commerce Storefronts, Marketplaces, Pricing, Booking & Checkout)
- **Product detail skeleton** - `7fr` aspect-locked media gallery (`aspect-ratio: 4 / 5` or `1 / 1` with keyboard-accessible thumbnail strip, zero CLS) paired with `5fr` sticky buy column (`position: sticky; top: 24px`): title, review count link, `tabular-nums` price (with unit/comparison price if applicable), accessible radio swatch/size group (`aria-checked`, explicit out-of-stock diagonal slash + disabled reason), clear delivery window, and full-width primary `Add to Bag` button.
- **Pricing page skeleton** - `2-3` plan columns max with aligned feature rows, plain toggle for billing interval showing exact dollar math (`$24/mo billed annually ($288/yr)` rather than vague `Save 20%!!` badges), and a collapsible comparison table below.
- **Checkout & trust invariants** - Guest checkout on equal footing with sign-in, total cost (subtotal + shipping + tax) disclosed before card entry, `autocomplete` tokens (`given-name`, `street-address`, `cc-number`, `cc-csc`) + `inputmode="numeric"` on postal/card fields, `font-size >= 16px` on mobile inputs, `:user-invalid` validation after blur/submit (never red on initial focus), and persistent order summary disclosure on mobile.

### 1.5 `Create` (Canvas Editors, Video/Audio Studios, 3D Viewports, Spatial Node Tools)
- **Structural skeleton** - `height: 100dvh; overflow: hidden` application shell: `40-48px` compact top toolbar, docked left tool/layer rail (`44-240px`), unbounded central WebGL/Canvas/SVG stage (`min-width: 0; min-height: 0; touch-action: none` on stage only), and right property inspector (`260-300px`) with `1px` hairline dividers.
- **Precision controls** - Scrubbable numeric inputs (`tabular-nums`, unit suffix muted), `0ms` tool activation (`aria-pressed`), anchored floating popovers for color/curve pickers, and visible zoom/coordinate readout.

### 1.6 `Converse` (AI Assistants, Streaming GenUI Apps, Multiplayer Threads)
- **Structural skeleton** - Centered `65-72ch` conversation stream with sticky bottom composer (`<textarea>` using progressive `field-sizing: content; min-height: 48px; max-height: 35dvh`) + collapsible right-hand `45-55%` split pane for live code, document, or interactive GenUI artifacts.
- **Streaming stability** - Reserve fixed line-height and code/chart container heights while tokens stream; auto-scroll only when the user is pinned within `64px` of the bottom (`scrollTop + clientHeight >= scrollHeight - 64`) and surface a quiet `Jump to latest` pill when scrolled up.

---

## 2. The 6 Aesthetic Registers & Anti-Mismatch Rules

| Register | Light Mode `--bg` / `--fg` | Dark Mode `--bg` / `--fg` | Font Pairing | Corner & Border Posture |
|---|---|---|---|---|
| **Precision Technical** | `oklch(0.985 0.004 255)` / `oklch(0.18 0.008 255)` | `oklch(0.158 0.006 255)` / `oklch(0.95 0.004 255)` | Geist / Inter + JetBrains Mono | `4-8px` radii, `1px` crisp hairlines, zero drop shadow |
| **Editorial & Literary** | `oklch(0.980 0.010 85)` / `oklch(0.19 0.010 65)` | `oklch(0.162 0.008 65)` / `oklch(0.94 0.008 85)` | Newsreader / Instrument Serif + Source Serif / Inter | `0-4px` radii, horizontal rules (`1px`), typographic hierarchy |
| **Warm Craft Consumer** | `oklch(0.978 0.014 75)` / `oklch(0.21 0.014 55)` | `oklch(0.172 0.010 55)` / `oklch(0.945 0.010 75)` | Plus Jakarta Sans / General Sans + system sans | `8-12px` radii, soft tonal surface steps, warm photography |
| **Swiss / Structural Grid** | `oklch(0.990 0.001 0)` / `oklch(0.14 0.001 0)` | `oklch(0.148 0.002 0)` / `oklch(0.96 0.001 0)` | Neue Haas / Space Grotesk / Inter + tabular mono | `0-2px` sharp edges, visible structural cell borders |
| **Atmospheric Studio** | `oklch(0.976 0.010 270)` / `oklch(0.19 0.014 270)` | `oklch(0.152 0.012 270)` / `oklch(0.95 0.006 270)` | Satoshi / Cabinet Grotesk + clean UI sans | `6-10px` radii, subtle specular top border (`14%` mix) |
| **Calm Daylight / Japanese Craft** | `oklch(0.986 0.006 95)` / `oklch(0.19 0.008 240)` | `oklch(0.160 0.006 240)` / `oklch(0.948 0.006 95)` | Inter / Hiragino Sans + clean system sans (`15-16px` body, never cramped `12px` defaults) | `6-10px` soft-rect radii (pills sparingly for compact filter chips/toggles), airy paper/stone/mist surfaces, soft botanical or sky single-family accent, generous breathing room, unified tonal badges, subtle intentional micro-motion |

### Reference-Site Calibration ("Rip" Discipline)
Before writing CSS or drafting a redesign, inspect 2-3 high-craft real products in the target genre and extract concrete proportions instead of relying on generic template averages:
1. **Typography scale & floor** - Measure body size (`15-16px` for calm consumer/productivity tools; never `12px` default prose), heading-to-body jump, and weight contrast.
2. **Spacing rhythm & density** - Note container max-width, section breathing room, row padding, and how whitespace replaces nested card borders.
3. **Corner-radius & badge restraint** - Observe where soft-rect radii (`6-10px`) stop and where full pills actually belong (compact removable chips or switches only), plus how few badge hues appear on one card.
4. **Button & motion cadence** - Count primary vs secondary buttons per viewport band and match interaction durations to action frequency.

### Anti-Mismatch Calibration Check
Before writing CSS, verify that both axes match the domain:
1. **Consumer food, apparel, health, or local storefront (`Transact`)** - Default to **Light** polarity in `Warm Craft Consumer` or `Editorial & Literary` unless the brand explicitly specifies night/luxury dark mode. Never apply dark hacker slate + monospace labels to everyday consumer shopping.
2. **Infrastructure, compilers, observability, trading, or database consoles (`Operate`)** - Use `Precision Technical` or `Swiss / Structural Grid` (light, dark, or `light-dark()` user preference). Never inject unrequested terracotta `#D97757` + italic serif headlines.
3. **Longform essays, legal analysis, or documentation (`Read`)** - Prioritize `Editorial & Literary` or `Precision Technical` with `light-dark()` support and `|Lc| >= 85` body ink.
4. **Consumer productivity, calm workspaces, personal tools, planners, and companion apps (`Operate` / `Converse`)** - Default to `Calm Daylight / Japanese Craft` (light-first with calm dark polarity support): neutral paper/stone/mist surfaces, single-family botanical or sky accent, `15-16px` readable body text, `6-10px` soft-rect radii, unified tonal badges, and generous whitespace.

---

## 3. `DESIGN.md` Contract Schema

Store project-level aesthetic decisions in a root `DESIGN.md` (synthesized via `ui_palette.py generate ... --format design-md` and consumed automatically by `ui_gate.py --design-md DESIGN.md`):

```markdown
# DESIGN.md
- Surface intent: Transact
- Aesthetic register: editorial
- Color polarity: light (with [data-theme="dark"] support)
- Palette (OKLCH):
  - --bg: oklch(0.980 0.010 82) /* #fcf8f1 */
  - --surface: oklch(0.952 0.012 82) /* #f3eee4 */
  - --raised: oklch(0.922 0.014 82) /* #e9e2d5 */
  - --fg: oklch(0.185 0.010 65) /* #161310 */
  - --fg-2: oklch(0.355 0.010 65) /* #3e3a35 */
  - --fg-muted: oklch(0.465 0.010 65) /* #5d5852 */
  - --border-control: oklch(0.540 0.012 65) /* #736d66 */
  - --accent: oklch(0.475 0.125 32) /* #8e3b24 */
  - --accent-ink: oklch(0.985 0.004 82) /* #fdfbf8 */
- Typography:
  - Display: "Newsreader", Georgia, serif (-0.025em tracking, weight 500)
  - Body: "Inter", system-ui, sans-serif (16px, line-height 1.55, 65ch max)
  - Numeric: tabular-nums on all prices, quantities, and order totals
- Radii & borders: 4px controls, 6px panels, 1px solid hairlines, >= 3:1 control borders
- Motion: 0ms quantity/tab switches, 140ms hover tints, 220ms cart drawer @starting-style
```
