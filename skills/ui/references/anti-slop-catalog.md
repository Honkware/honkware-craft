# Universal Anti-Slop Defect Catalog (2025-2026)

Distributional LLM UI defects cluster into five distinct layers: first-order starter-pack clichés, second-order "anti-slop" monoculture reflexes, synthetic microcopy, genre/responsive geometry failures, and VLM screenshot-loop code degradation. `lilskil ui-gate` enforces deterministic checks across both source ASTs and rendered Chromium pixels via pure-Go CDP; use this catalog to eliminate subtle tells before running the gate.

---

## 1. First-Order Visual Template Slop

| Defect Pattern | Why It Signals Generic AI Output | Structural Replacement |
|---|---|---|
| **Purple/indigo-to-cyan gradients & glowing orbs** | Default Tailwind/SaaS boilerplate bias across model weights | Cohesive OKLCH palette anchored to one neutral surface hue + one functional accent |
| **Gradient headline text (`bg-clip-text text-transparent`)** | Substitutes color tricks for typographic scale; clips descenders and drops contrast | Solid high-contrast ink (`--fg`), negative display tracking (`-0.025em` to `-0.04em`), `text-wrap: balance` |
| **`border-l-4` colored left callout stripes** | Overused LLM documentation/alert box stamp | `8-12%` `color-mix` surface tint + uniform `1px` full perimeter border + 16px SVG status icon |
| **Muddy dark-mode drop shadows** | Dark shadows disappear or dirty dark surfaces | 3-tier lightness elevation (`--bg` -> `--surface` -> `--raised`) + `1px` crisp hairlines |
| **Static card `backdrop-blur`** | Burns compositor fill-rate and muddies text contrast over busy backgrounds | Solid `--surface` fills on in-flow panels; reserve `backdrop-filter: blur(8px)` for sticky bars and modal backdrops |
| **Opacity-faded text (`text-fg/40`, `opacity-50`)** | Fails WCAG AA (`4.5:1`) and APCA (`|Lc| >= 58`) over tinted containers | Calibrated `--fg-2` and `--fg-muted` tokens solved against all 3 surface tiers |
| **Pure `#000000` canvas + `#ffffff` ink** | Causes astigmatic halation glare on OLED/mini-LED panels | Lifted obsidian (`oklch(0.15-0.17 ...)`) paired with off-white ink (`oklch(0.94-0.96 ...)`) |
| **Decorative colored status dots (`COLORED_STATUS_DOT`)** | Small `4-10px` colored circles stamped beside labels, headings, or cards scream default AI template | Clean typography, hairline tonal text labels, or purposeful SVG icons only when signaling genuine live state deltas |
| **Pill / oval-itis (`EXCESSIVE_PILL_RADIUS`)** | Slapping `border-radius: 9999px` / `rounded-full` onto every button, tag, company badge, and metadata label produces bubbly template soup | Reserve full pills selectively for compact removable filter chips, switches, or segmented controls; use intentional `6-10px` soft-rect/squircle radii for buttons, badges, and cards |
| **Rainbow semantic badge soup** | Mixing unrelated bright green, blue, amber, and purple badges on the same card fragments hierarchy | Keep routine metadata and positive match cues inside one calm cohesive tonal family; reserve warning/danger hue strictly for true cautions or errors |

---

## 2. Second-Order "Anti-Slop" Monoculture Tells (2025-2026)

When prompted to "avoid generic purple SaaS UI", uncalibrated agents converge onto an equally recognizable second monoculture:

| Second-Order Reflex | Signature Tell | How to Break It |
|---|---|---|
| **Unrequested Cream + Terracotta + Italic Serif** | Pasting `#F4F1EA` / `#FAF8F5` + `#D97757` + editorial italic headlines onto developer tools, dashboards, or generic SaaS | Select polarity and chroma from the `Surface Intent x Aesthetic Register` matrix or repo `DESIGN.md` |
| **Pitch-Black `#0B0B0B` + Acid Green `#39FF14`** | Cartoonish "cyber/hacker terminal" palette with fake scanlines or `[BRACKET]` labels on ordinary apps | Use calm neutral slate/graphite (`Precision Technical`) with emerald/amber/red reserved strictly for real state deltas |
| **Fake `01 / 02 / 03` Zero-Padded Badges** | Stamping `01`, `02`, `03` above unordered feature pillars or benefit cards | Remove numbers unless the user actually executes steps in strict sequential order |
| **`"WORD - fragment"` Tracked Eyebrows** | Putting `PLATFORM - CAPABILITIES` or `TELEMETRY - LIVE` above every section heading | Use direct sentence-case headings; reserve kickers for genuine category/status metadata without hyphenated slogans |
| **Double-slash UI headers & eyebrows (`EYEBROW_SLASH_CLICHE`)** | Stamping `` `01 // STATUS` ``, `` `AUTH // V2` ``, or `` `// OVERVIEW` `` prefixes and separators across UI eyebrows and headings | Remove decorative `//` separators; use clean whitespace, subtle typography, or plain sentence-case labels |
| **UI bold-bullet walls (`UI_BOLD_BULLET_WALL`)** | Three or more consecutive `<li><strong>Label:</strong>` items turning marketing or product UI into a wall of AI bullets | Replace with concise prose, structured specification tables, or plain scannable labels without colon-bold repetition |
| **Single-Word Italic `<em>` H1 Verb** | `Ship *faster* infrastructure` or ` Craft *timeless* workspaces` with an italic/colored verb | Let clean display typography carry emphasis without mid-headline font/style switches |
| **Trailing `->` Arrows on Every Button** | Appending `->` or `U+2192` inside `Get started ->`, `Save changes ->`, `Checkout ->` | Use plain action verbs on buttons; reserve directional chevrons for pagination or external/navigation links |
| **Symmetric 3-Card Icon-in-Circle Rows** | Three equal rounded boxes each topped with a 40px tinted circle + generic Lucide spark/shield/bolt icon | Replace with an asymmetric product preview, compact specification table, or direct feature list without filler icons |
| **Invented Vanity Metrics & Fake Social Proof** | Hardcoding `99.99% Uptime`, `10x Faster`, `Trusted by 10,000+ teams`, or fictional quotes | Display only measured repo benchmarks, real product capabilities, or honest empty/demo states |

---

## 3. Copywriting, Microcopy, & Character Hygiene

1. **Zero literal `U+2014` em dashes or decorative emojis in UI** - Replace em dashes with commas, colons, or ASCII hyphens (`-`). Replace emoji icons/statuses with crisp `1.5-1.75px` stroke SVGs (`aria-hidden="true"` when paired with text, `aria-label` when icon-only).
2. **Zero marketing inflation or assistant filler** - Strip `Welcome back, <Name>!`, `Supercharge your workflow`, `seamless`, `delve`, `elevate`, `unleash`, `empower`, `cutting-edge`, and exclamation-mark status banners (`Saved!`, `Oops!`).
3. **Strict CTA-to-toast verb continuity** - Match button, pending state, and completion notice to one exact verb stem:
   - `Create API key` -> `Creating API key...` -> `API key created`
   - `Place order` -> `Placing order...` -> `Order #4821 placed`
   - `Approve diff` -> `Approving diff...` -> `Diff approved`
4. **Actionable error microcopy (`<operation> failed: <cause>. <recovery>`)** - Write `Card declined: postal code mismatch. Check billing ZIP or try another card` instead of `Payment error occurred. Please try again later.`
5. **Silent normal state on consoles** - Text that only confirms things are fine is noise. Delete `Synced`, `Connected`, `Live data`, `Heartbeat 2s ago`, `0 errors`, `Flat`, `No deposits yet`, and status footers; show a state only once it is abnormal (`Stale`, `Reconnecting`, `Feed unverified`).
6. **Labels, not sentences, on `Operate` surfaces** - No explanatory or reassuring prose in panes, drawers, banners, or empty states. Write `No proposals`, not `No proposals awaiting review. Treasury moves appear here.`; write `$400 to $600`, not `Increase working limit from $400 to $600.` The one exception is the instruction inside a destructive confirm (`Type KILL to halt`). On these surfaces rule 4 compresses to a phrase: `Approval failed 409 proposal expired`.
7. **No narrated figures** - A row of labelled numbers beats a generated sentence about them. `Kalshi quotes imply a 2% chance: Yes asks 2.0c, No asks 99.0c.` becomes columns `Chance 2%`, `Yes 2.0c`, `No 99.0c`.
8. **No parenthetical or mid-dot qualifiers** - Strip `(estimate)`, `(simulated)`, `(N times)`, `(no metadata)` and `A · B · C` chains. Qualify a whole pane once in its heading (`Paper portfolio`, `Expected rewards`) and separate figures with space and labels.
9. **No capability disclaimers** - Do not print what the build or mode cannot do (`No real orders: real-order code is not in this build`, `Read-only, nothing can be bought from this console`). The mode word carries it.
10. **No bullet markers in product UI** - Lists of facts are rows or labelled figures with hairline dividers, never `<ul>` discs or dash prefixes.
11. **Avoid words that collide with a mode** - A chart range tab named `LIVE` beside a live-trading mode reads as a mode claim; name it by its span (`5M`).

---

## 4. Layout, Responsive, & Genre Anti-Patterns

| Failure Mode | Symptom | Fix & Verification Rule |
|---|---|---|
| **Card-itis (nested boxes)** | Outer card -> section card -> metric sub-cards eating 96px of horizontal padding on `390px` screens | Flatten hierarchy: use whitespace, section headings, and `1px` internal hairlines (`--line`) |
| **Shouting mode banner** | A full-width `SHADOW · SIMULATED` status rail, uppercase chips, and per-figure `(simulated)` tags on the safe default mode | The safe mode is one muted word beside the wordmark; the dangerous mode gets the weight (solid red chip, red rule under the top bar, filled stop control) |
| **State as pills** | Every row carrying filled badges for venue, category, and status, with a duplicate chip repeating an alert strip | Plain muted text for attributes, attention colour only on abnormal words, one alert surface per condition |
| **Dead controls on screen** | An emergency or approve button shown, enabled or greyed, in a mode where it can do nothing | Hide the control with a mode attribute on `<body>` (`body[data-mode="shadow"] #btn-kill { display: none; }`) and keep it prominent where it acts |
| **Gauge and pill market cards** | Probability dials and Yes/No pills per market in a card grid | One table (`Market`, `Chance`, `Yes`, `No`, `Spread`, `Position`) that stacks into labelled figures at `<= 520px` |
| **Uncontained flex/grid overflow** | Wide tables, `<pre>` blocks, or long URLs pushing `documentElement.scrollWidth > innerWidth` on mobile | Add `min-width: 0` on every flex/grid ancestor and wrap tables in `max-width: 100%; overflow-x: auto` |
| **`100vw` / `w-screen` horizontal overflow (`VIEWPORT_100VW_TRAP`)** | Setting `width: 100vw` or Tailwind `w-screen` ignores classic scrollbar width and triggers horizontal scrollbars | Use `width: 100%` / `w-full` or contain overflow cleanly on the root shell |
| **Wrapped short button/tab labels** | `"Add to cart"` or `"Rule Diffs"` breaking onto 2 awkward lines at `320-390px` (`BUTTON_LABEL_WRAPPED`) | Set `white-space: nowrap; flex-shrink: 0` on short buttons/tabs and reflow toolbar containers with `flex-wrap: wrap` |
| **Unbounded full-bleed prose** | `<p>` paragraphs stretching `110-140ch` across `1440px` desktop monitors (`PROSE_LINE_TOO_WIDE`) | Cap prose containers at `max-width: 68ch` (`55-75ch` target range) |
| **Invisible form inputs** | Borderless or `6%`-alpha inputs blending into `--bg` (`CONTROL_BORDER_LOW_CONTRAST`) | Use `--border-control` (`>= 3:1` in `ui_palette.py`, `>= 1.8:1` rendered floor) + distinct `--bg`/`--surface` fill |
| **iOS mobile input auto-zoom trap** | `<input>` / `<select>` / `<textarea>` with `font-size: 13-14px` on `<= 480px` viewports (`IOS_INPUT_ZOOM_TRAP`) | Enforce `font-size: 16px` (`1rem`) on form inputs under `@media (pointer: coarse)` or `@media (max-width: 480px)` |
| **Undersized touch targets** | `24x24px` icon buttons or `28px`-tall pills on touch viewports (`TOUCH_TARGET_SMALL`) | Keep desktop controls compact (`28-36px`) and expand hit areas to `>= 44x44px` under `@media (pointer: coarse)` |
| **Flow sibling collisions** | Negative margins or fixed heights causing sibling cards/buttons to overlap (`ELEMENT_OVERLAP`) | Use `gap` in CSS Grid/Flexbox and `min-height` instead of rigid `height` on text-bearing boxes |

### 4.1 Product Flow & State Honesty Anti-Patterns

| Failure Mode | Symptom | Fix & Verification Rule |
|---|---|---|
| **Column-trapped or boxed empty states (`GRID_EMPTY_STATE_UNSPANNED`)** | An empty state sits crammed inside column 1 of a multi-column CSS grid or wrapped in a heavy bordered card box | Span `grid-column: 1 / -1`, center horizontally (`margin-inline: auto`), and embed directly into `--bg` with generous padding and zero box chrome |
| **Viewport-clipping, sticky popovers (`POPOVER_UNBOUNDED_HEIGHT`)** | Tall filter or action popovers extend past the bottom edge of the viewport, hiding primary buttons, or stay stuck open after an action succeeds | Enforce `max-height: calc(100dvh - 5.5rem); overflow-y: auto; overscroll-behavior: contain` on every `popover="auto"` or floating menu, and call `hidePopover()` once a primary action succeeds |
| **Nanny `"Step 1:"` banners & redundant controls (`NANNY_STEP_BANNER`)** | Loud top `"Step 1 / Step 2"` tutorial strips nag users outside modal onboarding wizards, or two overlapping controls edit the same dimension (e.g. a mode selector plus a duplicate checkbox for one of its modes) | Guide flow through layout hierarchy and quiet inline cues; collapse overlapping controls for one dimension into a single unified multi-select control |
| **Blank text-input walls & invisible active filters** | Setup or filter flows confront users with empty free-text boxes, or active filters disappear into a closed popover with no visible summary | Lead with curated clickable preset chips plus search and a custom input escape hatch; render active filters as a compact row of 1-click removable (`x`) pills that stays `[hidden]` when zero filters are active |
| **Stale integration CTA & internal key leaks** | Authenticated accounts still show `"Connect <Provider>"`, setup cannot be re-opened later, or raw internal/binary keys (`*_base64`, `setting_*`, raw document stream bytes) leak into profile/settings tables | Swap `"Connect <Provider>"` immediately to a persistent connected indicator + account identity + `"Disconnect"`/`"Sync"` controls, allow re-running setup anytime from Settings/Profile, and strip internal/binary keys before rendering user-facing tables |

---

## 5. VLM Visual-Iteration Code Degradation (`UI2Code^N` / `Design2Code`)

Iterative screenshot patching introduces four severe code-quality regressions that pass naive visual glances at one resolution while breaking production apps:

1. **`position: absolute` coordinate hacking (`ABSOLUTE_COORD_CHEAT` / `ABSOLUTE_LAYOUT_HACK`)** - Hardcoding `top: 142px; left: 318px` to nudge misaligned elements in a `1440px` screenshot shatters layout at `768px`, `390px`, and `320px`. Always repair parent `display: grid` / `flex`, `align-items`, and `min-width: 0`.
2. **`[hidden]` and `<dialog>` CSS display leaks (`HIDDEN_DISPLAY_LEAK` / `CLOSED_DIALOG_VISIBLE`)** - Authoring `.banner { display: flex; }` or `dialog { display: flex; }` overrides UA stylesheet `display: none`, exposing hidden error strips, kill-switches, and closed modals simultaneously. Always place `[hidden] { display: none !important; }` in `@layer reset` and scope open dialog layout to `dialog[open]` alongside `dialog:not([open]) { display: none; }`.
3. **Inline `style="..."` CSP violations (`INLINE_STYLE_ATTR` / `RUNTIME_ERROR`)** - Emitting HTML `style="width: 42%"` fails silently under `Content-Security-Policy: style-src 'self'`. Use semantic classes for static rules and update dynamic bars/coordinates via JS CSSOM (`el.style.inlineSize = ...`) or `<svg>` geometry attributes.
4. **Dimensionless `<img>` layout shifts (`IMG_MISSING_DIMENSIONS` / `BROKEN_ASSET`) & checker gaming (`HEADLESS_CHECKER_GAMING`)** - Always declare intrinsic `width` and `height` (or CSS `aspect-ratio`) on `<img>` elements to eliminate CLS, verify every asset loads (`naturalWidth > 0`), and never branch on `navigator.webdriver` or `HeadlessChrome`.
