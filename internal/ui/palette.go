package ui

import (
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/Honkware/lilskil/internal/output"
)

// RGB represents an 8-bit sRGB color triplet.
type RGB struct {
	R uint8 `json:"r"`
	G uint8 `json:"g"`
	B uint8 `json:"b"`
}

// RGBA represents a floating-point sRGB color with alpha in [0, 1].
type RGBA struct {
	R, G, B float64
	A       float64
}

// ColorToken holds an OKLCH color token and its gamut-clipped 8-bit sRGB value.
type ColorToken struct {
	Name string  `json:"name"`
	L    float64 `json:"l"`
	C    float64 `json:"c"`
	H    float64 `json:"h"`
	RGB  RGB     `json:"rgb"`
}

// Hex returns the lowercase 6-digit hex representation.
func (t ColorToken) Hex() string {
	return fmt.Sprintf("#%02x%02x%02x", t.RGB.R, t.RGB.G, t.RGB.B)
}

// OKLCHCSS returns the CSS oklch() notation string.
func (t ColorToken) OKLCHCSS() string {
	return fmt.Sprintf("oklch(%.4f %.4f %.1f)", t.L, t.C, mod360(t.H))
}

// RegisterConfig defines perceptual synthesis parameters for an aesthetic register.
type RegisterConfig struct {
	CDark        float64
	CLight       float64
	LDark        float64
	LLight       float64
	AccentC      float64
	AccentOffset float64
	RadiusSM     string
	RadiusMD     string
	FontDisplay  string
	FontSans     string
	FontMono     string
}

// Registers maps the 6 supported aesthetic registers to their synthesis configs.
var Registers = map[string]RegisterConfig{
	"technical": {
		CDark: 0.006, CLight: 0.004, LDark: 0.158, LLight: 0.985,
		AccentC: 0.135, AccentOffset: -82.0,
		RadiusSM: "4px", RadiusMD: "8px",
		FontDisplay: `"Inter", system-ui, -apple-system, sans-serif`,
		FontSans:    `"Inter", system-ui, -apple-system, sans-serif`,
		FontMono:    `ui-monospace, "JetBrains Mono", "SFMono-Regular", Menlo, monospace`,
	},
	"editorial": {
		CDark: 0.008, CLight: 0.010, LDark: 0.162, LLight: 0.980,
		AccentC: 0.128, AccentOffset: -45.0,
		RadiusSM: "2px", RadiusMD: "6px",
		FontDisplay: `"Newsreader", "Iowan Old Style", Georgia, serif`,
		FontSans:    `"Source Serif 4", Charter, Georgia, serif`,
		FontMono:    `ui-monospace, "SFMono-Regular", Menlo, monospace`,
	},
	"warm": {
		CDark: 0.010, CLight: 0.014, LDark: 0.170, LLight: 0.978,
		AccentC: 0.145, AccentOffset: -30.0,
		RadiusSM: "8px", RadiusMD: "12px",
		FontDisplay: `"Plus Jakarta Sans", system-ui, sans-serif`,
		FontSans:    `"Plus Jakarta Sans", system-ui, sans-serif`,
		FontMono:    `ui-monospace, "SFMono-Regular", Menlo, monospace`,
	},
	"swiss": {
		CDark: 0.002, CLight: 0.0015, LDark: 0.148, LLight: 0.990,
		AccentC: 0.160, AccentOffset: 25.0,
		RadiusSM: "0px", RadiusMD: "2px",
		FontDisplay: `"Helvetica Neue", "Inter", Arial, sans-serif`,
		FontSans:    `"Helvetica Neue", "Inter", Arial, sans-serif`,
		FontMono:    `ui-monospace, "JetBrains Mono", monospace`,
	},
	"atmospheric": {
		CDark: 0.012, CLight: 0.010, LDark: 0.152, LLight: 0.976,
		AccentC: 0.155, AccentOffset: 40.0,
		RadiusSM: "6px", RadiusMD: "10px",
		FontDisplay: `"Space Grotesk", system-ui, sans-serif`,
		FontSans:    `"Inter", system-ui, sans-serif`,
		FontMono:    `ui-monospace, "JetBrains Mono", monospace`,
	},
	"daylight": {
		CDark: 0.006, CLight: 0.006, LDark: 0.160, LLight: 0.986,
		AccentC: 0.115, AccentOffset: 60.0,
		RadiusSM: "6px", RadiusMD: "10px",
		FontDisplay: `"Inter", "Hiragino Sans", system-ui, -apple-system, sans-serif`,
		FontSans:    `"Inter", "Hiragino Sans", system-ui, -apple-system, sans-serif`,
		FontMono:    `ui-monospace, "JetBrains Mono", "SFMono-Regular", Menlo, monospace`,
	},
}

// TokenSpec is the serialized representation of a single color token.
type TokenSpec struct {
	OKLCH string `json:"oklch"`
	Hex   string `json:"hex"`
	RGB   [3]int `json:"rgb"`
}

// ContrastMetric holds WCAG 2.1 ratio and APCA Lc for a foreground/background pair.
type ContrastMetric struct {
	WCAG   float64 `json:"wcag"`
	APCALc float64 `json:"apca_lc"`
}

// ModePalette holds all synthesized tokens and verified contrast metrics for one polarity.
type ModePalette struct {
	Mode       string                    `json:"mode"`
	Register   string                    `json:"register"`
	Hue        float64                   `json:"hue"`
	AccentHue  float64                   `json:"accent_hue"`
	TokenOrder []string                  `json:"-"`
	Tokens     map[string]TokenSpec      `json:"tokens"`
	Derived    map[string]string         `json:"derived"`
	Typography map[string]string         `json:"typography"`
	Radii      map[string]string         `json:"radii"`
	Metrics    map[string]ContrastMetric `json:"metrics"`
}

// AuditPairResult represents one contrast check during --audit.
type AuditPairResult struct {
	Pair    string  `json:"pair"`
	FgHex   string  `json:"fg_hex"`
	BgHex   string  `json:"bg_hex"`
	WCAG    float64 `json:"wcag"`
	MinWCAG float64 `json:"min_wcag"`
	APCALc  float64 `json:"apca_lc"`
	Status  string  `json:"status"`
}

// AuditReport is the JSON output for palette --audit mode.
type AuditReport struct {
	File     string            `json:"file"`
	Pairs    []AuditPairResult `json:"pairs"`
	Failures int               `json:"failures"`
}

func mod360(h float64) float64 {
	r := math.Mod(h, 360.0)
	if r < 0 {
		r += 360.0
	}
	return r
}

// OKLCHToLinSRGB converts OKLCH (L in [0,1], C >= 0, H in degrees) -> OKLab -> linear sRGB.
func OKLCHToLinSRGB(l, c, hDeg float64) (rLin, gLin, bLin float64) {
	rad := mod360(hDeg) * math.Pi / 180.0
	a := c * math.Cos(rad)
	b := c * math.Sin(rad)

	l_ := l + 0.3963377774*a + 0.2158037573*b
	m_ := l - 0.1055613458*a - 0.0638541728*b
	s_ := l - 0.0894841775*a - 1.2914855480*b

	lCub := l_ * l_ * l_
	mCub := m_ * m_ * m_
	sCub := s_ * s_ * s_

	rLin = +4.0767416621*lCub - 3.3077115913*mCub + 0.2309699292*sCub
	gLin = -1.2684380046*lCub + 2.6097574011*mCub - 0.3413193965*sCub
	bLin = -0.0041960863*lCub - 0.7034186147*mCub + 1.7076147010*sCub
	return rLin, gLin, bLin
}

// LinSRGBToOKLCH converts linear sRGB -> OKLab -> OKLCH.
func LinSRGBToOKLCH(rLin, gLin, bLin float64) (l, c, hDeg float64) {
	lCub := 0.4122214708*rLin + 0.5363325363*gLin + 0.0514459929*bLin
	mCub := 0.2119034982*rLin + 0.6806995451*gLin + 0.1073969566*bLin
	sCub := 0.0883024619*rLin + 0.2817188376*gLin + 0.6299787005*bLin

	l_ := math.Cbrt(math.Max(0, lCub))
	m_ := math.Cbrt(math.Max(0, mCub))
	s_ := math.Cbrt(math.Max(0, sCub))

	l = 0.2104542553*l_ + 0.7936177850*m_ - 0.0040720468*s_
	a := 1.9779984951*l_ - 2.4285922050*m_ + 0.4505937099*s_
	b := 0.0259040371*l_ + 0.7827717662*m_ - 0.8086757660*s_
	c = math.Hypot(a, b)
	if c < 1e-7 {
		hDeg = 0
	} else {
		hDeg = mod360(math.Atan2(b, a) * 180.0 / math.Pi)
	}
	return l, c, hDeg
}

// LinToSRGBChan applies the sRGB companding transfer function to a linear channel.
func LinToSRGBChan(u float64) float64 {
	if u <= 0 {
		return 0
	}
	if u >= 1 {
		return 1
	}
	if u <= 0.0031308 {
		return 12.92 * u
	}
	return 1.055*math.Pow(u, 1.0/2.4) - 0.055
}

// SRGBChanToLin linearizes a normalized sRGB channel in [0, 1].
func SRGBChanToLin(v float64) float64 {
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

// SRGBToOKLCH converts an 8-bit sRGB color to OKLCH.
func SRGBToOKLCH(rgb RGB) (l, c, h float64) {
	return LinSRGBToOKLCH(
		SRGBChanToLin(float64(rgb.R)/255.0),
		SRGBChanToLin(float64(rgb.G)/255.0),
		SRGBChanToLin(float64(rgb.B)/255.0),
	)
}

// ClampChromaSRGB performs 32-step bisection to find the maximum chroma in [0, cTarget]
// that lies within the linear sRGB cube [0, 1]^3.
func ClampChromaSRGB(l, cTarget, hDeg float64) float64 {
	if l <= 0 || l >= 1 || cTarget <= 0 {
		return 0
	}
	const eps = 1e-6
	inGamut := func(c float64) bool {
		r, g, b := OKLCHToLinSRGB(l, c, hDeg)
		return r >= -eps && r <= 1+eps && g >= -eps && g <= 1+eps && b >= -eps && b <= 1+eps
	}
	if inGamut(cTarget) {
		return cTarget
	}
	lo, hi := 0.0, cTarget
	for range 32 {
		mid := 0.5 * (lo + hi)
		if inGamut(mid) {
			lo = mid
		} else {
			hi = mid
		}
	}
	return lo
}

// MakeToken builds a gamut-safe sRGB ColorToken from target OKLCH coordinates.
func MakeToken(name string, lVal, cTarget, hDeg float64) ColorToken {
	lClamped := math.Max(0, math.Min(1, lVal))
	cSafe := ClampChromaSRGB(lClamped, math.Max(0, cTarget), hDeg)
	rLin, gLin, bLin := OKLCHToLinSRGB(lClamped, cSafe, hDeg)
	rgb := RGB{
		R: uint8(math.Round(LinToSRGBChan(rLin) * 255.0)),
		G: uint8(math.Round(LinToSRGBChan(gLin) * 255.0)),
		B: uint8(math.Round(LinToSRGBChan(bLin) * 255.0)),
	}
	return ColorToken{
		Name: name,
		L:    lClamped,
		C:    cSafe,
		H:    mod360(hDeg),
		RGB:  rgb,
	}
}

// WCAGLuminance computes WCAG 2.1 relative luminance for an 8-bit sRGB color.
func WCAGLuminance(rgb RGB) float64 {
	r := SRGBChanToLin(float64(rgb.R) / 255.0)
	g := SRGBChanToLin(float64(rgb.G) / 255.0)
	b := SRGBChanToLin(float64(rgb.B) / 255.0)
	return 0.2126*r + 0.7152*g + 0.0722*b
}

// WCAGContrast computes the WCAG 2.1 contrast ratio in [1, 21] between two colors.
func WCAGContrast(a, b RGB) float64 {
	l1 := WCAGLuminance(a)
	l2 := WCAGLuminance(b)
	if l2 > l1 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

// APCALc computes the exact APCA-W3 0.0.98G-4g (SAPC-4G) polarity-aware lightness contrast (Lc).
// Positive Lc indicates dark text on a light background; negative Lc indicates light text on a dark background.
func APCALc(txt, bg RGB) float64 {
	txtY := 0.2126729*math.Pow(float64(txt.R)/255.0, 2.4) +
		0.7151522*math.Pow(float64(txt.G)/255.0, 2.4) +
		0.0721750*math.Pow(float64(txt.B)/255.0, 2.4)
	bgY := 0.2126729*math.Pow(float64(bg.R)/255.0, 2.4) +
		0.7151522*math.Pow(float64(bg.G)/255.0, 2.4) +
		0.0721750*math.Pow(float64(bg.B)/255.0, 2.4)

	if txtY <= 0.022 {
		txtY += math.Pow(0.022-txtY, 1.414)
	}
	if bgY <= 0.022 {
		bgY += math.Pow(0.022-bgY, 1.414)
	}
	if math.Abs(bgY-txtY) < 0.0005 {
		return 0.0
	}
	if bgY > txtY {
		sapc := (math.Pow(bgY, 0.56) - math.Pow(txtY, 0.57)) * 1.14
		if sapc < 0.1 {
			return 0.0
		}
		return (sapc - 0.027) * 100.0
	}
	sapc := (math.Pow(bgY, 0.65) - math.Pow(txtY, 0.62)) * 1.14
	if sapc > -0.1 {
		return 0.0
	}
	return (sapc + 0.027) * 100.0
}

func solveTone(name string, lSeed, lExtreme, cTarget, hDeg float64, surfaces []RGB, minWCAG, minAbsLc float64) ColorToken {
	passes := func(tok ColorToken) bool {
		for _, s := range surfaces {
			if WCAGContrast(tok.RGB, s) < minWCAG {
				return false
			}
			if minAbsLc > 0 && math.Abs(APCALc(tok.RGB, s)) < minAbsLc {
				return false
			}
		}
		return true
	}

	seedTok := MakeToken(name, lSeed, cTarget, hDeg)
	if passes(seedTok) {
		return seedTok
	}

	lo, hi := 0.0, 1.0
	best := MakeToken(name, lExtreme, cTarget, hDeg)
	for range 36 {
		mid := 0.5 * (lo + hi)
		lTry := lSeed + mid*(lExtreme-lSeed)
		cand := MakeToken(name, lTry, cTarget, hDeg)
		if passes(cand) {
			best = cand
			hi = mid
		} else {
			lo = mid
		}
	}
	return best
}

func solveAccentPair(accentHue, accentC float64, darkMode bool, surfaces []RGB) (ColorToken, ColorToken) {
	inkL, inkC := 0.988, 0.004
	if darkMode {
		inkL, inkC = 0.132, 0.016
	}
	inkTok := MakeToken("--accent-ink", inkL, inkC, accentHue)

	if darkMode {
		for i := -16; i < 40; i++ {
			lTry := 0.72 + 0.005*float64(i)
			acc := MakeToken("--accent", lTry, accentC, accentHue)
			if WCAGContrast(inkTok.RGB, acc.RGB) >= 4.62 && math.Abs(APCALc(inkTok.RGB, acc.RGB)) >= 60.0 {
				minSurf := math.Min(WCAGContrast(acc.RGB, surfaces[0]), WCAGContrast(acc.RGB, surfaces[1]))
				if minSurf >= 3.05 {
					return acc, inkTok
				}
			}
		}
	} else {
		for i := -12; i < 48; i++ {
			lTry := 0.48 - 0.005*float64(i)
			acc := MakeToken("--accent", lTry, accentC, accentHue)
			if WCAGContrast(inkTok.RGB, acc.RGB) >= 4.62 && math.Abs(APCALc(inkTok.RGB, acc.RGB)) >= 60.0 {
				minSurf := math.Min(WCAGContrast(acc.RGB, surfaces[0]), WCAGContrast(acc.RGB, surfaces[1]))
				if minSurf >= 3.05 {
					return acc, inkTok
				}
			}
		}
	}

	fallbackL, extremeL := 0.43, 0.30
	if darkMode {
		fallbackL, extremeL = 0.79, 0.88
	}
	acc := solveTone("--accent", fallbackL, extremeL, accentC, accentHue, []RGB{inkTok.RGB}, 4.65, 60.0)
	return acc, inkTok
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round2(v float64) float64 { return math.Round(v*100) / 100 }

// SynthesizeModePalette builds a gamut-safe, contrast-verified palette for one register and polarity.
func SynthesizeModePalette(hue, accentHue float64, register, mode string) ModePalette {
	cfg, ok := Registers[register]
	if !ok {
		cfg = Registers["technical"]
		register = "technical"
	}
	dark := mode == "dark"
	baseH := mod360(hue)
	cSurf := cfg.CLight
	lBg := cfg.LLight
	if dark {
		cSurf = cfg.CDark
		lBg = cfg.LDark
	}

	var bg, surface, raised, raisedHover, fg, fg2, fgMuted, borderCtrl, okTok, warnTok, dangerTok ColorToken
	if dark {
		bg = MakeToken("--bg", lBg, cSurf, baseH)
		surface = MakeToken("--surface", lBg+0.038, cSurf*1.15, baseH)
		raised = MakeToken("--raised", lBg+0.078, cSurf*1.30, baseH)
		raisedHover = MakeToken("--raised-hover", lBg+0.112, cSurf*1.35, baseH)
		allSurfs := []RGB{bg.RGB, surface.RGB, raised.RGB}

		fg = solveTone("--fg", 0.952, 0.992, cSurf*0.65, baseH, allSurfs, 7.0, 85.0)
		fg2 = solveTone("--fg-2", 0.785, 0.960, cSurf*0.90, baseH, allSurfs, 5.5, 68.0)
		fgMuted = solveTone("--fg-muted", 0.695, 0.920, cSurf*0.95, baseH, allSurfs, 4.6, 58.0)
		borderCtrl = solveTone("--border-control", 0.490, 0.850, cSurf*1.10, baseH, []RGB{bg.RGB, surface.RGB}, 3.08, 0.0)

		okTok = solveTone("--ok", 0.750, 0.900, 0.135, 156.0, []RGB{bg.RGB, surface.RGB}, 4.6, 58.0)
		warnTok = solveTone("--warn", 0.790, 0.920, 0.130, 78.0, []RGB{bg.RGB, surface.RGB}, 4.6, 58.0)
		dangerTok = solveTone("--danger", 0.695, 0.880, 0.165, 25.0, []RGB{bg.RGB, surface.RGB}, 4.6, 58.0)
	} else {
		bg = MakeToken("--bg", lBg, cSurf, baseH)
		surface = MakeToken("--surface", lBg-0.028, cSurf*1.15, baseH)
		raised = MakeToken("--raised", lBg-0.058, cSurf*1.30, baseH)
		raisedHover = MakeToken("--raised-hover", lBg-0.088, cSurf*1.35, baseH)
		allSurfs := []RGB{bg.RGB, surface.RGB, raised.RGB}

		fg = solveTone("--fg", 0.180, 0.070, cSurf*0.90, baseH, allSurfs, 7.0, 85.0)
		fg2 = solveTone("--fg-2", 0.345, 0.120, cSurf*0.95, baseH, allSurfs, 5.5, 68.0)
		fgMuted = solveTone("--fg-muted", 0.445, 0.160, cSurf*0.95, baseH, allSurfs, 4.6, 58.0)
		borderCtrl = solveTone("--border-control", 0.545, 0.180, cSurf*1.05, baseH, []RGB{bg.RGB, surface.RGB}, 3.08, 0.0)

		okTok = solveTone("--ok", 0.460, 0.220, 0.130, 154.0, []RGB{bg.RGB, surface.RGB}, 4.6, 58.0)
		warnTok = solveTone("--warn", 0.470, 0.220, 0.125, 68.0, []RGB{bg.RGB, surface.RGB}, 4.6, 58.0)
		dangerTok = solveTone("--danger", 0.475, 0.220, 0.165, 25.0, []RGB{bg.RGB, surface.RGB}, 4.6, 58.0)
	}

	accent, accentInk := solveAccentPair(accentHue, cfg.AccentC, dark, []RGB{bg.RGB, surface.RGB})
	ordered := []ColorToken{
		bg, surface, raised, raisedHover, fg, fg2, fgMuted, borderCtrl,
		accent, accentInk, okTok, warnTok, dangerTok,
	}

	tokMap := make(map[string]TokenSpec, len(ordered))
	tokOrder := make([]string, 0, len(ordered))
	for _, t := range ordered {
		tokOrder = append(tokOrder, t.Name)
		tokMap[t.Name] = TokenSpec{
			OKLCH: t.OKLCHCSS(),
			Hex:   t.Hex(),
			RGB:   [3]int{int(t.RGB.R), int(t.RGB.G), int(t.RGB.B)},
		}
	}

	metric := func(a, b RGB) ContrastMetric {
		return ContrastMetric{
			WCAG:   round2(WCAGContrast(a, b)),
			APCALc: round1(APCALc(a, b)),
		}
	}

	return ModePalette{
		Mode:       mode,
		Register:   register,
		Hue:        round1(baseH),
		AccentHue:  round1(mod360(accentHue)),
		TokenOrder: tokOrder,
		Tokens:     tokMap,
		Derived: map[string]string{
			"--line":           "color-mix(in oklch, var(--fg) 10%, transparent)",
			"--line-strong":    "color-mix(in oklch, var(--fg) 16%, transparent)",
			"--accent-tint":    "color-mix(in oklch, var(--accent) 11%, transparent)",
			"--ok-surface":     "color-mix(in oklch, var(--ok) 12%, var(--surface))",
			"--warn-surface":   "color-mix(in oklch, var(--warn) 12%, var(--surface))",
			"--danger-surface": "color-mix(in oklch, var(--danger) 13%, var(--surface))",
		},
		Typography: map[string]string{
			"--font-display": cfg.FontDisplay,
			"--font-sans":    cfg.FontSans,
			"--font-mono":    cfg.FontMono,
		},
		Radii: map[string]string{
			"--radius-sm": cfg.RadiusSM,
			"--radius-md": cfg.RadiusMD,
		},
		Metrics: map[string]ContrastMetric{
			"fg_on_bg":                  metric(fg.RGB, bg.RGB),
			"fg_on_raised":              metric(fg.RGB, raised.RGB),
			"fg2_on_raised":             metric(fg2.RGB, raised.RGB),
			"fg_muted_on_bg":            metric(fgMuted.RGB, bg.RGB),
			"fg_muted_on_raised":        metric(fgMuted.RGB, raised.RGB),
			"border_control_on_bg":      metric(borderCtrl.RGB, bg.RGB),
			"border_control_on_surface": metric(borderCtrl.RGB, surface.RGB),
			"accent_ink_on_accent":      metric(accentInk.RGB, accent.RGB),
			"accent_on_bg":              metric(accent.RGB, bg.RGB),
		},
	}
}

var derivedOrder = []string{
	"--line", "--line-strong", "--accent-tint",
	"--ok-surface", "--warn-surface", "--danger-surface",
}

// FormatPaletteCSS renders synthesized palettes as layered CSS custom properties.
func FormatPaletteCSS(palettes []ModePalette) string {
	var sb strings.Builder
	sb.WriteString("@layer reset, tokens, base, layout, components, utilities;\n\n@layer tokens {\n")
	for idx, pal := range palettes {
		sel := ":root"
		if len(palettes) > 1 {
			if idx == 0 {
				sel = fmt.Sprintf(`:root, [data-theme="%s"]`, pal.Mode)
			} else {
				sel = fmt.Sprintf(`[data-theme="%s"]`, pal.Mode)
			}
		}
		fmt.Fprintf(&sb, "  %s {\n", sel)
		fmt.Fprintf(&sb, "    color-scheme: %s;\n", pal.Mode)
		for _, name := range pal.TokenOrder {
			info := pal.Tokens[name]
			fmt.Fprintf(&sb, "    %s: %s; /* %s */\n", name, info.OKLCH, info.Hex)
		}
		for _, name := range derivedOrder {
			if expr, ok := pal.Derived[name]; ok {
				fmt.Fprintf(&sb, "    %s: %s;\n", name, expr)
			}
		}
		if idx == 0 {
			for _, name := range []string{"--font-display", "--font-sans", "--font-mono"} {
				fmt.Fprintf(&sb, "    %s: %s;\n", name, pal.Typography[name])
			}
			for _, name := range []string{"--radius-sm", "--radius-md"} {
				fmt.Fprintf(&sb, "    %s: %s;\n", name, pal.Radii[name])
			}
			sb.WriteString("    --ease-out: cubic-bezier(0.23, 1, 0.32, 1);\n")
			sb.WriteString("    --ease-in-out: cubic-bezier(0.77, 0, 0.175, 1);\n")
			sb.WriteString("    --ease-drawer: cubic-bezier(0.32, 0.72, 0, 1);\n")
		}
		sb.WriteString("  }\n")
	}
	if len(palettes) == 2 {
		sec := palettes[1]
		fmt.Fprintf(&sb, "  @media (prefers-color-scheme: %s) {\n", sec.Mode)
		sb.WriteString("    :root:not([data-theme]) {\n")
		fmt.Fprintf(&sb, "      color-scheme: %s;\n", sec.Mode)
		for _, name := range sec.TokenOrder {
			info := sec.Tokens[name]
			fmt.Fprintf(&sb, "      %s: %s; /* %s */\n", name, info.OKLCH, info.Hex)
		}
		sb.WriteString("    }\n  }\n")
	}
	sb.WriteString("}")
	return sb.String()
}

// FormatPaletteDesignMD renders synthesized palettes as a DESIGN.md token contract.
func FormatPaletteDesignMD(palettes []ModePalette) string {
	primary := palettes[0]
	modes := make([]string, len(palettes))
	for i, p := range palettes {
		modes[i] = p.Mode
	}
	var sb strings.Builder
	sb.WriteString("# DESIGN.md\n")
	fmt.Fprintf(&sb, "- Aesthetic register: %s\n", primary.Register)
	fmt.Fprintf(&sb, "- Color polarity: %s\n", strings.Join(modes, " + "))
	fmt.Fprintf(&sb, "- Base hue: %.1f / Accent hue: %.1f\n", primary.Hue, primary.AccentHue)
	for _, pal := range palettes {
		fmt.Fprintf(&sb, "- Palette (%s OKLCH):\n", pal.Mode)
		for _, name := range pal.TokenOrder {
			info := pal.Tokens[name]
			fmt.Fprintf(&sb, "  - %s: %s (%s)\n", name, info.OKLCH, info.Hex)
		}
		m := pal.Metrics
		fmt.Fprintf(&sb, "  - Verified contrast (%s): fg/bg %.2f:1 (Lc %.1f), muted/raised %.2f:1 (Lc %.1f), border/surface %.2f:1, accent-ink/accent %.2f:1 (Lc %.1f)\n",
			pal.Mode,
			m["fg_on_bg"].WCAG, m["fg_on_bg"].APCALc,
			m["fg_muted_on_raised"].WCAG, m["fg_muted_on_raised"].APCALc,
			m["border_control_on_surface"].WCAG,
			m["accent_ink_on_accent"].WCAG, m["accent_ink_on_accent"].APCALc,
		)
	}
	sb.WriteString("- Typography:\n")
	fmt.Fprintf(&sb, "  - Display: %s\n", primary.Typography["--font-display"])
	fmt.Fprintf(&sb, "  - Body: %s\n", primary.Typography["--font-sans"])
	fmt.Fprintf(&sb, "  - Mono: %s (tabular-nums on live metrics/prices/tables)\n", primary.Typography["--font-mono"])
	fmt.Fprintf(&sb, "- Radii & borders: %s controls, %s containers, 1px solid hairlines\n", primary.Radii["--radius-sm"], primary.Radii["--radius-md"])
	sb.WriteString("- Motion: 0ms on 100+/day switches, 140ms hover color/transform, 200-240ms @starting-style overlays")
	return sb.String()
}

// FormatPaletteText renders a compact human-readable token summary.
func FormatPaletteText(palettes []ModePalette) string {
	var sb strings.Builder
	for i, pal := range palettes {
		if i > 0 {
			sb.WriteString("\n")
		}
		fmt.Fprintf(&sb, "Palette [%s / %s] hue=%.1f accent=%.1f\n", pal.Register, pal.Mode, pal.Hue, pal.AccentHue)
		for _, name := range pal.TokenOrder {
			info := pal.Tokens[name]
			fmt.Fprintf(&sb, "  %-18s %-32s %s\n", name, info.OKLCH, info.Hex)
		}
	}
	return strings.TrimRight(sb.String(), "\n")
}

var (
	hexColorRe = regexp.MustCompile(`^#([0-9a-fA-F]{3,8})$`)
	oklchRe    = regexp.MustCompile(`(?i)^oklch\(\s*([0-9.]+%?)\s+([0-9.]+)\s+([0-9.+-]+)(?:deg)?(?:\s*/\s*([0-9.]+%?))?\s*\)$`)
	rgbRe      = regexp.MustCompile(`(?i)^rgba?\(\s*([0-9.]+)\s*[,\s]\s*([0-9.]+)\s*[,\s]\s*([0-9.]+)(?:\s*[,/]\s*([0-9.]+%?))?\s*\)$`)
	hslRe      = regexp.MustCompile(`(?i)^hsla?\(\s*([0-9.+-]+)(?:deg)?\s*[,\s]\s*([0-9.]+)%\s*[,\s]\s*([0-9.]+)%(?:\s*[,/]\s*([0-9.]+%?))?\s*\)$`)
	varRefRe   = regexp.MustCompile(`^var\(\s*(--[A-Za-z0-9_-]+)\s*\)$`)
	colorMixRe = regexp.MustCompile(`(?i)^color-mix\(\s*in\s+(oklch|srgb)\s*,\s*(.+?)\s+(\d+(?:\.\d+)?)%\s*,\s*(.+?)\s*\)$`)
	cssVarDecl = regexp.MustCompile(`(--[A-Za-z0-9_-]+)\s*:\s*([^;}\n]+)`)
	blockComRe = regexp.MustCompile(`/\*[\s\S]*?\*/`)
)

func parseAlpha(raw string) float64 {
	if raw == "" {
		return 1.0
	}
	if strings.HasSuffix(raw, "%") {
		v, _ := strconv.ParseFloat(strings.TrimSuffix(raw, "%"), 64)
		return math.Max(0, math.Min(1, v/100.0))
	}
	v, _ := strconv.ParseFloat(raw, 64)
	return math.Max(0, math.Min(1, v))
}

func hslToRGB(hDeg, sPct, lPct float64) (float64, float64, float64) {
	h := mod360(hDeg) / 360.0
	s := math.Max(0, math.Min(1, sPct/100.0))
	l := math.Max(0, math.Min(1, lPct/100.0))
	if s == 0 {
		v := l * 255.0
		return v, v, v
	}
	var q float64
	if l < 0.5 {
		q = l * (1 + s)
	} else {
		q = l + s - l*s
	}
	p := 2*l - q
	hue2rgb := func(t float64) float64 {
		if t < 0 {
			t += 1
		}
		if t > 1 {
			t -= 1
		}
		switch {
		case t < 1.0/6.0:
			return p + (q-p)*6*t
		case t < 0.5:
			return q
		case t < 2.0/3.0:
			return p + (q-p)*(2.0/3.0-t)*6
		default:
			return p
		}
	}
	return hue2rgb(h+1.0/3.0) * 255.0, hue2rgb(h) * 255.0, hue2rgb(h-1.0/3.0) * 255.0
}

// ParseCSSRGBA resolves CSS hex, rgb(), hsl(), oklch(), var(), and color-mix() into RGBA.
func ParseCSSRGBA(expr string, rawVars map[string]string, depth int) (RGBA, bool) {
	if depth > 8 {
		return RGBA{}, false
	}
	val := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(expr), ";"))
	switch strings.ToLower(val) {
	case "transparent":
		return RGBA{0, 0, 0, 0}, true
	case "white":
		return RGBA{255, 255, 255, 1}, true
	case "black":
		return RGBA{0, 0, 0, 1}, true
	}

	if m := varRefRe.FindStringSubmatch(val); len(m) == 2 {
		if ref, ok := rawVars[m[1]]; ok {
			return ParseCSSRGBA(ref, rawVars, depth+1)
		}
		return RGBA{}, false
	}

	if m := hexColorRe.FindStringSubmatch(val); len(m) == 2 {
		hx := m[1]
		parseHexByte := func(s string) float64 {
			v, _ := strconv.ParseUint(s, 16, 8)
			return float64(v)
		}
		switch len(hx) {
		case 3:
			return RGBA{parseHexByte(hx[0:1] + hx[0:1]), parseHexByte(hx[1:2] + hx[1:2]), parseHexByte(hx[2:3] + hx[2:3]), 1.0}, true
		case 4:
			return RGBA{parseHexByte(hx[0:1] + hx[0:1]), parseHexByte(hx[1:2] + hx[1:2]), parseHexByte(hx[2:3] + hx[2:3]), parseHexByte(hx[3:4]+hx[3:4]) / 255.0}, true
		case 6:
			return RGBA{parseHexByte(hx[0:2]), parseHexByte(hx[2:4]), parseHexByte(hx[4:6]), 1.0}, true
		case 8:
			return RGBA{parseHexByte(hx[0:2]), parseHexByte(hx[2:4]), parseHexByte(hx[4:6]), parseHexByte(hx[6:8]) / 255.0}, true
		}
	}

	if m := oklchRe.FindStringSubmatch(val); len(m) == 5 {
		lRaw, cRaw, hRaw, aRaw := m[1], m[2], m[3], m[4]
		var lVal float64
		if strings.HasSuffix(lRaw, "%") {
			v, _ := strconv.ParseFloat(strings.TrimSuffix(lRaw, "%"), 64)
			lVal = v / 100.0
		} else {
			lVal, _ = strconv.ParseFloat(lRaw, 64)
		}
		cVal, _ := strconv.ParseFloat(cRaw, 64)
		hVal, _ := strconv.ParseFloat(hRaw, 64)
		tok := MakeToken("_", lVal, cVal, hVal)
		return RGBA{float64(tok.RGB.R), float64(tok.RGB.G), float64(tok.RGB.B), parseAlpha(aRaw)}, true
	}

	if m := rgbRe.FindStringSubmatch(val); len(m) == 5 {
		r, _ := strconv.ParseFloat(m[1], 64)
		g, _ := strconv.ParseFloat(m[2], 64)
		b, _ := strconv.ParseFloat(m[3], 64)
		return RGBA{r, g, b, parseAlpha(m[4])}, true
	}

	if m := hslRe.FindStringSubmatch(val); len(m) == 5 {
		h, _ := strconv.ParseFloat(m[1], 64)
		s, _ := strconv.ParseFloat(m[2], 64)
		l, _ := strconv.ParseFloat(m[3], 64)
		r, g, b := hslToRGB(h, s, l)
		return RGBA{r, g, b, parseAlpha(m[4])}, true
	}

	if m := colorMixRe.FindStringSubmatch(val); len(m) == 5 {
		c1, ok1 := ParseCSSRGBA(m[2], rawVars, depth+1)
		c2, ok2 := ParseCSSRGBA(m[4], rawVars, depth+1)
		if !ok1 || !ok2 {
			return RGBA{}, false
		}
		pct, _ := strconv.ParseFloat(m[3], 64)
		p1 := pct / 100.0
		p2 := 1.0 - p1
		if c2.A == 0 {
			return RGBA{c1.R, c1.G, c1.B, c1.A * p1}, true
		}
		if c1.A == 0 {
			return RGBA{c2.R, c2.G, c2.B, c2.A * p2}, true
		}
		aOut := c1.A*p1 + c2.A*p2
		if aOut <= 1e-6 {
			return RGBA{0, 0, 0, 0}, true
		}
		return RGBA{
			R: (c1.R*c1.A*p1 + c2.R*c2.A*p2) / aOut,
			G: (c1.G*c1.A*p1 + c2.G*c2.A*p2) / aOut,
			B: (c1.B*c1.A*p1 + c2.B*c2.A*p2) / aOut,
			A: aOut,
		}, true
	}

	return RGBA{}, false
}

func compositeOver(fg RGBA, bg RGB) RGB {
	a := fg.A
	clamp8 := func(v float64) uint8 {
		if v < 0 {
			return 0
		}
		if v > 255 {
			return 255
		}
		return uint8(math.Round(v))
	}
	return RGB{
		R: clamp8(fg.R*a + float64(bg.R)*(1-a)),
		G: clamp8(fg.G*a + float64(bg.G)*(1-a)),
		B: clamp8(fg.B*a + float64(bg.B)*(1-a)),
	}
}

// AuditTokenFile extracts CSS custom-property color tokens from a CSS/HTML file and verifies contrast.
func AuditTokenFile(path string) (AuditReport, error) {
	rawBytes, err := output.ReadFilePooled(path)
	if err != nil {
		return AuditReport{File: path}, err
	}
	clean := blockComRe.ReplaceAllString(string(rawBytes), "")
	rawVars := make(map[string]string)
	for _, m := range cssVarDecl.FindAllStringSubmatch(clean, -1) {
		name := strings.TrimSpace(m[1])
		expr := strings.TrimSpace(m[2])
		if _, exists := rawVars[name]; !exists {
			rawVars[name] = expr
		}
	}

	bgExpr := rawVars["--bg"]
	if bgExpr == "" {
		bgExpr = rawVars["--background"]
	}
	if bgExpr == "" {
		bgExpr = "#ffffff"
	}
	bgRGB := RGB{255, 255, 255}
	if bgRGBA, ok := ParseCSSRGBA(bgExpr, rawVars, 0); ok {
		bgRGB = compositeOver(bgRGBA, RGB{255, 255, 255})
	}

	surfExpr := rawVars["--surface"]
	if surfExpr == "" {
		surfExpr = rawVars["--card"]
	}
	surfRGB := bgRGB
	if surfExpr != "" {
		if surfRGBA, ok := ParseCSSRGBA(surfExpr, rawVars, 0); ok {
			surfRGB = compositeOver(surfRGBA, bgRGB)
		}
	}

	type checkPair struct {
		fgName  string
		bgName  string
		fixedBG *RGB
		minWCAG float64
		minLc   float64
	}
	checks := []checkPair{
		{"--fg", "--bg", &bgRGB, 4.5, 60.0},
		{"--foreground", "--background", &bgRGB, 4.5, 60.0},
		{"--fg", "--surface", &surfRGB, 4.5, 60.0},
		{"--fg-2", "--bg", &bgRGB, 4.5, 55.0},
		{"--fg-muted", "--bg", &bgRGB, 4.5, 50.0},
		{"--muted-foreground", "--background", &bgRGB, 4.5, 50.0},
		{"--fg-muted", "--surface", &surfRGB, 4.5, 50.0},
		{"--border-control", "--bg", &bgRGB, 1.8, 0.0},
		{"--accent-ink", "--accent", nil, 4.5, 55.0},
		{"--primary-foreground", "--primary", nil, 4.5, 55.0},
	}

	var rows []AuditPairResult
	failures := 0
	for _, chk := range checks {
		fgExpr, ok := rawVars[chk.fgName]
		if !ok {
			continue
		}
		var targetBG RGB
		if chk.fixedBG == nil {
			bExpr, ok := rawVars[chk.bgName]
			if !ok {
				continue
			}
			bRGBA, ok := ParseCSSRGBA(bExpr, rawVars, 0)
			if !ok {
				continue
			}
			targetBG = compositeOver(bRGBA, bgRGB)
		} else {
			if _, ok := rawVars[chk.bgName]; !ok && chk.bgName != "--bg" && chk.bgName != "--background" {
				continue
			}
			targetBG = *chk.fixedBG
		}

		fRGBA, ok := ParseCSSRGBA(fgExpr, rawVars, 0)
		if !ok {
			continue
		}
		fgComp := compositeOver(fRGBA, targetBG)
		ratio := WCAGContrast(fgComp, targetBG)
		lc := APCALc(fgComp, targetBG)
		passed := ratio >= chk.minWCAG && (chk.minLc <= 0 || math.Abs(lc) >= chk.minLc)
		status := "PASS"
		if !passed {
			status = "FAIL"
			failures++
		}
		rows = append(rows, AuditPairResult{
			Pair:    fmt.Sprintf("%s on %s", chk.fgName, chk.bgName),
			FgHex:   fmt.Sprintf("#%02x%02x%02x", fgComp.R, fgComp.G, fgComp.B),
			BgHex:   fmt.Sprintf("#%02x%02x%02x", targetBG.R, targetBG.G, targetBG.B),
			WCAG:    round2(ratio),
			MinWCAG: chk.minWCAG,
			APCALc:  round1(lc),
			Status:  status,
		})
	}

	return AuditReport{
		File:     path,
		Pairs:    rows,
		Failures: failures,
	}, nil
}

// RunPalette is the CLI entrypoint for perceptual OKLCH palette synthesis and auditing.
func RunPalette(args []string) int {
	return runPaletteWithWriter(args, os.Stdout, os.Stderr)
}

func runPaletteWithWriter(args []string, stdout, stderr io.Writer) int {
	raw := make([]string, len(args))
	copy(raw, args)

	subcmd := ""
	if len(raw) > 0 && (raw[0] == "generate" || raw[0] == "audit") {
		subcmd = raw[0]
		raw = raw[1:]
	}

	// Reorder so flags placed after a positional filename still parse cleanly.
	flagArgs, posArgs := splitFlagsAndPositionals(raw, map[string]bool{
		"--audit": true, "--hue": true, "--accent-hue": true,
		"--register": true, "--mode": true, "--format": true,
	})

	fs := flag.NewFlagSet("ui-palette", flag.ContinueOnError)
	fs.SetOutput(stderr)

	auditFlag := fs.String("audit", "", "Audit CSS/HTML token file")
	hueFlag := fs.Float64("hue", 250.0, "Base neutral surface hue (0-360)")
	accentHueFlag := fs.Float64("accent-hue", math.NaN(), "Accent hue (0-360); defaults by register")
	registerFlag := fs.String("register", "technical", "Aesthetic register")
	modeFlag := fs.String("mode", "both", "Polarity: dark, light, or both")
	formatFlag := fs.String("format", "", "Output format: css, design-md, json, or text")
	strictFlag := fs.Bool("strict", false, "Exit 1 if any audited token pair fails thresholds")

	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}

	auditPath := *auditFlag
	if auditPath == "" && subcmd == "audit" && len(posArgs) > 0 {
		auditPath = posArgs[0]
	}

	if subcmd == "audit" || auditPath != "" {
		if auditPath == "" {
			fmt.Fprintln(stderr, "ERROR: --audit <file> or 'audit <file>' requires a file path")
			return 1
		}
		if _, err := os.Stat(auditPath); err != nil {
			fmt.Fprintf(stderr, "ERROR: token file not found: %s\n", auditPath)
			return 1
		}
		report, err := AuditTokenFile(auditPath)
		if err != nil {
			fmt.Fprintf(stderr, "ERROR: %v\n", err)
			return 1
		}
		fmtMode := strings.ToLower(strings.TrimSpace(*formatFlag))
		if fmtMode == "" {
			fmtMode = "text"
		}
		if fmtMode == "json" {
			_ = output.WriteJSON(stdout, report) // best-effort: stdout/temp I/O
		} else {
			if len(report.Pairs) == 0 {
				fmt.Fprintf(stdout, "WARN: no recognized CSS custom-property color pairs found in %s\n", auditPath)
			}
			for _, r := range report.Pairs {
				fmt.Fprintf(stdout, "%s: %-28s %s on %s -> WCAG %5.2f:1 (min %.1f:1), APCA Lc %+6.1f\n",
					r.Status, r.Pair, r.FgHex, r.BgHex, r.WCAG, r.MinWCAG, r.APCALc)
			}
		}
		if report.Failures > 0 && (*strictFlag || subcmd == "audit") {
			return 1
		}
		return 0
	}

	reg := strings.ToLower(strings.TrimSpace(*registerFlag))
	cfg, ok := Registers[reg]
	if !ok {
		fmt.Fprintf(stderr, "ERROR: unknown --register %q\n", reg)
		return 2
	}
	mode := strings.ToLower(strings.TrimSpace(*modeFlag))
	if mode != "dark" && mode != "light" && mode != "both" {
		fmt.Fprintf(stderr, "ERROR: unknown --mode %q (expected dark, light, or both)\n", mode)
		return 2
	}

	accH := *accentHueFlag
	if math.IsNaN(accH) {
		accH = mod360(*hueFlag + cfg.AccentOffset)
	}

	var modes []string
	if mode == "both" {
		if reg == "editorial" || reg == "warm" || reg == "swiss" || reg == "daylight" {
			modes = []string{"light", "dark"}
		} else {
			modes = []string{"dark", "light"}
		}
	} else {
		modes = []string{mode}
	}

	palettes := make([]ModePalette, 0, len(modes))
	for _, m := range modes {
		palettes = append(palettes, SynthesizeModePalette(*hueFlag, accH, reg, m))
	}

	fmtMode := strings.ToLower(strings.TrimSpace(*formatFlag))
	if fmtMode == "" {
		fmtMode = "css"
	}
	switch fmtMode {
	case "json":
		if len(palettes) == 1 {
			_ = output.WriteJSON(stdout, palettes[0]) // best-effort: stdout/temp I/O
		} else {
			_ = output.WriteJSON(stdout, palettes) // best-effort: stdout/temp I/O
		}
	case "design-md":
		fmt.Fprintln(stdout, FormatPaletteDesignMD(palettes))
	case "text":
		fmt.Fprintln(stdout, FormatPaletteText(palettes))
	case "css":
		fmt.Fprintln(stdout, FormatPaletteCSS(palettes))
	default:
		fmt.Fprintf(stderr, "ERROR: unknown --format %q\n", fmtMode)
		return 2
	}
	return 0
}

// splitFlagsAndPositionals separates flags (with value-taking flag names) from positional args.
func splitFlagsAndPositionals(args []string, valueFlags map[string]bool) (flags, positionals []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positionals = append(positionals, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			flags = append(flags, a)
			norm := a
			if !strings.HasPrefix(norm, "--") && len(norm) > 1 {
				norm = "-" + norm
			}
			if !strings.Contains(a, "=") && valueFlags[norm] && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		positionals = append(positionals, a)
	}
	return flags, positionals
}
