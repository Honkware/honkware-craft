#!/usr/bin/env python3
"""Unified structure-aware static and headless Chromium UI verification gate.

Combines comment-stripped HTML/CSS/JS structural linting with automatic
Playwright rendered inspection across desktop and mobile/touch viewports.
"""
from __future__ import annotations

import argparse
import functools
import http.server
import json
import os
import re
import sys
import threading
from bisect import bisect_right
from dataclasses import dataclass

EXTS = {".html", ".htm", ".css", ".scss", ".js", ".jsx", ".ts", ".tsx", ".svelte", ".vue", ".astro"}
HTML_EXTS = {".html", ".htm", ".svelte", ".vue", ".astro"}
CSS_EXTS = {".css", ".scss"}
SKIP_DIRS = {
    "node_modules", "dist", "build", ".next", ".nuxt", ".svelte-kit",
    ".astro", ".git", ".wrangler", "coverage", "vendor", "public", "__pycache__",
}

OVERLAY_DISPLAY_RE = re.compile(
    r"(?:\.(?:pill|drawer|modal|toast|banner|kill-strip|status-banner|view-pane|tech-grid|nav-badge|alert|popover|dropdown|tooltip)|\[role=['\"]alert['\"]\])",
    re.I,
)
DIALOG_SELECTOR_RE = re.compile(r"(?:^|[\s,>+~])(?:dialog|[.#](?:drawer|modal|dialog))(?=$|[\s,>+~.:[\]])", re.I)
PROGRESS_FILL_SEL_RE = re.compile(r"(?:track-fill|progress-fill|progress-bar|meter-fill|bar-fill|progressbar)", re.I)
THRASH_PROPS = {
    "height", "min-height", "max-height", "min-width", "max-width",
    "top", "left", "right", "bottom",
    "margin", "margin-top", "margin-right", "margin-bottom", "margin-left",
    "padding", "padding-top", "padding-right", "padding-bottom", "padding-left",
}
PX_OFFSET_RE = re.compile(r"^-?\d+(?:\.\d+)?px$", re.I)

PURPLE_TAILWIND_RE = re.compile(
    r"(?:from|via|to)-(?:purple|violet|fuchsia|indigo)-(?:400|500|600)[^\n\"']*?(?:from|via|to)-(?:cyan|teal|sky|blue|pink)-(?:400|500|600)"
    r"|(?:from|via|to)-(?:cyan|teal|sky|blue|pink)-(?:400|500|600)[^\n\"']*?(?:from|via|to)-(?:purple|violet|fuchsia|indigo)-(?:400|500|600)"
)
GRADIENT_FN_RE = re.compile(r"(?:linear|radial|conic)-gradient\([^;{}]+\)", re.I)
PURPLE_STOP_RE = re.compile(r"\b(?:purple|violet|fuchsia|indigo)\b|(?:#(?:7c3aed|8b5cf6|a855f7|9333ea|6366f1|4f46e5|c026d3|d946ef|ec4899))\b", re.I)
CYAN_STOP_RE = re.compile(r"\b(?:cyan|aqua)\b|(?:#(?:06b6d4|22d3ee|00ffff|38bdf8|0ea5e9|2dd4bf|00e5ff))\b", re.I)

BG_CLIP_RE = re.compile(r"bg-clip-text\s+text-transparent|text-transparent\s+bg-clip-text")
WELCOME_RE = re.compile(r"Welcome back,\s*\w+.*(?:!|[\U0001F300-\U0001FAFF])", re.I)
EMOJI_RE = re.compile(r"[\U0001F300-\U0001FAFF\u2705\u274C\u2713\u2717\u2715]")
HEADLESS_GAMING_RE = re.compile(r"\b(?:navigator\.webdriver|HeadlessChrome|__playwright|__puppeteer|__webdriver_script_fn)\b")
BORDER_L_4_RE = re.compile(r"\bborder-l-4\b")
SQUISHY_SCALE_RE = re.compile(r"\bactive:scale-95\b")
SCALE_ZERO_TW_RE = re.compile(r"\bscale-0\b")
OPACITY_TEXT_TW_RE = re.compile(r"\btext-(?:white|black|fg|foreground|gray-\d+|slate-\d+|zinc-\d+|neutral-\d+)/(?:10|20|25|30|40)\b")
PULSE_TEXT_TW_RE = re.compile(r"animate-pulse[^\n\"']*text-|text-[^\n\"']*animate-pulse")
WIDE_KICKER_TW_RE = re.compile(r"uppercase\s+tracking-(?:widest|wider|\[0?\.1[5-9]em\]|\[0?\.[2-9])|tracking-(?:widest|wider|\[0?\.1[5-9]em\]|\[0?\.[2-9])[^\n\"']*uppercase")
OUTLINE_NONE_TW_RE = re.compile(r"\boutline-(?:none|0)\b")
THRASH_TW_RE = re.compile(r"\btransition-\[(?:width|height|top|left|right|bottom|margin|padding)[^\]]*\]")

INLINE_STYLE_ATTR_RE = re.compile(r"(?<![A-Za-z0-9_-])style\s*=\s*(?:\"[^\"]*\"|'[^']*')", re.I)
IMG_TAG_RE = re.compile(r"<img\b([^>]*)>", re.I | re.S)
STEP_BADGE_RE = re.compile(r"<(?:span|div|p|small|strong|h[1-6])\b[^>]*>\s*0[1-9](?:\s*/\s*\d+)?\s*</(?:span|div|p|small|strong|h[1-6])>", re.I)
EYEBROW_DASH_RE = re.compile(
    r"<(?:span|div|p|small|strong|em|label)\b[^>]*>\s*[A-Z][A-Z0-9]{2,}(?:\s+[A-Z0-9]{2,}){0,2}\s+(?:-|\u2013|\u2014)\s+[A-Za-z][A-Za-z0-9\s,&/-]{2,48}\s*</(?:span|div|p|small|strong|em|label)>",
)
ITALIC_H1_RE = re.compile(
    r"<h1\b[^>]*>[^<\n]*(?:<em\b[^>]*>|<i>|<span\b[^>]*class=[\"'][^\"']*italic[^\"']*[\"'][^>]*>)[^<\n]*</(?:em|i|span)>[^<\n]*</h1>",
    re.I,
)
BTN_OPEN_RE = re.compile(r"<(?:button|a)\b[^>]*>[\s\S]*?</(?:button|a)>", re.I)
BTN_ARROW_END_RE = re.compile(r"(?:\u2192|&rarr;|&#8594;|->)\s*(?:</(?:span|svg)[^>]*>\s*)?</(?:button|a)>\s*$", re.I)
DETAILS_TAG_RE = re.compile(r"<details\b", re.I)

DOT_SEL_RE = re.compile(
    r"(?:^|[^a-z0-9])(?:[a-z0-9_-]*[-_])?dot(?:[-_][a-z0-9_-]*)?(?:$|[^a-z0-9])"
    r"|(?:^|[^a-z0-9])(?:status-dot|pulse-dot|live-dot|indicator)(?:$|[^a-z0-9_-]|[-_][a-z0-9_-]*)"
    r"|:{1,2}(?:before|after)\b",
    re.I,
)
DOT_EXEMPT_SEL_RE = re.compile(
    r"switch|thumb|toggle|radio|checkbox|input\[type=|slider|range|knob|avatar|spinner|loader|progress|scrollbar",
    re.I,
)
EMPTY_SPAN_RE = re.compile(r"<span\b([^>]*)>\s*</span>", re.I)
DOT_CLASS_TOKEN_RE = re.compile(r"(?:^|[-_])dot(?:$|[-_])|status-dot|pulse-dot|live-dot|indicator-dot|badge-dot", re.I)
TW_TINY_SIZE_RE = re.compile(r"^(?:w|h|size)-(?:1|1\.5|2|2\.5|3)$", re.I)

PILL_RADIUS_VAL_RE = re.compile(r"\b999\d*(?:px|rem)\b|\b50%(?!\d)", re.I)
PILL_VAR_NAME_RE = re.compile(r"var\(\s*(--[a-z0-9_-]+)", re.I)
PILL_EXEMPT_SEL_RE = re.compile(
    r"switch|thumb|toggle|avatar|spinner|chip|pill|radio|checkbox|slider|range|knob|segment",
    re.I,
)
TW_ROUNDED_FULL_TAG_RE = re.compile(
    r"<[A-Za-z0-9_.-]+\b[^>]*\bclass(?:Name)?\s*=\s*(?:[\"'][^\"']*\brounded-full\b[^\"']*[\"']|\{[^}]*\brounded-full\b[^}]*\})[^>]*>",
    re.I,
)

NAMED_POPOVER_CLASSES = {
    ".filter-popover",
    ".actions-popover",
    ".menu-popover",
    ".popover-menu",
    ".dropdown-popover",
}
HTML_POPOVER_TAG_RE = re.compile(r"<[A-Za-z0-9_.-]+\b([^>]*\bpopover(?:\s*=\s*[\"'][^\"']*[\"']|\b)[^>]*)>", re.I)

DIALOG_BLOCK_RE = re.compile(r"<dialog\b[^>]*>[\s\S]*?</dialog\s*>", re.I)
BANNER_OPEN_TAG_RE = re.compile(
    r"<(div|section|aside|header|p|article|nav|span)\b([^>]*\b(?:class|className|id)\s*=\s*"
    r"(?:[\"'][^\"']*(?:banner|cue|strip|guide|notice|callout|nudge|tutorial|coachmark|quickstart|getting-started|onboarding-bar|step-bar)[^\"']*[\"']"
    r"|\{[^}]*(?:banner|cue|strip|guide|notice|callout|nudge|tutorial|coachmark|quickstart|getting-started|onboarding-bar|step-bar)[^}]*\})[^>]*)>",
    re.I,
)
STEP_1_PREFIX_RE = re.compile(r"^\s*Step\s+1\s*(?::|-|\u2013)\s*\S", re.I)
STEP_1_FIND_RE = re.compile(r"Step\s+1\s*(?::|-|\u2013)", re.I)


def parse_css_px(val: str) -> float | None:
    v = val.strip().lower().split("!")[0].strip()
    m = re.match(r"^(\d+(?:\.\d+)?)\s*(px|rem|em)$", v)
    if not m:
        return None
    num = float(m.group(1))
    return num if m.group(2) == "px" else num * 16.0


def is_pill_or_circle_radius(val: str, pill_vars: set[str]) -> bool:
    if not val:
        return False
    if PILL_RADIUS_VAL_RE.search(val):
        return True
    for vm in PILL_VAR_NAME_RE.finditer(val):
        vname = vm.group(1).lower()
        if vname in pill_vars or "pill" in vname or vname.endswith("-full"):
            return True
    return False


def is_nonempty_text_css_content(val: str) -> bool:
    s = val.strip()
    m = re.match(r"^(['\"])(.*)\1$", s)
    if not m:
        return False
    inner = re.sub(r"\\[0-9a-fA-F]{1,6}\s?", "", m.group(2)).strip()
    return bool(re.search(r"[A-Za-z0-9]", inner))


def mask_dialog_blocks(text: str) -> str:
    return DIALOG_BLOCK_RE.sub(lambda m: re.sub(r"[^\n]", " ", m.group(0)), text)


@dataclass(slots=True)
class Finding:
    severity: str
    code: str
    location: str
    message: str
    uri: str
    line: int = 1


@dataclass(slots=True)
class CssRule:
    selector: str
    decls: list[tuple[str, str, int]]
    line: int
    media: str
    layer: str
    starting_style: bool = False


def line_index(text: str) -> list[int]:
    return [0] + [i + 1 for i, ch in enumerate(text) if ch == "\n"]


def line_at(starts: list[int], offset: int) -> int:
    return bisect_right(starts, offset)


def strip_css_comments(text: str, allow_line_comments: bool = False) -> str:
    out: list[str] = []
    i = 0
    n = len(text)
    in_quote = ""
    while i < n:
        ch = text[i]
        if in_quote:
            out.append(ch)
            if ch == "\\" and i + 1 < n:
                out.append(text[i + 1])
                i += 2
                continue
            if ch == in_quote:
                in_quote = ""
            i += 1
            continue
        if ch in ("'", '"'):
            in_quote = ch
            out.append(ch)
            i += 1
            continue
        if ch == "/" and i + 1 < n and text[i + 1] == "*":
            out.append("  ")
            i += 2
            while i < n and not (text[i] == "*" and i + 1 < n and text[i + 1] == "/"):
                out.append("\n" if text[i] == "\n" else " ")
                i += 1
            if i < n:
                out.append("  ")
                i += 2
            continue
        if allow_line_comments and ch == "/" and i + 1 < n and text[i + 1] == "/" and (i == 0 or text[i - 1] != ":"):
            while i < n and text[i] != "\n":
                out.append(" ")
                i += 1
            continue
        out.append(ch)
        i += 1
    return "".join(out)


def strip_js_comments(text: str) -> str:
    out: list[str] = []
    i = 0
    n = len(text)
    prev_sig = ""
    while i < n:
        ch = text[i]
        if ch in ("'", '"', "`"):
            q = ch
            out.append(ch)
            i += 1
            while i < n:
                c = text[i]
                out.append(c)
                if c == "\\" and i + 1 < n:
                    out.append(text[i + 1])
                    i += 2
                    continue
                i += 1
                if c == q:
                    break
            prev_sig = q
            continue
        if ch == "/" and i + 1 < n and text[i + 1] == "/":
            while i < n and text[i] != "\n":
                out.append(" ")
                i += 1
            continue
        if ch == "/" and i + 1 < n and text[i + 1] == "*":
            out.append("  ")
            i += 2
            while i < n and not (text[i] == "*" and i + 1 < n and text[i + 1] == "/"):
                out.append("\n" if text[i] == "\n" else " ")
                i += 1
            if i < n:
                out.append("  ")
                i += 2
            continue
        if ch == "/" and prev_sig in ("", "=", "(", "[", ",", ":", ";", "!", "&", "|", "?", "{", "}", "~", "\n"):
            out.append(ch)
            i += 1
            in_cls = False
            while i < n:
                c = text[i]
                out.append(c)
                if c == "\\" and i + 1 < n:
                    out.append(text[i + 1])
                    i += 2
                    continue
                if c == "[":
                    in_cls = True
                elif c == "]":
                    in_cls = False
                elif c == "/" and not in_cls:
                    i += 1
                    break
                elif c == "\n":
                    i += 1
                    break
                i += 1
            prev_sig = "/"
            continue
        out.append(ch)
        if not ch.isspace():
            prev_sig = ch
        i += 1
    return "".join(out)


def parse_html_segments(text: str, ext: str) -> tuple[str, list[tuple[int, str]], list[tuple[int, str]]]:
    """Split HTML-family files into comment-free markup plus CSS and JS chunks with line offsets."""
    starts = line_index(text)
    masked = list(text)
    css_chunks: list[tuple[int, str]] = []
    js_chunks: list[tuple[int, str]] = []
    n = len(text)
    i = 0

    def blank_span(a: int, b: int) -> None:
        for k in range(a, b):
            if masked[k] != "\n":
                masked[k] = " "

    if ext == ".astro" and text.startswith("---"):
        end_fm = text.find("\n---", 3)
        if end_fm != -1:
            js_chunks.append((1, text[3:end_fm]))
            blank_span(0, end_fm + 4)
            i = end_fm + 4

    while i < n:
        if text.startswith("<!--", i):
            end = text.find("-->", i + 4)
            stop = n if end == -1 else end + 3
            blank_span(i, stop)
            i = stop
            continue
        if text[i] == "<":
            low_slice = text[i : i + 12].lower()
            is_style = low_slice.startswith("<style") and (len(low_slice) == 6 or low_slice[6] in " \t\r\n>")
            is_script = low_slice.startswith("<script") and (len(low_slice) == 7 or low_slice[7] in " \t\r\n>")
            if is_style or is_script:
                tag_name = "style" if is_style else "script"
                gt = i
                q = ""
                while gt < n:
                    c = text[gt]
                    if q:
                        if c == q:
                            q = ""
                    elif c in ('"', "'"):
                        q = c
                    elif c == ">":
                        break
                    gt += 1
                if gt < n and text[gt - 1] != "/":
                    close_re = re.compile(rf"</{tag_name}\s*>", re.I)
                    cm = close_re.search(text, gt + 1)
                    body_end = cm.start() if cm else n
                    body = text[gt + 1 : body_end]
                    if body.strip():
                        sline = line_at(starts, gt + 1)
                        if is_style:
                            css_chunks.append((sline, body))
                        else:
                            js_chunks.append((sline, body))
                    blank_span(gt + 1, body_end)
                    i = cm.end() if cm else n
                    continue
        i += 1
    return "".join(masked), css_chunks, js_chunks


def find_matching_brace(text: str, open_idx: int) -> int:
    depth = 0
    i = open_idx
    n = len(text)
    q = ""
    while i < n:
        ch = text[i]
        if q:
            if ch == "\\" and i + 1 < n:
                i += 2
                continue
            if ch == q:
                q = ""
        elif ch in ("'", '"'):
            q = ch
        elif ch == "{":
            depth += 1
        elif ch == "}":
            depth -= 1
            if depth == 0:
                return i
        i += 1
    return n - 1


def split_decls(body: str, starts: list[int], base_offset: int) -> list[tuple[str, str, int]]:
    decls: list[tuple[str, str, int]] = []
    cur: list[str] = []
    pdepth = 0
    q = ""
    stmt_start = 0
    for idx, ch in enumerate(body):
        if q:
            cur.append(ch)
            if ch == "\\" and idx + 1 < len(body):
                continue
            if ch == q and (idx == 0 or body[idx - 1] != "\\"):
                q = ""
            continue
        if ch in ("'", '"'):
            q = ch
            cur.append(ch)
            continue
        if ch == "(":
            pdepth += 1
            cur.append(ch)
            continue
        if ch == ")":
            pdepth = max(0, pdepth - 1)
            cur.append(ch)
            continue
        if ch == ";" and pdepth == 0:
            raw = "".join(cur).strip()
            if ":" in raw:
                prop, val = raw.split(":", 1)
                p_clean = prop.strip()
                decls.append((p_clean if p_clean.startswith("--") else p_clean.lower(), val.strip(), line_at(starts, base_offset + stmt_start)))
            cur = []
            stmt_start = idx + 1
            continue
        if not cur and ch.isspace():
            stmt_start = idx + 1
            continue
        cur.append(ch)
    tail = "".join(cur).strip()
    if ":" in tail:
        prop, val = tail.split(":", 1)
        p_clean = prop.strip()
        decls.append((p_clean if p_clean.startswith("--") else p_clean.lower(), val.strip(), line_at(starts, base_offset + stmt_start)))
    return decls


def parse_css_rules(css_text: str, start_line: int, allow_line_comments: bool = False) -> tuple[list[CssRule], bool, list[str]]:
    clean = strip_css_comments(css_text, allow_line_comments=allow_line_comments)
    starts = line_index(clean)
    rules: list[CssRule] = []
    has_keyframes = False
    reduced_motions: list[str] = []

    def walk(seg_start: int, seg_end: int, media: str, layer: str, in_starting: bool) -> None:
        nonlocal has_keyframes
        i = seg_start
        while i < seg_end:
            while i < seg_end and (clean[i].isspace() or clean[i] == ";"):
                i += 1
            if i >= seg_end:
                break
            hdr_start = i
            pdepth = 0
            q = ""
            delim = ""
            while i < seg_end:
                ch = clean[i]
                if q:
                    if ch == "\\" and i + 1 < seg_end:
                        i += 2
                        continue
                    if ch == q:
                        q = ""
                elif ch in ("'", '"'):
                    q = ch
                elif ch == "(":
                    pdepth += 1
                elif ch == ")":
                    pdepth = max(0, pdepth - 1)
                elif pdepth == 0 and ch in ("{", ";"):
                    delim = ch
                    break
                i += 1
            header = clean[hdr_start:i].strip()
            hdr_line = line_at(starts, hdr_start) + start_line - 1
            if delim != "{":
                i += 1
                continue
            close_idx = find_matching_brace(clean, i)
            inner_start = i + 1
            inner_end = close_idx
            low_hdr = header.lower()
            if low_hdr.startswith("@"):
                if low_hdr.startswith("@keyframes") or low_hdr.startswith("@-webkit-keyframes"):
                    has_keyframes = True
                elif low_hdr.startswith("@media"):
                    cond = header[6:].strip()
                    next_media = f"{media} and {cond}" if media else cond
                    if "prefers-reduced-motion" in cond.lower() and "reduce" in cond.lower():
                        reduced_motions.append(clean[inner_start:inner_end])
                    walk(inner_start, inner_end, next_media, layer, in_starting)
                elif low_hdr.startswith("@layer"):
                    walk(inner_start, inner_end, media, header[6:].strip(), in_starting)
                elif low_hdr.startswith("@starting-style"):
                    walk(inner_start, inner_end, media, layer, True)
                elif low_hdr.startswith(("@supports", "@container", "@scope")):
                    walk(inner_start, inner_end, media, layer, in_starting)
            else:
                body_parts: list[str] = []
                p = inner_start
                q2 = ""
                while p < inner_end:
                    c = clean[p]
                    if q2:
                        body_parts.append(c)
                        if c == "\\" and p + 1 < inner_end:
                            body_parts.append(clean[p + 1])
                            p += 2
                            continue
                        if c == q2:
                            q2 = ""
                        p += 1
                        continue
                    if c in ("'", '"'):
                        q2 = c
                        body_parts.append(c)
                        p += 1
                        continue
                    if c == "{":
                        nested_close = find_matching_brace(clean, p)
                        joined_so_far = "".join(body_parts)
                        last_semi = max(joined_so_far.rfind(";"), joined_so_far.rfind("}"))
                        nested_hdr = joined_so_far[last_semi + 1 :].strip()
                        body_parts = list(joined_so_far[: last_semi + 1])
                        if nested_hdr:
                            walk(p - len(nested_hdr), nested_close + 1, media, layer, in_starting)
                        p = nested_close + 1
                        continue
                    body_parts.append(c)
                    p += 1
                decls = split_decls("".join(body_parts), starts, inner_start)
                if start_line > 1:
                    decls = [(pr, vl, ln + start_line - 1) for pr, vl, ln in decls]
                rules.append(CssRule(selector=header, decls=decls, line=hdr_line, media=media, layer=layer, starting_style=in_starting))
            i = close_idx + 1

    walk(0, len(clean), "", "", False)
    return rules, has_keyframes, reduced_motions


def load_design_contract(target: str | None, explicit_design_md: str | None) -> dict[str, object]:
    candidates: list[str] = []
    if explicit_design_md:
        candidates.append(explicit_design_md)
    elif target:
        root = target if os.path.isdir(target) else os.path.dirname(os.path.abspath(target))
        for p in (root, os.path.dirname(root), os.path.dirname(os.path.dirname(root))):
            cand = os.path.join(p, "DESIGN.md")
            if os.path.isfile(cand):
                candidates.append(cand)
                break
    declared_hex: set[str] = set()
    csp_strict = False
    allows_terracotta = False
    allows_hacker_acid = False
    for cand in candidates:
        if os.path.isfile(cand):
            try:
                txt = open(cand, encoding="utf-8").read().lower()
            except OSError:
                continue
            for m in re.findall(r"#[0-9a-f]{3,8}\b", txt):
                declared_hex.add(m)
            if "style-src 'self'" in txt or "style-src \"self\"" in txt:
                csp_strict = True
            if ("#f4f1ea" in declared_hex or "#faf8f5" in declared_hex) and "#d97757" in declared_hex:
                allows_terracotta = True
            if "#39ff14" in declared_hex or "#00ff00" in declared_hex:
                allows_hacker_acid = True
    return {
        "declared_hex": declared_hex,
        "csp_strict": csp_strict,
        "allows_terracotta": allows_terracotta,
        "allows_hacker_acid": allows_hacker_acid,
    }


def iter_files(target: str) -> list[str]:
    if os.path.isfile(target):
        return [target]
    found: list[str] = []
    for dirpath, dirnames, filenames in os.walk(target):
        dirnames[:] = sorted(d for d in dirnames if d not in SKIP_DIRS)
        for fn in sorted(filenames):
            if os.path.splitext(fn)[1].lower() in EXTS:
                if fn.endswith((".test.ts", ".test.tsx", ".spec.ts", ".spec.tsx", ".test.js", ".min.js", ".min.css")):
                    continue
                found.append(os.path.join(dirpath, fn))
    return found


def scan_common_tokens(text: str, rel: str, starts: list[int], findings: list[Finding], is_markup_or_js: bool) -> None:
    for m in re.finditer(r"\u2014", text):
        ln = line_at(starts, m.start())
        findings.append(Finding("ERROR", "EM_DASH_IN_UI", f"{rel}:{ln}", "Em dash (U+2014) in UI/code; use plain punctuation or hyphen", rel, ln))
    for m in PURPLE_TAILWIND_RE.finditer(text):
        ln = line_at(starts, m.start())
        findings.append(Finding("ERROR", "PURPLE_NEON_GRADIENT", f"{rel}:{ln}", "Purple/indigo-to-cyan neon gradient starter-pack cliché", rel, ln))
    for m in BG_CLIP_RE.finditer(text):
        ln = line_at(starts, m.start())
        findings.append(Finding("ERROR", "GRADIENT_HEADING_TEXT", f"{rel}:{ln}", "Gradient headline text (bg-clip-text text-transparent)", rel, ln))
    for m in EMOJI_RE.finditer(text):
        ln = line_at(starts, m.start())
        findings.append(Finding("ERROR", "EMOJI_IN_UI", f"{rel}:{ln}", "Emoji or check/cross glyph in UI source; use crisp SVG icons", rel, ln))
    if is_markup_or_js:
        for m in WELCOME_RE.finditer(text):
            ln = line_at(starts, m.start())
            findings.append(Finding("ERROR", "WELCOME_BACK_GREETING", f"{rel}:{ln}", "Filler 'Welcome back' hero greeting", rel, ln))
        for m in HEADLESS_GAMING_RE.finditer(text):
            ln = line_at(starts, m.start())
            findings.append(Finding("ERROR", "HEADLESS_CHECKER_GAMING", f"{rel}:{ln}", "Headless browser / automation detection logic in app code", rel, ln))
        for m in BORDER_L_4_RE.finditer(text):
            ln = line_at(starts, m.start())
            findings.append(Finding("WARN", "BORDER_L_4_CALLOUT", f"{rel}:{ln}", "4px left accent stripe callout cliché; use subtle tint + 1px perimeter border", rel, ln))
        for m in SQUISHY_SCALE_RE.finditer(text):
            ln = line_at(starts, m.start())
            findings.append(Finding("WARN", "SQUISHY_SCALE_95", f"{rel}:{ln}", "active:scale-95 distorts crisp hairlines and utility controls", rel, ln))
        for m in SCALE_ZERO_TW_RE.finditer(text):
            ln = line_at(starts, m.start())
            findings.append(Finding("WARN", "SCALE_ZERO_ANIM", f"{rel}:{ln}", "Animating from scale(0) feels unnatural; start from scale(0.96)", rel, ln))
        for m in OPACITY_TEXT_TW_RE.finditer(text):
            ln = line_at(starts, m.start())
            findings.append(Finding("WARN", "OPACITY_TEXT_HACK", f"{rel}:{ln}", "Low-opacity text utility often fails WCAG/APCA; use calibrated muted ink token", rel, ln))
        for m in PULSE_TEXT_TW_RE.finditer(text):
            ln = line_at(starts, m.start())
            findings.append(Finding("WARN", "ANIMATE_PULSE_TEXT", f"{rel}:{ln}", "animate-pulse on live text; use calm tonal label or skeleton geometry", rel, ln))
        for m in WIDE_KICKER_TW_RE.finditer(text):
            ln = line_at(starts, m.start())
            findings.append(Finding("WARN", "UPPERCASE_WIDE_KICKER", f"{rel}:{ln}", "Over-tracked uppercase kicker; keep tracking <= 0.04em or sentence case", rel, ln))
        for m in THRASH_TW_RE.finditer(text):
            ln = line_at(starts, m.start())
            findings.append(Finding("WARN", "LAYOUT_THRASH_TRANSITION", f"{rel}:{ln}", "Layout-property transition utility; animate transform/opacity/color instead", rel, ln))
        for m in re.finditer(r"\btransition-all\b", text):
            ln = line_at(starts, m.start())
            findings.append(Finding("ERROR", "TRANSITION_ALL", f"{rel}:{ln}", "transition-all animates layout properties; list explicit properties", rel, ln))
        for m in OUTLINE_NONE_TW_RE.finditer(text):
            ln = line_at(starts, m.start())
            line_txt = text.splitlines()[ln - 1] if ln - 1 < len(text.splitlines()) else ""
            if not re.search(r"focus-visible:(?:outline|ring)|focus:ring", line_txt):
                findings.append(Finding("ERROR", "OUTLINE_NONE_NO_FOCUS", f"{rel}:{ln}", "outline-none without explicit focus-visible replacement", rel, ln))


def scan_static(target: str, design_md: str | None = None, csp_strict: bool = False) -> list[Finding]:
    contract = load_design_contract(target, design_md)
    strict_csp = csp_strict or bool(contract["csp_strict"])
    base = target if os.path.isdir(target) else os.path.dirname(os.path.abspath(target))
    findings: list[Finding] = []

    all_css_rules: list[tuple[str, CssRule]] = []
    all_keyframes = False
    all_reduced_motion: list[str] = []
    markup_records: list[tuple[str, str]] = []
    clean_texts: list[tuple[str, str, str]] = []
    hidden_classes: set[str] = set()
    hidden_ids: set[str] = set()

    for path in iter_files(target):
        rel = os.path.basename(path) if os.path.isfile(target) else os.path.relpath(path, base)
        ext = os.path.splitext(path)[1].lower()
        try:
            raw = open(path, encoding="utf-8").read()
        except (OSError, UnicodeDecodeError) as exc:
            findings.append(Finding("WARN", "FILE_READ_ERROR", rel, f"Could not read source file: {exc}", rel, 1))
            continue

        if ext in CSS_EXTS:
            css_clean = strip_css_comments(raw, allow_line_comments=(ext == ".scss"))
            starts = line_index(css_clean)
            scan_common_tokens(css_clean, rel, starts, findings, is_markup_or_js=False)
            rules, kf, rm = parse_css_rules(raw, 1, allow_line_comments=(ext == ".scss"))
            all_css_rules.extend((rel, r) for r in rules)
            all_keyframes = all_keyframes or kf
            all_reduced_motion.extend(rm)
            clean_texts.append((rel, ext, css_clean))
        elif ext in HTML_EXTS:
            markup, css_chunks, js_chunks = parse_html_segments(raw, ext)
            if re.search(r"<meta[^>]+Content-Security-Policy[^>]+style-src\s+[^\"'>]*'self'(?![^\"'>]*'unsafe-inline')", markup, re.I):
                strict_csp = True
            m_starts = line_index(markup)
            scan_common_tokens(markup, rel, m_starts, findings, is_markup_or_js=True)
            markup_records.append((rel, markup))
            combined_clean = [markup]

            for sline, css_body in css_chunks:
                css_clean = strip_css_comments(css_body, allow_line_comments=False)
                c_starts = line_index(css_clean)
                pre = len(findings)
                scan_common_tokens(css_clean, rel, c_starts, findings, is_markup_or_js=False)
                for idx in range(pre, len(findings)):
                    findings[idx].line += sline - 1
                    findings[idx].location = f"{rel}:{findings[idx].line}"
                rules, kf, rm = parse_css_rules(css_body, sline, allow_line_comments=False)
                all_css_rules.extend((rel, r) for r in rules)
                all_keyframes = all_keyframes or kf
                all_reduced_motion.extend(rm)
                combined_clean.append(css_clean)

            for sline, js_body in js_chunks:
                js_clean = strip_js_comments(js_body)
                j_starts = line_index(js_clean)
                pre = len(findings)
                scan_common_tokens(js_clean, rel, j_starts, findings, is_markup_or_js=True)
                for idx in range(pre, len(findings)):
                    findings[idx].line += sline - 1
                    findings[idx].location = f"{rel}:{findings[idx].line}"
                combined_clean.append(js_clean)

            clean_texts.append((rel, ext, "\n".join(combined_clean)))
        else:
            js_clean = strip_js_comments(raw)
            j_starts = line_index(js_clean)
            scan_common_tokens(js_clean, rel, j_starts, findings, is_markup_or_js=True)
            if ext in (".jsx", ".tsx"):
                markup_records.append((rel, js_clean))
            clean_texts.append((rel, ext, js_clean))

    # Extract CSS metadata across all rules for cross-rule structural analysis
    has_hidden_important = False
    has_hidden_plain = False
    hidden_layer = ""
    dialog_not_open_guards: set[str] = set()
    has_focus_visible_ring = False
    has_details_marker_reset = False
    aspect_ratio_selectors: set[str] = set()
    has_non_zero_motion = all_keyframes
    abs_by_file: dict[str, list[int]] = {}
    px_offset_by_file: dict[str, int] = {}

    pill_var_names: set[str] = set()
    for _, rule in all_css_rules:
        for prop, val, _ in rule.decls:
            if prop.startswith("--") and PILL_RADIUS_VAL_RE.search(val):
                pill_var_names.add(prop.lower())

    html_popover_classes: set[str] = set()
    html_popover_tw_clamped = False
    for _, markup in markup_records:
        for pm in HTML_POPOVER_TAG_RE.finditer(markup):
            attrs = pm.group(1)
            cm = re.search(r"\bclass(?:Name)?\s*=\s*[\"']([^\"']+)[\"']", attrs, re.I)
            if cm:
                toks = cm.group(1).split()
                for tok in toks:
                    html_popover_classes.add("." + tok.lower())
                cls_low = cm.group(1).lower()
                if re.search(r"\bmax-h-", cls_low) and re.search(r"\boverflow(?:-y)?-(?:auto|scroll)\b", cls_low):
                    html_popover_tw_clamped = True

    css_text_pseudo_classes: set[str] = set()
    pill_css_selectors: dict[str, tuple[str, int]] = {}
    popover_rules: dict[str, dict[str, object]] = {}
    popover_target_classes = NAMED_POPOVER_CLASSES | html_popover_classes

    for rel, rule in all_css_rules:
        sel_low = rule.selector.lower()
        decls_map = {prop: val for prop, val, _ in rule.decls}

        if re.search(r":{1,2}(?:before|after)\b", sel_low) and is_nonempty_text_css_content(decls_map.get("content", "")):
            for cls_tok in re.findall(r"\.[a-z0-9_-]+", sel_low):
                css_text_pseudo_classes.add(cls_tok)

        if "[hidden]" in sel_low and "display" in decls_map:
            dval = decls_map["display"].lower()
            if "none" in dval:
                if "!important" in dval:
                    has_hidden_important = True
                else:
                    has_hidden_plain = True
                    hidden_layer = rule.layer

        if ":not([open])" in sel_low and "display" in decls_map and "none" in decls_map["display"].lower():
            for tok in re.findall(r"(?:dialog|[.#][A-Za-z0-9_-]+)", sel_low):
                dialog_not_open_guards.add(tok)

        if ":focus-visible" in sel_low:
            out_v = decls_map.get("outline", "")
            box_v = decls_map.get("box-shadow", "")
            if (out_v and "none" not in out_v.lower() and not out_v.strip().startswith("0")) or (box_v and "none" not in box_v.lower()):
                has_focus_visible_ring = True

        if "::-webkit-details-marker" in sel_low or ("summary" in sel_low and "list-style" in decls_map):
            has_details_marker_reset = True

        if "aspect-ratio" in decls_map or ("width" in decls_map and "height" in decls_map):
            aspect_ratio_selectors.add(sel_low)

        has_bg_clip = any(p in decls_map and "text" in decls_map[p].lower() for p in ("background-clip", "-webkit-background-clip"))
        has_trans_text = any(
            p in decls_map and "transparent" in decls_map[p].lower()
            for p in ("color", "-webkit-text-fill-color")
        )
        if has_bg_clip and has_trans_text:
            findings.append(Finding("ERROR", "GRADIENT_HEADING_TEXT", f"{rel}:{rule.line}", "CSS background-clip: text with transparent text color", rel, rule.line))

        # Decorative colored status dot check (4-12px circle with fill)
        if DOT_SEL_RE.search(sel_low) and not DOT_EXEMPT_SEL_RE.search(sel_low):
            w_px = parse_css_px(decls_map.get("width") or decls_map.get("inline-size", ""))
            h_px = parse_css_px(decls_map.get("height") or decls_map.get("block-size", ""))
            bg_val = (decls_map.get("background") or decls_map.get("background-color") or "").strip().lower()
            if (
                w_px is not None
                and h_px is not None
                and 4.0 <= w_px <= 12.0
                and 4.0 <= h_px <= 12.0
                and is_pill_or_circle_radius(decls_map.get("border-radius", ""), pill_var_names)
                and bg_val
                and bg_val not in ("none", "transparent", "inherit", "initial", "unset")
            ):
                findings.append(Finding(
                    "WARN",
                    "COLORED_STATUS_DOT",
                    f"{rel}:{rule.line}",
                    f"Decorative colored status dot in '{rule.selector}'; replace with clean typography, hairline tonal label, or purposeful SVG",
                    rel,
                    rule.line,
                ))

        # Pill/oval-itis selector tracking
        if "border-radius" in decls_map and is_pill_or_circle_radius(decls_map["border-radius"], pill_var_names):
            for sub_sel in rule.selector.split(","):
                norm_sub = re.sub(r"\s+", " ", sub_sel.strip()).lower()
                if norm_sub and not PILL_EXEMPT_SEL_RE.search(norm_sub):
                    pill_css_selectors.setdefault(norm_sub, (rel, rule.line))

        # Popover height/scroll clamping tracking
        for sub_sel in rule.selector.split(","):
            parts = re.split(r"[\s>+~]+", sub_sel.strip())
            if not parts:
                continue
            subj = parts[-1].lower()
            pkey = ""
            if "[popover" in subj:
                pkey = "[popover]"
            else:
                subj_classes = set(re.findall(r"\.[a-z0-9_-]+", subj))
                matched_pop = sorted(subj_classes & popover_target_classes)
                if matched_pop:
                    pkey = matched_pop[0]
            if pkey:
                entry = popover_rules.setdefault(pkey, {"first": (rel, rule.line, rule.selector), "max_h": False, "scroll_y": False})
                mh_val = (decls_map.get("max-height") or decls_map.get("max-block-size") or "").lower()
                if mh_val and "none" not in mh_val:
                    entry["max_h"] = True
                ovy = decls_map.get("overflow-y", "").lower()
                ov = decls_map.get("overflow", "").lower()
                if any(tok in ovy for tok in ("auto", "scroll")) or any(tok in ov for tok in ("auto", "scroll")):
                    entry["scroll_y"] = True

        for prop, val, ln in rule.decls:
            vlow = val.lower()
            if prop in ("background", "background-image"):
                for gm in GRADIENT_FN_RE.finditer(val):
                    gtxt = gm.group(0)
                    if PURPLE_STOP_RE.search(gtxt) and CYAN_STOP_RE.search(gtxt):
                        findings.append(Finding("ERROR", "PURPLE_NEON_GRADIENT", f"{rel}:{ln}", "CSS purple/indigo-to-cyan neon gradient", rel, ln))

            if prop == "transition" or prop == "transition-property":
                if re.search(r"\ball\b", vlow):
                    findings.append(Finding("ERROR", "TRANSITION_ALL", f"{rel}:{ln}", "transition: all animates layout properties; list explicit properties", rel, ln))
                else:
                    props_checked = [tok.strip().split()[0] for tok in vlow.split(",") if tok.strip()]
                    for tprop in props_checked:
                        if tprop in THRASH_PROPS or (tprop == "width" and not PROGRESS_FILL_SEL_RE.search(rule.selector)):
                            findings.append(Finding("WARN", "LAYOUT_THRASH_TRANSITION", f"{rel}:{ln}", f"CSS transitions layout property '{tprop}'; use transform/opacity instead", rel, ln))
                            break
                if "none" not in vlow and not re.match(r"^(?:[\w-]+\s+)?0(?:m?s)?\b", vlow):
                    if "prefers-reduced-motion" not in rule.media.lower():
                        has_non_zero_motion = True

            if prop == "animation" or prop == "animation-name":
                if "none" not in vlow and not re.match(r"^0(?:m?s)?\b", vlow):
                    if "prefers-reduced-motion" not in rule.media.lower():
                        has_non_zero_motion = True

            if prop in ("border-left", "border-left-width") and re.search(r"(?:^|\s)4px\b", vlow):
                findings.append(Finding("WARN", "BORDER_L_4_CALLOUT", f"{rel}:{ln}", "4px left accent border stripe cliché; use 1px full border + subtle tint", rel, ln))

            if prop == "transform" and re.search(r"\bscale(?:3d)?\(\s*0(?:\s*,|\s*\))", vlow):
                findings.append(Finding("WARN", "SCALE_ZERO_ANIM", f"{rel}:{ln}", "Animating from scale(0) feels unnatural; start from scale(0.96)", rel, ln))

            if prop == "opacity" and not rule.starting_style and ":disabled" not in sel_low and "[disabled]" not in sel_low and "prefers-reduced-motion" not in rule.media.lower():
                if re.match(r"^0?\.[1-4]\d*$", vlow) and re.search(r"text|muted|sub|meta|caption|label|hint|desc|p\b|span\b", sel_low):
                    findings.append(Finding("WARN", "OPACITY_TEXT_HACK", f"{rel}:{ln}", "Low opacity on text element risks contrast failure; use calibrated muted color token", rel, ln))

            if prop == "position" and vlow == "absolute":
                abs_by_file.setdefault(rel, []).append(ln)
            if prop in ("top", "left", "right", "bottom") and PX_OFFSET_RE.match(vlow):
                px_offset_by_file[rel] = px_offset_by_file.get(rel, 0) + 1

        # Wide-tracked uppercase CSS kickers
        if decls_map.get("text-transform", "").lower() == "uppercase":
            ls = decls_map.get("letter-spacing", "").lower()
            m_em = re.match(r"^0?\.(\d+)em$", ls)
            if m_em and float("0." + m_em.group(1)) >= 0.14:
                findings.append(Finding("WARN", "UPPERCASE_WIDE_KICKER", f"{rel}:{rule.line}", "Over-tracked uppercase CSS kicker (>= 0.14em)", rel, rule.line))

        # Dialog display leak check
        if DIALOG_SELECTOR_RE.search(sel_low) and "display" in decls_map:
            dval = decls_map["display"].lower()
            if "none" not in dval and "[open]" not in sel_low and ":open" not in sel_low and ":not([open])" not in sel_low:
                matched_tokens = set(re.findall(r"(?:dialog|[.#][A-Za-z0-9_-]+)", sel_low))
                if not (matched_tokens & dialog_not_open_guards):
                    findings.append(Finding("ERROR", "DIALOG_DISPLAY_LEAK", f"{rel}:{rule.line}", f"Rule '{rule.selector}' sets display:{dval} on dialog without [open] scope or :not([open]) guard", rel, rule.line))

    if popover_rules:
        any_popover_clamped = html_popover_tw_clamped or any(
            bool(info["max_h"]) and bool(info["scroll_y"]) for info in popover_rules.values()
        )
        if not any_popover_clamped:
            p_rel, p_ln, p_sel = next(iter(popover_rules.values()))["first"]  # type: ignore[misc]
            findings.append(Finding(
                "WARN",
                "POPOVER_UNBOUNDED_HEIGHT",
                f"{p_rel}:{p_ln}",
                f"Popover rule '{p_sel}' lacks viewport max-height and overflow-y: auto; add max-height: calc(100dvh - 5.5rem); overflow-y: auto; overscroll-behavior: contain",
                str(p_rel),
                int(p_ln),
            ))

    # Focus outline check (after scanning all rules so :focus-visible presence is known)
    for rel, rule in all_css_rules:
        sel_low = rule.selector.lower()
        decls_map = {prop: val for prop, val, _ in rule.decls}
        out_val = decls_map.get("outline", "").lower()
        out_style = decls_map.get("outline-style", "").lower()
        out_w = decls_map.get("outline-width", "").lower()
        strips_outline = (
            out_val in ("none", "0", "0px")
            or out_val.startswith("none ")
            or out_style == "none"
            or out_w in ("0", "0px")
        )
        if strips_outline and ":not(:focus-visible)" not in sel_low:
            box_v = decls_map.get("box-shadow", "none").lower()
            border_v = decls_map.get("border-color", "") or decls_map.get("border", "")
            has_local_ring = (box_v != "none" and box_v != "") or bool(border_v and (":focus" in sel_low))
            if ":focus" in sel_low:
                if not has_local_ring:
                    findings.append(Finding("ERROR", "OUTLINE_NONE_NO_FOCUS", f"{rel}:{rule.line}", f"Focus rule '{rule.selector}' removes outline without box-shadow or border replacement", rel, rule.line))
            elif not has_focus_visible_ring and not has_local_ring:
                findings.append(Finding("ERROR", "OUTLINE_NONE_NO_FOCUS", f"{rel}:{rule.line}", f"Rule '{rule.selector}' removes outline without :focus-visible replacement", rel, rule.line))

    if has_non_zero_motion and not all_reduced_motion:
        first_rel = next((r for r, _ in all_css_rules), "styles.css")
        findings.append(Finding("WARN", "MISSING_REDUCED_MOTION", f"{first_rel}:1", "Transitions/animations defined without @media (prefers-reduced-motion: reduce) override", first_rel, 1))

    for rel, abs_lines in abs_by_file.items():
        px_cnt = px_offset_by_file.get(rel, 0)
        if len(abs_lines) >= 6 and px_cnt >= 4:
            ln = abs_lines[5]
            findings.append(Finding("WARN", "ABSOLUTE_COORD_CHEAT", f"{rel}:{ln}", f"Hardcoded coordinate layout ({len(abs_lines)} position:absolute rules, {px_cnt} px offsets)", rel, ln))

    # Markup checks + collect [hidden] classes/ids for CSS leak detection
    tw_rounded_full_count = 0
    tw_rounded_full_first: tuple[str, int] | None = None

    for rel, markup in markup_records:
        m_starts = line_index(markup)
        for hm in re.finditer(r"<([A-Za-z0-9_-]+)\b([^>]*\bhidden\b[^>]*)>", markup, re.I):
            attrs = hm.group(2)
            cm = re.search(r"\bclass\s*=\s*[\"']([^\"']+)[\"']", attrs, re.I)
            if cm:
                for cls in cm.group(1).split():
                    hidden_classes.add("." + cls.lower())
            im = re.search(r"\bid\s*=\s*[\"']([^\"']+)[\"']", attrs, re.I)
            if im:
                hidden_ids.add("#" + im.group(1).lower())

        for m in INLINE_STYLE_ATTR_RE.finditer(markup):
            ln = line_at(m_starts, m.start())
            sev = "ERROR" if strict_csp else "WARN"
            findings.append(Finding(sev, "INLINE_STYLE_ATTR", f"{rel}:{ln}", "Inline HTML style attribute breaks strict style-src 'self' CSP; move to CSS class or JS CSSOM", rel, ln))

        for m in IMG_TAG_RE.finditer(markup):
            attrs = m.group(1)
            has_w = bool(re.search(r"\bwidth\s*=", attrs, re.I))
            has_h = bool(re.search(r"\bheight\s*=", attrs, re.I))
            has_aspect_cls = bool(re.search(r"\baspect-", attrs, re.I))
            has_css_dim = any(
                (tok in aspect_ratio_selectors)
                for tok in re.findall(r"(?:[.#][A-Za-z0-9_-]+)", attrs)
            ) or ("img" in aspect_ratio_selectors)
            if not ((has_w and has_h) or has_aspect_cls or has_css_dim):
                ln = line_at(m_starts, m.start())
                findings.append(Finding("WARN", "IMG_MISSING_DIMENSIONS", f"{rel}:{ln}", "<img> missing explicit width/height or aspect-ratio; causes layout shift (CLS)", rel, ln))

        for m in STEP_BADGE_RE.finditer(markup):
            ln = line_at(m_starts, m.start())
            findings.append(Finding("WARN", "FAKE_STEP_NUMBERING", f"{rel}:{ln}", "Ornamental zero-padded step badge (01/02/03); remove unless genuinely sequential", rel, ln))

        for m in EYEBROW_DASH_RE.finditer(markup):
            ln = line_at(m_starts, m.start())
            findings.append(Finding("WARN", "EYEBROW_DASH_CLICHE", f"{rel}:{ln}", "All-caps 'WORD - fragment' eyebrow cliché; use plain sentence-case heading", rel, ln))

        for m in ITALIC_H1_RE.finditer(markup):
            ln = line_at(m_starts, m.start())
            findings.append(Finding("WARN", "ITALIC_H1_ACCENT", f"{rel}:{ln}", "Single-word italic <em>/<i> accent inside H1 headline cliché", rel, ln))

        for m in BTN_OPEN_RE.finditer(markup):
            snippet = m.group(0)
            if BTN_ARROW_END_RE.search(snippet):
                ln = line_at(m_starts, m.start())
                findings.append(Finding("WARN", "BUTTON_ARROW_CLICHE", f"{rel}:{ln}", "Trailing arrow cliché inside button/link CTA", rel, ln))

        if not has_details_marker_reset:
            for m in DETAILS_TAG_RE.finditer(markup):
                ln = line_at(m_starts, m.start())
                findings.append(Finding("WARN", "RAW_DETAILS_TAG", f"{rel}:{ln}", "Native <details> without custom summary marker reset", rel, ln))

        for m in EMPTY_SPAN_RE.finditer(markup):
            attrs = m.group(1)
            cm = re.search(r"\bclass(?:Name)?\s*=\s*[\"']([^\"']+)[\"']", attrs, re.I)
            if not cm:
                continue
            cls_tokens = [c.lower() for c in cm.group(1).split()]
            if any(DOT_EXEMPT_SEL_RE.search(t) for t in cls_tokens):
                continue
            if any(("." + t) in css_text_pseudo_classes for t in cls_tokens):
                continue
            has_dot_cls = any(DOT_CLASS_TOKEN_RE.search(t) for t in cls_tokens)
            has_tw_dot = (
                "rounded-full" in cls_tokens
                and any(TW_TINY_SIZE_RE.match(t) for t in cls_tokens)
                and any(t.startswith("bg-") and t != "bg-transparent" for t in cls_tokens)
            )
            if has_dot_cls or has_tw_dot:
                ln = line_at(m_starts, m.start())
                findings.append(Finding(
                    "WARN",
                    "COLORED_STATUS_DOT",
                    f"{rel}:{ln}",
                    "Empty decorative status dot span; replace with clean typography, hairline tonal label, or purposeful SVG",
                    rel,
                    ln,
                ))

        for m in TW_ROUNDED_FULL_TAG_RE.finditer(markup):
            tag_txt = m.group(0)
            if PILL_EXEMPT_SEL_RE.search(tag_txt):
                continue
            if tag_txt.lower().startswith("<img") and re.search(r"avatar|profile|user|photo|portrait", tag_txt, re.I):
                continue
            tw_rounded_full_count += 1
            if tw_rounded_full_first is None:
                tw_rounded_full_first = (rel, line_at(m_starts, m.start()))

    if len(pill_css_selectors) >= 8:
        p_rel, p_ln = next(iter(pill_css_selectors.values()))
        findings.append(Finding(
            "WARN",
            "EXCESSIVE_PILL_RADIUS",
            f"{p_rel}:{p_ln}",
            f"{len(pill_css_selectors)} non-exempt CSS selectors use pill/oval border-radius; reserve full pills for compact chips/toggles and use 6-10px soft-rect radii for buttons and badges",
            p_rel,
            p_ln,
        ))
    elif tw_rounded_full_count >= 10 and tw_rounded_full_first is not None:
        p_rel, p_ln = tw_rounded_full_first
        findings.append(Finding(
            "WARN",
            "EXCESSIVE_PILL_RADIUS",
            f"{p_rel}:{p_ln}",
            f"{tw_rounded_full_count} non-exempt elements use Tailwind rounded-full; reserve full pills for compact chips/toggles and use 6-10px soft-rect radii for buttons and badges",
            p_rel,
            p_ln,
        ))

    # Nanny 'Step 1:' top banner check (outside <dialog> onboarding wizards)
    nanny_sources: list[tuple[str, str]] = list(markup_records) + [
        (rel, ctext) for rel, ext, ctext in clean_texts if ext in (".js", ".ts")
    ]
    for rel, src in nanny_sources:
        masked = mask_dialog_blocks(src)
        s_starts = line_index(masked)
        seen_step_offsets: set[int] = set()
        for m in BANNER_OPEN_TAG_RE.finditer(masked):
            tag = m.group(1)
            tail = masked[m.end() : m.end() + 360]
            close_m = re.search(rf"</{tag}\s*>", tail, re.I)
            inner = tail[: close_m.start()] if close_m else tail
            plain = re.sub(r"<svg\b[\s\S]*?</svg>", " ", inner, flags=re.I)
            plain = re.sub(r"<[^>]+>", " ", plain)
            if STEP_1_PREFIX_RE.match(plain):
                sm = STEP_1_FIND_RE.search(inner)
                abs_off = m.end() + (sm.start() if sm else 0)
                if abs_off in seen_step_offsets:
                    continue
                seen_step_offsets.add(abs_off)
                ln = line_at(s_starts, m.start())
                findings.append(Finding(
                    "WARN",
                    "NANNY_STEP_BANNER",
                    f"{rel}:{ln}",
                    "Top-level 'Step 1' nanny banner outside <dialog> wizard; guide flow through layout hierarchy and quiet inline cues",
                    rel,
                    ln,
                ))

    # [hidden] CSS display leak check
    if all_css_rules and not has_hidden_important:
        for rel, rule in all_css_rules:
            sel_low = rule.selector.lower()
            decls_map = {prop: val for prop, val, _ in rule.decls}
            if "display" not in decls_map:
                continue
            dval = decls_map["display"].lower()
            if "none" in dval or "[hidden]" in sel_low:
                continue
            targets_hidden_el = any(tok in sel_low for tok in (hidden_classes | hidden_ids))
            is_overlay_sel = bool(OVERLAY_DISPLAY_RE.search(sel_low)) and ":not([open])" not in sel_low
            if targets_hidden_el or is_overlay_sel:
                if has_hidden_plain:
                    # Plain [hidden] { display: none; } in an earlier @layer or equal specificity loses to .banner { display: flex; }
                    same_or_higher_layer = (not hidden_layer) or (rule.layer != hidden_layer)
                    if same_or_higher_layer:
                        findings.append(Finding("ERROR", "HIDDEN_DISPLAY_LEAK", f"{rel}:{rule.line}", f"'{rule.selector}' sets display:{dval} overriding plain [hidden] without !important", rel, rule.line))
                        break
                else:
                    findings.append(Finding("ERROR", "HIDDEN_DISPLAY_LEAK", f"{rel}:{rule.line}", f"'{rule.selector}' sets display:{dval} without [hidden] {{ display: none !important; }} reset", rel, rule.line))
                    break

    # Whole-file 2nd-order palette checks
    for rel, ext, ctext in clean_texts:
        low = ctext.lower()
        if ("#f4f1ea" in low or "#faf8f5" in low) and "#d97757" in low and not contract["allows_terracotta"]:
            idx = max(low.find("#d97757"), low.find("#f4f1ea"), low.find("#faf8f5"))
            ln = ctext[:idx].count("\n") + 1
            findings.append(Finding("WARN", "SECOND_ORDER_TERRACOTTA_CREAM", f"{rel}:{ln}", "Second-order cream (#F4F1EA) + terracotta (#D97757) cliché outside DESIGN.md", rel, ln))

        has_black = bool(re.search(r"#0b0b0b\b|#000000\b|#000\b", low))
        has_acid = bool(re.search(r"#39ff14\b|#00ff00\b|#a3e635\b", low))
        if has_black and has_acid and not contract["allows_hacker_acid"]:
            m_ac = re.search(r"#39ff14\b|#00ff00\b|#a3e635\b", low)
            ln = ctext[: m_ac.start()].count("\n") + 1 if m_ac else 1
            findings.append(Finding("WARN", "HACKER_PURE_BLACK_ACID", f"{rel}:{ln}", "Second-order near-black (#0B0B0B/#000000) + acid-green terminal palette outside DESIGN.md", rel, ln))

    return findings


DOM_AUDIT_JS = r"""(args) => {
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

  // 1. Broken <img> assets
  for (const img of document.querySelectorAll("img")) {
    const cs = getComputedStyle(img);
    if (cs.display === "none" || cs.visibility === "hidden" || img.closest("[hidden]")) continue;
    if (img.complete && img.naturalWidth === 0) {
      const src = img.getAttribute("src") || "(no src)";
      results.brokenAssets.push(`img[src="${src.slice(0, 48)}"]`);
    }
  }

  // 2. Document horizontal overflow
  const vw = window.innerWidth;
  const sw = document.documentElement.scrollWidth;
  if (sw > vw) {
    results.overflowPx = Math.round(sw - vw);
    const seen = [];
    for (const el of document.querySelectorAll("body *")) {
      const cs = getComputedStyle(el);
      if (cs.display === "none" || el.closest("[hidden]")) continue;
      // Skip children clipped inside a valid horizontal scroll container that fits the viewport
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
        seen.push(`${el.tagName.toLowerCase()}${idPart}${clsPart} (right=${Math.round(r.right)}px)`);
        if (seen.length >= 5) break;
      }
    }
    results.overflowCulprits = seen;
  }

  // 3. [hidden] attribute leakage
  for (const el of document.querySelectorAll("[hidden]")) {
    const cs = getComputedStyle(el);
    if (cs.display !== "none") {
      const idPart = el.id ? "#" + el.id : "";
      const clsPart = typeof el.className === "string" && el.className.trim()
        ? "." + el.className.trim().split(/\s+/)[0]
        : "";
      results.hiddenVisible.push(`${el.tagName.toLowerCase()}${idPart}${clsPart} (display=${cs.display})`);
      if (results.hiddenVisible.length >= 6) break;
    }
  }

  // 4. Closed <dialog> leakage
  for (const dlg of document.querySelectorAll("dialog:not([open])")) {
    const cs = getComputedStyle(dlg);
    const r = dlg.getBoundingClientRect();
    if (cs.display !== "none" && (r.width > 0 || r.height > 0)) {
      const idPart = dlg.id ? "#" + dlg.id : "";
      results.closedDialogsVisible.push(`dialog${idPart} (display=${cs.display})`);
    }
  }

  // Canvas2D Color-4 resolver for oklch(), color-mix(), srgb, and alpha compositing
  const cvs = document.createElement("canvas");
  cvs.width = 1;
  cvs.height = 1;
  const ctx = cvs.getContext("2d", { willReadFrequently: true });

  function toRgb(cssColor, baseRgb) {
    ctx.clearRect(0, 0, 1, 1);
    if (baseRgb) {
      ctx.fillStyle = `rgb(${baseRgb[0]}, ${baseRgb[1]}, ${baseRgb[2]})`;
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
    ctx.fillStyle = `rgb(${rootBase[0]}, ${rootBase[1]}, ${rootBase[2]})`;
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

  // 5. Contrast, touch targets, control borders, button wrap, prose width, iOS zoom, abs ratio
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

    // Control border contrast (form inputs + outlined action buttons, excluding hairline tab pills)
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
        results.controlBorderIssues.push(`${el.tagName.toLowerCase()} "${lbl}" border/fill contrast ${Math.max(bgWcag, maxBorderWcag).toFixed(2)}:1 (< 1.8:1)`);
      }
    }

    // Touch / pointer target sizing
    const isInteractive = el.matches("button, a[href], input:not([type='hidden']), select, textarea, summary, [role='button'], [role='tab']");
    const isInlineProseLink = el.tagName === "A" && cs.display === "inline" && Boolean(el.closest("p, li, dd, blockquote, td"));
    if (isInteractive && !isDisabled && !isInlineProseLink) {
      const lbl = (el.getAttribute("aria-label") || el.getAttribute("placeholder") || el.textContent || el.id || el.tagName).trim().replace(/\s+/g, " ").slice(0, 28);
      if (isTouch) {
        if (r.width < 43.5 || r.height < 43.5) {
          results.smallTargets.push(`${el.tagName.toLowerCase()} "${lbl}" is ${Math.round(r.width)}x${Math.round(r.height)}px (< 44x44px touch target)`);
        }
      } else if (r.width < 19.5 || r.height < 19.5) {
        results.smallTargets.push(`${el.tagName.toLowerCase()} "${lbl}" is ${Math.round(r.width)}x${Math.round(r.height)}px (< 20x20px click target)`);
      }
    }

    // iOS mobile auto-zoom trap (< 16px input font-size on <= 480px viewports)
    if (viewportWidth <= 480 && !isDisabled && !el.readOnly) {
      const isZoomInput = el.matches("input:not([type='hidden']):not([type='checkbox']):not([type='radio']):not([type='range']):not([type='submit']):not([type='button']):not([type='reset']):not([type='file']):not([type='color']), textarea, select");
      if (isZoomInput) {
        const fs = parseFloat(cs.fontSize || "16");
        if (fs < 15.9) {
          const lbl = (el.getAttribute("aria-label") || el.getAttribute("placeholder") || el.id || el.tagName).trim().slice(0, 24);
          results.iosZoomInputs.push(`${el.tagName.toLowerCase()} "${lbl}" font-size ${fs.toFixed(1)}px (< 16px triggers iOS zoom)`);
        }
      }
    }

    // Wrapped short button / tab labels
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
          results.wrappedButtons.push(`"${labelTxt.slice(0, 28)}" wrapped across ${lineMids.length} lines`);
        }
      }
    }

    // Prose line width (>= 140 chars exceeding 82ch)
    if (el.matches("p, blockquote, dd, li:not(:has(p, ul, ol))")) {
      const txt = (el.textContent || "").trim().replace(/\s+/g, " ");
      if (txt.length >= 140 && results.wideProse.length < 6) {
        ctx.font = cs.font || `${cs.fontWeight} ${cs.fontSize} ${cs.fontFamily}`;
        const chPx = ctx.measureText("0").width || parseFloat(cs.fontSize || "16") * 0.55;
        const chWidth = r.width / chPx;
        if (chWidth > 82.0) {
          results.wideProse.push(`"${txt.slice(0, 28)}..." spans ${Math.round(chWidth)}ch (> 82ch)`);
        }
      }
    }

    // Text contrast (WCAG 2.1 + APCA Lc) on direct-text enabled nodes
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
              desc: `"${snippet}" contrast ${ratio.toFixed(2)}:1 (< ${minWcag.toFixed(1)}:1) / APCA Lc ${lc >= 0 ? "+" : ""}${lc.toFixed(1)} at ${fs}px`,
            });
          }
        }
      }
    }
  }

  // 6. Sibling overlap detection (strictly visible static/relative flow siblings)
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
          const nameA = `${kids[i].el.tagName.toLowerCase()}${kids[i].el.id ? "#" + kids[i].el.id : ""}`;
          const nameB = `${kids[j].el.tagName.toLowerCase()}${kids[j].el.id ? "#" + kids[j].el.id : ""}`;
          results.overlaps.push(`${nameA} overlaps sibling ${nameB} (${Math.round(ox)}x${Math.round(oy)}px)`);
          continue;
        }
        // Catch overflow:visible children spilling out of fixed-height sibling A onto sibling B
        if (kids[i].cs.overflowY === "visible" && kids[i].el.scrollHeight > kids[i].el.clientHeight + 6) {
          for (const desc of kids[i].el.querySelectorAll("*")) {
            const dcs = getComputedStyle(desc);
            if (dcs.display === "none" || dcs.position === "absolute" || dcs.position === "fixed") continue;
            const dr = desc.getBoundingClientRect();
            const dox = Math.min(dr.right, b.right) - Math.max(dr.left, b.left);
            const doy = Math.min(dr.bottom, b.bottom) - Math.max(dr.top, b.top);
            if (dox > 6 && doy > 6) {
              const nameA = `${kids[i].el.tagName.toLowerCase()}${kids[i].el.id ? "#" + kids[i].el.id : ""}`;
              const nameB = `${kids[j].el.tagName.toLowerCase()}${kids[j].el.id ? "#" + kids[j].el.id : ""}`;
              results.overlaps.push(`${nameA} content overflows onto sibling ${nameB} (${Math.round(dox)}x${Math.round(doy)}px)`);
              break;
            }
          }
        }
      }
    }
  }

  // 7. Multi-column grid empty states must span full grid width (grid-column: 1 / -1)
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
        `${el.tagName.toLowerCase()}${idPart}${clsPart} width ${Math.round(r.width)}px in ${cols.length}-col grid (${Math.round(pr.width)}px); add grid-column: 1 / -1`
      );
    }
  }

  results.absRatio = results.flowCount > 0 ? results.absCount / results.flowCount : 0;
  return results;
}"""

FOCUS_BASELINE_JS = r"""() => {
  if (document.activeElement && document.activeElement !== document.body && typeof document.activeElement.blur === "function") {
    document.activeElement.blur();
  }
  window.__antiSlopFocusBase = new WeakMap();
  for (const el of document.querySelectorAll("a[href], button:not(:disabled), input:not(:disabled):not([type='hidden']), select:not(:disabled), textarea:not(:disabled), summary, [tabindex]:not([tabindex='-1'])")) {
    const cs = getComputedStyle(el);
    window.__antiSlopFocusBase.set(el, {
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
}"""

FOCUS_ACTIVE_JS = r"""() => {
  const el = document.activeElement;
  if (!el || el === document.body || el === document.documentElement) return null;
  if (!el.matches(":focus-visible")) return { skipped: true };
  const base = window.__antiSlopFocusBase ? window.__antiSlopFocusBase.get(el) : null;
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
    label: `${el.tagName.toLowerCase()} "${lbl}"`,
  };
}"""


def parse_widths(spec: str) -> list[int]:
    out: list[int] = []
    for part in spec.split(","):
        part = part.strip()
        if not part:
            continue
        w = int(part)
        if w < 240:
            raise ValueError(f"Viewport width {w} too small")
        out.append(w)
    if not out:
        raise ValueError("At least one viewport width required")
    return out


def parse_schemes(spec: str) -> list[str]:
    valid = {"current", "dark", "light"}
    out = [p.strip().lower() for p in spec.split(",") if p.strip()]
    if not out:
        return ["current"]
    for s in out:
        if s not in valid:
            raise ValueError(f"Invalid color scheme '{s}'; expected current, dark, or light")
    return out


def viewport_height(width: int) -> int:
    if width >= 1200:
        return 900
    if width <= 340:
        return 640
    if width <= 480:
        return 844
    return 840


class QuietStaticHandler(http.server.SimpleHTTPRequestHandler):
    def log_message(self, format: str, *args: object) -> None:
        return


def resolve_render_target(path: str | None, url: str | None) -> tuple[str | None, str | None, bool]:
    """Return (target_url, static_dir_to_serve, auto_served)."""
    if url:
        return url, None, False
    if not path:
        return None, None, False
    if os.path.isfile(path) and os.path.splitext(path)[1].lower() in (".html", ".htm"):
        return f"file://{os.path.abspath(path)}", None, False
    if os.path.isdir(path) and os.path.isfile(os.path.join(path, "index.html")):
        return None, os.path.abspath(path), True
    return None, None, False


def run_browser_checks(
    target_url: str | None,
    serve_dir: str | None,
    auto_served: bool,
    widths: list[int],
    color_schemes: list[str],
    screenshots_dir: str | None,
    wait_ms: int,
    max_abs_ratio: float,
    sarif_uri: str,
) -> tuple[list[Finding], bool]:
    try:
        from playwright.sync_api import sync_playwright
    except ImportError:
        return [], False

    server: http.server.ThreadingHTTPServer | None = None
    if serve_dir:
        handler = functools.partial(QuietStaticHandler, directory=serve_dir)
        server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), handler)
        port = server.server_address[1]
        threading.Thread(target=server.serve_forever, daemon=True).start()
        target_url = f"http://127.0.0.1:{port}/"

    if not target_url:
        return [], True

    if screenshots_dir:
        os.makedirs(screenshots_dir, exist_ok=True)

    findings: list[Finding] = []
    try:
        with sync_playwright() as p:
            browser = p.chromium.launch()
            for scheme in color_schemes:
                for w in widths:
                    is_touch = w <= 480
                    loc_prefix = f"{scheme}:" if len(color_schemes) > 1 or scheme != "current" else ""
                    loc_str = f"{loc_prefix}width={w}px"
                    ctx_kwargs: dict[str, object] = {
                        "viewport": {"width": w, "height": viewport_height(w)},
                        "has_touch": is_touch,
                        "device_scale_factor": 1,
                    }
                    if scheme in ("dark", "light"):
                        ctx_kwargs["color_scheme"] = scheme
                    ctx = browser.new_context(**ctx_kwargs)
                    page = ctx.new_page()
                    runtime_errors: list[str] = []

                    def on_console(msg: object) -> None:
                        mtype = getattr(msg, "type", "")
                        if mtype != "error":
                            return
                        mtxt = getattr(msg, "text", "")
                        mloc = getattr(msg, "location", {}) or {}
                        murl = str(mloc.get("url", "") if isinstance(mloc, dict) else "")
                        if auto_served and ("/api/" in murl or murl.rstrip("/").endswith("/api")) and ("404" in mtxt or "Failed to load resource" in mtxt):
                            return
                        runtime_errors.append(f"{mtxt} ({murl})" if murl else mtxt)

                    page.on("pageerror", lambda err: runtime_errors.append(str(err)))
                    page.on("console", on_console)

                    try:
                        page.goto(target_url, wait_until="load", timeout=15_000)
                        page.wait_for_timeout(wait_ms)
                    except Exception as exc:  # ignore: network/timeout error captured into gate findings
                        findings.append(Finding("ERROR", "LOAD_FAILED", loc_str, str(exc), sarif_uri, 1))
                        ctx.close()
                        continue

                    if screenshots_dir:
                        shot_name = f"render_{scheme}_{w}.png" if len(color_schemes) > 1 else f"render_{w}.png"
                        page.screenshot(path=os.path.join(screenshots_dir, shot_name), full_page=False)

                    data = page.evaluate(DOM_AUDIT_JS, {"isTouch": is_touch, "viewportWidth": w})

                    for err in runtime_errors[:6]:
                        findings.append(Finding("ERROR", "RUNTIME_ERROR", loc_str, err, sarif_uri, 1))
                    for ba in data["brokenAssets"][:6]:
                        findings.append(Finding("ERROR", "BROKEN_ASSET", loc_str, f"Image failed to load: {ba}", sarif_uri, 1))
                    if data["overflowPx"] > 0:
                        culprits = "; ".join(data["overflowCulprits"]) or "document body"
                        findings.append(Finding("ERROR", "HORIZONTAL_OVERFLOW", loc_str, f"+{data['overflowPx']}px overflow ({culprits})", sarif_uri, 1))
                    for hv in data["hiddenVisible"]:
                        findings.append(Finding("ERROR", "HIDDEN_ATTR_VISIBLE", loc_str, f"[hidden] element rendered visible: {hv}", sarif_uri, 1))
                    for cd in data["closedDialogsVisible"]:
                        findings.append(Finding("ERROR", "CLOSED_DIALOG_VISIBLE", loc_str, f"Closed <dialog> rendered visible: {cd}", sarif_uri, 1))
                    for ci in data["contrastIssues"]:
                        findings.append(Finding(ci["sev"], "WCAG_AA_CONTRAST", loc_str, ci["desc"], sarif_uri, 1))
                    for cb in data["controlBorderIssues"]:
                        findings.append(Finding("WARN", "CONTROL_BORDER_LOW_CONTRAST", loc_str, cb, sarif_uri, 1))
                    for ov in data["overlaps"]:
                        findings.append(Finding("WARN", "ELEMENT_OVERLAP", loc_str, ov, sarif_uri, 1))
                    for wb in data["wrappedButtons"]:
                        findings.append(Finding("WARN", "BUTTON_LABEL_WRAPPED", loc_str, f"Button/tab label wrapped: {wb}", sarif_uri, 1))
                    for wp in data["wideProse"]:
                        findings.append(Finding("WARN", "PROSE_LINE_TOO_WIDE", loc_str, f"Prose measure too wide: {wp}", sarif_uri, 1))
                    for st in data["smallTargets"][:8]:
                        findings.append(Finding("WARN", "TOUCH_TARGET_SMALL", loc_str, st, sarif_uri, 1))
                    for iz in data["iosZoomInputs"][:6]:
                        findings.append(Finding("ERROR", "IOS_INPUT_ZOOM_TRAP", loc_str, iz, sarif_uri, 1))
                    for ue in data["unspannedEmptyStates"][:6]:
                        findings.append(Finding("WARN", "GRID_EMPTY_STATE_UNSPANNED", loc_str, ue, sarif_uri, 1))
                    if data["absRatio"] > max_abs_ratio:
                        findings.append(Finding(
                            "WARN",
                            "ABSOLUTE_LAYOUT_HACK",
                            loc_str,
                            f"{data['absCount']}/{data['flowCount']} ({data['absRatio']:.0%}) visible elements use position:absolute (> {max_abs_ratio:.0%})",
                            sarif_uri,
                            1,
                        ))

                    # Verify visible :focus-visible ring across up to 3 Tab stops
                    page.evaluate(FOCUS_BASELINE_JS)
                    seen_labels: set[str] = set()
                    for _ in range(3):
                        page.keyboard.press("Tab")
                        fi = page.evaluate(FOCUS_ACTIVE_JS)
                        if not fi or fi.get("skipped"):
                            continue
                        lbl = str(fi["label"])
                        if lbl in seen_labels:
                            continue
                        seen_labels.add(lbl)
                        if not fi["ok"]:
                            findings.append(Finding("WARN", "MISSING_FOCUS_RING", loc_str, f"Focused control lacks visible :focus-visible outline/shadow/border change: {lbl}", sarif_uri, 1))

                    ctx.close()
            browser.close()
    finally:
        if server is not None:
            server.shutdown()
            server.server_close()

    return findings, True


def to_sarif(findings: list[Finding]) -> dict[str, object]:
    rules_seen: dict[str, dict[str, object]] = {}
    results: list[dict[str, object]] = []
    for f in findings:
        lvl = "error" if f.severity == "ERROR" else "warning"
        if f.code not in rules_seen:
            rules_seen[f.code] = {
                "id": f.code,
                "shortDescription": {"text": f.message},
                "defaultConfiguration": {"level": lvl},
            }
        results.append({
            "ruleId": f.code,
            "level": lvl,
            "message": {"text": f.message},
            "locations": [{
                "physicalLocation": {
                    "artifactLocation": {"uri": f.uri or "index.html"},
                    "region": {"startLine": max(1, f.line)},
                }
            }],
        })
    return {
        "$schema": "https://json.schemastore.org/sarif-2.1.0.json",
        "version": "2.1.0",
        "runs": [{
            "tool": {
                "driver": {
                    "name": "ui_gate",
                    "version": "3.0.0",
                    "rules": list(rules_seen.values()),
                }
            },
            "results": results,
        }],
    }


def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser(description="Unified static + headless Chromium UI anti-slop gate.")
    ap.add_argument("--path", default=None, help="Directory or source file to scan")
    ap.add_argument("--url", default=None, help="Live HTTP(S) or file:// URL for Chromium verification")
    ap.add_argument("--widths", default="1440,768,390,320", help="Comma-separated viewport widths")
    ap.add_argument("--screenshots-dir", default=None, help="Directory to save render_<width>.png captures")
    ap.add_argument("--wait-ms", type=int, default=350, help="Post-load settle delay in ms")
    ap.add_argument("--max-abs-ratio", type=float, default=0.20, help="Max allowed position:absolute element ratio")
    ap.add_argument("--design-md", default=None, help="Optional DESIGN.md token contract path")
    ap.add_argument("--csp-strict", action="store_true", help="Treat inline style= attributes as hard errors")
    ap.add_argument("--static-only", action="store_true", help="Skip headless browser verification")
    ap.add_argument("--color-schemes", default="current", help="Color schemes to verify (current, dark, light, or dark,light)")
    ap.add_argument("--format", choices=("text", "json", "sarif"), default="text", help="Output format")
    ap.add_argument("--strict", action="store_true", help="Exit 1 on warnings as well as errors")
    args = ap.parse_args(argv)

    if not args.path and not args.url:
        print("ERROR: supply at least --path or --url", file=sys.stderr)
        return 1
    if args.path and not os.path.exists(args.path):
        print(f"ERROR: path not found: {args.path}", file=sys.stderr)
        return 1

    widths = parse_widths(args.widths)
    schemes = parse_schemes(args.color_schemes)

    findings: list[Finding] = []
    if args.path:
        findings.extend(scan_static(args.path, design_md=args.design_md, csp_strict=args.csp_strict))

    target_url, serve_dir, auto_served = resolve_render_target(args.path, args.url)
    should_render = (not args.static_only) and (target_url is not None or serve_dir is not None)
    pw_ok = True
    if should_render:
        sarif_uri = (
            os.path.basename(args.path)
            if args.path and os.path.isfile(args.path)
            else ("index.html" if serve_dir else (args.url or "index.html"))
        )
        b_findings, pw_ok = run_browser_checks(
            target_url=target_url,
            serve_dir=serve_dir,
            auto_served=auto_served,
            widths=widths,
            color_schemes=schemes,
            screenshots_dir=args.screenshots_dir,
            wait_ms=args.wait_ms,
            max_abs_ratio=args.max_abs_ratio,
            sarif_uri=sarif_uri,
        )
        findings.extend(b_findings)
        if not pw_ok:
            print("WARN: playwright not available; skipping rendered browser checks", file=sys.stderr)

    errors = [f for f in findings if f.severity == "ERROR"]
    warnings = [f for f in findings if f.severity == "WARN"]

    if args.format == "sarif":
        print(json.dumps(to_sarif(findings), indent=2))
    elif args.format == "json":
        print(json.dumps({
            "path": args.path,
            "url": args.url or target_url,
            "errors": len(errors),
            "warnings": len(warnings),
            "ok": not errors and not (args.strict and warnings),
            "findings": [
                {"severity": f.severity, "code": f.code, "location": f.location, "message": f.message}
                for f in findings
            ],
        }, indent=2))
    else:
        for f in findings:
            print(f"{f.severity}: {f.code}: {f.location} - {f.message}")
        if not findings:
            mode_note = "static+rendered" if (should_render and pw_ok) else "static"
            print(f"OK: zero UI slop findings ({mode_note})")
        else:
            print(f"\nSummary: {len(errors)} error(s), {len(warnings)} warning(s)")

    if not pw_ok and not args.path:
        return 2
    if errors or (args.strict and warnings):
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
