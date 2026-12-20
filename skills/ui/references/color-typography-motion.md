# Perceptual Color, Optical Typography, & Motion Engineering

High-craft frontend engineering replaces guesswork (`opacity: 0.5`, arbitrary hex picks, `transition: all 0.3s ease`) with perceptual color space math, dual contrast verification, fluid optical type scales, and interaction-frequency motion budgets.

---

## 1. Perceptual OKLCH Surface Math & Gamut Safety

HSL and sRGB distort perceived lightness: `#0000ff` (`hsl(240 100% 50%)`) has WCAG relative luminance `Y = 0.072`, whereas `#ffff00` (`hsl(60 100% 50%)`) has `Y = 0.928`. Build every token palette in **OKLCH** (`oklch(L C H)`) where `L` tracks human perceptual lightness uniformly across hues.

### 1.1 Three-Tier Tonal Surface Architecture
Construct depth through subtle lightness steps along one coherent base hue `H` rather than muddy drop shadows:

| Token | Dark Polarity Envelope | Light Polarity Envelope | Role |
|---|---|---|---|
| `--bg` | `oklch(0.148-0.172 C H)` | `oklch(0.976-0.990 C H)` | Document canvas, recessed input wells (dark) |
| `--surface` | `oklch(L_bg + 0.036 C H)` | `oklch(L_bg - 0.028 C H)` | Docked panels, navigation bars, table bodies, code blocks |
| `--raised` | `oklch(L_bg + 0.076 C H)` | `oklch(L_bg - 0.058 C H)` | Active pills/tabs, floating popovers, toasts, hover states |
| `--raised-hover` | `oklch(L_bg + 0.110 C H)` | `oklch(L_bg - 0.086 C H)` | Secondary button hover (`@media (hover: hover)`) |

Chroma (`C`) on neutral surfaces stays tightly bounded by register: `0.001-0.003` (`swiss`), `0.005-0.008` (`technical`, `daylight`), `0.008-0.012` (`editorial`, `atmospheric`), `0.010-0.016` (`warm`).

### 1.2 sRGB Binary-Search Gamut Clamping & Display-P3
High OKLCH chroma at extreme lightness (`L > 0.85` or `L < 0.25`) exceeds the sRGB cube; naive channel clipping shifts hue noticeably (e.g., blue clipping toward purple). `scripts/ui_palette.py` performs 32-step binary search on `C` at fixed `(L, H)` via Ottosson's Oklab -> LMS^3 -> linear sRGB matrix so every emitted token sits cleanly inside sRGB, with optional progressive enhancement for wide-gamut displays:

```css
@media (color-gamut: p3) {
  :root {
    --accent: oklch(0.68 0.175 168);
  }
}
```

When supporting automatic user theme switching without duplicating component rules, pair `:root` / `[data-theme]` tokens or CSS `light-dark()` with `color-scheme: light dark`.

### 1.3 Split Border Contrast Tiers
Never use one border token for both table hairlines and text inputs:
1. **Decorative seams (`--line`, `--line-strong`)** - `color-mix(in oklch, var(--fg) 9%, transparent)` and `15%` for structural dividers, card edges, and table row rules (exempt from WCAG 1.4.11 non-text contrast).
2. **Interactive control boundaries (`--border-control`)** - Must achieve **`>= 3.0:1`** in synthesized token systems (`>= 1.8:1` absolute rendered floor on dark subtle mixes) against adjacent `--bg` and `--surface` fills so `<input>`, `<textarea>`, and `<select>` boxes remain unmistakable on low-contrast monitors.

---

## 2. Dual Contrast Verification: WCAG 2.1 AA + APCA-W3 (`Lc`)

WCAG 2.1 luminance ratio $(Y_{\max} + 0.05) / (Y_{\min} + 0.05)$ is polarity-agnostic and overstates readability near black while under-scoring mid-tone warm pairs. Pair WCAG 2.1 AA compliance with **APCA (`0.0.98G-4g` `Lc`)**, which models spatial contrast sensitivity separately for dark-on-light (`+Lc`) and light-on-dark (`-Lc`):

| Semantic Ink / UI Role | WCAG 2.1 Floor | APCA `\|Lc\|` Floor | Usage |
|---|---|---|---|
| `--fg` (Primary ink) | `>= 7.0:1` (AAA) | `\|Lc\| >= 85` | Longform prose, primary values, table keys, input text |
| `--fg-2` (Secondary ink) | `>= 5.5:1` | `\|Lc\| >= 68` | Supporting descriptions, secondary table cells, form hints |
| `--fg-muted` (Tertiary ink) | `>= 4.6:1` (AA+) | `\|Lc\| >= 58` | Timestamps, column headers, metadata captions (`>= 12px`) |
| `--accent-ink` on `--accent` | `>= 4.6:1` | `\|Lc\| >= 60` | Primary CTA button label contrast |
| Large display (`>= 24px` or `19px` bold) | `>= 3.0:1` | `\|Lc\| >= 45` | Hero display headlines |
| `--border-control` / focus indicator | `>= 3.0:1` | `\|Lc\| >= 40` | Text input borders, checkboxes, `:focus-visible` outlines |

Always evaluate contrast after compositing alpha layers (`color-mix`, `rgba`) from `<html>` down to the element. `scripts/ui_palette.py` guarantees every floor above across all 3 surface tiers (`--bg`, `--surface`, `--raised`).

---

## 3. Fluid & Optical Typography

### 3.1 Fluid `clamp()` Type Scale (Zoom-Safe)
Always combine `rem` + viewport/container units (`vw` or `cqi`) inside `clamp()` so `200%` browser text zoom still scales headings proportionally (pure `vw` locks out zoom):

```css
:root {
  --text-xs: 0.75rem;                                    /* 12px metadata */
  --text-sm: 0.8125rem;                                  /* 13px compact UI */
  --text-base: clamp(0.875rem, 0.84rem + 0.18vw, 1rem);  /* 14px -> 16px */
  --text-lg: clamp(1.05rem, 0.98rem + 0.35vw, 1.25rem);  /* 16.8px -> 20px */
  --text-xl: clamp(1.35rem, 1.18rem + 0.85vw, 1.85rem);  /* 21.6px -> 29.6px */
  --text-hero: clamp(1.85rem, 1.40rem + 2.10vw, 3.25rem);/* 29.6px -> 52px */
}
```

### 3.2 Optical Tracking, Measure, & Numeric Alignment
- **Size-dependent tracking** - Tighten display headlines (`letter-spacing: -0.025em` to `-0.04em`, `line-height: 1.08-1.18`, `text-wrap: balance`). Keep body copy neutral (`0em`, `line-height: 1.5-1.6`, `text-wrap: pretty`, `max-width: 60-70ch`). Keep micro-labels (`11-12px`) at `0` to `+0.03em` (never `+0.15em` wide-tracked uppercase clichés).
- **Weight restraint** - Use `400`, `500`, and `600` weights; avoid heavy `800-900` weights on dense interfaces.
- **Tabular figures** - Set `font-variant-numeric: tabular-nums` on every price, live counter, latency readout, percentage, timestamp, and numeric table column so streaming updates never shift sibling layout horizontally.
- **Zero font-swap CLS** - Pair web fonts with `font-display: swap` and a metric-adjusted fallback (`size-adjust`, `ascent-override`) or modern system font stacks.

---

## 4. Interaction-Frequency Motion Physics (`emilkowalski` + Baseline 2026 CSS)

Decide *whether* to animate from daily usage frequency before picking a curve:

| Interaction Frequency | Concrete UI Examples | Timing & Physics Rule |
|---|---|---|
| **High (`100+/day`)** | Tab switches, keyboard `j/k` stepping, command palette open, tool selection, filter pills | **`0ms` instant transition.** Any animation on keyboard-driven or high-frequency switches registers as input lag. |
| **Moderate (`10-50/day`)** | Button/row hover tints, disclosure chevrons, toggle thumb, progress bar fill | **`120-160ms`** using `--ease-out` on `background-color`, `border-color`, `color`, `transform`, or `opacity`. |
| **Low (`< 10/day` / Spatial)** | `<dialog>` modals, slide-over drawers, anchored popovers, page/view transitions | **`180-280ms`** (hard UI ceiling `300ms`). Exit duration `~20-25%` shorter than entry (`140-180ms`). |

### 4.1 Canonical Curves & Compositor Discipline
```css
:root {
  --ease-out: cubic-bezier(0.23, 1, 0.32, 1);
  --ease-in-out: cubic-bezier(0.77, 0, 0.175, 1);
  --ease-drawer: cubic-bezier(0.32, 0.72, 0, 1);
}
```
1. **Never use `ease-in` on user-initiated UI** - Slow starts delay visual response at the exact millisecond the user clicks.
2. **Never animate from `scale(0)` or `transition: all`** - Expand popovers and modals from `scale(0.96)` + `opacity: 0` anchored to trigger `transform-origin`. Animate only compositor-friendly `transform`, `opacity`, `clip-path`, or explicit color properties; never transition `width`, `height`, `top`, `left`, `margin`, or `padding`.
3. **Pure-CSS discrete entry via `@starting-style`** - Animate native `<dialog>` and `[popover]` without JS mount timers:
   ```css
   dialog[open] {
     opacity: 1;
     transform: translateY(0) scale(1);
     transition: opacity 200ms var(--ease-out), transform 200ms var(--ease-out),
                 overlay 200ms allow-discrete, display 200ms allow-discrete;
   }
   @starting-style {
     dialog[open] {
       opacity: 0;
       transform: translateY(6px) scale(0.97);
     }
   }
   ```
4. **View Transitions & Scroll-Driven Animations (`Persuade` / `Read`)** - Guard same-document state morphs with `if (document.startViewTransition && !matchMedia('(prefers-reduced-motion: reduce)').matches)` and bind reading progress or hero parallax to CSS `animation-timeline: scroll()` / `view()` rather than main-thread `scroll` listeners.
5. **Mandatory reduced-motion override** - Every stylesheet defining `@keyframes` or transitions must include `@media (prefers-reduced-motion: reduce)` collapsing decorative motion to instant state changes.
