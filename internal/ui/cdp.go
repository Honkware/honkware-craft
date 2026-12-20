package ui

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Honkware/lilskil/internal/output"
)

const domAuditJS = `(args) => {
  const { isTouch, viewportWidth } = args;
  const results = {
    overflowPx: 0,
    overflowCulprits: [],
    brokenAssets: [],
    hiddenVisible: [],
    closedDialogsVisible: [],
    contrastIssues: [],
    controlBorderIssues: [],
    overlaps: [],
    wrappedButtons: [],
    wideProse: [],
    smallTargets: [],
    iosZoomInputs: [],
    unspannedEmptyStates: [],
    absRatio: 0,
    absCount: 0,
    flowCount: 0,
  };

  for (const img of document.querySelectorAll("img")) {
    const cs = getComputedStyle(img);
    if (cs.display === "none" || cs.visibility === "hidden" || img.closest("[hidden]")) continue;
    if (img.complete && img.naturalWidth === 0) {
      const src = img.getAttribute("src") || "(no src)";
      results.brokenAssets.push(` + "`" + `img[src="${src.slice(0, 48)}"]` + "`" + `);
    }
  }

  const vw = window.innerWidth;
  const sw = document.documentElement.scrollWidth;
  if (sw > vw) {
    results.overflowPx = Math.round(sw - vw);
    const seen = [];
    for (const el of document.querySelectorAll("body *")) {
      const cs = getComputedStyle(el);
      if (cs.display === "none" || el.closest("[hidden]")) continue;
      let clippedInsideScroller = false;
      let p = el.parentElement;
      while (p && p !== document.body) {
        const pcs = getComputedStyle(p);
        if (pcs.overflowX === "auto" || pcs.overflowX === "scroll" || pcs.overflowX === "hidden") {
          if (p.getBoundingClientRect().right <= vw + 0.5) {
            clippedInsideScroller = true;
            break;
          }
        }
        p = p.parentElement;
      }
      if (clippedInsideScroller) continue;
      const r = el.getBoundingClientRect();
      if (r.width > 0 && r.height > 0 && r.right > vw + 0.5) {
        const idPart = el.id ? "#" + el.id : "";
        const clsPart = typeof el.className === "string" && el.className.trim()
          ? "." + el.className.trim().split(/\s+/).slice(0, 2).join(".")
          : "";
        seen.push(` + "`" + `${el.tagName.toLowerCase()}${idPart}${clsPart} (right=${Math.round(r.right)}px)` + "`" + `);
        if (seen.length >= 5) break;
      }
    }
    results.overflowCulprits = seen;
  }

  for (const el of document.querySelectorAll("[hidden]")) {
    const cs = getComputedStyle(el);
    if (cs.display !== "none") {
      const idPart = el.id ? "#" + el.id : "";
      const clsPart = typeof el.className === "string" && el.className.trim()
        ? "." + el.className.trim().split(/\s+/)[0]
        : "";
      results.hiddenVisible.push(` + "`" + `${el.tagName.toLowerCase()}${idPart}${clsPart} (display=${cs.display})` + "`" + `);
      if (results.hiddenVisible.length >= 6) break;
    }
  }

  for (const dlg of document.querySelectorAll("dialog:not([open])")) {
    const cs = getComputedStyle(dlg);
    const r = dlg.getBoundingClientRect();
    if (cs.display !== "none" && (r.width > 0 || r.height > 0)) {
      const idPart = dlg.id ? "#" + dlg.id : "";
      results.closedDialogsVisible.push(` + "`" + `dialog${idPart} (display=${cs.display})` + "`" + `);
    }
  }

  const cvs = document.createElement("canvas");
  cvs.width = 1;
  cvs.height = 1;
  const ctx = cvs.getContext("2d", { willReadFrequently: true });

  function toRgb(cssColor, baseRgb) {
    ctx.clearRect(0, 0, 1, 1);
    if (baseRgb) {
      ctx.fillStyle = ` + "`" + `rgb(${baseRgb[0]}, ${baseRgb[1]}, ${baseRgb[2]})` + "`" + `;
      ctx.fillRect(0, 0, 1, 1);
    }
    ctx.fillStyle = cssColor;
    ctx.fillRect(0, 0, 1, 1);
    const d = ctx.getImageData(0, 0, 1, 1).data;
    return [d[0], d[1], d[2]];
  }

  const rootScheme = (getComputedStyle(document.documentElement).colorScheme || "").toLowerCase();
  const darkBase = rootScheme.includes("dark") && matchMedia("(prefers-color-scheme: dark)").matches;
  let rootBase = darkBase ? [18, 18, 18] : [255, 255, 255];
  const rootBg = getComputedStyle(document.documentElement).backgroundColor;
  const bodyBg = getComputedStyle(document.body).backgroundColor;
  if (rootBg && rootBg !== "transparent") rootBase = toRgb(rootBg, rootBase);
  if (bodyBg && bodyBg !== "transparent") rootBase = toRgb(bodyBg, rootBase);

  function compositeBg(el) {
    const ancs = [];
    let cur = el;
    while (cur && cur.nodeType === 1) {
      ancs.push(cur);
      cur = cur.parentElement;
    }
    ancs.reverse();
    ctx.fillStyle = ` + "`" + `rgb(${rootBase[0]}, ${rootBase[1]}, ${rootBase[2]})` + "`" + `;
    ctx.fillRect(0, 0, 1, 1);
    for (const anc of ancs) {
      const bg = getComputedStyle(anc).backgroundColor;
      if (bg && bg !== "transparent" && bg !== "rgba(0, 0, 0, 0)") {
        ctx.fillStyle = bg;
        ctx.fillRect(0, 0, 1, 1);
      }
    }
    const d = ctx.getImageData(0, 0, 1, 1).data;
    return [d[0], d[1], d[2]];
  }

  function effectiveOpacity(el) {
    let op = 1.0;
    let cur = el;
    while (cur && cur.nodeType === 1) {
      op *= parseFloat(getComputedStyle(cur).opacity || "1");
      cur = cur.parentElement;
    }
    return Math.max(0, Math.min(1, op));
  }

  function relLum(rgb) {
    const [r, g, b] = rgb.map((v) => {
      const c = v / 255;
      return c <= 0.03928 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4);
    });
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
  }

  function wcag(a, b) {
    const l1 = relLum(a);
    const l2 = relLum(b);
    return (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05);
  }

  function apcaLc(txt, bg) {
    let ty = 0.2126729 * Math.pow(txt[0] / 255, 2.4) + 0.7151522 * Math.pow(txt[1] / 255, 2.4) + 0.0721750 * Math.pow(txt[2] / 255, 2.4);
    let by = 0.2126729 * Math.pow(bg[0] / 255, 2.4) + 0.7151522 * Math.pow(bg[1] / 255, 2.4) + 0.0721750 * Math.pow(bg[2] / 255, 2.4);
    if (ty <= 0.022) ty += Math.pow(0.022 - ty, 1.414);
    if (by <= 0.022) by += Math.pow(0.022 - by, 1.414);
    if (Math.abs(by - ty) < 0.0005) return 0;
    if (by > ty) {
      const s = (Math.pow(by, 0.56) - Math.pow(ty, 0.57)) * 1.14;
      return s < 0.1 ? 0 : (s - 0.027) * 100;
    }
    const s = (Math.pow(by, 0.65) - Math.pow(ty, 0.62)) * 1.14;
    return s > -0.1 ? 0 : (s + 0.027) * 100;
  }

  const checkedText = new Set();
  for (const el of document.querySelectorAll("body *")) {
    const cs = getComputedStyle(el);
    if (cs.display === "none" || cs.visibility === "hidden") continue;
    const op = effectiveOpacity(el);
    if (op < 0.05) continue;
    if (el.closest("[hidden]") || el.closest("dialog:not([open])")) continue;
    const r = el.getBoundingClientRect();
    if (r.width < 1 || r.height < 1) continue;

    if (el.tagName !== "SVG" && !el.closest("svg")) {
      results.flowCount += 1;
      if (cs.position === "absolute") {
        results.absCount += 1;
      }
    }

    const isDisabled = Boolean(el.disabled || el.closest(":disabled, [aria-disabled='true']"));

    const isFormCtrl = el.matches("input:not([type='hidden']):not([type='checkbox']):not([type='radio']):not([type='range']):not([type='submit']):not([type='button']):not([type='reset']), textarea, select, [role='textbox'], [role='combobox']");
    const isOutlinedBtn = el.matches("button.btn-plain, button.btn-danger-outline, button[class*='outline'], a.btn-plain");
    if ((isFormCtrl || isOutlinedBtn) && !isDisabled) {
      const parBg = el.parentElement ? compositeBg(el.parentElement) : rootBase;
      const selfBg = compositeBg(el);
      const bgWcag = wcag(selfBg, parBg);
      const bColors = [cs.borderTopColor, cs.borderRightColor, cs.borderBottomColor, cs.borderLeftColor];
      const bWidths = [parseFloat(cs.borderTopWidth), parseFloat(cs.borderRightWidth), parseFloat(cs.borderBottomWidth), parseFloat(cs.borderLeftWidth)];
      const bStyles = [cs.borderTopStyle, cs.borderRightStyle, cs.borderBottomStyle, cs.borderLeftStyle];
      let maxBorderWcag = 0;
      for (let i = 0; i < 4; i++) {
        if (bWidths[i] > 0 && bStyles[i] !== "none") {
          const bRgb = toRgb(bColors[i], parBg);
          maxBorderWcag = Math.max(maxBorderWcag, wcag(bRgb, parBg), wcag(bRgb, selfBg));
        }
      }
      if (Math.max(bgWcag, maxBorderWcag) < 1.8 && results.controlBorderIssues.length < 8) {
        const lbl = (el.getAttribute("aria-label") || el.getAttribute("placeholder") || el.textContent || el.id || el.tagName).trim().slice(0, 28);
        results.controlBorderIssues.push(` + "`" + `${el.tagName.toLowerCase()} "${lbl}" border/fill contrast ${Math.max(bgWcag, maxBorderWcag).toFixed(2)}:1 (< 1.8:1)` + "`" + `);
      }
    }

    const isInteractive = el.matches("button, a[href], input:not([type='hidden']), select, textarea, summary, [role='button'], [role='tab']");
    const isInlineProseLink = el.tagName === "A" && cs.display === "inline" && Boolean(el.closest("p, li, dd, blockquote, td"));
    if (isInteractive && !isDisabled && !isInlineProseLink) {
      const lbl = (el.getAttribute("aria-label") || el.getAttribute("placeholder") || el.textContent || el.id || el.tagName).trim().replace(/\s+/g, " ").slice(0, 28);
      if (isTouch) {
        if (r.width < 43.5 || r.height < 43.5) {
          results.smallTargets.push(` + "`" + `${el.tagName.toLowerCase()} "${lbl}" is ${Math.round(r.width)}x${Math.round(r.height)}px (< 44x44px touch target)` + "`" + `);
        }
      } else if (r.width < 19.5 || r.height < 19.5) {
        results.smallTargets.push(` + "`" + `${el.tagName.toLowerCase()} "${lbl}" is ${Math.round(r.width)}x${Math.round(r.height)}px (< 20x20px click target)` + "`" + `);
      }
    }

    if (viewportWidth <= 480 && !isDisabled && !el.readOnly) {
      const isZoomInput = el.matches("input:not([type='hidden']):not([type='checkbox']):not([type='radio']):not([type='range']):not([type='submit']):not([type='button']):not([type='reset']):not([type='file']):not([type='color']), textarea, select");
      if (isZoomInput) {
        const fs = parseFloat(cs.fontSize || "16");
        if (fs < 15.9) {
          const lbl = (el.getAttribute("aria-label") || el.getAttribute("placeholder") || el.id || el.tagName).trim().slice(0, 24);
          results.iosZoomInputs.push(` + "`" + `${el.tagName.toLowerCase()} "${lbl}" font-size ${fs.toFixed(1)}px (< 16px triggers iOS zoom)` + "`" + `);
        }
      }
    }

    if (el.matches("button, a.btn, a.button, a[class*='btn'], a[class*='cta'], [role='button'], [role='tab'], .nav-tab, .filter-pill")) {
      const labelTxt = (el.textContent || "").trim().replace(/\s+/g, " ");
      if (labelTxt.length > 0 && labelTxt.length <= 48) {
        const fs = parseFloat(cs.fontSize || "14");
        const walker = document.createTreeWalker(el, NodeFilter.SHOW_TEXT, null);
        const lineMids = [];
        let node;
        while ((node = walker.nextNode())) {
          if (!node.textContent.trim()) continue;
          const par = node.parentElement;
          if (!par || par.closest("svg") || par.closest("[hidden]") || getComputedStyle(par).display === "none") continue;
          const rng = document.createRange();
          rng.selectNodeContents(node);
          for (const cr of rng.getClientRects()) {
            if (cr.width > 1 && cr.height > 1) {
              const mid = 0.5 * (cr.top + cr.bottom);
              if (!lineMids.some((m) => Math.abs(m - mid) < Math.max(8, fs * 0.65))) {
                lineMids.push(mid);
              }
            }
          }
        }
        if (lineMids.length > 1 && results.wrappedButtons.length < 6) {
          results.wrappedButtons.push(` + "`" + `"${labelTxt.slice(0, 28)}" wrapped across ${lineMids.length} lines` + "`" + `);
        }
      }
    }

    if (el.matches("p, blockquote, dd, li:not(:has(p, ul, ol))")) {
      const txt = (el.textContent || "").trim().replace(/\s+/g, " ");
      if (txt.length >= 140 && results.wideProse.length < 6) {
        ctx.font = cs.font || ` + "`" + `${cs.fontWeight} ${cs.fontSize} ${cs.fontFamily}` + "`" + `;
        const chPx = ctx.measureText("0").width || parseFloat(cs.fontSize || "16") * 0.55;
        const chWidth = r.width / chPx;
        if (chWidth > 82.0) {
          results.wideProse.push(` + "`" + `"${txt.slice(0, 28)}..." spans ${Math.round(chWidth)}ch (> 82ch)` + "`" + `);
        }
      }
    }

    if (!isDisabled) {
      let hasDirectText = false;
      for (const child of el.childNodes) {
        if (child.nodeType === 3 && child.textContent.trim().length > 0) {
          hasDirectText = true;
          break;
        }
      }
      if (hasDirectText && !el.closest("svg")) {
        const snippet = el.textContent.trim().replace(/\s+/g, " ").slice(0, 28);
        if (snippet && !checkedText.has(el)) {
          checkedText.add(el);
          const fs = parseFloat(cs.fontSize || "14");
          const fw = parseInt(cs.fontWeight || "400", 10);
          const isLarge = fs >= 24 || (fs >= 18.66 && fw >= 700);
          const minWcag = isLarge ? 3.0 : 4.5;
          const minLc = isLarge ? 30.0 : 38.0;

          const bg = compositeBg(el);
          const rawFg = toRgb(cs.color, bg);
          const fg = op < 0.999
            ? [
                Math.round(rawFg[0] * op + bg[0] * (1 - op)),
                Math.round(rawFg[1] * op + bg[1] * (1 - op)),
                Math.round(rawFg[2] * op + bg[2] * (1 - op)),
              ]
            : rawFg;
          const ratio = wcag(fg, bg);
          const lc = apcaLc(fg, bg);
          const absLc = Math.abs(lc);
          if ((ratio < minWcag || absLc < minLc) && results.contrastIssues.length < 10) {
            const sev = ratio < 3.0 || absLc < 28.0 ? "ERROR" : "WARN";
            results.contrastIssues.push({
              sev,
              desc: ` + "`" + `"${snippet}" contrast ${ratio.toFixed(2)}:1 (< ${minWcag.toFixed(1)}:1) / APCA Lc ${lc >= 0 ? "+" : ""}${lc.toFixed(1)} at ${fs}px` + "`" + `,
            });
          }
        }
      }
    }
  }

  for (const parent of document.querySelectorAll("body, body *")) {
    if (parent.tagName === "SVG" || parent.closest("svg") || parent.closest("[hidden]") || parent.closest("dialog:not([open])")) continue;
    const pcs = getComputedStyle(parent);
    if (pcs.display === "none" || pcs.visibility === "hidden" || parseFloat(pcs.opacity || "1") < 0.05) continue;

    const kids = [];
    for (const ch of parent.children) {
      if (ch.tagName === "SVG" || ch.tagName === "COL" || ch.tagName === "COLGROUP") continue;
      const cs = getComputedStyle(ch);
      if (cs.display === "none" || cs.display === "inline" || cs.visibility === "hidden") continue;
      if (parseFloat(cs.opacity || "1") < 0.05) continue;
      if (cs.position !== "static" && cs.position !== "relative") continue;
      const r = ch.getBoundingClientRect();
      if (r.width < 2 || r.height < 2) continue;
      kids.push({ el: ch, r, cs });
    }
    for (let i = 0; i < kids.length && results.overlaps.length < 8; i++) {
      for (let j = i + 1; j < kids.length && results.overlaps.length < 8; j++) {
        const a = kids[i].r;
        const b = kids[j].r;
        const ox = Math.min(a.right, b.right) - Math.max(a.left, b.left);
        const oy = Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top);
        if (ox > 6 && oy > 6) {
          const nameA = ` + "`" + `${kids[i].el.tagName.toLowerCase()}${kids[i].el.id ? "#" + kids[i].el.id : ""}` + "`" + `;
          const nameB = ` + "`" + `${kids[j].el.tagName.toLowerCase()}${kids[j].el.id ? "#" + kids[j].el.id : ""}` + "`" + `;
          results.overlaps.push(` + "`" + `${nameA} overlaps sibling ${nameB} (${Math.round(ox)}x${Math.round(oy)}px)` + "`" + `);
          continue;
        }
        if (kids[i].cs.overflowY === "visible" && kids[i].el.scrollHeight > kids[i].el.clientHeight + 6) {
          for (const desc of kids[i].el.querySelectorAll("*")) {
            const dcs = getComputedStyle(desc);
            if (dcs.display === "none" || dcs.position === "absolute" || dcs.position === "fixed") continue;
            const dr = desc.getBoundingClientRect();
            const dox = Math.min(dr.right, b.right) - Math.max(dr.left, b.left);
            const doy = Math.min(dr.bottom, b.bottom) - Math.max(dr.top, b.top);
            if (dox > 6 && doy > 6) {
              const nameA = ` + "`" + `${kids[i].el.tagName.toLowerCase()}${kids[i].el.id ? "#" + kids[i].el.id : ""}` + "`" + `;
              const nameB = ` + "`" + `${kids[j].el.tagName.toLowerCase()}${kids[j].el.id ? "#" + kids[j].el.id : ""}` + "`" + `;
              results.overlaps.push(` + "`" + `${nameA} content overflows onto sibling ${nameB} (${Math.round(dox)}x${Math.round(doy)}px)` + "`" + `);
              break;
            }
          }
        }
      }
    }
  }

  for (const el of document.querySelectorAll(".empty-state, [data-empty-state]")) {
    const cs = getComputedStyle(el);
    if (cs.display === "none" || cs.visibility === "hidden") continue;
    if (effectiveOpacity(el) < 0.05) continue;
    if (el.closest("[hidden]") || el.closest("dialog:not([open])")) continue;
    const r = el.getBoundingClientRect();
    if (r.width < 1 || r.height < 1) continue;
    const parent = el.parentElement;
    if (!parent) continue;
    const pcs = getComputedStyle(parent);
    if (pcs.display !== "grid" && pcs.display !== "inline-grid") continue;
    const cols = (pcs.gridTemplateColumns || "")
      .trim()
      .split(/\s+/)
      .filter((t) => t && t !== "none" && !t.startsWith("["));
    if (cols.length < 2) continue;
    const pr = parent.getBoundingClientRect();
    const spansFull =
      cs.gridColumnEnd === "-1" ||
      /^span\s+\d+/.test(cs.gridColumnStart || "") ||
      /^span\s+\d+/.test(cs.gridColumnEnd || "");
    const elCenter = 0.5 * (r.left + r.right);
    const parCenter = 0.5 * (pr.left + pr.right);
    const isCentered = Math.abs(elCenter - parCenter) <= Math.max(16, pr.width * 0.05);
    if (pr.width > 0 && r.width < pr.width * 0.6 && !(spansFull && isCentered) && results.unspannedEmptyStates.length < 6) {
      const idPart = el.id ? "#" + el.id : "";
      const clsPart = typeof el.className === "string" && el.className.trim()
        ? "." + el.className.trim().split(/\s+/)[0]
        : "";
      results.unspannedEmptyStates.push(
        ` + "`" + `${el.tagName.toLowerCase()}${idPart}${clsPart} width ${Math.round(r.width)}px in ${cols.length}-col grid (${Math.round(pr.width)}px); add grid-column: 1 / -1` + "`" + `
      );
    }
  }

  results.absRatio = results.flowCount > 0 ? results.absCount / results.flowCount : 0;
  return results;
}`

const focusBaselineJS = `() => {
  if (document.activeElement && document.activeElement !== document.body && typeof document.activeElement.blur === "function") {
    document.activeElement.blur();
  }
  window.__lilskilFocusBase = new WeakMap();
  for (const el of document.querySelectorAll("a[href], button:not(:disabled), input:not(:disabled):not([type='hidden']), select:not(:disabled), textarea:not(:disabled), summary, [tabindex]:not([tabindex='-1'])")) {
    const cs = getComputedStyle(el);
    window.__lilskilFocusBase.set(el, {
      outlineStyle: cs.outlineStyle,
      outlineWidth: cs.outlineWidth,
      outlineColor: cs.outlineColor,
      boxShadow: cs.boxShadow,
      borderTopColor: cs.borderTopColor,
      borderRightColor: cs.borderRightColor,
      borderBottomColor: cs.borderBottomColor,
      borderLeftColor: cs.borderLeftColor,
      borderTopWidth: cs.borderTopWidth,
    });
  }
}`

const focusActiveJS = `() => {
  const el = document.activeElement;
  if (!el || el === document.body || el === document.documentElement) return null;
  if (!el.matches(":focus-visible")) return { skipped: true };
  const base = window.__lilskilFocusBase ? window.__lilskilFocusBase.get(el) : null;
  const cs = getComputedStyle(el);
  const hasOutline = cs.outlineStyle !== "none" && parseFloat(cs.outlineWidth || "0") >= 1.0 && cs.outlineColor !== "rgba(0, 0, 0, 0)";
  const outlineChanged = hasOutline && (!base || cs.outlineStyle !== base.outlineStyle || cs.outlineWidth !== base.outlineWidth || cs.outlineColor !== base.outlineColor);
  const shadowChanged = cs.boxShadow !== "none" && (!base || cs.boxShadow !== base.boxShadow);
  const borderChanged = Boolean(base && (
    cs.borderTopColor !== base.borderTopColor
    || cs.borderRightColor !== base.borderRightColor
    || cs.borderBottomColor !== base.borderBottomColor
    || cs.borderLeftColor !== base.borderLeftColor
    || cs.borderTopWidth !== base.borderTopWidth
  ));
  const lbl = (el.getAttribute("aria-label") || el.getAttribute("placeholder") || el.textContent || el.id || el.tagName).trim().replace(/\s+/g, " ").slice(0, 28);
  return {
    skipped: false,
    ok: outlineChanged || shadowChanged || borderChanged,
    label: ` + "`" + `${el.tagName.toLowerCase()} "${lbl}"` + "`" + `,
  };
}`

type domAuditResult struct {
	OverflowPx           int      `json:"overflowPx"`
	OverflowCulprits     []string `json:"overflowCulprits"`
	BrokenAssets         []string `json:"brokenAssets"`
	HiddenVisible        []string `json:"hiddenVisible"`
	ClosedDialogsVisible []string `json:"closedDialogsVisible"`
	ContrastIssues       []struct {
		Sev  string `json:"sev"`
		Desc string `json:"desc"`
	} `json:"contrastIssues"`
	ControlBorderIssues  []string `json:"controlBorderIssues"`
	Overlaps             []string `json:"overlaps"`
	WrappedButtons       []string `json:"wrappedButtons"`
	WideProse            []string `json:"wideProse"`
	SmallTargets         []string `json:"smallTargets"`
	IOSZoomInputs        []string `json:"iosZoomInputs"`
	UnspannedEmptyStates []string `json:"unspannedEmptyStates"`
	AbsRatio             float64  `json:"absRatio"`
	AbsCount             int      `json:"absCount"`
	FlowCount            int      `json:"flowCount"`
}

type focusCheckResult struct {
	Skipped bool   `json:"skipped"`
	OK      bool   `json:"ok"`
	Label   string `json:"label"`
}

// findChromiumBinary locates a local Chromium, Chrome, or Playwright headless shell binary.
func findChromiumBinary() string {
	if env := strings.TrimSpace(os.Getenv("LILSKIL_CHROME")); env != "" {
		if st, err := os.Stat(env); err == nil && !st.IsDir() {
			return env
		}
	}
	for _, name := range []string{"google-chrome-stable", "google-chrome", "chromium", "chromium-browser", "chrome-headless-shell"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	home, _ := os.UserHomeDir()
	patterns := []string{
		"/opt/ms-playwright/chromium-*/chrome-linux*/chrome",
		"/opt/ms-playwright/chromium_headless_shell-*/chrome-headless-shell-linux*/chrome-headless-shell",
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"/Applications/Chromium.app/Contents/MacOS/Chromium",
	}
	if home != "" {
		patterns = append(patterns,
			filepath.Join(home, ".cache/ms-playwright/chromium-*/chrome-*/chrome"),
			filepath.Join(home, ".cache/ms-playwright/chromium_headless_shell-*/chrome-headless-shell-*/chrome-headless-shell"),
			filepath.Join(home, ".cache/puppeteer/chrome/*/chrome-*/chrome"),
		)
	}
	for _, pat := range patterns {
		matches, err := filepath.Glob(pat)
		if err != nil {
			continue
		}
		for i := len(matches) - 1; i >= 0; i-- {
			if st, err := os.Stat(matches[i]); err == nil && !st.IsDir() {
				return matches[i]
			}
		}
	}
	return ""
}

// maybeServeStatic serves a local HTML file or directory containing index.html on an ephemeral loopback port.
func maybeServeStatic(target string) (string, func(), bool) {
	if target == "" {
		return "", nil, false
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return "", nil, false
	}
	st, err := os.Stat(absTarget)
	if err != nil {
		return "", nil, false
	}
	var serveDir string
	entry := ""
	if !st.IsDir() {
		ext := strings.ToLower(filepath.Ext(absTarget))
		if ext != ".html" && ext != ".htm" {
			return "", nil, false
		}
		serveDir = filepath.Dir(absTarget)
		entry = filepath.Base(absTarget)
	} else {
		candidates := []string{
			absTarget,
			filepath.Join(absTarget, "dist"),
			filepath.Join(absTarget, "public"),
		}
		for _, c := range candidates {
			if idx, err := os.Stat(filepath.Join(c, "index.html")); err == nil && !idx.IsDir() {
				serveDir = c
				break
			}
		}
		if serveDir == "" {
			return "", nil, false
		}
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, false
	}
	srv := &http.Server{
		Handler:           http.FileServer(http.Dir(serveDir)),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		_ = srv.Serve(ln) // best-effort: stops cleanly on Shutdown/Close
	}()
	cleanup := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx) // best-effort: server teardown
		_ = ln.Close()        // best-effort: listener teardown
	}
	addr := ln.Addr().String()
	liveURL := "http://" + addr + "/"
	if entry != "" {
		liveURL += url.PathEscape(entry)
	}
	return liveURL, cleanup, true
}

func parseWidths(spec string) ([]int, error) {
	var out []int
	for _, part := range strings.Split(spec, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		w, err := strconv.Atoi(p)
		if err != nil || w < 240 {
			return nil, fmt.Errorf("invalid viewport width %q (expected integer >= 240)", p)
		}
		out = append(out, w)
	}
	if len(out) == 0 {
		return nil, errors.New("at least one viewport width required")
	}
	return out, nil
}

func parseColorSchemes(spec string) ([]string, error) {
	var out []string
	for _, part := range strings.Split(spec, ",") {
		s := strings.ToLower(strings.TrimSpace(part))
		switch s {
		case "":
			continue
		case "both":
			out = append(out, "dark", "light")
		case "current", "dark", "light":
			out = append(out, s)
		default:
			return nil, fmt.Errorf("invalid color scheme %q (expected current, dark, light, or both)", s)
		}
	}
	if len(out) == 0 {
		return []string{"current"}, nil
	}
	return out, nil
}

// cdpClient is a minimal RFC 6455 WebSocket JSON-RPC client for Chrome DevTools Protocol.
type cdpClient struct {
	conn          net.Conn
	br            *bufio.Reader
	mu            sync.Mutex
	nextID        int
	runtimeErrors []string
	loadEvents    int
}

func dialCDP(ctx context.Context, wsURL string) (*cdpClient, error) {
	u, err := url.Parse(wsURL)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "ws" {
		return nil, fmt.Errorf("unsupported CDP scheme %q", u.Scheme)
	}
	host := u.Host
	if !strings.Contains(host, ":") {
		host += ":80"
	}
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", host)
	if err != nil {
		return nil, err
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl) // best-effort: deadline hint
	}

	var keyBytes [16]byte
	if _, err := rand.Read(keyBytes[:]); err != nil {
		_ = conn.Close() // best-effort: cleanup on dial error
		return nil, err
	}
	wsKey := base64.StdEncoding.EncodeToString(keyBytes[:])
	reqPath := u.RequestURI()
	if reqPath == "" {
		reqPath = "/"
	}
	req := fmt.Sprintf(
		"GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n",
		reqPath, u.Host, wsKey,
	)
	if _, err := io.WriteString(conn, req); err != nil {
		_ = conn.Close() // best-effort: cleanup on dial error
		return nil, err
	}

	br := bufio.NewReaderSize(conn, 64*1024)
	statusLine, err := br.ReadString('\n')
	if err != nil {
		_ = conn.Close() // best-effort: cleanup on dial error
		return nil, err
	}
	if !strings.Contains(statusLine, "101") {
		_ = conn.Close() // best-effort: cleanup on dial error
		return nil, fmt.Errorf("websocket handshake rejected: %s", strings.TrimSpace(statusLine))
	}

	sum := sha1.Sum([]byte(wsKey + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	wantAccept := base64.StdEncoding.EncodeToString(sum[:])
	gotAccept := ""
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			_ = conn.Close() // best-effort: cleanup on dial error
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		if colon := strings.IndexByte(line, ':'); colon > 0 {
			k := strings.ToLower(strings.TrimSpace(line[:colon]))
			v := strings.TrimSpace(line[colon+1:])
			if k == "sec-websocket-accept" {
				gotAccept = v
			}
		}
	}
	if gotAccept != wantAccept {
		_ = conn.Close() // best-effort: cleanup on dial error
		return nil, fmt.Errorf("websocket accept mismatch: got %q want %q", gotAccept, wantAccept)
	}
	return &cdpClient{conn: conn, br: br}, nil
}

func (c *cdpClient) close() {
	_ = c.writeFrame(0x8, nil) // best-effort: graceful close frame
	_ = c.conn.Close()         // best-effort: socket teardown
}

func (c *cdpClient) writeFrame(opcode byte, payload []byte) error {
	var header []byte
	header = append(header, 0x80|opcode)
	n := len(payload)
	switch {
	case n <= 125:
		header = append(header, 0x80|byte(n))
	case n <= 65535:
		header = append(header, 0x80|126, byte(n>>8), byte(n))
	default:
		header = append(header, 0x80|127)
		var lenBuf [8]byte
		binary.BigEndian.PutUint64(lenBuf[:], uint64(n))
		header = append(header, lenBuf[:]...)
	}
	var mask [4]byte
	if _, err := rand.Read(mask[:]); err != nil {
		return err
	}
	header = append(header, mask[:]...)
	frame := make([]byte, len(header)+n)
	copy(frame, header)
	for i := 0; i < n; i++ {
		frame[len(header)+i] = payload[i] ^ mask[i%4]
	}
	_, err := c.conn.Write(frame)
	return err
}

func (c *cdpClient) writeText(payload []byte) error {
	return c.writeFrame(0x1, payload)
}

func (c *cdpClient) readMessage() ([]byte, error) {
	var msg []byte
	inFrag := false
	for {
		var hdr [2]byte
		if _, err := io.ReadFull(c.br, hdr[:]); err != nil {
			return nil, err
		}
		fin := (hdr[0] & 0x80) != 0
		opcode := hdr[0] & 0x0f
		masked := (hdr[1] & 0x80) != 0
		plen := uint64(hdr[1] & 0x7f)
		switch plen {
		case 126:
			var ext [2]byte
			if _, err := io.ReadFull(c.br, ext[:]); err != nil {
				return nil, err
			}
			plen = uint64(binary.BigEndian.Uint16(ext[:]))
		case 127:
			var ext [8]byte
			if _, err := io.ReadFull(c.br, ext[:]); err != nil {
				return nil, err
			}
			plen = binary.BigEndian.Uint64(ext[:])
		}
		if plen > 64*1024*1024 {
			return nil, fmt.Errorf("websocket frame too large: %d bytes", plen)
		}
		var mask [4]byte
		if masked {
			if _, err := io.ReadFull(c.br, mask[:]); err != nil {
				return nil, err
			}
		}
		payload := make([]byte, plen)
		if plen > 0 {
			if _, err := io.ReadFull(c.br, payload); err != nil {
				return nil, err
			}
			if masked {
				for i := range payload {
					payload[i] ^= mask[i%4]
				}
			}
		}
		switch opcode {
		case 0x8:
			return nil, io.EOF
		case 0x9:
			_ = c.writeFrame(0xA, payload) // best-effort: pong reply
			continue
		case 0xA:
			continue
		case 0x1, 0x2:
			msg = append(msg, payload...)
			if fin {
				return msg, nil
			}
			inFrag = true
		case 0x0:
			if !inFrag {
				return nil, errors.New("unexpected websocket continuation frame")
			}
			msg = append(msg, payload...)
			if fin {
				return msg, nil
			}
		}
	}
}

type cdpEnvelope struct {
	ID     int             `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (c *cdpClient) recordEvent(method string, params json.RawMessage) {
	switch method {
	case "Page.loadEventFired":
		c.loadEvents++
	case "Runtime.exceptionThrown":
		var p struct {
			ExceptionDetails struct {
				Text      string `json:"text"`
				Exception struct {
					Description string `json:"description"`
				} `json:"exception"`
			} `json:"exceptionDetails"`
		}
		if json.Unmarshal(params, &p) == nil {
			msg := strings.TrimSpace(p.ExceptionDetails.Exception.Description)
			if msg == "" {
				msg = strings.TrimSpace(p.ExceptionDetails.Text)
			}
			if msg != "" {
				if len(msg) > 180 {
					msg = msg[:180]
				}
				c.runtimeErrors = append(c.runtimeErrors, msg)
			}
		}
	case "Runtime.consoleAPICalled":
		var p struct {
			Type string `json:"type"`
			Args []struct {
				Value       any    `json:"value"`
				Description string `json:"description"`
			} `json:"args"`
		}
		if json.Unmarshal(params, &p) == nil && p.Type == "error" {
			var parts []string
			for _, a := range p.Args {
				if a.Description != "" {
					parts = append(parts, a.Description)
				} else if a.Value != nil {
					parts = append(parts, fmt.Sprint(a.Value))
				}
			}
			if len(parts) > 0 {
				msg := strings.Join(parts, " ")
				if len(msg) > 180 {
					msg = msg[:180]
				}
				c.runtimeErrors = append(c.runtimeErrors, msg)
			}
		}
	}
}

func (c *cdpClient) call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if dl, ok := ctx.Deadline(); ok {
		_ = c.conn.SetDeadline(dl) // best-effort: keep deadline synced with caller context
	}
	c.nextID++
	id := c.nextID
	req := map[string]any{
		"id":     id,
		"method": method,
	}
	if params != nil {
		req["params"] = params
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	if err := c.writeText(raw); err != nil {
		return nil, err
	}
	for {
		msg, err := c.readMessage()
		if err != nil {
			return nil, err
		}
		var env cdpEnvelope
		if err := json.Unmarshal(msg, &env); err != nil {
			continue
		}
		if env.ID == 0 {
			c.recordEvent(env.Method, env.Params)
			continue
		}
		if env.ID != id {
			continue
		}
		if env.Error != nil {
			return nil, fmt.Errorf("CDP %s error %d: %s", method, env.Error.Code, env.Error.Message)
		}
		return env.Result, nil
	}
}

func (c *cdpClient) waitForLoad(ctx context.Context, prevLoads int, waitMS int) error {
	deadline := time.Now().Add(6 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	for time.Now().Before(deadline) {
		if c.loadEvents > prevLoads {
			break
		}
		pollCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
		res, err := c.call(pollCtx, "Runtime.evaluate", map[string]any{
			"expression":    "document.readyState",
			"returnByValue": true,
		})
		cancel()
		if err == nil {
			var evalResp struct {
				Result struct {
					Value string `json:"value"`
				} `json:"result"`
			}
			if json.Unmarshal(res, &evalResp) == nil && evalResp.Result.Value == "complete" {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if waitMS > 0 {
		time.Sleep(time.Duration(waitMS) * time.Millisecond)
	}
	return nil
}

func (c *cdpClient) evalJSON(ctx context.Context, expr string, dest any) error {
	res, err := c.call(ctx, "Runtime.evaluate", map[string]any{
		"expression":    expr,
		"returnByValue": true,
		"awaitPromise":  true,
	})
	if err != nil {
		return err
	}
	var env struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(res, &env); err != nil {
		return err
	}
	if env.ExceptionDetails != nil {
		return fmt.Errorf("JS eval exception: %s", env.ExceptionDetails.Text)
	}
	if len(env.Result.Value) == 0 || string(env.Result.Value) == "null" {
		return nil
	}
	return json.Unmarshal(env.Result.Value, dest)
}

func launchChromiumCDP(ctx context.Context, chromeBin string) (*cdpClient, func(), error) {
	userDataDir, err := os.MkdirTemp("", "lilskil-cdp-*")
	if err != nil {
		return nil, nil, err
	}
	args := []string{
		"--disable-gpu",
		"--no-sandbox",
		"--disable-dev-shm-usage",
		"--remote-debugging-port=0",
		"--user-data-dir=" + userDataDir,
		"--no-first-run",
		"--no-default-browser-check",
		"--mute-audio",
		"--disable-background-networking",
	}
	if !strings.Contains(strings.ToLower(filepath.Base(chromeBin)), "headless-shell") {
		args = append(args, "--headless=new")
	}
	args = append(args, "about:blank")

	cmd := exec.CommandContext(ctx, chromeBin, args...)
	var errBuf syncBuffer
	cmd.Stderr = &errBuf
	cmd.Stdout = io.Discard
	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(userDataDir) // best-effort: temp dir cleanup
		return nil, nil, err
	}

	cleanup := func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill() // best-effort: browser shutdown
		}
		_ = cmd.Wait()                // best-effort: reap child
		_ = os.RemoveAll(userDataDir) // best-effort: temp dir cleanup
	}

	portFile := filepath.Join(userDataDir, "DevToolsActivePort")
	var port int
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(portFile); err == nil {
			first := strings.TrimSpace(strings.SplitN(string(b), "\n", 2)[0])
			if p, err := strconv.Atoi(first); err == nil && p > 0 {
				port = p
				break
			}
		}
		errTxt := errBuf.String()
		if idx := strings.Index(errTxt, "DevTools listening on ws://127.0.0.1:"); idx >= 0 {
			rest := errTxt[idx+len("DevTools listening on ws://127.0.0.1:"):]
			if slash := strings.IndexByte(rest, '/'); slash > 0 {
				if p, err := strconv.Atoi(rest[:slash]); err == nil && p > 0 {
					port = p
					break
				}
			}
		}
		time.Sleep(40 * time.Millisecond)
	}
	if port == 0 {
		cleanup()
		return nil, nil, fmt.Errorf("chromium did not expose DevTools port: %s", strings.TrimSpace(errBuf.String()))
	}

	pageWS, err := findOrCreatePageWS(ctx, port)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	client, err := dialCDP(ctx, pageWS)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	return client, func() {
		client.close()
		cleanup()
	}, nil
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func findOrCreatePageWS(ctx context.Context, port int) (string, error) {
	httpClient := &http.Client{Timeout: 3 * time.Second}
	listURL := fmt.Sprintf("http://127.0.0.1:%d/json/list", port)
	for attempt := 0; attempt < 10; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, listURL, nil)
		if err != nil {
			return "", err
		}
		resp, err := httpClient.Do(req)
		if err == nil {
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close() // best-effort: close HTTP body
			var targets []struct {
				Type                 string `json:"type"`
				WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
			}
			if json.Unmarshal(body, &targets) == nil {
				for _, t := range targets {
					if t.Type == "page" && t.WebSocketDebuggerURL != "" {
						return t.WebSocketDebuggerURL, nil
					}
				}
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	newReq, err := http.NewRequestWithContext(ctx, http.MethodPut, fmt.Sprintf("http://127.0.0.1:%d/json/new?about:blank", port), nil)
	if err != nil {
		return "", err
	}
	resp, err := httpClient.Do(newReq)
	if err != nil {
		return "", err
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close() // best-effort: close HTTP body
	var t struct {
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	if err := json.Unmarshal(body, &t); err != nil || t.WebSocketDebuggerURL == "" {
		return "", fmt.Errorf("could not obtain CDP page target: %s", strings.TrimSpace(string(body)))
	}
	return t.WebSocketDebuggerURL, nil
}

func runLiveCDPCheck(rawURL, widthsCSV, schemesCSV, screenshotsDir string, waitMS int, maxAbsRatio float64) ([]output.Finding, bool, []string) {
	chromeBin := findChromiumBinary()
	if chromeBin == "" {
		return []output.Finding{{
			RuleID:   "CHROMIUM_UNAVAILABLE",
			Severity: output.SeverityInfo,
			Message:  fmt.Sprintf("Headless Chromium not found; skipping live rendered check for %s (install chromium/google-chrome, set LILSKIL_CHROME, or pass --static-only)", rawURL),
		}}, false, nil
	}

	widths, err := parseWidths(widthsCSV)
	if err != nil {
		return []output.Finding{{
			RuleID:   "CHROMIUM_RENDER_ERROR",
			Severity: output.SeverityError,
			Message:  err.Error(),
		}}, false, nil
	}
	schemes, err := parseColorSchemes(schemesCSV)
	if err != nil {
		return []output.Finding{{
			RuleID:   "CHROMIUM_RENDER_ERROR",
			Severity: output.SeverityError,
			Message:  err.Error(),
		}}, false, nil
	}

	totalTimeout := time.Duration(len(widths)*len(schemes)*(waitMS+5000))*time.Millisecond + 15*time.Second
	ctx, cancel := context.WithTimeout(context.Background(), totalTimeout)
	defer cancel()

	client, cleanup, err := launchChromiumCDP(ctx, chromeBin)
	if err != nil {
		return []output.Finding{{
			RuleID:   "CHROMIUM_RENDER_ERROR",
			Severity: output.SeverityWarning,
			Message:  fmt.Sprintf("Headless Chromium CDP startup failed for %s: %v", rawURL, err),
		}}, true, nil
	}
	defer cleanup()

	_, _ = client.call(ctx, "Page.enable", nil)    // best-effort: domain enable
	_, _ = client.call(ctx, "Runtime.enable", nil) // best-effort: domain enable
	_, _ = client.call(ctx, "DOM.enable", nil)     // best-effort: domain enable

	if screenshotsDir != "" {
		if err := os.MkdirAll(screenshotsDir, 0o755); err != nil {
			return []output.Finding{{
				RuleID:   "CHROMIUM_RENDER_ERROR",
				Severity: output.SeverityWarning,
				Message:  fmt.Sprintf("Cannot create screenshots directory %s: %v", screenshotsDir, err),
			}}, true, nil
		}
	}

	var findings []output.Finding
	var savedShots []string
	seenRuntimeErrs := make(map[string]bool)

	for _, scheme := range schemes {
		if scheme == "dark" || scheme == "light" {
			_, _ = client.call(ctx, "Emulation.setEmulatedMedia", map[string]any{ // best-effort: scheme emulation
				"features": []map[string]string{{"name": "prefers-color-scheme", "value": scheme}},
			})
		} else {
			_, _ = client.call(ctx, "Emulation.setEmulatedMedia", map[string]any{ // best-effort: reset emulation
				"features": []map[string]string{},
			})
		}

		focusCheckedThisScheme := false
		for i, w := range widths {
			isTouch := w <= 480
			_, err = client.call(ctx, "Emulation.setDeviceMetricsOverride", map[string]any{
				"width":             w,
				"height":            900,
				"deviceScaleFactor": 1,
				"mobile":            isTouch,
			})
			if err != nil {
				findings = append(findings, output.Finding{
					RuleID:   "CHROMIUM_RENDER_ERROR",
					Severity: output.SeverityWarning,
					File:     rawURL,
					Message:  fmt.Sprintf("viewport %dpx override failed: %v", w, err),
				})
				continue
			}
			_, _ = client.call(ctx, "Emulation.setTouchEmulationEnabled", map[string]any{ // best-effort: touch emulation
				"enabled": isTouch,
			})

			prevLoads := client.loadEvents
			client.runtimeErrors = nil
			if _, err := client.call(ctx, "Page.navigate", map[string]any{"url": rawURL}); err != nil {
				findings = append(findings, output.Finding{
					RuleID:   "CHROMIUM_RENDER_ERROR",
					Severity: output.SeverityWarning,
					File:     rawURL,
					Message:  fmt.Sprintf("navigation failed at %dpx: %v", w, err),
				})
				continue
			}
			_ = client.waitForLoad(ctx, prevLoads, waitMS) // best-effort: readyState fallback handled inside

			tag := fmt.Sprintf("%dpx", w)
			if len(schemes) > 1 || scheme != "current" {
				tag = fmt.Sprintf("%dpx/%s", w, scheme)
			}

			for _, reMsg := range client.runtimeErrors {
				if seenRuntimeErrs[reMsg] {
					continue
				}
				seenRuntimeErrs[reMsg] = true
				findings = append(findings, output.Finding{
					RuleID:   "RUNTIME_ERROR",
					Severity: output.SeverityError,
					File:     rawURL,
					Line:     1,
					Message:  fmt.Sprintf("[%s] %s", tag, reMsg),
				})
			}

			evalExpr := fmt.Sprintf("(%s)({isTouch: %t, viewportWidth: %d})", domAuditJS, isTouch, w)
			var res domAuditResult
			if err := client.evalJSON(ctx, evalExpr, &res); err != nil {
				findings = append(findings, output.Finding{
					RuleID:   "CHROMIUM_RENDER_ERROR",
					Severity: output.SeverityWarning,
					File:     rawURL,
					Message:  fmt.Sprintf("[%s] DOM audit failed: %v", tag, err),
				})
				continue
			}

			if res.OverflowPx > 1 {
				culp := ""
				if len(res.OverflowCulprits) > 0 {
					culp = " culprits: " + strings.Join(res.OverflowCulprits, ", ")
				}
				findings = append(findings, output.Finding{
					RuleID:   "HORIZONTAL_OVERFLOW",
					Severity: output.SeverityError,
					File:     rawURL,
					Line:     1,
					Message:  fmt.Sprintf("[%s] Horizontal overflow of %dpx.%s", tag, res.OverflowPx, culp),
				})
			}
			for _, a := range res.BrokenAssets {
				findings = append(findings, output.Finding{
					RuleID: "BROKEN_ASSET", Severity: output.SeverityError, File: rawURL, Line: 1,
					Message: fmt.Sprintf("[%s] Broken image asset: %s", tag, a),
				})
			}
			for _, h := range res.HiddenVisible {
				findings = append(findings, output.Finding{
					RuleID: "HIDDEN_ATTR_VISIBLE", Severity: output.SeverityError, File: rawURL, Line: 1,
					Message: fmt.Sprintf("[%s] Element with [hidden] rendered visibly: %s", tag, h),
				})
			}
			for _, d := range res.ClosedDialogsVisible {
				findings = append(findings, output.Finding{
					RuleID: "CLOSED_DIALOG_VISIBLE", Severity: output.SeverityError, File: rawURL, Line: 1,
					Message: fmt.Sprintf("[%s] Closed <dialog> rendered visibly: %s", tag, d),
				})
			}
			for _, c := range res.ContrastIssues {
				sev := output.SeverityWarning
				if c.Sev == "ERROR" {
					sev = output.SeverityError
				}
				findings = append(findings, output.Finding{
					RuleID: "WCAG_AA_CONTRAST", Severity: sev, File: rawURL, Line: 1,
					Message: fmt.Sprintf("[%s] %s", tag, c.Desc),
				})
			}
			for _, cb := range res.ControlBorderIssues {
				findings = append(findings, output.Finding{
					RuleID: "CONTROL_BORDER_LOW_CONTRAST", Severity: output.SeverityWarning, File: rawURL, Line: 1,
					Message: fmt.Sprintf("[%s] %s", tag, cb),
				})
			}
			for _, st := range res.SmallTargets {
				sev := output.SeverityWarning
				if isTouch {
					sev = output.SeverityError
				}
				findings = append(findings, output.Finding{
					RuleID: "TOUCH_TARGET_SMALL", Severity: sev, File: rawURL, Line: 1,
					Message: fmt.Sprintf("[%s] %s", tag, st),
				})
			}
			for _, zi := range res.IOSZoomInputs {
				findings = append(findings, output.Finding{
					RuleID: "IOS_INPUT_ZOOM_TRAP", Severity: output.SeverityError, File: rawURL, Line: 1,
					Message: fmt.Sprintf("[%s] %s", tag, zi),
				})
			}
			for _, wb := range res.WrappedButtons {
				findings = append(findings, output.Finding{
					RuleID: "BUTTON_LABEL_WRAPPED", Severity: output.SeverityWarning, File: rawURL, Line: 1,
					Message: fmt.Sprintf("[%s] %s", tag, wb),
				})
			}
			for _, wp := range res.WideProse {
				findings = append(findings, output.Finding{
					RuleID: "PROSE_LINE_TOO_WIDE", Severity: output.SeverityWarning, File: rawURL, Line: 1,
					Message: fmt.Sprintf("[%s] %s", tag, wp),
				})
			}
			for _, ov := range res.Overlaps {
				findings = append(findings, output.Finding{
					RuleID: "ELEMENT_OVERLAP", Severity: output.SeverityError, File: rawURL, Line: 1,
					Message: fmt.Sprintf("[%s] %s", tag, ov),
				})
			}
			for _, es := range res.UnspannedEmptyStates {
				findings = append(findings, output.Finding{
					RuleID: "GRID_EMPTY_STATE_UNSPANNED", Severity: output.SeverityWarning, File: rawURL, Line: 1,
					Message: fmt.Sprintf("[%s] %s", tag, es),
				})
			}
			if res.FlowCount >= 12 && maxAbsRatio > 0 && res.AbsRatio > maxAbsRatio {
				findings = append(findings, output.Finding{
					RuleID: "ABSOLUTE_COORD_CHEAT", Severity: output.SeverityWarning, File: rawURL, Line: 1,
					Message: fmt.Sprintf("[%s] High position:absolute ratio %.2f (%d/%d > %.2f)", tag, res.AbsRatio, res.AbsCount, res.FlowCount, maxAbsRatio),
				})
			}

			// Keyboard Tab focus-ring verification on desktop width
			if !focusCheckedThisScheme && (w >= 768 || i == len(widths)-1) {
				focusCheckedThisScheme = true
				_, _ = client.call(ctx, "Runtime.evaluate", map[string]any{"expression": "(" + focusBaselineJS + ")()"}) // best-effort: focus baseline
				seenFocus := make(map[string]bool)
				for tab := 0; tab < 8; tab++ {
					_, _ = client.call(ctx, "Input.dispatchKeyEvent", map[string]any{ // best-effort: Tab keyDown
						"type":                  "keyDown",
						"key":                   "Tab",
						"code":                  "Tab",
						"windowsVirtualKeyCode": 9,
						"nativeVirtualKeyCode":  9,
					})
					_, _ = client.call(ctx, "Input.dispatchKeyEvent", map[string]any{ // best-effort: Tab keyUp
						"type":                  "keyUp",
						"key":                   "Tab",
						"code":                  "Tab",
						"windowsVirtualKeyCode": 9,
						"nativeVirtualKeyCode":  9,
					})
					var fc *focusCheckResult
					if err := client.evalJSON(ctx, "("+focusActiveJS+")()", &fc); err != nil || fc == nil || fc.Skipped {
						continue
					}
					if seenFocus[fc.Label] {
						break
					}
					seenFocus[fc.Label] = true
					if !fc.OK {
						findings = append(findings, output.Finding{
							RuleID:   "MISSING_FOCUS_RING",
							Severity: output.SeverityError,
							File:     rawURL,
							Line:     1,
							Message:  fmt.Sprintf("[%s] Keyboard focus indicator missing on %s", tag, fc.Label),
						})
					}
				}
			}

			if screenshotsDir != "" {
				shotName := fmt.Sprintf("render_%d.png", w)
				if len(schemes) > 1 || scheme != "current" {
					shotName = fmt.Sprintf("render_%d_%s.png", w, scheme)
				}
				shotPath := filepath.Join(screenshotsDir, shotName)
				shotRes, err := client.call(ctx, "Page.captureScreenshot", map[string]any{
					"format":                "png",
					"fromSurface":           true,
					"captureBeyondViewport": true,
				})
				if err == nil {
					var sr struct {
						Data string `json:"data"`
					}
					if json.Unmarshal(shotRes, &sr) == nil && sr.Data != "" {
						if imgBytes, err := base64.StdEncoding.DecodeString(sr.Data); err == nil {
							if os.WriteFile(shotPath, imgBytes, 0o644) == nil {
								savedShots = append(savedShots, shotPath)
							}
						}
					}
				}
			}
		}
	}

	return findings, true, savedShots
}
