package ui

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Honkware/lilskil/internal/output"
)

// --- OKLCH / WCAG / APCA Math Oracle Tests ---

func TestOKLCHRoundtripOracle(t *testing.T) {
	colors := []RGB{
		{0, 0, 0},
		{255, 255, 255},
		{255, 0, 0},
		{0, 255, 0},
		{0, 0, 255},
		{34, 48, 72},
		{212, 165, 98},
		{128, 128, 128},
	}
	for _, c := range colors {
		l, ch, h := SRGBToOKLCH(c)
		tok := MakeToken("test", l, ch, h)
		dr := math.Abs(float64(tok.RGB.R) - float64(c.R))
		dg := math.Abs(float64(tok.RGB.G) - float64(c.G))
		db := math.Abs(float64(tok.RGB.B) - float64(c.B))
		if dr > 1 || dg > 1 || db > 1 {
			t.Errorf("roundtrip mismatch for %+v -> oklch(%.4f %.4f %.1f) -> %+v", c, l, ch, h, tok.RGB)
		}
	}
}

func TestClampChromaSRGBGamutSafety(t *testing.T) {
	for _, h := range []float64{0, 45, 120, 180, 250, 310} {
		for _, l := range []float64{0.15, 0.5, 0.85} {
			cSafe := ClampChromaSRGB(l, 0.45, h)
			r, g, b := OKLCHToLinSRGB(l, cSafe, h)
			const eps = 1e-4
			if r < -eps || r > 1+eps || g < -eps || g > 1+eps || b < -eps || b > 1+eps {
				t.Errorf("clamped chroma %.5f at L=%.2f H=%.0f outside sRGB cube: (%.5f, %.5f, %.5f)", cSafe, l, h, r, g, b)
			}
		}
	}
}

func TestWCAGContrastOracle(t *testing.T) {
	black := RGB{0, 0, 0}
	white := RGB{255, 255, 255}
	if got := WCAGContrast(black, white); math.Abs(got-21.0) > 0.01 {
		t.Fatalf("expected black/white contrast 21.0, got %.4f", got)
	}
	if got := WCAGContrast(white, black); math.Abs(got-21.0) > 0.01 {
		t.Fatalf("expected white/black contrast 21.0, got %.4f", got)
	}
	if got := WCAGContrast(RGB{120, 120, 120}, RGB{120, 120, 120}); math.Abs(got-1.0) > 1e-6 {
		t.Fatalf("expected identical color contrast 1.0, got %.4f", got)
	}
	// #767676 on #ffffff is the canonical WCAG AA 4.54:1 boundary gray
	aaGray := RGB{0x76, 0x76, 0x76}
	if got := WCAGContrast(aaGray, white); got < 4.5 || got > 4.6 {
		t.Fatalf("expected #767676 on #ffffff ~4.54:1, got %.4f", got)
	}
}

func TestAPCALcOracle(t *testing.T) {
	black := RGB{0, 0, 0}
	white := RGB{255, 255, 255}

	// Dark text on light background -> positive Lc ~ +106.0
	lcBoW := APCALc(black, white)
	if lcBoW < 105.0 || lcBoW > 107.0 {
		t.Errorf("expected APCA black-on-white ~ +106.0, got %.2f", lcBoW)
	}

	// Light text on dark background -> negative Lc ~ -107.9
	lcWoB := APCALc(white, black)
	if lcWoB > -106.5 || lcWoB < -109.0 {
		t.Errorf("expected APCA white-on-black ~ -107.9, got %.2f", lcWoB)
	}

	// Identical colors -> 0.0
	if got := APCALc(RGB{80, 90, 100}, RGB{80, 90, 100}); got != 0 {
		t.Errorf("expected APCA identical colors 0.0, got %.4f", got)
	}
}

// --- Palette Synthesis & Audit Tests ---

func TestSynthesizeAllSixRegistersVerified(t *testing.T) {
	registers := []string{"technical", "editorial", "warm", "swiss", "atmospheric", "daylight"}
	for _, reg := range registers {
		cfg := Registers[reg]
		for _, mode := range []string{"dark", "light"} {
			pal := SynthesizeModePalette(250.0, mod360(250.0+cfg.AccentOffset), reg, mode)
			if pal.Metrics["fg_on_bg"].WCAG < 7.0 {
				t.Errorf("%s/%s fg_on_bg WCAG %.2f < 7.0", reg, mode, pal.Metrics["fg_on_bg"].WCAG)
			}
			if math.Abs(pal.Metrics["fg_on_bg"].APCALc) < 85.0 {
				t.Errorf("%s/%s fg_on_bg |Lc| %.1f < 85", reg, mode, pal.Metrics["fg_on_bg"].APCALc)
			}
			if pal.Metrics["fg_muted_on_raised"].WCAG < 4.5 {
				t.Errorf("%s/%s fg_muted_on_raised WCAG %.2f < 4.5", reg, mode, pal.Metrics["fg_muted_on_raised"].WCAG)
			}
			if pal.Metrics["border_control_on_surface"].WCAG < 3.0 {
				t.Errorf("%s/%s border_control_on_surface WCAG %.2f < 3.0", reg, mode, pal.Metrics["border_control_on_surface"].WCAG)
			}
			if pal.Metrics["accent_ink_on_accent"].WCAG < 4.5 {
				t.Errorf("%s/%s accent_ink_on_accent WCAG %.2f < 4.5", reg, mode, pal.Metrics["accent_ink_on_accent"].WCAG)
			}
		}
	}
}

func TestRunPaletteFormatsAndAudit(t *testing.T) {
	tmp := t.TempDir()
	var out, errBuf bytes.Buffer

	// Generate CSS and verify it passes our own --audit --strict!
	code := runPaletteWithWriter([]string{"--register", "technical", "--mode", "dark", "--format", "css"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("palette css failed (%d): %s", code, errBuf.String())
	}
	cssText := out.String()
	if !strings.Contains(cssText, "@layer tokens") || !strings.Contains(cssText, "oklch(") {
		t.Fatalf("unexpected css output: %s", cssText)
	}
	goodCSS := filepath.Join(tmp, "good.css")
	if err := os.WriteFile(goodCSS, []byte(cssText), 0o644); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	errBuf.Reset()
	code = runPaletteWithWriter([]string{"audit", goodCSS, "--strict", "--format", "json"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("expected generated palette to pass strict audit, got %d: %s %s", code, out.String(), errBuf.String())
	}
	var rep AuditReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("invalid audit json: %v", err)
	}
	if rep.Failures != 0 || len(rep.Pairs) == 0 {
		t.Fatalf("expected 0 failures and non-empty pairs, got %+v", rep)
	}

	// Low-contrast CSS must fail under --strict
	badCSS := filepath.Join(tmp, "bad.css")
	if err := os.WriteFile(badCSS, []byte(`:root { --bg: #222222; --fg: #333333; --accent: #444444; --accent-ink: #4a4a4a; }`), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	code = runPaletteWithWriter([]string{"--audit", badCSS, "--strict"}, &out, &errBuf)
	if code != 1 {
		t.Fatalf("expected exit 1 on failing strict audit, got %d (out: %s)", code, out.String())
	}

	// Verify design-md format
	out.Reset()
	errBuf.Reset()
	code = runPaletteWithWriter([]string{"--register", "editorial", "--mode", "both", "--format", "design-md"}, &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), "# DESIGN.md") {
		t.Fatalf("design-md generation failed (%d): %s", code, out.String())
	}
}

// --- UI Gate Static Anti-Slop Tests ---

func TestGateDetectsAntiSlopPatterns(t *testing.T) {
	tmp := t.TempDir()

	designMD := filepath.Join(tmp, "DESIGN.md")
	if err := os.WriteFile(designMD, []byte("# DESIGN.md\n- --bg: #111318\n- --fg: #eef0f4\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	badHTML := `<!doctype html>
<html>
<head><title>Slop</title></head>
<body>
  <div style="color: red">Inline style</div>
  <div class="banner" hidden>Hidden banner</div>
  <img src="./missing-logo.png">
  <button><svg></svg></button>
  <div class="bg-gradient-to-r from-purple-500 to-cyan-400 transition-all">Hero</div>
</body>
</html>`
	badCSS := `* { margin: 0; padding: 0; }
.banner { display: flex; }
input { font-size: 13px; }
.card {
  color: #123456;
  transition: all 200ms ease;
  background: linear-gradient(90deg, #7c3aed, #06b6d4);
}
`
	if err := os.WriteFile(filepath.Join(tmp, "index.html"), []byte(badHTML), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "styles.css"), []byte(badCSS), 0o644); err != nil {
		t.Fatal(err)
	}

	findings, scanned := ScanStatic(tmp, designMD, true)
	if scanned != 2 {
		t.Fatalf("expected 2 scanned files, got %d", scanned)
	}

	gotRules := make(map[string]output.Severity)
	for _, f := range findings {
		gotRules[f.RuleID] = f.Severity
	}

	wantRules := []string{
		"MISSING_VIEWPORT_META",
		"INLINE_STYLE_ATTR",
		"IMG_MISSING_ALT",
		"BUTTON_MISSING_LABEL",
		"BROKEN_LOCAL_ASSET",
		"HIDDEN_DISPLAY_LEAK",
		"INPUT_FONT_SIZE_TINY",
		"TRANSITION_ALL",
		"PURPLE_NEON_GRADIENT",
		"UNLAYERED_CSS_RESET",
		"HARDCODED_MAGIC_COLOR",
	}
	for _, rule := range wantRules {
		if _, ok := gotRules[rule]; !ok {
			t.Errorf("expected rule %q to trigger; got rules: %v", rule, gotRules)
		}
	}
	if gotRules["INLINE_STYLE_ATTR"] != output.SeverityError {
		t.Errorf("expected INLINE_STYLE_ATTR to be error under --csp-strict, got %q", gotRules["INLINE_STYLE_ATTR"])
	}
}

func TestGateCleanFixtureAndFormats(t *testing.T) {
	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "logo.svg"), []byte("<svg></svg>"), 0o644); err != nil {
		t.Fatal(err)
	}
	cleanHTML := `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Clean</title>
  <link rel="stylesheet" href="./styles.css">
</head>
<body>
  <!-- <div style="color:red">commented out inline style must not trigger</div> -->
  <img src="./logo.svg" alt="Brand mark" width="32" height="32">
  <button type="button" aria-label="Close">Close</button>
  <input id="email" type="email">
</body>
</html>`
	cleanCSS := `@layer reset, tokens, base;
@layer reset {
  *, *::before, *::after { box-sizing: border-box; }
  [hidden] { display: none !important; }
}
@layer base {
  input { font-size: 16px; }
  .banner { display: flex; transition: opacity 140ms ease; }
  @media (prefers-reduced-motion: reduce) {
    .banner { transition: none; }
  }
}
`
	if err := os.WriteFile(filepath.Join(tmp, "index.html"), []byte(cleanHTML), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "styles.css"), []byte(cleanCSS), 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errBuf bytes.Buffer
	code := runGateWithWriter([]string{"--path", tmp, "--static-only", "--strict", "--format", "json"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("expected clean fixture to pass strict gate, got %d:\n%s\n%s", code, out.String(), errBuf.String())
	}

	var env output.Envelope
	if err := json.Unmarshal(out.Bytes(), &env); err != nil {
		t.Fatalf("invalid json envelope: %v", err)
	}
	if !env.OK || len(env.Findings) != 0 {
		t.Fatalf("expected OK with 0 findings, got %+v", env)
	}

	// Verify SARIF output format
	out.Reset()
	errBuf.Reset()
	code = runGateWithWriter([]string{"--path", tmp, "--static-only", "--format", "sarif"}, &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), `"version": "2.1.0"`) {
		t.Fatalf("expected valid SARIF 2.1.0 output, got code=%d out=%s", code, out.String())
	}
}
