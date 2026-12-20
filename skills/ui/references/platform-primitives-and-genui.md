# Platform Primitives, Modern Frameworks, & Generative UI Safety (2026)

Apply the **Rule of Least Power**: solve state, layering, validation, and responsive geometry in native HTML and modern CSS first, then add headless framework primitives or streaming GenUI protocols only where interactivity demands them.

---

## 1. Interop 2026 HTML & CSS Primitives

| Capability | Legacy JS Workaround (Drop) | Modern Native Pattern (Ship) |
|---|---|---|
| **Modal & Drawer Layering** | Portal `<div>` + `z-index: 9999` + manual focus-trap & `Esc` hooks | `<dialog>` opened via `.showModal()` + `::backdrop` + `dialog:not([open]) { display: none; }` (native top-layer + background `inert` + focus restore) |
| **Menus, Tooltips & Light-Dismiss** | Popper/Floating-UI state wrappers for simple menus | `popover="auto"` + declarative `<button popovertarget="menu">` (or Invoker Commands `commandfor`/`command` with progressive fallback) |
| **Floating Trigger Tethering** | Resize/scroll JS bounding-rect listeners | CSS Anchor Positioning (`anchor-name`, `position-anchor`, `position-try-fallbacks: flip-block`) gated inside `@supports (anchor-name: --a)` |
| **Hidden State Isolation** | Conditional inline `style="display:none"` | `[hidden] { display: none !important; }` in `@layer reset` so `.banner { display: flex; }` never leaks hidden elements |
| **Component-Relative Reflow** | Viewport `@media` queries breaking inside narrow sidebars | `container-type: inline-size` on layout slots + `@container (max-width: 420px)` on cards/toolbars |
| **Parent-Aware State Styling** | JS class toggling on wrapper divs | `:has()` (e.g., `.field:has(:user-invalid)`, `tr:has(input:checked)`) |
| **Non-Hostile Form Validation** | Red `:invalid` borders before the user types a character | `:user-invalid` + `aria-describedby` inline error message revealed after blur or submit |
| **Auto-Growing Composers** | `onInput` scrollHeight measurement hacks | `field-sizing: content; min-height: 2.75rem; max-height: 35dvh` on `<textarea>` (graceful fixed-row fallback on older engines) |
| **Zero-CLS Media Slots** | Bare `<img>` tags reflowing page on load | Explicit `width` & `height` attributes + CSS `aspect-ratio` + `object-fit: cover` |

### Strict Cascade & CSP Architecture (`style-src 'self'`)
1. **Explicit cascade layers** - Declare `@layer reset, tokens, base, layout, components, utilities;` on line 1 of the root stylesheet so utility overrides and resets never fight specificity wars.
2. **Zero inline `style="..."` HTML attributes** - Production apps serving `Content-Security-Policy: default-src 'self'; style-src 'self'` block inline HTML `style` attributes and `<style>` tags without nonces. Put static rules in external stylesheets and drive runtime coordinates/bars via JS CSSOM (`el.style.setProperty('--pct', val)` or SVG attributes).
3. **Flex/Grid overflow containment** - Every flex item and grid track defaults to `min-width: auto`, allowing wide `<table>` or `<pre>` children to blow past `320px`/`390px` viewports. Set `min-width: 0` on page shells, split panes, and card bodies, and wrap wide tables in `.table-wrap { width: 100%; max-width: 100%; overflow-x: auto; }`.

---

## 2. 2026 Frontend Stack & Headless Primitive Matrix

| Target Surface | Recommended Stack | Key 2026 Idioms & Pitfalls to Avoid |
|---|---|---|
| **Docs, Marketing, Storefronts, Embedded Rust/Go UIs** | **Astro** or **Vanilla HTML + CSS + TS/JS** | Zero VDOM overhead, instant LCP, trivial strict-CSP compliance. Hydrate only interactive islands (`client:visible` / `client:idle`). |
| **Server-Driven SaaS & Ops Consoles** | **HTMX** or **Datastar** (SSE signals + DOM morphing) | Keep canonical state on the server; stream HTML fragments or SSE state patches without duplicating validation schemas in client bundles. |
| **React 19 Workspaces & Design Systems** | **React 19 + Vite / Next / TanStack Start** + **`@base-ui/react`** (or **React Aria** / **Ark UI**) | Pass `ref` as a standard prop (drop `forwardRef`). In `shadcn/ui` v4+, **Base UI** is the default foundation: compose triggers via `render={<CustomTrigger />}` instead of Radix `asChild`, read `--transform-origin` for popover motion, and style plain `<a>` links with `buttonVariants()` rather than `<Button render={<a />} nativeButton={false} />` (which overrides link semantics with `role="button"`). |
| **Tailwind CSS v4 Projects** | **Tailwind v4 CSS-first `@theme` / `@theme inline`** | Drop legacy `tailwind.config.js` HSL triples; bind OKLCH tokens from `DESIGN.md` / `ui_palette.py` directly inside `@theme` and expose `data-slot` hooks on compound components. |
| **Fine-Grained Reactive SPAs & Studios** | **Svelte 5** (runes `$state`, `$derived` + **Bits UI**) or **Vue 3.5+ + Reka UI** / **SolidJS + Ark UI** | Compute derived UI state inline (`$derived` / `computed`) rather than synchronizing state inside effect hooks. |
| **Self-Contained Interactive Artifacts** | **Single-file HTML + `@layer` CSS + `<svg>`/Canvas** | Zero CDN fragility when offline; synthesize tokens with `ui_palette.py` and verify via `ui_gate.py --path artifact.html --strict`. |

---

## 3. Generative UI (`Converse`) & Streaming Safety Boundaries

When an LLM or agent composes UI at runtime, decouple **event transport** from **declarative component rendering** and enforce a hard trust boundary between read-only views and state-mutating actions:

| Layer | 2026 Protocol / Runtime | Architectural Role |
|---|---|---|
| **Bidirectional Agent Transport** | **AG-UI** (`@ag-ui/core`) | Streams typed lifecycle & state events (`TEXT_MESSAGE_CONTENT`, `TOOL_CALL_START`, `STATE_DELTA`, human-in-the-loop interrupt/resume) between agent backends and owned web apps. |
| **Host-Embedded Tool Surfaces** | **MCP Apps** (`SEP-1865` / `ui://` resources) | Delivers interactive tool UIs inside sandboxed host iframes with explicit CSP declarations and structured JSON-RPC `postMessage` bridges. |
| **Compact Streaming Component DSL** | **OpenUI** (`OpenUI Lang`) | Line-oriented declarative component stream (`~50-67%` fewer tokens than verbose JSON) mapped to local **Zod**-validated React/Vue/Svelte component catalogs; model never emits raw HTML or `<script>`. |
| **Multi-Target Spec / Patch Stream** | **`json-render`** / **A2UI** | Streams catalog-constrained JSON specs or RFC 6902 JSON Patches across web, mobile, email, PDF, and 3D renderers. |

### Control-Plane Safety Invariants for Agentic UIs
1. **Catalog allowlisting (never `innerHTML` model output)** - Map model outputs exclusively onto pre-registered, schema-validated host components with sanitized props and strict URL scheme checks (`https:` / `mailto:` only; block `javascript:` and `data:text/html`).
2. **Read-only GenUI vs deterministic mutation forms** - Use streamed GenUI freely for explanatory charts, comparison tables, trace inspectors, and draft previews. Keep high-consequence mutations (payments, fund transfers, production deploys, risk/rule approvals, destructive deletes) inside deterministic, host-authored confirmation controls backed by server-verified hashes/nonces and explicit human sign-off.
3. **Layout-stable progressive streaming** - Pre-allocate card/chart skeleton boxes (`min-height`, `aspect-ratio`) as line/patch tokens arrive so streaming UI never shifts focusable buttons underneath the user's pointer.
