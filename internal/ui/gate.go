package ui

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Honkware/lilskil/internal/output"
)

var (
	uiExts = map[string]bool{
		".html": true, ".htm": true, ".css": true, ".scss": true,
		".js": true, ".jsx": true, ".ts": true, ".tsx": true,
		".svelte": true, ".vue": true, ".astro": true,
	}
	htmlExts = map[string]bool{
		".html": true, ".htm": true, ".svelte": true, ".vue": true, ".astro": true,
	}
	cssExts = map[string]bool{
		".css": true, ".scss": true,
	}
	gateSkipDirs = map[string]bool{
		"node_modules": true, "dist": true, "build": true, ".next": true,
		".nuxt": true, ".svelte-kit": true, ".astro": true, ".git": true,
		".wrangler": true, "coverage": true, "vendor": true, "__pycache__": true,
	}
)

var (
	overlayDisplayRe   = regexp.MustCompile(`(?i)(?:\.(?:pill|drawer|modal|toast|banner|kill-strip|status-banner|view-pane|tech-grid|nav-badge|alert|popover|dropdown|tooltip)|\[role=['"]alert['"]\])`)
	dialogSelRe        = regexp.MustCompile(`(?i)(?:^|[\s,>+~])(?:dialog|[.#](?:drawer|modal|dialog))(?:$|[\s,>+~.:[\]])`)
	progressFillSelRe  = regexp.MustCompile(`(?i)(?:track-fill|progress-fill|progress-bar|meter-fill|bar-fill|progressbar)`)
	purpleTailwindRe   = regexp.MustCompile(`(?:from|via|to)-(?:purple|violet|fuchsia|indigo)-(?:400|500|600)[^\n"']*?(?:from|via|to)-(?:cyan|teal|sky|blue|pink)-(?:400|500|600)|(?:from|via|to)-(?:cyan|teal|sky|blue|pink)-(?:400|500|600)[^\n"']*?(?:from|via|to)-(?:purple|violet|fuchsia|indigo)-(?:400|500|600)`)
	gradientFnRe       = regexp.MustCompile(`(?i)(?:linear|radial|conic)-gradient\([^;{}]+\)`)
	purpleStopRe       = regexp.MustCompile(`(?i)\b(?:purple|violet|fuchsia|indigo)\b|#(?:7c3aed|8b5cf6|a855f7|9333ea|6366f1|4f46e5|c026d3|d946ef|ec4899)\b`)
	cyanStopRe         = regexp.MustCompile(`(?i)\b(?:cyan|aqua)\b|#(?:06b6d4|22d3ee|00ffff|38bdf8|0ea5e9|2dd4bf|00e5ff)\b`)
	bgClipTWRe         = regexp.MustCompile(`bg-clip-text\s+text-transparent|text-transparent\s+bg-clip-text`)
	emojiRe            = regexp.MustCompile(`[\x{1F300}-\x{1FAFF}\x{2705}\x{274C}\x{2713}\x{2717}\x{2715}]`)
	inlineStyleAttrRe  = regexp.MustCompile(`(?i)(?:^|[\s<])style\s*=\s*(?:"[^"]*"|'[^']*')`)
	transitionAllTWRe  = regexp.MustCompile(`\btransition-all\b`)
	transitionAllCSSRe = regexp.MustCompile(`(?i)\ball\b`)
	outlineNoneTWRe    = regexp.MustCompile(`\boutline-(?:none|0)\b`)
	focusVisTWRe       = regexp.MustCompile(`focus-visible:(?:outline|ring)|focus:ring`)
	imgTagRe           = regexp.MustCompile(`(?is)<img\b([^>]*)>`)
	buttonTagRe        = regexp.MustCompile(`(?is)<button\b([^>]*)>([\s\S]*?)</button>`)
	inputTagRe         = regexp.MustCompile(`(?is)<input\b([^>]*)>`)
	hiddenElRe         = regexp.MustCompile(`(?i)<([A-Za-z0-9_-]+)\b([^>]*\bhidden\b[^>]*)>`)
	htmlDocRe          = regexp.MustCompile(`(?i)<(?:!doctype\s+html|html\b|head\b)`)
	viewportMetaRe     = regexp.MustCompile(`(?i)<meta\b[^>]*\bname\s*=\s*["']?viewport["']?[^>]*>`)
	cspStrictMetaRe    = regexp.MustCompile(`(?i)<meta[^>]+Content-Security-Policy[^>]+style-src\s+[^"'>]*'self'`)
	assetAttrRe        = regexp.MustCompile(`(?i)<(?:img|script|link|source|video|audio)\b[^>]*\b(?:src|href)\s*=\s*["']([^"']+)["']`)
	hexLiteralRe       = regexp.MustCompile(`(?i)#[0-9a-f]{3,8}\b`)
	cssUnitPxRe        = regexp.MustCompile(`(?i)^(\d+(?:\.\d+)?)\s*(px|rem|em)$`)
	inputSelRe         = regexp.MustCompile(`(?i)(?:^|[\s,>+~])(?:input|textarea|select)(?:$|[\s,>+~.:[\]])`)
	resetSelRe         = regexp.MustCompile(`(?i)^(?:\*|html\s*,\s*body|body)$`)
	classAttrRe        = regexp.MustCompile(`(?i)\bclass(?:Name)?\s*=\s*["']([^"']+)["']`)
	idAttrRe           = regexp.MustCompile(`(?i)\bid\s*=\s*["']([^"']+)["']`)
	altAttrRe          = regexp.MustCompile(`(?i)\balt\s*=`)
	ariaLabelRe        = regexp.MustCompile(`(?i)\b(?:aria-label|aria-labelledby|title)\s*=\s*["'][^"']+["']`)
	placeholderRe      = regexp.MustCompile(`(?i)\bplaceholder\s*=\s*["'][^"']+["']`)
	inputTypeHiddenRe  = regexp.MustCompile(`(?i)\btype\s*=\s*["']?(?:hidden|submit|button|reset)["']?`)
	stripTagsRe        = regexp.MustCompile(`<[^>]+>`)
	blackHexRe         = regexp.MustCompile(`(?i)#0b0b0b\b|#000000\b|#000\b`)
	acidHexRe          = regexp.MustCompile(`(?i)#39ff14\b|#00ff00\b|#a3e635\b`)
)

var thrashProps = map[string]bool{
	"height": true, "min-height": true, "max-height": true,
	"min-width": true, "max-width": true,
	"top": true, "left": true, "right": true, "bottom": true,
	"margin": true, "margin-top": true, "margin-right": true, "margin-bottom": true, "margin-left": true,
	"padding": true, "padding-top": true, "padding-right": true, "padding-bottom": true, "padding-left": true,
}

type cssDecl struct {
	Prop string
	Val  string
	Line int
}

type cssRule struct {
	Selector      string
	Decls         []cssDecl
	Line          int
	Media         string
	Layer         string
	StartingStyle bool
}

type designContract struct {
	HasDesignMD      bool
	DeclaredHex      map[string]bool
	CSPStrict        bool
	AllowsTerracotta bool
	AllowsHackerAcid bool
}

// RunGate is the CLI entrypoint for static anti-slop UI verification and optional headless Chromium checks.
func RunGate(args []string) int {
	return runGateWithWriter(args, os.Stdout, os.Stderr)
}

func runGateWithWriter(args []string, stdout, stderr io.Writer) int {
	flagArgs, posArgs := splitFlagsAndPositionals(args, map[string]bool{
		"--path": true, "--url": true, "--widths": true,
		"--screenshots-dir": true, "--wait-ms": true, "--max-abs-ratio": true,
		"--design-md": true, "--color-schemes": true, "--format": true,
	})

	fs := flag.NewFlagSet("ui-gate", flag.ContinueOnError)
	fs.SetOutput(stderr)

	pathFlag := fs.String("path", "", "Directory or file to scan statically")
	urlFlag := fs.String("url", "", "URL to inspect with headless Chromium if available")
	widthsFlag := fs.String("widths", "1440,768,390,320", "Comma-separated viewport widths")
	screenshotsDirFlag := fs.String("screenshots-dir", "", "Directory to save screenshots if Chromium is available")
	waitMSFlag := fs.Int("wait-ms", 400, "Wait duration in ms for live URL checks")
	maxAbsRatioFlag := fs.Float64("max-abs-ratio", 0.25, "Max allowed ratio of position:absolute elements")
	designMDFlag := fs.String("design-md", "", "Path to DESIGN.md token contract")
	cspStrictFlag := fs.Bool("csp-strict", false, "Treat inline style= attributes as errors")
	staticOnlyFlag := fs.Bool("static-only", false, "Skip headless Chromium live URL checks")
	colorSchemesFlag := fs.String("color-schemes", "current", "Color schemes to check (current, dark, light, both)")
	formatFlag := fs.String("format", "text", "Output format: text, json, or sarif")
	strictFlag := fs.Bool("strict", false, "Fail on warnings as well as errors")

	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}

	target := *pathFlag
	if target == "" && len(posArgs) > 0 {
		target = posArgs[0]
	}

	fmtMode := strings.ToLower(strings.TrimSpace(*formatFlag))
	if fmtMode != "text" && fmtMode != "json" && fmtMode != "sarif" {
		fmt.Fprintf(stderr, "ERROR: unsupported --format %q (expected text, json, or sarif)\n", fmtMode)
		return 2
	}

	if target == "" && *urlFlag == "" {
		fmt.Fprintln(stderr, "ERROR: specify --path <dir_or_file> and/or --url <url>")
		return 2
	}

	var findings []output.Finding
	metrics := map[string]any{
		"widths":        *widthsFlag,
		"wait_ms":       *waitMSFlag,
		"max_abs_ratio": *maxAbsRatioFlag,
		"color_schemes": *colorSchemesFlag,
		"static_only":   *staticOnlyFlag,
	}

	if target != "" {
		if _, err := os.Stat(target); err != nil {
			fmt.Fprintf(stderr, "ERROR: path not found: %s\n", target)
			return 2
		}
		staticFindings, filesScanned := ScanStatic(target, *designMDFlag, *cspStrictFlag)
		findings = append(findings, staticFindings...)
		metrics["files_scanned"] = filesScanned
	}

	if *urlFlag != "" && !*staticOnlyFlag {
		liveFindings, chromiumUsed := runHeadlessURLCheck(*urlFlag, *widthsFlag, *screenshotsDirFlag, *waitMSFlag)
		findings = append(findings, liveFindings...)
		metrics["chromium_used"] = chromiumUsed
	}

	return output.EmitFindings(stdout, "ui-gate", fmtMode, findings, *strictFlag, metrics)
}

func loadDesignContract(target, explicitDesignMD string) designContract {
	c := designContract{DeclaredHex: make(map[string]bool)}
	var candidates []string
	if explicitDesignMD != "" {
		candidates = append(candidates, explicitDesignMD)
	} else if target != "" {
		root := target
		if st, err := os.Stat(target); err == nil && !st.IsDir() {
			root = filepath.Dir(target)
		}
		absRoot, _ := filepath.Abs(root)
		for _, p := range []string{absRoot, filepath.Dir(absRoot), filepath.Dir(filepath.Dir(absRoot))} {
			cand := filepath.Join(p, "DESIGN.md")
			if st, err := os.Stat(cand); err == nil && !st.IsDir() {
				candidates = append(candidates, cand)
				break
			}
		}
	}

	for _, cand := range candidates {
		raw, err := output.ReadFilePooled(cand)
		if err != nil {
			continue
		}
		c.HasDesignMD = true
		low := strings.ToLower(string(raw))
		for _, hx := range hexLiteralRe.FindAllString(low, -1) {
			c.DeclaredHex[normalizeHex(hx)] = true
		}
		if strings.Contains(low, "style-src 'self'") || strings.Contains(low, `style-src "self"`) {
			c.CSPStrict = true
		}
		if (c.DeclaredHex["#f4f1ea"] || c.DeclaredHex["#faf8f5"]) && c.DeclaredHex["#d97757"] {
			c.AllowsTerracotta = true
		}
		if c.DeclaredHex["#39ff14"] || c.DeclaredHex["#00ff00"] {
			c.AllowsHackerAcid = true
		}
	}
	return c
}

func normalizeHex(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	if len(h) == 4 && h[0] == '#' {
		return fmt.Sprintf("#%c%c%c%c%c%c", h[1], h[1], h[2], h[2], h[3], h[3])
	}
	return h
}

func iterUIFiles(target string) []string {
	st, err := os.Stat(target)
	if err != nil {
		return nil
	}
	if !st.IsDir() {
		return []string{target}
	}
	var found []string
	_ = filepath.WalkDir(target, func(p string, d os.DirEntry, err error) error { // best-effort: non-fatal walk/scan
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != target && gateSkipDirs[name] {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(name))
		if !uiExts[ext] {
			return nil
		}
		if strings.HasSuffix(name, ".test.ts") || strings.HasSuffix(name, ".test.tsx") ||
			strings.HasSuffix(name, ".spec.ts") || strings.HasSuffix(name, ".spec.tsx") ||
			strings.HasSuffix(name, ".test.js") || strings.HasSuffix(name, ".min.js") ||
			strings.HasSuffix(name, ".min.css") {
			return nil
		}
		found = append(found, p)
		return nil
	})
	sort.Strings(found)
	return found
}

// ScanStatic runs all static HTML/CSS/JS anti-slop checks against target (file or directory).
func ScanStatic(target, designMD string, cspStrict bool) ([]output.Finding, int) {
	contract := loadDesignContract(target, designMD)
	strictCSP := cspStrict || contract.CSPStrict

	st, _ := os.Stat(target)
	isSingleFile := st != nil && !st.IsDir()
	baseDir := target
	if isSingleFile {
		baseDir = filepath.Dir(target)
	}

	files := iterUIFiles(target)
	var findings []output.Finding

	type ruleEntry struct {
		rel  string
		rule cssRule
	}
	type markupEntry struct {
		rel      string
		fullPath string
		ext      string
		text     string
	}
	type cleanTextEntry struct {
		rel  string
		text string
	}

	var allCSSRules []ruleEntry
	var allKeyframes bool
	var hasReducedMotion bool
	var hasAnyLayer bool
	var markupRecords []markupEntry
	var cleanTexts []cleanTextEntry
	hiddenClasses := make(map[string]bool)
	hiddenIDs := make(map[string]bool)

	for _, fullPath := range files {
		rel := filepath.Base(fullPath)
		if !isSingleFile {
			if r, err := filepath.Rel(baseDir, fullPath); err == nil {
				rel = filepath.ToSlash(r)
			}
		}
		ext := strings.ToLower(filepath.Ext(fullPath))
		rawBytes, err := output.ReadFilePooled(fullPath)
		if err != nil {
			findings = append(findings, output.Finding{
				RuleID:   "FILE_READ_ERROR",
				Severity: output.SeverityWarning,
				File:     rel,
				Line:     1,
				Message:  fmt.Sprintf("Could not read source file: %v", err),
			})
			continue
		}
		raw := string(rawBytes)

		switch {
		case cssExts[ext]:
			cssClean := stripCSSComments(raw, ext == ".scss")
			starts := buildLineStarts(cssClean)
			scanCommonTokens(cssClean, rel, starts, 0, &findings, false)
			rules, kf, rm, usedLayer := parseCSSRules(raw, 1, ext == ".scss")
			for _, r := range rules {
				allCSSRules = append(allCSSRules, ruleEntry{rel, r})
			}
			allKeyframes = allKeyframes || kf
			hasReducedMotion = hasReducedMotion || rm
			hasAnyLayer = hasAnyLayer || usedLayer
			cleanTexts = append(cleanTexts, cleanTextEntry{rel, cssClean})

		case htmlExts[ext]:
			markup, cssChunks, jsChunks := parseHTMLSegments(raw, ext)
			if cspStrictMetaRe.MatchString(markup) && !strings.Contains(strings.ToLower(markup), "'unsafe-inline'") {
				strictCSP = true
			}
			mStarts := buildLineStarts(markup)
			scanCommonTokens(markup, rel, mStarts, 0, &findings, true)
			markupRecords = append(markupRecords, markupEntry{rel, fullPath, ext, markup})

			var combined strings.Builder
			combined.WriteString(markup)
			for _, chunk := range cssChunks {
				cssClean := stripCSSComments(chunk.body, false)
				cStarts := buildLineStarts(cssClean)
				scanCommonTokens(cssClean, rel, cStarts, chunk.startLine-1, &findings, false)
				rules, kf, rm, usedLayer := parseCSSRules(chunk.body, chunk.startLine, false)
				for _, r := range rules {
					allCSSRules = append(allCSSRules, ruleEntry{rel, r})
				}
				allKeyframes = allKeyframes || kf
				hasReducedMotion = hasReducedMotion || rm
				hasAnyLayer = hasAnyLayer || usedLayer
				combined.WriteByte('\n')
				combined.WriteString(cssClean)
			}
			for _, chunk := range jsChunks {
				jsClean := stripJSComments(chunk.body)
				jStarts := buildLineStarts(jsClean)
				scanCommonTokens(jsClean, rel, jStarts, chunk.startLine-1, &findings, true)
				combined.WriteByte('\n')
				combined.WriteString(jsClean)
			}
			cleanTexts = append(cleanTexts, cleanTextEntry{rel, combined.String()})

		default:
			jsClean := stripJSComments(raw)
			jStarts := buildLineStarts(jsClean)
			scanCommonTokens(jsClean, rel, jStarts, 0, &findings, true)
			if ext == ".jsx" || ext == ".tsx" {
				markupRecords = append(markupRecords, markupEntry{rel, fullPath, ext, jsClean})
			}
			cleanTexts = append(cleanTexts, cleanTextEntry{rel, jsClean})
		}
	}

	// Cross-rule CSS analysis
	hasHiddenImportant := false
	hasHiddenPlain := false
	hiddenLayer := ""
	hasFocusVisibleRing := false
	hasNonZeroMotion := allKeyframes
	dialogNotOpenGuards := make(map[string]bool)
	aspectRatioSelectors := make(map[string]bool)

	for _, entry := range allCSSRules {
		rel, rule := entry.rel, entry.rule
		selLow := strings.ToLower(rule.Selector)
		declsMap := make(map[string]string, len(rule.Decls))
		for _, d := range rule.Decls {
			declsMap[d.Prop] = d.Val
		}

		if strings.Contains(selLow, "[hidden]") {
			if dval, ok := declsMap["display"]; ok && strings.Contains(strings.ToLower(dval), "none") {
				if strings.Contains(strings.ToLower(dval), "!important") {
					hasHiddenImportant = true
				} else {
					hasHiddenPlain = true
					hiddenLayer = rule.Layer
				}
			}
		}

		if strings.Contains(selLow, ":not([open])") {
			if dval, ok := declsMap["display"]; ok && strings.Contains(strings.ToLower(dval), "none") {
				dialogNotOpenGuards["dialog"] = true
			}
		}

		if strings.Contains(selLow, ":focus-visible") {
			outV := strings.ToLower(strings.TrimSpace(declsMap["outline"]))
			boxV := strings.ToLower(strings.TrimSpace(declsMap["box-shadow"]))
			if (outV != "" && !strings.Contains(outV, "none") && !strings.HasPrefix(outV, "0")) || (boxV != "" && !strings.Contains(boxV, "none")) {
				hasFocusVisibleRing = true
			}
		}

		if _, ok := declsMap["aspect-ratio"]; ok {
			aspectRatioSelectors[selLow] = true
		} else if _, hasW := declsMap["width"]; hasW {
			if _, hasH := declsMap["height"]; hasH {
				aspectRatioSelectors[selLow] = true
			}
		}

		// Unlayered CSS reset check
		if rule.Layer == "" && resetSelRe.MatchString(strings.TrimSpace(selLow)) {
			_, hasMargin := declsMap["margin"]
			_, hasPadding := declsMap["padding"]
			_, hasBoxSizing := declsMap["box-sizing"]
			if hasAnyLayer || (hasMargin && hasPadding) || hasBoxSizing {
				findings = append(findings, output.Finding{
					RuleID:   "UNLAYERED_CSS_RESET",
					Severity: output.SeverityWarning,
					File:     rel,
					Line:     rule.Line,
					Message:  fmt.Sprintf("Unlayered CSS reset '%s'; wrap global resets inside @layer reset { ... }", rule.Selector),
				})
			}
		}

		// Gradient heading text
		bgClip := strings.ToLower(declsMap["background-clip"] + " " + declsMap["-webkit-background-clip"])
		textFill := strings.ToLower(declsMap["color"] + " " + declsMap["-webkit-text-fill-color"])
		if strings.Contains(bgClip, "text") && strings.Contains(textFill, "transparent") {
			findings = append(findings, output.Finding{
				RuleID:   "GRADIENT_HEADING_TEXT",
				Severity: output.SeverityError,
				File:     rel,
				Line:     rule.Line,
				Message:  "CSS background-clip: text with transparent text color",
			})
		}

		// Dialog display leak
		if dialogSelRe.MatchString(selLow) {
			if dval, ok := declsMap["display"]; ok {
				dlow := strings.ToLower(dval)
				if !strings.Contains(dlow, "none") && !strings.Contains(selLow, "[open]") && !strings.Contains(selLow, ":open") && !strings.Contains(selLow, ":not([open])") {
					if !dialogNotOpenGuards["dialog"] {
						findings = append(findings, output.Finding{
							RuleID:   "DIALOG_DISPLAY_LEAK",
							Severity: output.SeverityError,
							File:     rel,
							Line:     rule.Line,
							Message:  fmt.Sprintf("Rule '%s' sets display:%s on dialog without [open] scope", rule.Selector, dval),
						})
					}
				}
			}
		}

		// Per-declaration checks
		for _, d := range rule.Decls {
			vlow := strings.ToLower(d.Val)
			if d.Prop == "background" || d.Prop == "background-image" {
				for _, gtxt := range gradientFnRe.FindAllString(d.Val, -1) {
					if purpleStopRe.MatchString(gtxt) && cyanStopRe.MatchString(gtxt) {
						findings = append(findings, output.Finding{
							RuleID:   "PURPLE_NEON_GRADIENT",
							Severity: output.SeverityError,
							File:     rel,
							Line:     d.Line,
							Message:  "CSS purple/indigo-to-cyan neon gradient AI-slop default",
						})
					}
				}
			}

			if d.Prop == "transition" || d.Prop == "transition-property" {
				if transitionAllCSSRe.MatchString(vlow) {
					findings = append(findings, output.Finding{
						RuleID:   "TRANSITION_ALL",
						Severity: output.SeverityError,
						File:     rel,
						Line:     d.Line,
						Message:  "transition: all animates layout properties; list explicit properties",
					})
				} else {
					for _, part := range strings.Split(vlow, ",") {
						fields := strings.Fields(strings.TrimSpace(part))
						if len(fields) == 0 {
							continue
						}
						tprop := fields[0]
						if thrashProps[tprop] || (tprop == "width" && !progressFillSelRe.MatchString(rule.Selector)) {
							findings = append(findings, output.Finding{
								RuleID:   "LAYOUT_THRASH_TRANSITION",
								Severity: output.SeverityWarning,
								File:     rel,
								Line:     d.Line,
								Message:  fmt.Sprintf("CSS transitions layout property '%s'; animate transform/opacity instead", tprop),
							})
							break
						}
					}
				}
				if !strings.Contains(vlow, "none") && !strings.HasPrefix(vlow, "0") && !strings.Contains(strings.ToLower(rule.Media), "prefers-reduced-motion") {
					hasNonZeroMotion = true
				}
			}

			if (d.Prop == "animation" || d.Prop == "animation-name") && !strings.Contains(vlow, "none") && !strings.HasPrefix(vlow, "0") {
				if !strings.Contains(strings.ToLower(rule.Media), "prefers-reduced-motion") {
					hasNonZeroMotion = true
				}
			}

			// Tiny mobile font-size < 16px on form inputs (triggers iOS auto-zoom)
			if d.Prop == "font-size" && inputSelRe.MatchString(selLow) {
				if px, ok := parseCSSPx(vlow); ok && px > 0 && px < 16.0 {
					findings = append(findings, output.Finding{
						RuleID:   "INPUT_FONT_SIZE_TINY",
						Severity: output.SeverityWarning,
						File:     rel,
						Line:     d.Line,
						Message:  fmt.Sprintf("Form input font-size %.1fpx (< 16px) triggers iOS Safari auto-zoom on focus", px),
					})
				}
			}

			// Hardcoded magic hex colors when DESIGN.md is provided
			if contract.HasDesignMD && !strings.HasPrefix(d.Prop, "--") && rule.Layer != "tokens" {
				for _, hx := range hexLiteralRe.FindAllString(vlow, -1) {
					norm := normalizeHex(hx)
					if !contract.DeclaredHex[norm] {
						findings = append(findings, output.Finding{
							RuleID:   "HARDCODED_MAGIC_COLOR",
							Severity: output.SeverityWarning,
							File:     rel,
							Line:     d.Line,
							Message:  fmt.Sprintf("Hardcoded color %s not declared in DESIGN.md; use a CSS custom property token", hx),
						})
					}
				}
			}
		}
	}

	// Focus outline check
	for _, entry := range allCSSRules {
		rel, rule := entry.rel, entry.rule
		selLow := strings.ToLower(rule.Selector)
		if strings.Contains(selLow, ":not(:focus-visible)") {
			continue
		}
		declsMap := make(map[string]string, len(rule.Decls))
		for _, d := range rule.Decls {
			declsMap[d.Prop] = strings.ToLower(strings.TrimSpace(d.Val))
		}
		outVal := declsMap["outline"]
		strips := outVal == "none" || outVal == "0" || outVal == "0px" || strings.HasPrefix(outVal, "none ") ||
			declsMap["outline-style"] == "none" || declsMap["outline-width"] == "0" || declsMap["outline-width"] == "0px"
		if strips {
			boxV := declsMap["box-shadow"]
			hasLocalRing := (boxV != "" && boxV != "none") || (strings.Contains(selLow, ":focus") && (declsMap["border-color"] != "" || declsMap["border"] != ""))
			if strings.Contains(selLow, ":focus") && !hasLocalRing {
				findings = append(findings, output.Finding{
					RuleID:   "OUTLINE_NONE_NO_FOCUS",
					Severity: output.SeverityError,
					File:     rel,
					Line:     rule.Line,
					Message:  fmt.Sprintf("Focus rule '%s' removes outline without box-shadow or border replacement", rule.Selector),
				})
			} else if !hasFocusVisibleRing && !hasLocalRing {
				findings = append(findings, output.Finding{
					RuleID:   "OUTLINE_NONE_NO_FOCUS",
					Severity: output.SeverityError,
					File:     rel,
					Line:     rule.Line,
					Message:  fmt.Sprintf("Rule '%s' removes outline without :focus-visible replacement", rule.Selector),
				})
			}
		}
	}

	if hasNonZeroMotion && !hasReducedMotion && len(allCSSRules) > 0 {
		findings = append(findings, output.Finding{
			RuleID:   "MISSING_REDUCED_MOTION",
			Severity: output.SeverityWarning,
			File:     allCSSRules[0].rel,
			Line:     1,
			Message:  "Transitions/animations defined without @media (prefers-reduced-motion: reduce) override",
		})
	}

	// Markup checks
	for _, rec := range markupRecords {
		rel, markup := rec.rel, rec.text
		mStarts := buildLineStarts(markup)

		// Collect [hidden] classes/ids
		for _, hm := range hiddenElRe.FindAllStringSubmatch(markup, -1) {
			attrs := hm[2]
			if cm := classAttrRe.FindStringSubmatch(attrs); len(cm) == 2 {
				for _, cls := range strings.Fields(cm[1]) {
					hiddenClasses["."+strings.ToLower(cls)] = true
				}
			}
			if im := idAttrRe.FindStringSubmatch(attrs); len(im) == 2 {
				hiddenIDs["#"+strings.ToLower(im[1])] = true
			}
		}

		// Missing <meta name="viewport"> on full HTML documents
		if (rec.ext == ".html" || rec.ext == ".htm") && htmlDocRe.MatchString(markup) && !viewportMetaRe.MatchString(markup) {
			findings = append(findings, output.Finding{
				RuleID:   "MISSING_VIEWPORT_META",
				Severity: output.SeverityError,
				File:     rel,
				Line:     1,
				Message:  `HTML document missing <meta name="viewport" content="width=device-width, initial-scale=1">`,
			})
		}

		// Inline style= attributes
		for _, loc := range inlineStyleAttrRe.FindAllStringIndex(markup, -1) {
			ln := lineAtOffset(mStarts, loc[0])
			sev := output.SeverityWarning
			if strictCSP {
				sev = output.SeverityError
			}
			findings = append(findings, output.Finding{
				RuleID:   "INLINE_STYLE_ATTR",
				Severity: sev,
				File:     rel,
				Line:     ln,
				Message:  "Inline HTML style attribute breaks strict style-src 'self' CSP; move to CSS class or token",
			})
		}

		// <img> missing alt or dimensions
		for _, loc := range imgTagRe.FindAllStringSubmatchIndex(markup, -1) {
			attrs := markup[loc[2]:loc[3]]
			ln := lineAtOffset(mStarts, loc[0])
			if !altAttrRe.MatchString(attrs) {
				findings = append(findings, output.Finding{
					RuleID:   "IMG_MISSING_ALT",
					Severity: output.SeverityError,
					File:     rel,
					Line:     ln,
					Message:  "<img> missing alt attribute for accessibility (use alt=\"\" for purely decorative images)",
				})
			}
			hasW := regexp.MustCompile(`(?i)\bwidth\s*=`).MatchString(attrs)
			hasH := regexp.MustCompile(`(?i)\bheight\s*=`).MatchString(attrs)
			hasAspect := regexp.MustCompile(`(?i)\baspect-`).MatchString(attrs)
			if !(hasW && hasH) && !hasAspect && !aspectRatioSelectors["img"] {
				findings = append(findings, output.Finding{
					RuleID:   "IMG_MISSING_DIMENSIONS",
					Severity: output.SeverityWarning,
					File:     rel,
					Line:     ln,
					Message:  "<img> missing explicit width/height or aspect-ratio; causes layout shift (CLS)",
				})
			}
		}

		// Icon-only <button> missing accessible label
		for _, loc := range buttonTagRe.FindAllStringSubmatchIndex(markup, -1) {
			attrs := markup[loc[2]:loc[3]]
			inner := markup[loc[4]:loc[5]]
			plain := strings.TrimSpace(stripTagsRe.ReplaceAllString(inner, ""))
			if plain == "" && !ariaLabelRe.MatchString(attrs) {
				ln := lineAtOffset(mStarts, loc[0])
				findings = append(findings, output.Finding{
					RuleID:   "BUTTON_MISSING_LABEL",
					Severity: output.SeverityError,
					File:     rel,
					Line:     ln,
					Message:  "<button> has no visible text and no aria-label/title",
				})
			}
		}

		// <input> missing accessible label/id/aria-label/placeholder
		for _, loc := range inputTagRe.FindAllStringSubmatchIndex(markup, -1) {
			attrs := markup[loc[2]:loc[3]]
			if inputTypeHiddenRe.MatchString(attrs) {
				continue
			}
			if !ariaLabelRe.MatchString(attrs) && !idAttrRe.MatchString(attrs) && !placeholderRe.MatchString(attrs) {
				ln := lineAtOffset(mStarts, loc[0])
				findings = append(findings, output.Finding{
					RuleID:   "INPUT_MISSING_LABEL",
					Severity: output.SeverityWarning,
					File:     rel,
					Line:     ln,
					Message:  "<input> missing id (for <label for=...>), aria-label, title, or placeholder",
				})
			}
		}

		// Broken local asset refs (src="..." / href="...")
		fileDir := filepath.Dir(rec.fullPath)
		for _, loc := range assetAttrRe.FindAllStringSubmatchIndex(markup, -1) {
			ref := strings.TrimSpace(markup[loc[2]:loc[3]])
			if ref == "" || strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://") ||
				strings.HasPrefix(ref, "//") || strings.HasPrefix(ref, "data:") ||
				strings.HasPrefix(ref, "#") || strings.HasPrefix(ref, "mailto:") ||
				strings.HasPrefix(ref, "tel:") || strings.HasPrefix(ref, "javascript:") ||
				strings.Contains(ref, "{{") || strings.Contains(ref, "${") {
				continue
			}
			cleanRef := ref
			if idx := strings.IndexAny(cleanRef, "?#"); idx >= 0 {
				cleanRef = cleanRef[:idx]
			}
			if cleanRef == "" {
				continue
			}
			var candPath string
			if strings.HasPrefix(cleanRef, "/") {
				candPath = filepath.Join(baseDir, strings.TrimPrefix(cleanRef, "/"))
			} else {
				candPath = filepath.Join(fileDir, cleanRef)
			}
			if _, err := os.Stat(candPath); err != nil {
				ln := lineAtOffset(mStarts, loc[0])
				findings = append(findings, output.Finding{
					RuleID:   "BROKEN_LOCAL_ASSET",
					Severity: output.SeverityError,
					File:     rel,
					Line:     ln,
					Message:  fmt.Sprintf("Local asset reference %q does not exist on disk", ref),
				})
			}
		}
	}

	// [hidden] CSS display leak check
	if len(allCSSRules) > 0 && !hasHiddenImportant {
		for _, entry := range allCSSRules {
			rel, rule := entry.rel, entry.rule
			selLow := strings.ToLower(rule.Selector)
			dval := ""
			for _, d := range rule.Decls {
				if d.Prop == "display" {
					dval = strings.ToLower(d.Val)
				}
			}
			if dval == "" || strings.Contains(dval, "none") || strings.Contains(selLow, "[hidden]") {
				continue
			}
			targetsHidden := false
			for tok := range hiddenClasses {
				if strings.Contains(selLow, tok) {
					targetsHidden = true
					break
				}
			}
			if !targetsHidden {
				for tok := range hiddenIDs {
					if strings.Contains(selLow, tok) {
						targetsHidden = true
						break
					}
				}
			}
			isOverlay := overlayDisplayRe.MatchString(selLow) && !strings.Contains(selLow, ":not([open])")
			if targetsHidden || isOverlay {
				if hasHiddenPlain {
					if hiddenLayer == "" || rule.Layer != hiddenLayer {
						findings = append(findings, output.Finding{
							RuleID:   "HIDDEN_DISPLAY_LEAK",
							Severity: output.SeverityError,
							File:     rel,
							Line:     rule.Line,
							Message:  fmt.Sprintf("'%s' sets display:%s overriding plain [hidden] without !important", rule.Selector, dval),
						})
						break
					}
				} else {
					findings = append(findings, output.Finding{
						RuleID:   "HIDDEN_DISPLAY_LEAK",
						Severity: output.SeverityError,
						File:     rel,
						Line:     rule.Line,
						Message:  fmt.Sprintf("'%s' sets display:%s without [hidden] { display: none !important; } reset", rule.Selector, dval),
					})
					break
				}
			}
		}
	}

	// Whole-file 2nd-order palette clichés
	for _, ct := range cleanTexts {
		low := strings.ToLower(ct.text)
		if (strings.Contains(low, "#f4f1ea") || strings.Contains(low, "#faf8f5")) && strings.Contains(low, "#d97757") && !contract.AllowsTerracotta {
			findings = append(findings, output.Finding{
				RuleID:   "SECOND_ORDER_TERRACOTTA_CREAM",
				Severity: output.SeverityWarning,
				File:     ct.rel,
				Line:     1,
				Message:  "Second-order cream (#F4F1EA) + terracotta (#D97757) cliché outside DESIGN.md",
			})
		}
		if blackHexRe.MatchString(low) && acidHexRe.MatchString(low) && !contract.AllowsHackerAcid {
			findings = append(findings, output.Finding{
				RuleID:   "HACKER_PURE_BLACK_ACID",
				Severity: output.SeverityWarning,
				File:     ct.rel,
				Line:     1,
				Message:  "Second-order near-black (#0B0B0B/#000000) + acid-green terminal palette outside DESIGN.md",
			})
		}
	}

	return findings, len(files)
}

func scanCommonTokens(text, rel string, starts []int, lineOffset int, findings *[]output.Finding, isMarkupOrJS bool) {
	for _, loc := range regexp.MustCompile("\u2014").FindAllStringIndex(text, -1) {
		ln := lineAtOffset(starts, loc[0]) + lineOffset
		*findings = append(*findings, output.Finding{
			RuleID: "EM_DASH_IN_UI", Severity: output.SeverityError, File: rel, Line: ln,
			Message: "Em dash (U+2014) in UI/code; use plain punctuation or hyphen",
		})
	}
	for _, loc := range purpleTailwindRe.FindAllStringIndex(text, -1) {
		ln := lineAtOffset(starts, loc[0]) + lineOffset
		*findings = append(*findings, output.Finding{
			RuleID: "PURPLE_NEON_GRADIENT", Severity: output.SeverityError, File: rel, Line: ln,
			Message: "Purple/indigo-to-cyan neon gradient starter-pack cliché",
		})
	}
	for _, loc := range bgClipTWRe.FindAllStringIndex(text, -1) {
		ln := lineAtOffset(starts, loc[0]) + lineOffset
		*findings = append(*findings, output.Finding{
			RuleID: "GRADIENT_HEADING_TEXT", Severity: output.SeverityError, File: rel, Line: ln,
			Message: "Gradient headline text (bg-clip-text text-transparent)",
		})
	}
	for _, loc := range emojiRe.FindAllStringIndex(text, -1) {
		ln := lineAtOffset(starts, loc[0]) + lineOffset
		*findings = append(*findings, output.Finding{
			RuleID: "EMOJI_IN_UI", Severity: output.SeverityError, File: rel, Line: ln,
			Message: "Emoji or check/cross glyph in UI source; use crisp SVG icons",
		})
	}
	if isMarkupOrJS {
		for _, loc := range transitionAllTWRe.FindAllStringIndex(text, -1) {
			ln := lineAtOffset(starts, loc[0]) + lineOffset
			*findings = append(*findings, output.Finding{
				RuleID: "TRANSITION_ALL", Severity: output.SeverityError, File: rel, Line: ln,
				Message: "transition-all animates layout properties; list explicit properties",
			})
		}
		lines := strings.Split(text, "\n")
		for _, loc := range outlineNoneTWRe.FindAllStringIndex(text, -1) {
			ln := lineAtOffset(starts, loc[0])
			if ln-1 < len(lines) && !focusVisTWRe.MatchString(lines[ln-1]) {
				*findings = append(*findings, output.Finding{
					RuleID: "OUTLINE_NONE_NO_FOCUS", Severity: output.SeverityError, File: rel, Line: ln + lineOffset,
					Message: "outline-none without explicit focus-visible replacement",
				})
			}
		}
	}
}

func runHeadlessURLCheck(rawURL, widthsCSV, screenshotsDir string, waitMS int) ([]output.Finding, bool) {
	var chromeBin string
	for _, name := range []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable"} {
		if p, err := exec.LookPath(name); err == nil {
			chromeBin = p
			break
		}
	}
	if chromeBin == "" {
		return []output.Finding{{
			RuleID:   "CHROMIUM_UNAVAILABLE",
			Severity: output.SeverityInfo,
			Message:  fmt.Sprintf("Headless Chromium not found on PATH; skipping live rendered check for %s (install chromium/google-chrome or pass --static-only)", rawURL),
		}}, false
	}

	timeout := time.Duration(waitMS)*time.Millisecond + 10*time.Second
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	var findings []output.Finding
	cmd := exec.CommandContext(ctx, chromeBin, "--headless=new", "--disable-gpu", "--no-sandbox", "--dump-dom", rawURL)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		findings = append(findings, output.Finding{
			RuleID:   "CHROMIUM_RENDER_ERROR",
			Severity: output.SeverityWarning,
			Message:  fmt.Sprintf("Headless Chromium check for %s failed: %v", rawURL, err),
		})
		return findings, true
	}

	dom := outBuf.String()
	if !viewportMetaRe.MatchString(dom) {
		findings = append(findings, output.Finding{
			RuleID:   "MISSING_VIEWPORT_META",
			Severity: output.SeverityError,
			File:     rawURL,
			Line:     1,
			Message:  "Rendered DOM missing <meta name=\"viewport\">",
		})
	}

	if screenshotsDir != "" {
		_ = os.MkdirAll(screenshotsDir, 0o755) // best-effort: stdout/temp I/O
		for _, wStr := range strings.Split(widthsCSV, ",") {
			w, err := strconv.Atoi(strings.TrimSpace(wStr))
			if err != nil || w <= 0 {
				continue
			}
			shotPath := filepath.Join(screenshotsDir, fmt.Sprintf("viewport-%d.png", w))
			sCtx, sCancel := context.WithTimeout(context.Background(), timeout)
			sCmd := exec.CommandContext(sCtx, chromeBin, "--headless=new", "--disable-gpu", "--no-sandbox",
				fmt.Sprintf("--window-size=%d,900", w), "--screenshot="+shotPath, rawURL)
			_ = sCmd.Run() // best-effort: non-fatal walk/scan
			sCancel()
		}
	}

	return findings, true
}

func parseCSSPx(val string) (float64, bool) {
	v := strings.TrimSpace(strings.ToLower(strings.Split(val, "!")[0]))
	m := cssUnitPxRe.FindStringSubmatch(v)
	if len(m) != 3 {
		return 0, false
	}
	num, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, false
	}
	if m[2] != "px" {
		num *= 16.0
	}
	return num, true
}

func buildLineStarts(s string) []int {
	starts := []int{0}
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

func lineAtOffset(starts []int, offset int) int {
	return sort.Search(len(starts), func(i int) bool { return starts[i] > offset })
}

func stripCSSComments(text string, allowLineComments bool) string {
	var out strings.Builder
	out.Grow(len(text))
	n := len(text)
	var inQuote byte
	for i := 0; i < n; {
		ch := text[i]
		if inQuote != 0 {
			out.WriteByte(ch)
			if ch == '\\' && i+1 < n {
				out.WriteByte(text[i+1])
				i += 2
				continue
			}
			if ch == inQuote {
				inQuote = 0
			}
			i++
			continue
		}
		if ch == '\'' || ch == '"' {
			inQuote = ch
			out.WriteByte(ch)
			i++
			continue
		}
		if ch == '/' && i+1 < n && text[i+1] == '*' {
			out.WriteString("  ")
			i += 2
			for i < n && !(text[i] == '*' && i+1 < n && text[i+1] == '/') {
				if text[i] == '\n' {
					out.WriteByte('\n')
				} else {
					out.WriteByte(' ')
				}
				i++
			}
			if i < n {
				out.WriteString("  ")
				i += 2
			}
			continue
		}
		if allowLineComments && ch == '/' && i+1 < n && text[i+1] == '/' && (i == 0 || text[i-1] != ':') {
			for i < n && text[i] != '\n' {
				out.WriteByte(' ')
				i++
			}
			continue
		}
		out.WriteByte(ch)
		i++
	}
	return out.String()
}

func stripJSComments(text string) string {
	var out strings.Builder
	out.Grow(len(text))
	n := len(text)
	for i := 0; i < n; {
		ch := text[i]
		if ch == '\'' || ch == '"' || ch == '`' {
			q := ch
			out.WriteByte(ch)
			i++
			for i < n {
				c := text[i]
				out.WriteByte(c)
				if c == '\\' && i+1 < n {
					out.WriteByte(text[i+1])
					i += 2
					continue
				}
				i++
				if c == q {
					break
				}
			}
			continue
		}
		if ch == '/' && i+1 < n && text[i+1] == '/' {
			for i < n && text[i] != '\n' {
				out.WriteByte(' ')
				i++
			}
			continue
		}
		if ch == '/' && i+1 < n && text[i+1] == '*' {
			out.WriteString("  ")
			i += 2
			for i < n && !(text[i] == '*' && i+1 < n && text[i+1] == '/') {
				if text[i] == '\n' {
					out.WriteByte('\n')
				} else {
					out.WriteByte(' ')
				}
				i++
			}
			if i < n {
				out.WriteString("  ")
				i += 2
			}
			continue
		}
		out.WriteByte(ch)
		i++
	}
	return out.String()
}

type htmlChunk struct {
	startLine int
	body      string
}

func parseHTMLSegments(text, ext string) (string, []htmlChunk, []htmlChunk) {
	starts := buildLineStarts(text)
	masked := []byte(text)
	var cssChunks, jsChunks []htmlChunk
	n := len(text)
	i := 0

	blankSpan := func(a, b int) {
		for k := a; k < b && k < len(masked); k++ {
			if masked[k] != '\n' {
				masked[k] = ' '
			}
		}
	}

	if ext == ".astro" && strings.HasPrefix(text, "---") {
		if endFM := strings.Index(text[3:], "\n---"); endFM >= 0 {
			jsChunks = append(jsChunks, htmlChunk{1, text[3 : 3+endFM]})
			blankSpan(0, 3+endFM+4)
			i = 3 + endFM + 4
		}
	}

	for i < n {
		if strings.HasPrefix(text[i:], "<!--") {
			end := strings.Index(text[i+4:], "-->")
			stop := n
			if end >= 0 {
				stop = i + 4 + end + 3
			}
			blankSpan(i, stop)
			i = stop
			continue
		}
		if text[i] == '<' {
			endSlice := min(i+12, n)
			lowSlice := strings.ToLower(text[i:endSlice])
			isStyle := strings.HasPrefix(lowSlice, "<style") && (len(lowSlice) == 6 || strings.ContainsRune(" \t\r\n>", rune(lowSlice[6])))
			isScript := strings.HasPrefix(lowSlice, "<script") && (len(lowSlice) == 7 || strings.ContainsRune(" \t\r\n>", rune(lowSlice[7])))
			if isStyle || isScript {
				tagName := "script"
				if isStyle {
					tagName = "style"
				}
				gt := i
				var q byte
				for gt < n {
					c := text[gt]
					if q != 0 {
						if c == q {
							q = 0
						}
					} else if c == '"' || c == '\'' {
						q = c
					} else if c == '>' {
						break
					}
					gt++
				}
				if gt < n && gt > 0 && text[gt-1] != '/' {
					closeRe := regexp.MustCompile(`(?i)</` + tagName + `\s*>`)
					loc := closeRe.FindStringIndex(text[gt+1:])
					bodyEnd := n
					nextIdx := n
					if loc != nil {
						bodyEnd = gt + 1 + loc[0]
						nextIdx = gt + 1 + loc[1]
					}
					body := text[gt+1 : bodyEnd]
					if strings.TrimSpace(body) != "" {
						sline := lineAtOffset(starts, gt+1)
						if isStyle {
							cssChunks = append(cssChunks, htmlChunk{sline, body})
						} else {
							jsChunks = append(jsChunks, htmlChunk{sline, body})
						}
					}
					blankSpan(gt+1, bodyEnd)
					i = nextIdx
					continue
				}
			}
		}
		i++
	}
	return string(masked), cssChunks, jsChunks
}

func findMatchingBrace(text string, openIdx int) int {
	depth := 0
	var q byte
	n := len(text)
	for i := openIdx; i < n; i++ {
		ch := text[i]
		if q != 0 {
			if ch == '\\' && i+1 < n {
				i++
				continue
			}
			if ch == q {
				q = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			q = ch
		} else if ch == '{' {
			depth++
		} else if ch == '}' {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return n - 1
}

func splitCSSDecls(body string, starts []int, baseOffset int) []cssDecl {
	var decls []cssDecl
	var cur strings.Builder
	pdepth := 0
	var q byte
	stmtStart := 0
	flush := func() {
		raw := strings.TrimSpace(cur.String())
		if idx := strings.IndexByte(raw, ':'); idx > 0 {
			prop := strings.TrimSpace(raw[:idx])
			if !strings.HasPrefix(prop, "--") {
				prop = strings.ToLower(prop)
			}
			val := strings.TrimSpace(raw[idx+1:])
			decls = append(decls, cssDecl{
				Prop: prop,
				Val:  val,
				Line: lineAtOffset(starts, baseOffset+stmtStart),
			})
		}
		cur.Reset()
	}

	for idx := 0; idx < len(body); idx++ {
		ch := body[idx]
		if q != 0 {
			cur.WriteByte(ch)
			if ch == '\\' && idx+1 < len(body) {
				idx++
				cur.WriteByte(body[idx])
				continue
			}
			if ch == q {
				q = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			q = ch
			cur.WriteByte(ch)
			continue
		}
		if ch == '(' {
			pdepth++
			cur.WriteByte(ch)
			continue
		}
		if ch == ')' {
			if pdepth > 0 {
				pdepth--
			}
			cur.WriteByte(ch)
			continue
		}
		if ch == ';' && pdepth == 0 {
			flush()
			stmtStart = idx + 1
			continue
		}
		if cur.Len() == 0 && (ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r') {
			stmtStart = idx + 1
			continue
		}
		cur.WriteByte(ch)
	}
	flush()
	return decls
}

func parseCSSRules(cssText string, startLine int, allowLineComments bool) ([]cssRule, bool, bool, bool) {
	clean := stripCSSComments(cssText, allowLineComments)
	starts := buildLineStarts(clean)
	var rules []cssRule
	hasKeyframes := false
	hasReducedMotion := false
	hasAnyLayer := false

	var walk func(segStart, segEnd int, media, layer string, inStarting bool)
	walk = func(segStart, segEnd int, media, layer string, inStarting bool) {
		i := segStart
		for i < segEnd {
			for i < segEnd && (clean[i] == ' ' || clean[i] == '\t' || clean[i] == '\n' || clean[i] == '\r' || clean[i] == ';') {
				i++
			}
			if i >= segEnd {
				break
			}
			hdrStart := i
			pdepth := 0
			var q byte
			var delim byte
			for i < segEnd {
				ch := clean[i]
				if q != 0 {
					if ch == '\\' && i+1 < segEnd {
						i += 2
						continue
					}
					if ch == q {
						q = 0
					}
				} else if ch == '\'' || ch == '"' {
					q = ch
				} else if ch == '(' {
					pdepth++
				} else if ch == ')' {
					if pdepth > 0 {
						pdepth--
					}
				} else if pdepth == 0 && (ch == '{' || ch == ';') {
					delim = ch
					break
				}
				i++
			}
			header := strings.TrimSpace(clean[hdrStart:i])
			hdrLine := lineAtOffset(starts, hdrStart) + startLine - 1
			lowHdr := strings.ToLower(header)
			if strings.HasPrefix(lowHdr, "@layer") {
				hasAnyLayer = true
			}
			if delim != '{' {
				i++
				continue
			}
			closeIdx := findMatchingBrace(clean, i)
			innerStart := i + 1
			innerEnd := closeIdx
			if strings.HasPrefix(lowHdr, "@") {
				switch {
				case strings.HasPrefix(lowHdr, "@keyframes") || strings.HasPrefix(lowHdr, "@-webkit-keyframes"):
					hasKeyframes = true
				case strings.HasPrefix(lowHdr, "@media"):
					cond := strings.TrimSpace(header[6:])
					nextMedia := cond
					if media != "" {
						nextMedia = media + " and " + cond
					}
					condLow := strings.ToLower(cond)
					if strings.Contains(condLow, "prefers-reduced-motion") && strings.Contains(condLow, "reduce") {
						hasReducedMotion = true
					}
					walk(innerStart, innerEnd, nextMedia, layer, inStarting)
				case strings.HasPrefix(lowHdr, "@layer"):
					walk(innerStart, innerEnd, media, strings.TrimSpace(header[6:]), inStarting)
				case strings.HasPrefix(lowHdr, "@starting-style"):
					walk(innerStart, innerEnd, media, layer, true)
				case strings.HasPrefix(lowHdr, "@supports") || strings.HasPrefix(lowHdr, "@container") || strings.HasPrefix(lowHdr, "@scope"):
					walk(innerStart, innerEnd, media, layer, inStarting)
				}
			} else {
				decls := splitCSSDecls(clean[innerStart:innerEnd], starts, innerStart)
				if startLine > 1 {
					for idx := range decls {
						decls[idx].Line += startLine - 1
					}
				}
				rules = append(rules, cssRule{
					Selector:      header,
					Decls:         decls,
					Line:          hdrLine,
					Media:         media,
					Layer:         layer,
					StartingStyle: inStarting,
				})
			}
			i = closeIdx + 1
		}
	}

	walk(0, len(clean), "", "", false)
	return rules, hasKeyframes, hasReducedMotion, hasAnyLayer
}
