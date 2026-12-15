#!/usr/bin/env python3
"""Perceptual OKLCH token synthesizer and WCAG 2.1 + APCA-W3 contrast auditor.

Zero third-party dependencies (Python 3.12 stdlib only).

Modes:
  generate:
    python3 ui_palette.py generate --hue 250 [--accent-hue 168]
      [--register {technical,editorial,warm,swiss,atmospheric,daylight}]
      [--mode {dark,light,both}] [--format {css,design-md,json}]

  audit:
    python3 ui_palette.py audit <css_or_html_file> [--format {text,json}] [--strict]
"""
from __future__ import annotations

import argparse
import colorsys
import json
import math
import os
import re
import sys
from dataclasses import dataclass

REGISTERS: dict[str, dict[str, object]] = {
    "technical": {
        "c_dark": 0.006,
        "c_light": 0.004,
        "l_dark": 0.158,
        "l_light": 0.985,
        "accent_c": 0.135,
        "accent_offset": -82.0,
        "radius_sm": "4px",
        "radius_md": "8px",
        "font_display": '"Inter", system-ui, -apple-system, sans-serif',
        "font_sans": '"Inter", system-ui, -apple-system, sans-serif',
        "font_mono": 'ui-monospace, "JetBrains Mono", "SFMono-Regular", Menlo, monospace',
    },
    "editorial": {
        "c_dark": 0.008,
        "c_light": 0.010,
        "l_dark": 0.162,
        "l_light": 0.980,
        "accent_c": 0.128,
        "accent_offset": -45.0,
        "radius_sm": "2px",
        "radius_md": "6px",
        "font_display": '"Newsreader", "Iowan Old Style", Georgia, serif',
        "font_sans": '"Source Serif 4", Charter, Georgia, serif',
        "font_mono": 'ui-monospace, "SFMono-Regular", Menlo, monospace',
    },
    "warm": {
        "c_dark": 0.010,
        "c_light": 0.014,
        "l_dark": 0.170,
        "l_light": 0.978,
        "accent_c": 0.145,
        "accent_offset": -30.0,
        "radius_sm": "8px",
        "radius_md": "12px",
        "font_display": '"Plus Jakarta Sans", system-ui, sans-serif',
        "font_sans": '"Plus Jakarta Sans", system-ui, sans-serif',
        "font_mono": 'ui-monospace, "SFMono-Regular", Menlo, monospace',
    },
    "swiss": {
        "c_dark": 0.002,
        "c_light": 0.0015,
        "l_dark": 0.148,
        "l_light": 0.990,
        "accent_c": 0.160,
        "accent_offset": 25.0,
        "radius_sm": "0px",
        "radius_md": "2px",
        "font_display": '"Helvetica Neue", "Inter", Arial, sans-serif',
        "font_sans": '"Helvetica Neue", "Inter", Arial, sans-serif',
        "font_mono": 'ui-monospace, "JetBrains Mono", monospace',
    },
    "atmospheric": {
        "c_dark": 0.012,
        "c_light": 0.010,
        "l_dark": 0.152,
        "l_light": 0.976,
        "accent_c": 0.155,
        "accent_offset": 40.0,
        "radius_sm": "6px",
        "radius_md": "10px",
        "font_display": '"Space Grotesk", system-ui, sans-serif',
        "font_sans": '"Inter", system-ui, sans-serif',
        "font_mono": 'ui-monospace, "JetBrains Mono", monospace',
    },
    "daylight": {
        "c_dark": 0.006,
        "c_light": 0.006,
        "l_dark": 0.160,
        "l_light": 0.986,
        "accent_c": 0.115,
        "accent_offset": 60.0,
        "radius_sm": "6px",
        "radius_md": "10px",
        "font_display": '"Inter", "Hiragino Sans", system-ui, -apple-system, sans-serif',
        "font_sans": '"Inter", "Hiragino Sans", system-ui, -apple-system, sans-serif',
        "font_mono": 'ui-monospace, "JetBrains Mono", "SFMono-Regular", Menlo, monospace',
    },
}


@dataclass(slots=True, frozen=True)
class ColorToken:
    name: str
    l: float
    c: float
    h: float
    rgb: tuple[int, int, int]

    @property
    def hex(self) -> str:
        r, g, b = self.rgb
        return f"#{r:02x}{g:02x}{b:02x}"

    @property
    def oklch_css(self) -> str:
        return f"oklch({self.l:.4f} {self.c:.4f} {self.h % 360.0:.1f})"


def oklch_to_lin_srgb(l_val: float, c_val: float, h_deg: float) -> tuple[float, float, float]:
    rad = math.radians(h_deg % 360.0)
    a = c_val * math.cos(rad)
    b = c_val * math.sin(rad)

    l_ = l_val + 0.3963377774 * a + 0.2158037573 * b
    m_ = l_val - 0.1055613458 * a - 0.0638541728 * b
    s_ = l_val - 0.0894841775 * a - 1.2914855480 * b

    l_cub = l_ * l_ * l_
    m_cub = m_ * m_ * m_
    s_cub = s_ * s_ * s_

    r_lin = +4.0767416621 * l_cub - 3.3077115913 * m_cub + 0.2309699292 * s_cub
    g_lin = -1.2684380046 * l_cub + 2.6097574011 * m_cub - 0.3413193965 * s_cub
    b_lin = -0.0041960863 * l_cub - 0.7034186147 * m_cub + 1.7076147010 * s_cub
    return r_lin, g_lin, b_lin


def lin_srgb_to_oklch(r_lin: float, g_lin: float, b_lin: float) -> tuple[float, float, float]:
    l_cub = 0.4122214708 * r_lin + 0.5363325363 * g_lin + 0.0514459929 * b_lin
    m_cub = 0.2119034982 * r_lin + 0.6806995451 * g_lin + 0.1073969566 * b_lin
    s_cub = 0.0883024619 * r_lin + 0.2817188376 * g_lin + 0.6299787005 * b_lin

    l_ = math.cbrt(max(0.0, l_cub))
    m_ = math.cbrt(max(0.0, m_cub))
    s_ = math.cbrt(max(0.0, s_cub))

    l_val = 0.2104542553 * l_ + 0.7936177850 * m_ - 0.0040720468 * s_
    a = 1.9779984951 * l_ - 2.4285922050 * m_ + 0.4505937099 * s_
    b = 0.0259040371 * l_ + 0.7827717662 * m_ - 0.8086757660 * s_
    c_val = math.hypot(a, b)
    h_deg = 0.0 if c_val < 1e-7 else (math.degrees(math.atan2(b, a)) % 360.0)
    return l_val, c_val, h_deg


def lin_to_srgb_chan(u: float) -> float:
    u_clamped = 0.0 if u < 0.0 else (1.0 if u > 1.0 else u)
    if u_clamped <= 0.0031308:
        return 12.92 * u_clamped
    return 1.055 * (u_clamped ** (1.0 / 2.4)) - 0.055


def srgb_chan_to_lin(v: float) -> float:
    if v <= 0.04045:
        return v / 12.92
    return ((v + 0.055) / 1.055) ** 2.4


def srgb_to_oklch(rgb: tuple[int, int, int]) -> tuple[float, float, float]:
    r_lin = srgb_chan_to_lin(rgb[0] / 255.0)
    g_lin = srgb_chan_to_lin(rgb[1] / 255.0)
    b_lin = srgb_chan_to_lin(rgb[2] / 255.0)
    return lin_srgb_to_oklch(r_lin, g_lin, b_lin)


def clamp_chroma_srgb(l_val: float, c_target: float, h_deg: float) -> float:
    """32-step bisection finding max chroma in [0, c_target] inside the sRGB cube."""
    if l_val <= 0.0 or l_val >= 1.0 or c_target <= 0.0:
        return 0.0
    r0, g0, b0 = oklch_to_lin_srgb(l_val, c_target, h_deg)
    eps = 1e-6
    if -eps <= r0 <= 1.0 + eps and -eps <= g0 <= 1.0 + eps and -eps <= b0 <= 1.0 + eps:
        return c_target
    lo, hi = 0.0, c_target
    for _ in range(32):
        mid = 0.5 * (lo + hi)
        rm, gm, bm = oklch_to_lin_srgb(l_val, mid, h_deg)
        if -eps <= rm <= 1.0 + eps and -eps <= gm <= 1.0 + eps and -eps <= bm <= 1.0 + eps:
            lo = mid
        else:
            hi = mid
    return lo


def make_token(name: str, l_val: float, c_target: float, h_deg: float) -> ColorToken:
    l_clamped = max(0.0, min(1.0, l_val))
    c_safe = clamp_chroma_srgb(l_clamped, max(0.0, c_target), h_deg)
    r_lin, g_lin, b_lin = oklch_to_lin_srgb(l_clamped, c_safe, h_deg)
    rgb = (
        int(round(lin_to_srgb_chan(r_lin) * 255.0)),
        int(round(lin_to_srgb_chan(g_lin) * 255.0)),
        int(round(lin_to_srgb_chan(b_lin) * 255.0)),
    )
    return ColorToken(name=name, l=l_clamped, c=c_safe, h=h_deg % 360.0, rgb=rgb)


def wcag_luminance(rgb: tuple[int, int, int]) -> float:
    # WCAG 2.1 Section 1.4.3 relative luminance uses 0.03928 threshold on 8-bit sRGB
    chans = []
    for v in rgb:
        c = v / 255.0
        chans.append(c / 12.92 if c <= 0.04045 else ((c + 0.055) / 1.055) ** 2.4)
    return 0.2126 * chans[0] + 0.7152 * chans[1] + 0.0722 * chans[2]


def wcag_contrast(rgb_a: tuple[int, int, int], rgb_b: tuple[int, int, int]) -> float:
    l1 = wcag_luminance(rgb_a)
    l2 = wcag_luminance(rgb_b)
    return (max(l1, l2) + 0.05) / (min(l1, l2) + 0.05)


def apca_lc(txt_rgb: tuple[int, int, int], bg_rgb: tuple[int, int, int]) -> float:
    """Exact APCA-W3 0.0.98G-4g polarity-aware lightness contrast (Lc)."""
    txt_y = (
        0.2126729 * ((txt_rgb[0] / 255.0) ** 2.4)
        + 0.7151522 * ((txt_rgb[1] / 255.0) ** 2.4)
        + 0.0721750 * ((txt_rgb[2] / 255.0) ** 2.4)
    )
    bg_y = (
        0.2126729 * ((bg_rgb[0] / 255.0) ** 2.4)
        + 0.7151522 * ((bg_rgb[1] / 255.0) ** 2.4)
        + 0.0721750 * ((bg_rgb[2] / 255.0) ** 2.4)
    )

    if txt_y <= 0.022:
        txt_y += (0.022 - txt_y) ** 1.414
    if bg_y <= 0.022:
        bg_y += (0.022 - bg_y) ** 1.414

    if abs(bg_y - txt_y) < 0.0005:
        return 0.0

    if bg_y > txt_y:
        sapc = (bg_y ** 0.56 - txt_y ** 0.57) * 1.14
        return 0.0 if sapc < 0.1 else (sapc - 0.027) * 100.0
    sapc = (bg_y ** 0.65 - txt_y ** 0.62) * 1.14
    return 0.0 if sapc > -0.1 else (sapc + 0.027) * 100.0


def solve_tone(
    name: str,
    l_seed: float,
    l_extreme: float,
    c_target: float,
    h_deg: float,
    surfaces: list[tuple[int, int, int]],
    min_wcag: float,
    min_abs_lc: float,
) -> ColorToken:
    """Monotone lightness bisection from l_seed toward l_extreme until all surface floors hold."""
    def passes(tok: ColorToken) -> bool:
        for s_rgb in surfaces:
            if wcag_contrast(tok.rgb, s_rgb) < min_wcag:
                return False
            if min_abs_lc > 0.0 and abs(apca_lc(tok.rgb, s_rgb)) < min_abs_lc:
                return False
        return True

    seed_tok = make_token(name, l_seed, c_target, h_deg)
    if passes(seed_tok):
        return seed_tok

    lo, hi = 0.0, 1.0
    best = make_token(name, l_extreme, c_target, h_deg)
    for _ in range(36):
        mid = 0.5 * (lo + hi)
        l_try = l_seed + mid * (l_extreme - l_seed)
        cand = make_token(name, l_try, c_target, h_deg)
        if passes(cand):
            best = cand
            hi = mid
        else:
            lo = mid
    return best


def solve_accent_pair(
    accent_hue: float,
    accent_c: float,
    dark_mode: bool,
    surfaces: list[tuple[int, int, int]],
) -> tuple[ColorToken, ColorToken]:
    """Solve --accent and --accent-ink so button label >= 4.6:1/|Lc|>=60 AND --accent vs bg/surface >= 3.05:1."""
    ink_l = 0.132 if dark_mode else 0.988
    ink_c = 0.016 if dark_mode else 0.004
    ink_tok = make_token("--accent-ink", ink_l, ink_c, accent_hue)

    # Search lightness range where both ink contrast and surface visibility hold simultaneously.
    l_candidates = (
        [0.72 + 0.005 * i for i in range(-16, 40)]
        if dark_mode
        else [0.48 - 0.005 * i for i in range(-12, 48)]
    )
    for l_try in l_candidates:
        acc = make_token("--accent", l_try, accent_c, accent_hue)
        ink_wcag = wcag_contrast(ink_tok.rgb, acc.rgb)
        ink_lc = abs(apca_lc(ink_tok.rgb, acc.rgb))
        surf_wcag = min(wcag_contrast(acc.rgb, s) for s in surfaces[:2])
        if ink_wcag >= 4.62 and ink_lc >= 60.0 and surf_wcag >= 3.05:
            return acc, ink_tok

    fallback_l = 0.79 if dark_mode else 0.43
    acc = solve_tone("--accent", fallback_l, 0.88 if dark_mode else 0.30, accent_c, accent_hue, [ink_tok.rgb], 4.65, 60.0)
    return acc, ink_tok


def synthesize_mode_palette(hue: float, accent_hue: float, register: str, mode: str) -> dict[str, object]:
    cfg = REGISTERS[register]
    dark = mode == "dark"
    base_h = hue % 360.0
    c_surf = float(cfg["c_dark"] if dark else cfg["c_light"])
    l_bg = float(cfg["l_dark"] if dark else cfg["l_light"])

    if dark:
        bg = make_token("--bg", l_bg, c_surf, base_h)
        surface = make_token("--surface", l_bg + 0.038, c_surf * 1.15, base_h)
        raised = make_token("--raised", l_bg + 0.078, c_surf * 1.30, base_h)
        raised_hover = make_token("--raised-hover", l_bg + 0.112, c_surf * 1.35, base_h)
        all_surfs = [bg.rgb, surface.rgb, raised.rgb]

        fg = solve_tone("--fg", 0.952, 0.992, c_surf * 0.65, base_h, all_surfs, 7.0, 85.0)
        fg2 = solve_tone("--fg-2", 0.785, 0.960, c_surf * 0.90, base_h, all_surfs, 5.5, 68.0)
        fg_muted = solve_tone("--fg-muted", 0.695, 0.920, c_surf * 0.95, base_h, all_surfs, 4.6, 58.0)
        border_ctrl = solve_tone("--border-control", 0.490, 0.850, c_surf * 1.10, base_h, [bg.rgb, surface.rgb], 3.08, 0.0)

        ok = solve_tone("--ok", 0.750, 0.900, 0.135, 156.0, [bg.rgb, surface.rgb], 4.6, 58.0)
        warn = solve_tone("--warn", 0.790, 0.920, 0.130, 78.0, [bg.rgb, surface.rgb], 4.6, 58.0)
        danger = solve_tone("--danger", 0.695, 0.880, 0.165, 25.0, [bg.rgb, surface.rgb], 4.6, 58.0)
    else:
        bg = make_token("--bg", l_bg, c_surf, base_h)
        surface = make_token("--surface", l_bg - 0.028, c_surf * 1.15, base_h)
        raised = make_token("--raised", l_bg - 0.058, c_surf * 1.30, base_h)
        raised_hover = make_token("--raised-hover", l_bg - 0.088, c_surf * 1.35, base_h)
        all_surfs = [bg.rgb, surface.rgb, raised.rgb]

        fg = solve_tone("--fg", 0.180, 0.070, c_surf * 0.90, base_h, all_surfs, 7.0, 85.0)
        fg2 = solve_tone("--fg-2", 0.345, 0.120, c_surf * 0.95, base_h, all_surfs, 5.5, 68.0)
        fg_muted = solve_tone("--fg-muted", 0.445, 0.160, c_surf * 0.95, base_h, all_surfs, 4.6, 58.0)
        border_ctrl = solve_tone("--border-control", 0.545, 0.180, c_surf * 1.05, base_h, [bg.rgb, surface.rgb], 3.08, 0.0)

        ok = solve_tone("--ok", 0.460, 0.220, 0.130, 154.0, [bg.rgb, surface.rgb], 4.6, 58.0)
        warn = solve_tone("--warn", 0.470, 0.220, 0.125, 68.0, [bg.rgb, surface.rgb], 4.6, 58.0)
        danger = solve_tone("--danger", 0.475, 0.220, 0.165, 25.0, [bg.rgb, surface.rgb], 4.6, 58.0)

    accent, accent_ink = solve_accent_pair(accent_hue, float(cfg["accent_c"]), dark, [bg.rgb, surface.rgb])

    tokens = [bg, surface, raised, raised_hover, fg, fg2, fg_muted, border_ctrl, accent, accent_ink, ok, warn, danger]
    metrics = {
        "fg_on_bg": {"wcag": round(wcag_contrast(fg.rgb, bg.rgb), 2), "apca_lc": round(apca_lc(fg.rgb, bg.rgb), 1)},
        "fg_on_raised": {"wcag": round(wcag_contrast(fg.rgb, raised.rgb), 2), "apca_lc": round(apca_lc(fg.rgb, raised.rgb), 1)},
        "fg2_on_raised": {"wcag": round(wcag_contrast(fg2.rgb, raised.rgb), 2), "apca_lc": round(apca_lc(fg2.rgb, raised.rgb), 1)},
        "fg_muted_on_bg": {"wcag": round(wcag_contrast(fg_muted.rgb, bg.rgb), 2), "apca_lc": round(apca_lc(fg_muted.rgb, bg.rgb), 1)},
        "fg_muted_on_raised": {"wcag": round(wcag_contrast(fg_muted.rgb, raised.rgb), 2), "apca_lc": round(apca_lc(fg_muted.rgb, raised.rgb), 1)},
        "border_control_on_bg": {"wcag": round(wcag_contrast(border_ctrl.rgb, bg.rgb), 2), "apca_lc": round(apca_lc(border_ctrl.rgb, bg.rgb), 1)},
        "border_control_on_surface": {"wcag": round(wcag_contrast(border_ctrl.rgb, surface.rgb), 2), "apca_lc": round(apca_lc(border_ctrl.rgb, surface.rgb), 1)},
        "accent_ink_on_accent": {"wcag": round(wcag_contrast(accent_ink.rgb, accent.rgb), 2), "apca_lc": round(apca_lc(accent_ink.rgb, accent.rgb), 1)},
        "accent_on_bg": {"wcag": round(wcag_contrast(accent.rgb, bg.rgb), 2), "apca_lc": round(apca_lc(accent.rgb, bg.rgb), 1)},
    }
    return {
        "mode": mode,
        "register": register,
        "hue": round(base_h, 1),
        "accent_hue": round(accent_hue % 360.0, 1),
        "tokens": {t.name: {"oklch": t.oklch_css, "hex": t.hex, "rgb": list(t.rgb)} for t in tokens},
        "derived": {
            "--line": "color-mix(in oklch, var(--fg) 10%, transparent)",
            "--line-strong": "color-mix(in oklch, var(--fg) 16%, transparent)",
            "--accent-tint": "color-mix(in oklch, var(--accent) 11%, transparent)",
            "--ok-surface": "color-mix(in oklch, var(--ok) 12%, var(--surface))",
            "--warn-surface": "color-mix(in oklch, var(--warn) 12%, var(--surface))",
            "--danger-surface": "color-mix(in oklch, var(--danger) 13%, var(--surface))",
        },
        "typography": {
            "--font-display": cfg["font_display"],
            "--font-sans": cfg["font_sans"],
            "--font-mono": cfg["font_mono"],
        },
        "radii": {
            "--radius-sm": cfg["radius_sm"],
            "--radius-md": cfg["radius_md"],
        },
        "metrics": metrics,
    }


def format_css(palettes: list[dict[str, object]]) -> str:
    lines = ["@layer reset, tokens, base, layout, components, utilities;", "", "@layer tokens {"]
    for idx, pal in enumerate(palettes):
        mode = str(pal["mode"])
        if len(palettes) == 1:
            sel = ":root"
        elif idx == 0:
            sel = f':root, [data-theme="{mode}"]'
        else:
            sel = f'[data-theme="{mode}"]'
        lines.append(f"  {sel} {{")
        lines.append(f"    color-scheme: {mode};")
        toks = pal["tokens"]
        assert isinstance(toks, dict)
        for name, info in toks.items():
            lines.append(f"    {name}: {info['oklch']}; /* {info['hex']} */")
        derived = pal["derived"]
        assert isinstance(derived, dict)
        for name, expr in derived.items():
            lines.append(f"    {name}: {expr};")
        if idx == 0:
            typo = pal["typography"]
            radii = pal["radii"]
            assert isinstance(typo, dict) and isinstance(radii, dict)
            for name, val in typo.items():
                lines.append(f"    {name}: {val};")
            for name, val in radii.items():
                lines.append(f"    {name}: {val};")
            lines.append("    --ease-out: cubic-bezier(0.23, 1, 0.32, 1);")
            lines.append("    --ease-in-out: cubic-bezier(0.77, 0, 0.175, 1);")
            lines.append("    --ease-drawer: cubic-bezier(0.32, 0.72, 0, 1);")
        lines.append("  }")
    if len(palettes) == 2:
        sec = palettes[1]
        sec_mode = str(sec["mode"])
        lines.append(f"  @media (prefers-color-scheme: {sec_mode}) {{")
        lines.append("    :root:not([data-theme]) {")
        lines.append(f"      color-scheme: {sec_mode};")
        toks = sec["tokens"]
        assert isinstance(toks, dict)
        for name, info in toks.items():
            lines.append(f"      {name}: {info['oklch']}; /* {info['hex']} */")
        lines.append("    }")
        lines.append("  }")
    lines.append("}")
    return "\n".join(lines)


def format_design_md(palettes: list[dict[str, object]]) -> str:
    primary = palettes[0]
    reg = str(primary["register"])
    modes_str = " + ".join(str(p["mode"]) for p in palettes)
    typo = primary["typography"]
    radii = primary["radii"]
    assert isinstance(typo, dict) and isinstance(radii, dict)
    out = [
        "# DESIGN.md",
        f"- Aesthetic register: {reg}",
        f"- Color polarity: {modes_str}",
        f"- Base hue: {primary['hue']} / Accent hue: {primary['accent_hue']}",
    ]
    for pal in palettes:
        out.append(f"- Palette ({pal['mode']} OKLCH):")
        toks = pal["tokens"]
        assert isinstance(toks, dict)
        for name, info in toks.items():
            out.append(f"  - {name}: {info['oklch']} ({info['hex']})")
        m = pal["metrics"]
        assert isinstance(m, dict)
        out.append(
            f"  - Verified contrast ({pal['mode']}): "
            f"fg/bg {m['fg_on_bg']['wcag']}:1 (Lc {m['fg_on_bg']['apca_lc']}), "
            f"muted/raised {m['fg_muted_on_raised']['wcag']}:1 (Lc {m['fg_muted_on_raised']['apca_lc']}), "
            f"border/surface {m['border_control_on_surface']['wcag']}:1, "
            f"accent-ink/accent {m['accent_ink_on_accent']['wcag']}:1 (Lc {m['accent_ink_on_accent']['apca_lc']})"
        )
    out.extend([
        "- Typography:",
        f"  - Display: {typo['--font-display']}",
        f"  - Body: {typo['--font-sans']}",
        f"  - Mono: {typo['--font-mono']} (tabular-nums on live metrics/prices/tables)",
        f"- Radii & borders: {radii['--radius-sm']} controls, {radii['--radius-md']} containers, 1px solid hairlines",
        "- Motion: 0ms on 100+/day switches, 140ms hover color/transform, 200-240ms @starting-style overlays",
    ])
    return "\n".join(out)


HEX_RE = re.compile(r"^#([0-9a-fA-F]{3,8})$")
OKLCH_RE = re.compile(
    r"^oklch\(\s*([0-9.]+%?)\s+([0-9.]+)\s+([0-9.+-]+)(?:deg)?(?:\s*/\s*([0-9.]+%?))?\s*\)$",
    re.I,
)
RGB_RE = re.compile(
    r"^rgba?\(\s*([0-9.]+)\s*[,\s]\s*([0-9.]+)\s*[,\s]\s*([0-9.]+)(?:\s*[,/]\s*([0-9.]+%?))?\s*\)$",
    re.I,
)
HSL_RE = re.compile(
    r"^hsla?\(\s*([0-9.+-]+)(?:deg)?\s*[,\s]\s*([0-9.]+)%\s*[,\s]\s*([0-9.]+)%(?:\s*[,/]\s*([0-9.]+%?))?\s*\)$",
    re.I,
)
VAR_RE = re.compile(r"^var\(\s*(--[A-Za-z0-9_-]+)\s*\)$")
COLOR_MIX_RE = re.compile(
    r"^color-mix\(\s*in\s+(oklch|srgb)\s*,\s*(.+?)\s+(\d+(?:\.\d+)?)%\s*,\s*(.+?)\s*\)$",
    re.I,
)


def parse_css_rgba(
    expr: str,
    raw_vars: dict[str, str],
    depth: int = 0,
) -> tuple[float, float, float, float] | None:
    """Resolve CSS hex, rgb(), hsl(), oklch(), var(), or color-mix() into (r, g, b, alpha) in 0..255, 0..1."""
    if depth > 8:
        return None
    val = expr.strip().rstrip(";").strip()
    if val.lower() == "transparent":
        return (0.0, 0.0, 0.0, 0.0)
    if val.lower() == "white":
        return (255.0, 255.0, 255.0, 1.0)
    if val.lower() == "black":
        return (0.0, 0.0, 0.0, 1.0)

    mv = VAR_RE.match(val)
    if mv and mv.group(1) in raw_vars:
        return parse_css_rgba(raw_vars[mv.group(1)], raw_vars, depth + 1)

    mh = HEX_RE.match(val)
    if mh:
        hx = mh.group(1)
        if len(hx) == 3:
            return (int(hx[0] * 2, 16), int(hx[1] * 2, 16), int(hx[2] * 2, 16), 1.0)
        if len(hx) == 4:
            return (int(hx[0] * 2, 16), int(hx[1] * 2, 16), int(hx[2] * 2, 16), int(hx[3] * 2, 16) / 255.0)
        if len(hx) == 6:
            return (int(hx[0:2], 16), int(hx[2:4], 16), int(hx[4:6], 16), 1.0)
        if len(hx) == 8:
            return (int(hx[0:2], 16), int(hx[2:4], 16), int(hx[4:6], 16), int(hx[6:8], 16) / 255.0)

    mo = OKLCH_RE.match(val)
    if mo:
        l_raw, c_raw, h_raw, a_raw = mo.groups()
        l_v = float(l_raw[:-1]) / 100.0 if l_raw.endswith("%") else float(l_raw)
        c_v = float(c_raw)
        h_v = float(h_raw)
        alpha = 1.0 if not a_raw else (float(a_raw[:-1]) / 100.0 if a_raw.endswith("%") else float(a_raw))
        tok = make_token("_", l_v, c_v, h_v)
        return (float(tok.rgb[0]), float(tok.rgb[1]), float(tok.rgb[2]), max(0.0, min(1.0, alpha)))

    mr = RGB_RE.match(val)
    if mr:
        r_s, g_s, b_s, a_raw = mr.groups()
        alpha = 1.0 if not a_raw else (float(a_raw[:-1]) / 100.0 if a_raw.endswith("%") else float(a_raw))
        return (float(r_s), float(g_s), float(b_s), max(0.0, min(1.0, alpha)))

    ms = HSL_RE.match(val)
    if ms:
        h_s, s_s, l_s, a_raw = ms.groups()
        r_f, g_f, b_f = colorsys.hls_to_rgb((float(h_s) % 360.0) / 360.0, float(l_s) / 100.0, float(s_s) / 100.0)
        alpha = 1.0 if not a_raw else (float(a_raw[:-1]) / 100.0 if a_raw.endswith("%") else float(a_raw))
        return (r_f * 255.0, g_f * 255.0, b_f * 255.0, max(0.0, min(1.0, alpha)))

    mm = COLOR_MIX_RE.match(val)
    if mm:
        _space, c1_expr, pct_s, c2_expr = mm.groups()
        p1 = float(pct_s) / 100.0
        p2 = 1.0 - p1
        c1 = parse_css_rgba(c1_expr, raw_vars, depth + 1)
        c2 = parse_css_rgba(c2_expr, raw_vars, depth + 1)
        if not c1 or not c2:
            return None
        if c2[3] == 0.0:
            return (c1[0], c1[1], c1[2], c1[3] * p1)
        if c1[3] == 0.0:
            return (c2[0], c2[1], c2[2], c2[3] * p2)
        a_out = c1[3] * p1 + c2[3] * p2
        if a_out <= 1e-6:
            return (0.0, 0.0, 0.0, 0.0)
        r_out = (c1[0] * c1[3] * p1 + c2[0] * c2[3] * p2) / a_out
        g_out = (c1[1] * c1[3] * p1 + c2[1] * c2[3] * p2) / a_out
        b_out = (c1[2] * c1[3] * p1 + c2[2] * c2[3] * p2) / a_out
        return (r_out, g_out, b_out, a_out)

    return None


def composite_over(fg_rgba: tuple[float, float, float, float], bg_rgb: tuple[int, int, int]) -> tuple[int, int, int]:
    a = fg_rgba[3]
    return (
        int(round(fg_rgba[0] * a + bg_rgb[0] * (1.0 - a))),
        int(round(fg_rgba[1] * a + bg_rgb[1] * (1.0 - a))),
        int(round(fg_rgba[2] * a + bg_rgb[2] * (1.0 - a))),
    )


def audit_token_file(path: str) -> tuple[list[dict[str, object]], int]:
    text = open(path, encoding="utf-8").read()
    text_clean = re.sub(r"/\*[\s\S]*?\*/", "", text)
    raw_vars: dict[str, str] = {}
    for m in re.finditer(r"(--[A-Za-z0-9_-]+)\s*:\s*([^;}\n]+)", text_clean):
        name, expr = m.group(1).strip(), m.group(2).strip()
        if name not in raw_vars:
            raw_vars[name] = expr

    bg_rgba = parse_css_rgba(raw_vars.get("--bg", raw_vars.get("--background", "#ffffff")), raw_vars)
    bg_rgb = (int(round(bg_rgba[0])), int(round(bg_rgba[1])), int(round(bg_rgba[2]))) if bg_rgba else (255, 255, 255)
    surf_rgba = parse_css_rgba(raw_vars.get("--surface", raw_vars.get("--card", "")), raw_vars)
    surf_rgb = composite_over(surf_rgba, bg_rgb) if surf_rgba else bg_rgb

    checks = [
        ("--fg", "--bg", bg_rgb, 4.5, 60.0),
        ("--foreground", "--background", bg_rgb, 4.5, 60.0),
        ("--fg", "--surface", surf_rgb, 4.5, 60.0),
        ("--fg-2", "--bg", bg_rgb, 4.5, 55.0),
        ("--fg-muted", "--bg", bg_rgb, 4.5, 50.0),
        ("--muted-foreground", "--background", bg_rgb, 4.5, 50.0),
        ("--fg-muted", "--surface", surf_rgb, 4.5, 50.0),
        ("--border-control", "--bg", bg_rgb, 1.8, 0.0),
        ("--accent-ink", "--accent", None, 4.5, 55.0),
        ("--primary-foreground", "--primary", None, 4.5, 55.0),
    ]

    rows: list[dict[str, object]] = []
    failures = 0
    for fg_name, bg_name, fixed_bg, min_wcag, min_lc in checks:
        if fg_name not in raw_vars:
            continue
        if fixed_bg is None:
            if bg_name not in raw_vars:
                continue
            b_rgba = parse_css_rgba(raw_vars[bg_name], raw_vars)
            if not b_rgba:
                continue
            target_bg = composite_over(b_rgba, bg_rgb)
        else:
            if bg_name not in raw_vars and bg_name not in ("--bg", "--background"):
                continue
            target_bg = fixed_bg

        f_rgba = parse_css_rgba(raw_vars[fg_name], raw_vars)
        if not f_rgba:
            continue
        fg_comp = composite_over(f_rgba, target_bg)
        ratio = wcag_contrast(fg_comp, target_bg)
        lc = apca_lc(fg_comp, target_bg)
        passed = ratio >= min_wcag and (min_lc <= 0.0 or abs(lc) >= min_lc)
        if not passed:
            failures += 1
        rows.append({
            "pair": f"{fg_name} on {bg_name}",
            "fg_hex": f"#{fg_comp[0]:02x}{fg_comp[1]:02x}{fg_comp[2]:02x}",
            "bg_hex": f"#{target_bg[0]:02x}{target_bg[1]:02x}{target_bg[2]:02x}",
            "wcag": round(ratio, 2),
            "min_wcag": min_wcag,
            "apca_lc": round(lc, 1),
            "status": "PASS" if passed else "FAIL",
        })
    return rows, failures


def main(argv: list[str] | None = None) -> int:
    raw = list(sys.argv[1:] if argv is None else argv)
    subcmd = None
    if raw and raw[0] in ("generate", "audit"):
        subcmd = raw.pop(0)

    ap = argparse.ArgumentParser(description="Synthesize or audit perceptual OKLCH UI tokens.")
    ap.add_argument("target", nargs="?", default=None, help="File path when running 'audit <file>'")
    ap.add_argument("--audit", dest="audit_file", default=None, help="Audit CSS/HTML token file")
    ap.add_argument("--hue", type=float, default=250.0, help="Base neutral surface hue (0-360)")
    ap.add_argument("--accent-hue", type=float, default=None, help="Accent hue (0-360); defaults by register")
    ap.add_argument("--register", choices=tuple(REGISTERS.keys()), default="technical", help="Aesthetic register")
    ap.add_argument("--mode", choices=("dark", "light", "both"), default="both", help="Polarity to synthesize")
    ap.add_argument("--format", choices=("css", "design-md", "json", "text"), default=None, help="Output format")
    ap.add_argument("--strict", action="store_true", help="Exit 1 if any audited token pair fails thresholds")
    args = ap.parse_args(raw)

    audit_path = args.audit_file or (args.target if subcmd == "audit" else None)
    if subcmd == "audit" or audit_path:
        if not audit_path or not os.path.isfile(audit_path):
            print(f"ERROR: token file not found: {audit_path}", file=sys.stderr)
            return 1
        rows, failures = audit_token_file(audit_path)
        fmt = args.format or "text"
        if fmt == "json":
            print(json.dumps({"file": audit_path, "pairs": rows, "failures": failures}, indent=2))
        else:
            if not rows:
                print(f"WARN: no recognized CSS custom-property color pairs found in {audit_path}")
            for r in rows:
                print(
                    f"{r['status']}: {r['pair']:28s} "
                    f"{r['fg_hex']} on {r['bg_hex']} -> WCAG {r['wcag']:5.2f}:1 "
                    f"(min {r['min_wcag']:.1f}:1), APCA Lc {r['apca_lc']:+6.1f}"
                )
        return 1 if (failures > 0 and args.strict) or (failures > 0 and subcmd == "audit") else 0

    cfg = REGISTERS[args.register]
    acc_h = args.accent_hue if args.accent_hue is not None else (args.hue + float(cfg["accent_offset"])) % 360.0
    modes = ["light", "dark"] if args.mode == "both" and args.register in ("editorial", "warm", "swiss", "daylight") else (
        ["dark", "light"] if args.mode == "both" else [args.mode]
    )
    palettes = [synthesize_mode_palette(args.hue, acc_h, args.register, m) for m in modes]
    fmt = args.format or "css"
    if fmt == "json":
        print(json.dumps(palettes if len(palettes) > 1 else palettes[0], indent=2))
    elif fmt == "design-md":
        print(format_design_md(palettes))
    else:
        print(format_css(palettes))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
