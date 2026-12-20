package craft

import (
	"bytes"
	"fmt"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/Honkware/lilskil/internal/output"
)

var auditSkipDirs = map[string]bool{
	".git":          true,
	"node_modules":  true,
	"target":        true,
	"dist":          true,
	"build":         true,
	"vendor":        true,
	".venv":         true,
	"venv":          true,
	"__pycache__":   true,
	".next":         true,
	".cache":        true,
	"coverage":      true,
	".mypy_cache":   true,
	".pytest_cache": true,
	".tox":          true,
}

var codeExts = map[string]bool{
	".go": true, ".rs": true, ".py": true, ".mojo": true,
	".ts": true, ".tsx": true, ".js": true, ".jsx": true, ".mjs": true, ".cjs": true,
	".c": true, ".h": true, ".cc": true, ".cpp": true, ".hpp": true,
	".zig": true, ".odin": true, ".java": true, ".kt": true, ".swift": true,
	".rb": true, ".php": true, ".sh": true, ".bash": true, ".zsh": true,
	".sql": true, ".tf": true,
}

var hashCommentExts = map[string]bool{
	".py": true, ".mojo": true, ".rb": true, ".sh": true, ".bash": true, ".zsh": true, ".tf": true,
}

var docExts = map[string]bool{
	".md": true, ".rst": true, ".txt": true, ".adoc": true,
}

var uiTextExts = map[string]bool{
	".html": true, ".htm": true, ".css": true, ".scss": true,
	".svelte": true, ".vue": true, ".astro": true,
}

var aiWatchwords = []string{
	"del" + "ve", "cru" + "cial", "tape" + "stry", "pivo" + "tal",
	"show" + "case", "testa" + "ment", "under" + "score", "under" + "scores",
	"vib" + "rant", "fos" + "ter", "en" + "hance", "leve" + "rage",
	"multi" + "faceted", "seam" + "lessly", "rob" + "ustly", "compre" + "hensive",
	"stream" + "line", "em" + "power", "ele" + "vate", "har" + "ness",
	"un" + "lock", "cutting-" + "edge", "next-" + "generation", "game-" + "changer",
	"battle-" + "tested", "para" + "mount", "ever-" + "evolving", "ground" + "breaking",
	"meti" + "culous", "re" + "alm", "land" + "scape",
}

var commentWatchwords = []string{
	"rob" + "ustly", "seam" + "lessly", "grace" + "fully", "effort" + "lessly",
}

var teacherMarkers = []string{
	"No" + "te:", "Impor" + "tant:",
}

var commitClicheWords = []string{
	"compre" + "hensive", "seam" + "lessly", "rob" + "ustly", "stream" + "line",
}

var (
	reSecretAWS     = regexp.MustCompile(`AKIA[0-9A-Z]{16}`)
	reSecretGHP     = regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{30,}`)
	reSecretSK      = regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}\b`)
	reSecretPrivKey = regexp.MustCompile(`-----BEGIN (?:RSA |EC |OPENSSH |DSA |PGP )?PRIVATE KEY-----`)
	reBoldBullet    = regexp.MustCompile(`^\s*(?:[-*]|\d+\.)\s+\*\*[^*]+(?:\*\*\s*:|:\*\*)`)
	reHeadingSlash  = regexp.MustCompile(`^#{1,6}\s+//\s+\S`)
	reSpacedSlash   = regexp.MustCompile(`\S\s+//\s+\S`)
	reAITrailer     = regexp.MustCompile(`(?i)^\s*(?:` + `co-authored-` + `by\s*:.*(?:claude|anthropic|openai|chatgpt|gpt-|copilot|gemini|cursor|aider|devin|\[bot\]|noreply@anthropic\.com)|` + `generated-` + `by\s*:|` + `generated ` + `with\s+.*(?:claude|chatgpt|gpt|copilot|gemini|cursor|ai))`)
	reAIAttribText  = regexp.MustCompile(`(?i)(?:` + `co-authored-` + `by\s*:.*(?:claude|anthropic|openai|chatgpt|gpt-|copilot|gemini|cursor|aider|devin|noreply@anthropic\.com)|` + `generated ` + `with\s+\[?(?:claude|chatgpt|gpt-|copilot|gemini|cursor)|` + `generated-` + `by\s*:\s*(?:claude|openai|copilot|gemini|cursor|ai))`)
	reRustTrait     = regexp.MustCompile(`\b(?:pub(?:\([^)]*\))?\s+)?trait\s+([A-Za-z_][A-Za-z0-9_]*)`)
	reRustImplFor   = regexp.MustCompile(`\bimpl(?:<[^>]*>)?\s+(?:[A-Za-z0-9_:]+::)?([A-Za-z_][A-Za-z0-9_]*)(?:<[^>]*>)?\s+for\b`)
	reGoInterface   = regexp.MustCompile(`^\s*type\s+([A-Za-z_][A-Za-z0-9_]*)\s+interface\s*\{`)
	reTSInterface   = regexp.MustCompile(`\b(?:export\s+)?interface\s+([A-Za-z_][A-Za-z0-9_]*)`)
	reTSImplements  = regexp.MustCompile(`\bimplements\s+([A-Za-z0-9_,\s]+)`)
	reGoDiscard     = regexp.MustCompile(`^\s*_\s*=\s*([A-Za-z0-9_.*()\[\]]+\s*\()`)
	reRustLetUnder  = regexp.MustCompile(`^\s*let\s+_\s*=\s*(.+);`)
	reRustOkStmt    = regexp.MustCompile(`^\s*[^/].*\.ok\(\)\s*;`)
	reJSCatch       = regexp.MustCompile(`\bcatch\s*(?:\([^)]*\))?\s*\{`)
	rePyExcept      = regexp.MustCompile(`^(\s*)except(?:\s+[^:]+)?\s*:(.*)$`)
	reDeclFunc      = regexp.MustCompile(`^\s*(?:export\s+)?(?:async\s+)?(?:pub(?:\([^)]*\))?\s+)?(?:func\s+(?:\([^)]*\)\s+)?|fn\s+|def\s+|function\s+)([A-Za-z_][A-Za-z0-9_]*)`)
	reDeclType      = regexp.MustCompile(`^\s*(?:export\s+)?(?:pub(?:\([^)]*\))?\s+)?(?:type|class|struct|interface)\s+([A-Za-z_][A-Za-z0-9_]*)`)
	reShortstatNum  = regexp.MustCompile(`(\d+)\s+(?:insertion|deletion)`)
)

func runGit(repo string, args ...string) (int, string) {
	cmd := exec.Command("git", args...)
	cmd.Dir = repo
	out, err := cmd.CombinedOutput()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode(), string(out)
		}
		return -1, string(out)
	}
	return 0, string(out)
}

func isAuditTestFile(rel string) bool {
	low := strings.ToLower(filepath.ToSlash(rel))
	base := filepath.Base(low)
	return strings.Contains(low, "/test/") || strings.Contains(low, "/tests/") ||
		strings.Contains(low, "/__tests__/") || strings.HasPrefix(low, "tests/") ||
		strings.HasPrefix(low, "test/") ||
		strings.HasSuffix(base, "_test.go") || strings.HasSuffix(base, "_test.rs") ||
		strings.HasPrefix(base, "test_") || strings.HasSuffix(base, "_test.py") ||
		strings.Contains(base, ".test.") || strings.Contains(base, ".spec.")
}

func hasIgnoreComment(lines []string, idx int) bool {
	check := func(s string) bool {
		low := strings.ToLower(s)
		return strings.Contains(low, "ignore:") || strings.Contains(low, "best-effort:") ||
			strings.Contains(low, "best effort:")
	}
	if idx >= 0 && idx < len(lines) && check(lines[idx]) {
		return true
	}
	if idx > 0 && idx-1 < len(lines) && check(lines[idx-1]) {
		return true
	}
	return false
}

// skipRustCfgTestAndDropRanges returns a boolean mask of 0-based line numbers inside
// balanced #[cfg(test)] items or `impl ... Drop for ... { ... }` blocks.
// Crucially, this does NOT truncate the rest of the file after #[cfg(test)]: any
// production code following an inline #[cfg(test)] mod tests { ... } is still audited!
func rustExcludedLines(masked string) map[int]bool {
	excluded := make(map[int]bool)
	n := len(masked)

	// Build line start offsets for byte->line mapping.
	lineStarts := []int{0}
	for i := 0; i < n; i++ {
		if masked[i] == '\n' {
			lineStarts = append(lineStarts, i+1)
		}
	}
	byteToLine := func(pos int) int {
		idx := sort.SearchInts(lineStarts, pos+1) - 1
		if idx < 0 {
			return 0
		}
		return idx
	}
	markRange := func(startPos, endPos int) {
		l0 := byteToLine(startPos)
		l1 := byteToLine(endPos)
		for l := l0; l <= l1; l++ {
			excluded[l] = true
		}
	}

	// Scan for #[cfg(...test...)] attributes and skip only the attached item.
	i := 0
	for i < n {
		idx := strings.Index(masked[i:], "#[cfg(")
		if idx < 0 {
			break
		}
		attrStart := i + idx
		// Find matching closing ']'
		p := attrStart + 2
		bracketDepth := 1
		for p < n && bracketDepth > 0 {
			if masked[p] == '[' {
				bracketDepth++
			} else if masked[p] == ']' {
				bracketDepth--
			}
			p++
		}
		attrText := masked[attrStart:p]
		if !isCfgTestAttr(attrText) {
			i = p
			continue
		}

		// Skip any chained outer attributes #[...] and whitespace before the attached item.
		cur := p
		for cur < n {
			for cur < n && (masked[cur] == ' ' || masked[cur] == '\t' || masked[cur] == '\r' || masked[cur] == '\n') {
				cur++
			}
			if cur+1 < n && masked[cur] == '#' && masked[cur+1] == '[' {
				cur += 2
				bd := 1
				for cur < n && bd > 0 {
					if masked[cur] == '[' {
						bd++
					} else if masked[cur] == ']' {
						bd--
					}
					cur++
				}
				continue
			}
			break
		}

		// Find either the item's balanced { ... } block or terminating ';'.
		itemEnd := cur
		braceDepth := 0
		seenBrace := false
		for itemEnd < n {
			ch := masked[itemEnd]
			if ch == '{' {
				braceDepth++
				seenBrace = true
			} else if ch == '}' {
				if braceDepth > 0 {
					braceDepth--
				}
				if seenBrace && braceDepth == 0 {
					itemEnd++
					break
				}
			} else if ch == ';' && !seenBrace {
				itemEnd++
				break
			}
			itemEnd++
		}
		markRange(attrStart, max(attrStart, itemEnd-1))
		i = itemEnd
	}

	// Scan for `impl ... Drop for ... { ... }` blocks and skip their balanced brace bodies.
	reDropImpl := regexp.MustCompile(`\bimpl(?:<[^>]*>)?\s+(?:(?:core|std)::ops::)?Drop\s+for\b`)
	for _, loc := range reDropImpl.FindAllStringIndex(masked, -1) {
		cur := loc[1]
		braceDepth := 0
		seenBrace := false
		for cur < n {
			if masked[cur] == '{' {
				braceDepth++
				seenBrace = true
			} else if masked[cur] == '}' {
				if braceDepth > 0 {
					braceDepth--
				}
				if seenBrace && braceDepth == 0 {
					markRange(loc[0], cur)
					break
				}
			}
			cur++
		}
	}

	return excluded
}

func isCfgTestAttr(attr string) bool {
	// Reject #[cfg(not(test))]
	compact := strings.ReplaceAll(strings.ReplaceAll(attr, " ", ""), "\t", "")
	if strings.Contains(compact, "not(test)") {
		return false
	}
	return compact == "#[cfg(test)]" ||
		strings.Contains(compact, "(test,") ||
		strings.Contains(compact, ",test)") ||
		strings.Contains(compact, ",test,")
}

func isAdvisoryRustExpr(rhs string) bool {
	t := strings.TrimSpace(rhs)
	if strings.Contains(t, "libc::") ||
		strings.HasPrefix(t, "write!(") || strings.HasPrefix(t, "writeln!(") ||
		strings.Contains(t, "::write!(") || strings.Contains(t, "::writeln!(") ||
		strings.HasPrefix(t, "drop(") || strings.HasPrefix(t, "mem::drop(") ||
		strings.HasPrefix(t, "std::mem::drop(") {
		return true
	}
	// Pure identifier binding like `let _ = x;` is not swallowing a fallible call.
	if !strings.ContainsRune(t, '(') {
		return true
	}
	return false
}

func isAdvisoryGoCall(call string) bool {
	t := strings.TrimSpace(call)
	for _, pfx := range []string{"fmt.Fprint", "fmt.Print", "w.Write(", "buf.Write"} {
		if strings.HasPrefix(t, pfx) {
			return true
		}
	}
	return false
}

func containsWordCI(haystackLow, word string) bool {
	wlen := len(word)
	if wlen == 0 || len(haystackLow) < wlen {
		return false
	}
	offset := 0
	for {
		idx := strings.Index(haystackLow[offset:], word)
		if idx < 0 {
			return false
		}
		pos := offset + idx
		leftOK := pos == 0 || !isWordChar(haystackLow[pos-1])
		rightOK := pos+wlen == len(haystackLow) || !isWordChar(haystackLow[pos+wlen])
		if leftOK && rightOK {
			return true
		}
		offset = pos + 1
	}
}

func isWordChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '-'
}

func hasEmoji(s string) bool {
	for _, r := range s {
		if (r >= 0x1F300 && r <= 0x1FAFF) || (r >= 0x2600 && r <= 0x27BF) {
			// Allow common CLI checkmarks/symbols only in non-slop contexts? Flag standard emoji ranges.
			if r == 0x2713 || r == 0x2714 || r == 0x2717 || r == 0x2718 || r == 0x26A0 {
				continue
			}
			return true
		}
	}
	return false
}

func hasSmartQuote(s string) bool {
	for _, r := range s {
		if r == '\u2018' || r == '\u2019' || r == '\u201c' || r == '\u201d' {
			return true
		}
	}
	return false
}

// extractGoPseudoVersions extracts all Go pseudo-version tokens and their UTC epoch timestamps
// from go.mod, supporting both `-yyyymmddhhmmss-<hex>` and `.yyyymmddhhmmss-<hex>` forms.
func extractGoPseudoVersions(goMod string) []struct {
	Token string
	Epoch int64
} {
	var out []struct {
		Token string
		Epoch int64
	}
	for _, line := range strings.Split(goMod, "\n") {
		code := strings.SplitN(line, "//", 2)[0]
		for _, tok := range strings.Fields(code) {
			if len(tok) < 28 {
				continue
			}
			for start := 0; start <= len(tok)-28; start++ {
				if (tok[start] != '-' && tok[start] != '.') || tok[start+15] != '-' {
					continue
				}
				tsStr := tok[start+1 : start+15]
				allDigits := true
				for k := 0; k < 14; k++ {
					if tsStr[k] < '0' || tsStr[k] > '9' {
						allDigits = false
						break
					}
				}
				if !allDigits {
					continue
				}
				revSlice := tok[start+16:]
				hexLen := 0
				for hexLen < len(revSlice) {
					c := revSlice[hexLen]
					if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F') {
						hexLen++
					} else {
						break
					}
				}
				if hexLen < 12 {
					continue
				}
				t, err := time.Parse("20060102150405", tsStr)
				if err != nil {
					continue
				}
				token := tok[start+1 : start+16+hexLen]
				out = append(out, struct {
					Token string
					Epoch int64
				}{Token: token, Epoch: t.UTC().Unix()})
				break
			}
		}
	}
	return out
}

func auditGitRepo(repo string, allowFuture bool, sinceRev string) []output.Finding {
	var findings []output.Finding
	if rc, _ := runGit(repo, "rev-parse", "--git-dir"); rc != 0 {
		return findings
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	addFinding := func(f output.Finding) {
		mu.Lock()
		findings = append(findings, f)
		mu.Unlock()
	}

	// 1. Commit log forensics (chronological via --reverse)
	wg.Add(1)
	go func() {
		defer wg.Done()
		logRange := "HEAD"
		if sinceRev != "" {
			logRange = sinceRev + "..HEAD"
		}
		rc, out := runGit(repo, "log", "--reverse", logRange, "--format=%H%x1f%at%x1f%ct%x1f%ae%x1f%ce%x1f%G?%x1f%s%x1f%B%x1e")
		if rc != 0 {
			return
		}
		_, cfgEmailRaw := runGit(repo, "config", "user.email")
		cfgEmail := strings.ToLower(strings.TrimSpace(cfgEmailRaw))

		isNoReply := func(e string) bool {
			return e == "noreply@github.com" || strings.HasSuffix(e, "@users.noreply.github.com")
		}

		nowUnix := time.Now().Unix()
		var authorTimes []int64
		var commitTimes []int64
		uniqueAT := make(map[int64]bool)
		sigStates := make(map[string]bool)
		zeroSecCount := 0
		clicheCount := 0
		emailMismatchReported := false
		nonMonoReported := false

		for _, rec := range strings.Split(out, "\x1e") {
			rec = strings.TrimSpace(rec)
			if rec == "" {
				continue
			}
			parts := strings.SplitN(rec, "\x1f", 8)
			if len(parts) < 8 {
				continue
			}
			sha := strings.TrimSpace(parts[0])
			shortSHA := sha
			if len(shortSHA) > 10 {
				shortSHA = shortSHA[:10]
			}
			at, errA := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
			ct, errC := strconv.ParseInt(strings.TrimSpace(parts[2]), 10, 64)
			ae := strings.ToLower(strings.TrimSpace(parts[3]))
			ce := strings.ToLower(strings.TrimSpace(parts[4]))
			sig := strings.TrimSpace(parts[5])
			subj := parts[6]
			body := parts[7]

			if sig != "" {
				sigStates[sig] = true
			}

			if errA == nil && errC == nil {
				authorTimes = append(authorTimes, at)
				commitTimes = append(commitTimes, ct)
				uniqueAT[at] = true
				if ct < at {
					addFinding(output.Finding{
						RuleID:   "COMMITTER_BEFORE_AUTHOR",
						Severity: output.SeverityError,
						Message:  fmt.Sprintf("commit %s has committer timestamp (%d) earlier than author timestamp (%d)", shortSHA, ct, at),
					})
				}
				if !allowFuture && (at > nowUnix+300 || ct > nowUnix+300) {
					addFinding(output.Finding{
						RuleID:   "FUTURE_TIMESTAMP",
						Severity: output.SeverityError,
						Message:  fmt.Sprintf("commit %s has future timestamp (author=%d, committer=%d)", shortSHA, at, ct),
					})
				}
				diff := ct - at
				if diff < 0 {
					diff = -diff
				}
				if diff > 86400 {
					addFinding(output.Finding{
						RuleID:   "AUTHOR_COMMITTER_GAP",
						Severity: output.SeverityWarning,
						Message:  fmt.Sprintf("commit %s has author/committer delta of %ds (> 86400s)", shortSHA, ct-at),
					})
				}
				if at%60 == 0 {
					zeroSecCount++
				}
				if !nonMonoReported && len(commitTimes) >= 2 && ct < commitTimes[len(commitTimes)-2] {
					nonMonoReported = true
					addFinding(output.Finding{
						RuleID:   "NON_MONOTONIC_COMMITTER",
						Severity: output.SeverityWarning,
						Message:  fmt.Sprintf("commit %s has committer timestamp earlier than parent", shortSHA),
					})
				}
			}

			if strings.ContainsRune(body, '\u2014') {
				addFinding(output.Finding{
					RuleID:   "EM_DASH_IN_MSG",
					Severity: output.SeverityError,
					Message:  fmt.Sprintf("commit %s contains em-dash (U+2014) in message", shortSHA),
				})
			}
			if hasSmartQuote(body) {
				addFinding(output.Finding{
					RuleID:   "CURLY_QUOTE_IN_MSG",
					Severity: output.SeverityError,
					Message:  fmt.Sprintf("commit %s contains curly/smart quote in message", shortSHA),
				})
			}
			if hasEmoji(body) {
				addFinding(output.Finding{
					RuleID:   "EMOJI_IN_MSG",
					Severity: output.SeverityError,
					Message:  fmt.Sprintf("commit %s contains emoji character in message", shortSHA),
				})
			}

			for _, line := range strings.Split(body, "\n") {
				if reAITrailer.MatchString(line) {
					addFinding(output.Finding{
						RuleID:   "AI_TRAILER",
						Severity: output.SeverityError,
						Message:  fmt.Sprintf("commit %s contains AI attribution trailer: %s", shortSHA, strings.TrimSpace(line)),
					})
					break
				}
			}

			subjLow := strings.ToLower(subj)
			for _, w := range commitClicheWords {
				if containsWordCI(subjLow, w) {
					clicheCount++
					break
				}
			}
			if strings.Contains(subjLow, "initial implementation of") {
				clicheCount++
			}

			// EMAIL_MISMATCH (whitelisting noreply@github.com / users.noreply.github.com)
			if !emailMismatchReported && ae != "" && !isNoReply(ae) {
				if ce != "" && !isNoReply(ce) && ae != ce {
					emailMismatchReported = true
					addFinding(output.Finding{
						RuleID:   "EMAIL_MISMATCH",
						Severity: output.SeverityWarning,
						Message:  fmt.Sprintf("commit %s author email %q differs from committer email %q", shortSHA, ae, ce),
					})
				} else if cfgEmail != "" && ae != cfgEmail {
					emailMismatchReported = true
					addFinding(output.Finding{
						RuleID:   "EMAIL_MISMATCH",
						Severity: output.SeverityWarning,
						Message:  fmt.Sprintf("commit %s author email %q differs from git config user.email %q", shortSHA, ae, cfgEmail),
					})
				}
			}
		}

		n := len(authorTimes)
		if n >= 2 && len(uniqueAT) < n {
			addFinding(output.Finding{
				RuleID:   "DUPLICATE_TIMESTAMPS",
				Severity: output.SeverityError,
				Message:  fmt.Sprintf("%d commits share duplicate exact-second author timestamps", n-len(uniqueAT)),
			})
		}
		if sigStates["G"] && sigStates["N"] {
			addFinding(output.Finding{
				RuleID:   "UNSIGNED_IN_SIGNED_HISTORY",
				Severity: output.SeverityError,
				Message:  "mixed signed and unsigned commits in audited history",
			})
		}
		if clicheCount >= 2 || (n >= 5 && float64(clicheCount)/float64(n) > 0.20) {
			addFinding(output.Finding{
				RuleID:   "COMMIT_MSG_CLICHE",
				Severity: output.SeverityWarning,
				Message:  fmt.Sprintf("%d/%d commit subjects contain synthetic phrasing", clicheCount, n),
			})
		}

		// :00-second clustering check
		if n >= 5 && float64(zeroSecCount)/float64(n) >= 0.20 {
			addFinding(output.Finding{
				RuleID:   "ZERO_SECOND_CLUSTERING",
				Severity: output.SeverityWarning,
				Message:  fmt.Sprintf("%d/%d commits land on :00 seconds (synthetic timestamp rounding)", zeroSecCount, n),
			})
		}

		// Uniform intervals check
		if n >= 5 {
			sorted := make([]int64, n)
			copy(sorted, authorTimes)
			sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
			var gaps []float64
			for k := 1; k < len(sorted); k++ {
				g := float64(sorted[k] - sorted[k-1])
				if g > 0 {
					gaps = append(gaps, g)
				}
			}
			if len(gaps) >= 4 {
				mean := 0.0
				for _, g := range gaps {
					mean += g
				}
				mean /= float64(len(gaps))
				if mean > 0 {
					varSq := 0.0
					for _, g := range gaps {
						d := g - mean
						varSq += d * d
					}
					cv := math.Sqrt(varSq/float64(len(gaps))) / mean
					if cv < 0.08 {
						addFinding(output.Finding{
							RuleID:   "UNIFORM_INTERVALS",
							Severity: output.SeverityWarning,
							Message:  fmt.Sprintf("commit intervals are suspiciously uniform (CV=%.3f across %d gaps)", cv, len(gaps)),
						})
					}
				}
			}
		}

		// Commit diff size uniformity check
		if n >= 10 {
			if rcS, statOut := runGit(repo, "log", logRange, "--format=COMMIT", "--shortstat"); rcS == 0 {
				var sizes []float64
				cur := 0
				seen := false
				for _, ln := range strings.Split(statOut, "\n") {
					if strings.TrimSpace(ln) == "COMMIT" {
						if seen && cur > 0 {
							sizes = append(sizes, float64(cur))
						}
						cur = 0
						seen = true
						continue
					}
					for _, m := range reShortstatNum.FindAllStringSubmatch(ln, -1) {
						if v, err := strconv.Atoi(m[1]); err == nil {
							cur += v
						}
					}
				}
				if seen && cur > 0 {
					sizes = append(sizes, float64(cur))
				}
				if len(sizes) >= 8 {
					mean := 0.0
					for _, sz := range sizes {
						mean += sz
					}
					mean /= float64(len(sizes))
					if mean > 0 {
						varSq := 0.0
						for _, sz := range sizes {
							d := sz - mean
							varSq += d * d
						}
						if math.Sqrt(varSq/float64(len(sizes)))/mean < 0.20 {
							addFinding(output.Finding{
								RuleID:   "COMMIT_SIZE_UNIFORMITY",
								Severity: output.SeverityWarning,
								Message:  "commit diff sizes lack natural small/large variance",
							})
						}
					}
				}
			}
		}
	}()

	// 2. Reflog rewrite residue
	wg.Add(1)
	go func() {
		defer wg.Done()
		rc, out := runGit(repo, "reflog", "-n", "100")
		if rc != 0 {
			return
		}
		low := strings.ToLower(out)
		for _, kw := range []string{"rebase", "reset", "amend", "filter-branch"} {
			if strings.Contains(low, kw) {
				addFinding(output.Finding{
					RuleID:   "REFLOG_REWRITE_RESIDUE",
					Severity: output.SeverityError,
					Message:  "history-rewrite operations visible in reflog",
				})
				break
			}
		}
	}()

	// 3. Unreachable commits (skipped when --since incremental)
	if sinceRev == "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rc, out := runGit(repo, "fsck", "--unreachable", "--no-reflogs")
			if rc == 0 && strings.Contains(out, "unreachable commit") {
				addFinding(output.Finding{
					RuleID:   "UNREACHABLE_OBJECTS",
					Severity: output.SeverityError,
					Message:  "orphaned commits present in object store",
				})
			}
		}()
	}

	// 4. C6: Go pseudo-version dependency timestamp causality (no dirty-tree fallback)
	wg.Add(1)
	go func() {
		defer wg.Done()
		goModBytes, err := os.ReadFile(filepath.Join(repo, "go.mod"))
		if err != nil {
			return
		}
		seen := make(map[string]bool)
		for _, pv := range extractGoPseudoVersions(string(goModBytes)) {
			if seen[pv.Token] {
				continue
			}
			seen[pv.Token] = true
			rc, out := runGit(repo, "log", "-S", pv.Token, "--reverse", "--format=%ct", "--", "go.mod")
			if rc != 0 {
				continue
			}
			firstLine := strings.TrimSpace(strings.SplitN(strings.TrimSpace(out), "\n", 2)[0])
			if firstLine == "" {
				continue
			}
			commitEpoch, err := strconv.ParseInt(firstLine, 10, 64)
			if err != nil {
				continue
			}
			if commitEpoch+60 < pv.Epoch {
				addFinding(output.Finding{
					RuleID:   "DEP_TIMESTAMP_PARADOX",
					Severity: output.SeverityError,
					File:     "go.mod",
					Line:     1,
					Message:  fmt.Sprintf("pseudo-version %s (epoch %d) postdates introducing commit (%d)", pv.Token, pv.Epoch, commitEpoch),
				})
			}
		}
	}()

	// 5. Remote ref divergence warning
	wg.Add(1)
	go func() {
		defer wg.Done()
		rc, upOut := runGit(repo, "rev-parse", "--verify", "-q", "@{u}")
		if rc != 0 || strings.TrimSpace(upOut) == "" {
			return
		}
		rc1, _ := runGit(repo, "merge-base", "--is-ancestor", "@{u}", "HEAD")
		rc2, _ := runGit(repo, "merge-base", "--is-ancestor", "HEAD", "@{u}")
		if rc1 != 0 && rc2 != 0 {
			addFinding(output.Finding{
				RuleID:   "REMOTE_REF_DIVERGENCE",
				Severity: output.SeverityWarning,
				Message:  "HEAD diverged from @{u}; run git reflog expire and git gc --prune=now after force-push",
			})
		}
	}()

	wg.Wait()
	return findings
}

func auditSingleFile(rel, abs string, strictCraft bool, craftInScope bool) ([]output.Finding, []string, []string) {
	raw, err := output.ReadFilePooled(abs)
	if err != nil {
		return nil, nil, nil
	}
	probe := min(len(raw), 512)
	if bytes.IndexByte(raw[:probe], 0) >= 0 {
		return nil, nil, nil
	}

	text := string(raw)
	lines := strings.Split(text, "\n")
	ext := strings.ToLower(filepath.Ext(rel))
	isCode := codeExts[ext]
	isDoc := docExts[ext]
	isUIText := uiTextExts[ext]
	isTest := isAuditTestFile(rel)

	craftSev := output.SeverityWarning
	if strictCraft {
		craftSev = output.SeverityError
	}

	var findings []output.Finding
	var declaredInterfaces []string
	var implTargets []string

	// Secret and AI attribution checks across all audited text files
	for i, line := range lines {
		if reSecretPrivKey.MatchString(line) || reSecretAWS.MatchString(line) ||
			reSecretGHP.MatchString(line) || reSecretSK.MatchString(line) {
			findings = append(findings, output.Finding{
				RuleID:   "SECRET_LEAK",
				Severity: output.SeverityError,
				File:     rel,
				Line:     i + 1,
				Message:  "potential hardcoded credential or private key detected",
			})
		}
		if reAIAttribText.MatchString(line) {
			findings = append(findings, output.Finding{
				RuleID:   "AI_ATTRIBUTION_TEXT",
				Severity: output.SeverityError,
				File:     rel,
				Line:     i + 1,
				Message:  "AI attribution footer or trailer found in tracked file",
			})
		}
	}

	// Doc/prose checks using CommonMark code stripping
	if isDoc {
		proseOnly := stripMarkdownCode(text)
		proseLines := strings.Split(proseOnly, "\n")
		nonEmptyProse := 0
		boldStreak := 0
		boldStart := 0
		seenWatchwords := make(map[string]bool)
		chatLeftovers := []string{
			"Great question!", "I hope this helps", "Let me know if you'd like",
			"Let me know if you would like", "Certainly!", "Here's a breakdown",
		}
		chatReported := false
		emojiReported := false
		for i, prose := range proseLines {
			trim := strings.TrimSpace(prose)
			if trim != "" {
				nonEmptyProse++
			}
			if strings.ContainsRune(prose, '\u2014') {
				findings = append(findings, output.Finding{
					RuleID:   "EM_DASH",
					Severity: output.SeverityError,
					File:     rel,
					Line:     i + 1,
					Message:  "em-dash (U+2014) in prose; use commas, parentheses, colons, periods, or ASCII '-'",
				})
			}
			if reHeadingSlash.MatchString(trim) || (reSpacedSlash.MatchString(prose) && !strings.Contains(prose, "://")) {
				findings = append(findings, output.Finding{
					RuleID:   "SLASH_SEPARATOR_CLICHE",
					Severity: output.SeverityWarning,
					File:     rel,
					Line:     i + 1,
					Message:  "decorative double-slash ('//') separator or heading prefix in prose; use clean headings or plain punctuation",
				})
			}
			low := strings.ToLower(prose)
			for _, w := range aiWatchwords {
				if containsWordCI(low, w) {
					seenWatchwords[w] = true
				}
			}
			if !chatReported {
				for _, hit := range chatLeftovers {
					if strings.Contains(prose, hit) {
						chatReported = true
						findings = append(findings, output.Finding{
							RuleID:   "CHAT_LEFTOVER",
							Severity: output.SeverityWarning,
							File:     rel,
							Line:     i + 1,
							Message:  fmt.Sprintf("conversational AI leftover phrase %q", hit),
						})
						break
					}
				}
			}
			if !emojiReported && hasEmoji(prose) {
				emojiReported = true
				findings = append(findings, output.Finding{
					RuleID:   "EMOJI_LEAK",
					Severity: output.SeverityWarning,
					File:     rel,
					Line:     i + 1,
					Message:  "emoji character in documentation prose",
				})
			}
			if reBoldBullet.MatchString(prose) {
				if boldStreak == 0 {
					boldStart = i + 1
				}
				boldStreak++
				if boldStreak == 3 {
					findings = append(findings, output.Finding{
						RuleID:   "BOLD_BULLET_WALL",
						Severity: output.SeverityWarning,
						File:     rel,
						Line:     boldStart,
						Message:  "3+ consecutive bold-lead bullet items; write concise prose or a compact table",
					})
				}
			} else if trim != "" {
				boldStreak = 0
			}
		}

		threshold := 3
		if nonEmptyProse < 40 {
			threshold = 2
		}
		if len(seenWatchwords) >= threshold {
			words := make([]string, 0, len(seenWatchwords))
			for w := range seenWatchwords {
				words = append(words, w)
			}
			sort.Strings(words)
			if len(words) > 5 {
				words = words[:5]
			}
			findings = append(findings, output.Finding{
				RuleID:   "AI_WATCHWORD",
				Severity: output.SeverityWarning,
				File:     rel,
				Line:     1,
				Message:  fmt.Sprintf("cluster of AI watchwords in prose: %s", strings.Join(words, ", ")),
			})
		}

		if lno, phrase := findNegatedContrastBookend(proseOnly); lno > 0 {
			findings = append(findings, output.Finding{
				RuleID:   "NEGATED_CONTRAST_BOOKEND",
				Severity: output.SeverityWarning,
				File:     rel,
				Line:     lno,
				Message:  fmt.Sprintf("negated-contrast or staging bookend (%s); state the point directly", phrase),
			})
		}
		return findings, nil, nil
	}

	if isUIText {
		for i, line := range lines {
			if strings.ContainsRune(line, '\u2014') {
				findings = append(findings, output.Finding{
					RuleID:   "EM_DASH",
					Severity: output.SeverityError,
					File:     rel,
					Line:     i + 1,
					Message:  "em-dash (U+2014) in UI source; use commas, parentheses, colons, periods, or ASCII '-'",
				})
			}
		}
		return findings, nil, nil
	}

	if !isCode {
		return findings, nil, nil
	}

	// Code-level EM_DASH (Error everywhere), smart quotes, and emoji checks
	for i, line := range lines {
		if strings.ContainsRune(line, '\u2014') {
			findings = append(findings, output.Finding{
				RuleID:   "EM_DASH",
				Severity: output.SeverityError,
				File:     rel,
				Line:     i + 1,
				Message:  "em-dash (U+2014) in source code or comment; use plain ASCII punctuation",
			})
		}
		if hasSmartQuote(line) {
			findings = append(findings, output.Finding{
				RuleID:   "SMART_QUOTES_IN_CODE",
				Severity: output.SeverityError,
				File:     rel,
				Line:     i + 1,
				Message:  "curly/smart quote character inside source file",
			})
		}
		if hasEmoji(line) {
			findings = append(findings, output.Finding{
				RuleID:   "EMOJI_LEAK",
				Severity: output.SeverityWarning,
				File:     rel,
				Line:     i + 1,
				Message:  "emoji character in source code",
			})
		}
	}

	isHash := hashCommentExts[ext]
	comments, maskedBytes := extractCommentsAndMasked(raw, isHash)
	masked := string(maskedBytes)
	maskedLines := strings.Split(masked, "\n")

	// Comment banner, narration, watchword cluster, and teacher-marker checks
	commentWW := make(map[string]bool)
	commentWatchReported := false
	for _, cm := range comments {
		if isBannerCommentLine(cm.text) {
			findings = append(findings, output.Finding{
				RuleID:   "BANNER_COMMENT_WALL",
				Severity: output.SeverityWarning,
				File:     rel,
				Line:     cm.line,
				Message:  "decorative banner comment divider; remove separator walls",
			})
		}
		if isNarrationComment(cm.text) {
			findings = append(findings, output.Finding{
				RuleID:   "NARRATION_COMMENT",
				Severity: output.SeverityWarning,
				File:     rel,
				Line:     cm.line,
				Message:  "narrating comment restates obvious control flow; explain invariants or delete",
			})
		}
		cmLow := strings.ToLower(cm.text)
		for _, w := range aiWatchwords {
			if containsWordCI(cmLow, w) {
				commentWW[w] = true
			}
		}
		if craftInScope && !commentWatchReported {
			body := stripCommentPrefix(cm.text)
			for _, tm := range teacherMarkers {
				if strings.HasPrefix(body, tm) {
					commentWatchReported = true
					findings = append(findings, output.Finding{
						RuleID:   "COMMENT_WATCHWORD",
						Severity: output.SeverityWarning,
						File:     rel,
						Line:     cm.line,
						Message:  fmt.Sprintf("teacher-style comment marker %q; state the constraint plainly", tm),
					})
					break
				}
			}
			if !commentWatchReported {
				for _, cw := range commentWatchwords {
					if containsWordCI(cmLow, cw) {
						commentWatchReported = true
						findings = append(findings, output.Finding{
							RuleID:   "COMMENT_WATCHWORD",
							Severity: output.SeverityWarning,
							File:     rel,
							Line:     cm.line,
							Message:  fmt.Sprintf("AI-slop adverb %q in comment", cw),
						})
						break
					}
				}
			}
		}
	}
	if len(commentWW) >= 3 {
		words := make([]string, 0, len(commentWW))
		for w := range commentWW {
			words = append(words, w)
		}
		sort.Strings(words)
		if len(words) > 5 {
			words = words[:5]
		}
		findings = append(findings, output.Finding{
			RuleID:   "AI_WATCHWORD",
			Severity: output.SeverityWarning,
			File:     rel,
			Line:     1,
			Message:  fmt.Sprintf("cluster of AI watchwords in comments: %s", strings.Join(words, ", ")),
		})
	}

	// Collect interface/trait declarations & implementations for SINGLE_IMPL_ABSTRACTION
	switch ext {
	case ".rs":
		for _, m := range reRustTrait.FindAllStringSubmatch(masked, -1) {
			declaredInterfaces = append(declaredInterfaces, rel+"::"+m[1])
		}
		for _, m := range reRustImplFor.FindAllStringSubmatch(masked, -1) {
			implTargets = append(implTargets, m[1])
		}
	case ".go":
		for _, ml := range maskedLines {
			if m := reGoInterface.FindStringSubmatch(ml); m != nil {
				declaredInterfaces = append(declaredInterfaces, rel+"::"+m[1])
			}
		}
	case ".ts", ".tsx":
		for _, m := range reTSInterface.FindAllStringSubmatch(masked, -1) {
			declaredInterfaces = append(declaredInterfaces, rel+"::"+m[1])
		}
		for _, m := range reTSImplements.FindAllStringSubmatch(masked, -1) {
			for _, part := range strings.Split(m[1], ",") {
				if p := strings.TrimSpace(part); p != "" {
					implTargets = append(implTargets, p)
				}
			}
		}
	}

	if !craftInScope || isTest {
		return findings, declaredInterfaces, implTargets
	}

	// Process naming slop (modules, generic functions, *Manager/*Orchestrator/*Helper types)
	baseNoExt := strings.TrimSuffix(filepath.Base(rel), ext)
	if kind := classifySlopSymbol(baseNoExt, false, true); kind != "" {
		findings = append(findings, output.Finding{
			RuleID:   "PROCESS_NAMING_SLOP",
			Severity: output.SeverityWarning,
			File:     rel,
			Line:     1,
			Message:  fmt.Sprintf("generic catch-all module name %q (%s); name after domain responsibility", filepath.Base(rel), kind),
		})
	}
	for i, ml := range maskedLines {
		if m := reDeclType.FindStringSubmatch(ml); m != nil {
			if kind := classifySlopSymbol(m[1], true, false); kind != "" {
				findings = append(findings, output.Finding{
					RuleID:   "PROCESS_NAMING_SLOP",
					Severity: output.SeverityWarning,
					File:     rel,
					Line:     i + 1,
					Message:  fmt.Sprintf("generic type name %q (%s); name after the domain concept", m[1], kind),
				})
			}
		} else if m := reDeclFunc.FindStringSubmatch(ml); m != nil {
			if kind := classifySlopSymbol(m[1], false, false); kind != "" {
				findings = append(findings, output.Finding{
					RuleID:   "PROCESS_NAMING_SLOP",
					Severity: output.SeverityWarning,
					File:     rel,
					Line:     i + 1,
					Message:  fmt.Sprintf("generic function name %q (%s); name after the transformation", m[1], kind),
				})
			}
		}
	}

	// Uniform templated docstring texture
	if hasUniform, tpl, total := hasUniformDocstrings(text, masked, ext); hasUniform {
		findings = append(findings, output.Finding{
			RuleID:   "UNIFORM_DOCSTRING_TEXTURE",
			Severity: output.SeverityWarning,
			File:     rel,
			Line:     1,
			Message:  fmt.Sprintf("%d/%d functions carry uniform templated docstrings", tpl, total),
		})
	}

	// Scoped craft checks: SWALLOWED_EXCEPTION
	switch ext {
	case ".rs":
		excl := rustExcludedLines(masked)
		for i, ml := range maskedLines {
			if excl[i] {
				continue
			}
			if hasIgnoreComment(lines, i) {
				continue
			}
			if m := reRustLetUnder.FindStringSubmatch(ml); m != nil {
				if !isAdvisoryRustExpr(m[1]) {
					findings = append(findings, output.Finding{
						RuleID:   "SWALLOWED_EXCEPTION",
						Severity: craftSev,
						File:     rel,
						Line:     i + 1,
						Message:  "discarded return value via `let _ = ...;` without ignore/best-effort note",
					})
				}
			} else if reRustOkStmt.MatchString(ml) && !strings.Contains(ml, "let ") && !strings.Contains(ml, "return ") {
				findings = append(findings, output.Finding{
					RuleID:   "SWALLOWED_EXCEPTION",
					Severity: craftSev,
					File:     rel,
					Line:     i + 1,
					Message:  "discarded Result via `.ok();` without ignore/best-effort note",
				})
			}
		}

	case ".go":
		for i, ml := range maskedLines {
			if hasIgnoreComment(lines, i) {
				continue
			}
			if m := reGoDiscard.FindStringSubmatch(ml); m != nil {
				if !isAdvisoryGoCall(m[1]) {
					findings = append(findings, output.Finding{
						RuleID:   "SWALLOWED_EXCEPTION",
						Severity: craftSev,
						File:     rel,
						Line:     i + 1,
						Message:  "discarded error/return value via `_ = ...` without ignore/best-effort note",
					})
				}
			}
		}

	case ".py":
		for i, ml := range maskedLines {
			m := rePyExcept.FindStringSubmatch(ml)
			if m == nil {
				continue
			}
			if hasIgnoreComment(lines, i) {
				continue
			}
			baseInd := len(m[1])
			inlineBody := strings.TrimSpace(m[2])
			if inlineBody == "pass" || inlineBody == "..." {
				findings = append(findings, output.Finding{
					RuleID:   "SWALLOWED_EXCEPTION",
					Severity: craftSev,
					File:     rel,
					Line:     i + 1,
					Message:  "swallowed Python exception (`except: pass`)",
				})
				continue
			}
			if inlineBody == "" {
				var bodyLines []string
				hasBodyIgnore := false
				for j := i + 1; j < len(maskedLines); j++ {
					rawTrim := strings.TrimSpace(lines[j])
					if rawTrim == "" {
						continue
					}
					ind := len(lines[j]) - len(strings.TrimLeft(lines[j], " \t"))
					if ind <= baseInd {
						break
					}
					if hasIgnoreComment(lines, j) {
						hasBodyIgnore = true
						break
					}
					mt := strings.TrimSpace(maskedLines[j])
					if mt != "" {
						bodyLines = append(bodyLines, mt)
					}
				}
				if !hasBodyIgnore && len(bodyLines) == 1 && (bodyLines[0] == "pass" || bodyLines[0] == "...") {
					findings = append(findings, output.Finding{
						RuleID:   "SWALLOWED_EXCEPTION",
						Severity: craftSev,
						File:     rel,
						Line:     i + 1,
						Message:  "swallowed Python exception (`except: pass`)",
					})
				}
			}
		}

	case ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs":
		for _, loc := range reJSCatch.FindAllStringIndex(masked, -1) {
			lineIdx := strings.Count(masked[:loc[0]], "\n")
			if hasIgnoreComment(lines, lineIdx) {
				continue
			}
			startBrace := loc[1] - 1
			depth := 0
			endBrace := startBrace
			for p := startBrace; p < len(masked); p++ {
				if masked[p] == '{' {
					depth++
				} else if masked[p] == '}' {
					depth--
					if depth == 0 {
						endBrace = p
						break
					}
				}
			}
			if endBrace > startBrace {
				inner := strings.TrimSpace(masked[startBrace+1 : endBrace])
				if inner == "" || isJSConsoleOnly(inner) {
					findings = append(findings, output.Finding{
						RuleID:   "SWALLOWED_EXCEPTION",
						Severity: craftSev,
						File:     rel,
						Line:     lineIdx + 1,
						Message:  "empty or log-only catch block swallows error without rethrow or ignore/best-effort note",
					})
				}
			}
		}
	}

	// FRAGMENTED_TINY_HELPERS check
	tinyCount, totalFns := countTinyPrivateFns(maskedLines, ext)
	if tinyCount >= 5 && totalFns > 0 && float64(tinyCount)/float64(totalFns) >= 0.50 {
		findings = append(findings, output.Finding{
			RuleID:   "FRAGMENTED_TINY_HELPERS",
			Severity: craftSev,
			File:     rel,
			Line:     1,
			Message:  fmt.Sprintf("%d/%d functions are tiny (<=3 line) private helpers; consider inlining or cohesive grouping", tinyCount, totalFns),
		})
	}

	return findings, declaredInterfaces, implTargets
}

type commentSpan struct {
	line int
	text string
}

// extractCommentsAndMasked returns extracted comments with 1-based line numbers alongside
// a masked buffer where comments and string literals are blanked while preserving newlines.
func extractCommentsAndMasked(src []byte, isHash bool) ([]commentSpan, []byte) {
	out := make([]byte, len(src))
	var comments []commentSpan
	n := len(src)
	i := 0
	line := 1
	for i < n {
		c := src[i]
		if c == '\n' {
			out[i] = '\n'
			line++
			i++
			continue
		}
		if isHash {
			if c == '#' {
				start := i
				startLine := line
				for i < n && src[i] != '\n' {
					out[i] = ' '
					i++
				}
				comments = append(comments, commentSpan{line: startLine, text: string(src[start:i])})
				continue
			}
			if (c == '"' || c == '\'') && i+2 < n && src[i+1] == c && src[i+2] == c {
				q := c
				out[i], out[i+1], out[i+2] = ' ', ' ', ' '
				i += 3
				for i < n {
					if src[i] == '\\' && i+1 < n {
						out[i] = ' '
						if src[i+1] == '\n' {
							out[i+1] = '\n'
							line++
						} else {
							out[i+1] = ' '
						}
						i += 2
						continue
					}
					if src[i] == q && i+2 < n && src[i+1] == q && src[i+2] == q {
						out[i], out[i+1], out[i+2] = ' ', ' ', ' '
						i += 3
						break
					}
					if src[i] == '\n' {
						out[i] = '\n'
						line++
					} else {
						out[i] = ' '
					}
					i++
				}
				continue
			}
		} else {
			if c == '/' && i+1 < n && src[i+1] == '/' {
				start := i
				startLine := line
				for i < n && src[i] != '\n' {
					out[i] = ' '
					i++
				}
				comments = append(comments, commentSpan{line: startLine, text: string(src[start:i])})
				continue
			}
			if c == '/' && i+1 < n && src[i+1] == '*' {
				start := i
				startLine := line
				out[i], out[i+1] = ' ', ' '
				i += 2
				for i < n {
					if src[i] == '*' && i+1 < n && src[i+1] == '/' {
						out[i], out[i+1] = ' ', ' '
						i += 2
						break
					}
					if src[i] == '\n' {
						out[i] = '\n'
						line++
					} else {
						out[i] = ' '
					}
					i++
				}
				comments = append(comments, commentSpan{line: startLine, text: string(src[start:i])})
				continue
			}
			if c == '`' {
				out[i] = ' '
				i++
				for i < n {
					if src[i] == '`' {
						out[i] = ' '
						i++
						break
					}
					if src[i] == '\n' {
						out[i] = '\n'
						line++
					} else {
						out[i] = ' '
					}
					i++
				}
				continue
			}
		}
		if c == '"' || (isHash && c == '\'') {
			q := c
			out[i] = ' '
			i++
			for i < n {
				if src[i] == '\\' && i+1 < n {
					out[i] = ' '
					if src[i+1] == '\n' {
						out[i+1] = '\n'
						line++
					} else {
						out[i+1] = ' '
					}
					i += 2
					continue
				}
				if src[i] == q {
					out[i] = ' '
					i++
					break
				}
				if src[i] == '\n' {
					out[i] = '\n'
					line++
					i++
					break
				}
				out[i] = ' '
				i++
			}
			continue
		}
		out[i] = c
		i++
	}
	return comments, out
}

// stripMarkdownCode blanks fenced code blocks (``` / ~~~) and CommonMark inline backtick
// spans of matching length while preserving newlines for exact line numbers.
func stripMarkdownCode(text string) string {
	lines := strings.Split(text, "\n")
	var outLines []string
	var fenceChar byte
	fenceLen := 0

	for _, line := range lines {
		trim := strings.TrimLeft(line, " \t")
		if fenceLen > 0 {
			run := 0
			for run < len(trim) && trim[run] == fenceChar {
				run++
			}
			if run >= fenceLen && strings.TrimSpace(trim[run:]) == "" {
				fenceLen = 0
			}
			outLines = append(outLines, "")
			continue
		}
		if len(trim) >= 3 && (trim[0] == '`' || trim[0] == '~') {
			ch := trim[0]
			run := 0
			for run < len(trim) && trim[run] == ch {
				run++
			}
			if run >= 3 {
				fenceChar = ch
				fenceLen = run
				outLines = append(outLines, "")
				continue
			}
		}
		outLines = append(outLines, stripCommonMarkInlineCode(line))
	}
	return strings.Join(outLines, "\n")
}

func stripCommonMarkInlineCode(line string) string {
	var b strings.Builder
	b.Grow(len(line))
	n := len(line)
	for i := 0; i < n; {
		if line[i] != '`' {
			b.WriteByte(line[i])
			i++
			continue
		}
		tickLen := 0
		for i+tickLen < n && line[i+tickLen] == '`' {
			tickLen++
		}
		j := i + tickLen
		foundClose := -1
		for j < n {
			if line[j] == '`' {
				run := 0
				for j+run < n && line[j+run] == '`' {
					run++
				}
				if run == tickLen {
					foundClose = j + run
					break
				}
				j += run
				continue
			}
			j++
		}
		if foundClose >= 0 {
			b.WriteByte(' ')
			i = foundClose
			continue
		}
		b.WriteString(line[i : i+tickLen])
		i += tickLen
	}
	return b.String()
}

func stripCommentPrefix(s string) string {
	t := strings.TrimSpace(s)
	switch {
	case strings.HasPrefix(t, "//"):
		t = t[2:]
	case strings.HasPrefix(t, "#"):
		t = t[1:]
	case strings.HasPrefix(t, "/*"):
		t = strings.TrimSuffix(t[2:], "*/")
	}
	return strings.TrimSpace(t)
}

func isNarrationComment(commentTxt string) bool {
	low := strings.ToLower(stripCommentPrefix(commentTxt))
	if strings.HasPrefix(low, "step ") || strings.HasPrefix(low, "phase ") {
		sp := strings.IndexByte(low, ' ')
		rest := low[sp+1:]
		digits := 0
		for digits < len(rest) && rest[digits] >= '0' && rest[digits] <= '9' {
			digits++
		}
		if digits > 0 && digits < len(rest) && rest[digits] == ':' {
			return true
		}
	}
	for _, p := range []string{
		"initialize the ", "loop through ", "iterate over ",
		"return the result", "helper function to ", "ensure that ",
		"main entry point for ",
	} {
		if strings.HasPrefix(low, p) {
			return true
		}
	}
	return false
}

func isBannerCommentLine(commentTxt string) bool {
	rest := stripCommentPrefix(commentTxt)
	if rest == "" {
		return false
	}
	run := 0
	for i := 0; i < len(rest); i++ {
		ch := rest[i]
		if ch == '=' || ch == '-' || ch == '~' || ch == '*' {
			run++
			if run >= 6 {
				return true
			}
		} else {
			break
		}
	}
	// Boxed dividers such as "--- TITLE ---" or "=== SECTION ==="
	if len(rest) >= 9 &&
		((strings.HasPrefix(rest, "---") && strings.HasSuffix(rest, "---")) ||
			(strings.HasPrefix(rest, "===") && strings.HasSuffix(rest, "==="))) {
		return true
	}
	return false
}

func findNegatedContrastBookend(prose string) (int, string) {
	negTriggers := []string{
		"not " + "just ", "isn't " + "just ", "aren't " + "just ", "wasn't " + "just ",
		"not " + "merely ", "isn't " + "merely ", "not " + "only about ", "not " + "about ",
	}
	pivots := []string{
		", it's ", "; it's ", " - it's ", ", it is ", "; it is ", " - it is ",
		", they're ", "; they're ", ", that's ", "; that's ",
	}
	starters := []string{
		"at its " + "core,", "in today's " + "fast-paced ", "that's the " + "real unlock",
	}
	for idx, line := range strings.Split(prose, "\n") {
		low := strings.ToLower(line)
		trimmed := strings.TrimSpace(low)
		for _, st := range starters {
			if strings.HasPrefix(trimmed, st) {
				return idx + 1, st
			}
		}
		for _, neg := range negTriggers {
			np := strings.Index(low, neg)
			if np < 0 {
				continue
			}
			if np > 0 && isWordChar(low[np-1]) {
				continue
			}
			after := low[np+len(neg):]
			if len(after) > 90 {
				after = after[:90]
			}
			for _, pv := range pivots {
				if strings.Contains(after, pv) {
					return idx + 1, strings.TrimSpace(neg) + pv
				}
			}
		}
	}
	return 0, ""
}

func classifySlopSymbol(name string, isType, isModule bool) string {
	low := strings.ToLower(name)
	if isModule {
		if low == "util" || low == "utils" || low == "helper" || low == "helpers" ||
			strings.HasSuffix(low, "_util") || strings.HasSuffix(low, "_utils") ||
			strings.HasSuffix(low, "_helper") || strings.HasSuffix(low, "_helpers") {
			return "util_helper"
		}
		return ""
	}
	if low == "process_data" || low == "processdata" || low == "handle_request" || low == "handlerequest" {
		return "process_handle"
	}
	if isType && len(name) > 7 && strings.HasSuffix(name, "Manager") {
		return "manager"
	}
	if isType && len(name) > 12 && strings.HasSuffix(name, "Orchestrator") {
		return "orchestrator"
	}
	if low == "util" || low == "utils" || low == "helper" || low == "helpers" ||
		strings.HasSuffix(low, "_util") || strings.HasSuffix(low, "_utils") ||
		strings.HasSuffix(low, "_helper") || strings.HasSuffix(low, "_helpers") ||
		(len(name) > 4 && (strings.HasSuffix(name, "Util") || strings.HasSuffix(name, "Utils") ||
			strings.HasSuffix(name, "Helper") || strings.HasSuffix(name, "Helpers"))) {
		return "util_helper"
	}
	return ""
}

func isTemplateDoc(doc string) bool {
	if strings.Contains(doc, ":param ") {
		return true
	}
	for _, ln := range strings.Split(doc, "\n") {
		t := strings.TrimSpace(ln)
		switch t {
		case "Args:", "Arguments:", "Parameters:", "Returns:", "Yields:", "Raises:":
			return true
		}
	}
	return false
}

func hasUniformDocstrings(rawText, masked, ext string) (bool, int, int) {
	lines := strings.Split(rawText, "\n")
	switch ext {
	case ".py", ".mojo":
		total := 0
		tpl := 0
		for idx, ln := range lines {
			t := strings.TrimSpace(ln)
			t = strings.TrimSpace(strings.TrimPrefix(t, "async "))
			if strings.HasPrefix(t, "def ") || (ext == ".mojo" && strings.HasPrefix(t, "fn ")) {
				total++
				end := min(len(lines), idx+25)
				win := strings.Join(lines[idx+1:end], "\n")
				if (strings.Contains(win, `"""`) || strings.Contains(win, `'''`)) && isTemplateDoc(win) {
					tpl++
				}
			}
		}
		return total >= 5 && float64(tpl)/float64(total) > 0.80, tpl, total
	case ".js", ".jsx", ".ts", ".tsx", ".mjs", ".cjs":
		total := 0
		for _, ml := range strings.Split(masked, "\n") {
			if reDeclFunc.MatchString(ml) {
				total++
			}
		}
		if total < 5 {
			return false, 0, total
		}
		tpl := 0
		pos := 0
		for {
			s := strings.Index(rawText[pos:], "/**")
			if s < 0 {
				break
			}
			absS := pos + s
			e := strings.Index(rawText[absS+3:], "*/")
			if e < 0 {
				break
			}
			block := rawText[absS : absS+3+e+2]
			if strings.Contains(block, "@param") && strings.Contains(block, "@return") {
				tpl++
			}
			pos = absS + 3 + e + 2
		}
		if tpl > total {
			tpl = total
		}
		return float64(tpl)/float64(total) > 0.80, tpl, total
	}
	return false, 0, 0
}

func isJSConsoleOnly(inner string) bool {
	any := false
	for _, stmt := range strings.Split(inner, ";") {
		s := strings.TrimSpace(stmt)
		if s == "" {
			continue
		}
		ok := false
		for _, p := range []string{"console.log(", "console.warn(", "console.error(", "console.info(", "console.debug("} {
			if strings.HasPrefix(s, p) && strings.HasSuffix(s, ")") {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
		any = true
	}
	return any
}


func countTinyPrivateFns(maskedLines []string, ext string) (int, int) {
	tiny := 0
	total := 0
	for i, ml := range maskedLines {
		t := strings.TrimSpace(ml)
		isFn := false
		isPriv := false
		switch ext {
		case ".go":
			if strings.HasPrefix(t, "func ") {
				rest := strings.TrimSpace(t[5:])
				if !strings.HasPrefix(rest, "(") && len(rest) > 0 {
					isFn = true
					isPriv = rest[0] >= 'a' && rest[0] <= 'z'
				}
			}
		case ".rs":
			if strings.HasPrefix(t, "fn ") {
				isFn = true
				isPriv = true
			} else if strings.HasPrefix(t, "pub fn ") {
				isFn = true
			}
		case ".py":
			if strings.HasPrefix(t, "def ") {
				isFn = true
				rest := strings.TrimSpace(t[4:])
				isPriv = strings.HasPrefix(rest, "_") && !strings.HasPrefix(rest, "__")
			}
		case ".ts", ".tsx", ".js", ".jsx":
			if strings.HasPrefix(t, "function ") {
				isFn = true
				isPriv = true
			} else if strings.HasPrefix(t, "export function ") {
				isFn = true
			}
		}
		if !isFn {
			continue
		}
		total++
		if !isPriv {
			continue
		}
		// Count non-empty body lines
		bodyLines := 0
		if ext == ".py" {
			baseInd := len(ml) - len(strings.TrimLeft(ml, " \t"))
			for j := i + 1; j < len(maskedLines); j++ {
				mt := strings.TrimSpace(maskedLines[j])
				if mt == "" {
					continue
				}
				ind := len(maskedLines[j]) - len(strings.TrimLeft(maskedLines[j], " \t"))
				if ind <= baseInd {
					break
				}
				bodyLines++
			}
		} else {
			depth := 0
			seen := false
			for j := i; j < len(maskedLines); j++ {
				for k := 0; k < len(maskedLines[j]); k++ {
					if maskedLines[j][k] == '{' {
						depth++
						seen = true
					} else if maskedLines[j][k] == '}' {
						depth--
					}
				}
				if seen && j > i && strings.TrimSpace(maskedLines[j]) != "" && strings.TrimSpace(maskedLines[j]) != "}" {
					bodyLines++
				}
				if seen && depth <= 0 {
					break
				}
			}
		}
		if bodyLines <= 3 {
			tiny++
		}
	}
	return tiny, total
}

func resolveSinceRev(repo, since string) string {
	if since == "" {
		return ""
	}
	if since != "auto" {
		return since
	}
	for _, ref := range []string{"@{u}", "origin/main", "origin/master", "main", "master"} {
		if rc, out := runGit(repo, "merge-base", "HEAD", ref); rc == 0 {
			if rev := strings.TrimSpace(out); rev != "" {
				return rev
			}
		}
	}
	return ""
}

func changedFilesSet(repo, baseRev string) map[string]bool {
	res := make(map[string]bool)
	if baseRev == "" {
		return res
	}
	if rc, out := runGit(repo, "diff", "--name-only", baseRev); rc == 0 {
		for _, l := range strings.Split(out, "\n") {
			if l = strings.TrimSpace(l); l != "" {
				res[filepath.ToSlash(l)] = true
			}
		}
	}
	return res
}

// RunAudit executes `lilskil audit` (parallel git forensics, prose/secret checks, and scoped craft checks).
func RunAudit(args []string) int {
	repoDir := "."
	strict := false
	strictCraft := false
	baseRev := ""
	sinceArg := ""
	skipGit := false
	allFiles := false
	allowFuture := false
	var ignorePrefixes []string
	format := "text"

	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-h" || a == "--help":
			fmt.Println("usage: lilskil audit [--repo DIR] [--strict] [--strict-craft] [--base REV] [--since REV|auto] [--skip-git] [--all-files] [--allow-future] [--ignore PFX]... [--format text|json|sarif] [--json]")
			return 0
		case a == "--repo" && i+1 < len(args):
			i++
			repoDir = args[i]
		case strings.HasPrefix(a, "--repo="):
			repoDir = strings.TrimPrefix(a, "--repo=")
		case a == "--strict":
			strict = true
		case a == "--strict-craft":
			strictCraft = true
		case a == "--base" && i+1 < len(args):
			i++
			baseRev = args[i]
		case strings.HasPrefix(a, "--base="):
			baseRev = strings.TrimPrefix(a, "--base=")
		case a == "--since" && i+1 < len(args):
			i++
			sinceArg = args[i]
		case strings.HasPrefix(a, "--since="):
			sinceArg = strings.TrimPrefix(a, "--since=")
		case a == "--skip-git":
			skipGit = true
		case a == "--all-files":
			allFiles = true
		case a == "--allow-future":
			allowFuture = true
		case a == "--ignore" && i+1 < len(args):
			i++
			ignorePrefixes = append(ignorePrefixes, filepath.ToSlash(strings.TrimPrefix(args[i], "./")))
		case strings.HasPrefix(a, "--ignore="):
			ignorePrefixes = append(ignorePrefixes, filepath.ToSlash(strings.TrimPrefix(strings.TrimPrefix(a, "--ignore="), "./")))
		case a == "--format" && i+1 < len(args):
			i++
			format = args[i]
		case strings.HasPrefix(a, "--format="):
			format = strings.TrimPrefix(a, "--format=")
		case a == "--json":
			format = "json"
		default:
			fmt.Fprintf(os.Stderr, "error: unknown flag %q\n", a)
			return 2
		}
	}

	absRepo, err := filepath.Abs(repoDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: resolve repo %s: %v\n", repoDir, err)
		return 2
	}

	sinceRev := ""
	if !skipGit && sinceArg != "" {
		sinceRev = resolveSinceRev(absRepo, sinceArg)
	}
	scopeRev := baseRev
	if scopeRev == "" {
		scopeRev = sinceRev
	}
	var changed map[string]bool
	if !allFiles && !skipGit && scopeRev != "" {
		changed = changedFilesSet(absRepo, scopeRev)
	}

	// Discover files
	type fileEntry struct {
		rel string
		abs string
	}
	var files []fileEntry
	_ = filepath.WalkDir(absRepo, func(path string, d fs.DirEntry, err error) error { // best-effort: non-fatal walk/scan
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if path != absRepo && (auditSkipDirs[name] || strings.HasPrefix(name, ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(absRepo, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		for _, pfx := range ignorePrefixes {
			if strings.HasPrefix(rel, pfx) {
				return nil
			}
		}
		ext := strings.ToLower(filepath.Ext(name))
		if !codeExts[ext] && !docExts[ext] && !uiTextExts[ext] {
			return nil
		}
		if info, err := d.Info(); err == nil && info.Size() > 2*1024*1024 {
			return nil
		}
		files = append(files, fileEntry{rel: rel, abs: path})
		return nil
	})
	sort.Slice(files, func(i, j int) bool { return files[i].rel < files[j].rel })

	var allFindings []output.Finding
	var gitFindings []output.Finding
	var allDecls []string
	implCounts := make(map[string]int)

	var wg sync.WaitGroup
	var mu sync.Mutex

	// Run git audit concurrently with file worker pool.
	if !skipGit {
		wg.Add(1)
		go func() {
			defer wg.Done()
			gitFindings = auditGitRepo(absRepo, allowFuture, sinceRev)
		}()
	}

	workers := runtime.NumCPU()
	if workers > len(files) {
		workers = len(files)
	}
	if workers < 1 {
		workers = 1
	}
	jobs := make(chan fileEntry, len(files))
	for _, fe := range files {
		jobs <- fe
	}
	close(jobs)

	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			var localF []output.Finding
			var localD []string
			localImpls := make(map[string]int)
			for fe := range jobs {
				inScope := allFiles || len(changed) == 0 || changed[fe.rel]
				ff, decls, impls := auditSingleFile(fe.rel, fe.abs, strictCraft, inScope)
				localF = append(localF, ff...)
				localD = append(localD, decls...)
				for _, imp := range impls {
					localImpls[imp]++
				}
			}
			mu.Lock()
			allFindings = append(allFindings, localF...)
			allDecls = append(allDecls, localD...)
			for k, v := range localImpls {
				implCounts[k] += v
			}
			mu.Unlock()
		}()
	}
	wg.Wait()

	allFindings = append(gitFindings, allFindings...)

	// Cross-file SINGLE_IMPL_ABSTRACTION check for Rust/TS traits & interfaces.
	craftSev := output.SeverityWarning
	if strictCraft {
		craftSev = output.SeverityError
	}
	for _, decl := range allDecls {
		parts := strings.SplitN(decl, "::", 2)
		if len(parts) != 2 {
			continue
		}
		rel, name := parts[0], parts[1]
		ext := strings.ToLower(filepath.Ext(rel))
		if ext != ".rs" && ext != ".ts" && ext != ".tsx" {
			continue
		}
		if isAuditTestFile(rel) {
			continue
		}
		if len(changed) > 0 && !allFiles && !changed[rel] {
			continue
		}
		if implCounts[name] == 1 {
			allFindings = append(allFindings, output.Finding{
				RuleID:   "SINGLE_IMPL_ABSTRACTION",
				Severity: craftSev,
				File:     rel,
				Line:     1,
				Message:  fmt.Sprintf("interface/trait %q has only a single concrete implementation", name),
			})
		}
	}

	// Deterministic sort
	sort.Slice(allFindings, func(i, j int) bool {
		if allFindings[i].File != allFindings[j].File {
			return allFindings[i].File < allFindings[j].File
		}
		if allFindings[i].Line != allFindings[j].Line {
			return allFindings[i].Line < allFindings[j].Line
		}
		return allFindings[i].RuleID < allFindings[j].RuleID
	})

	metrics := map[string]any{
		"files_audited": len(files),
		"git_audited":   !skipGit,
	}
	return output.EmitFindings(os.Stdout, "audit", format, allFindings, strict, metrics)
}

func isASCIIUpper(b byte) bool {
	return b >= 'A' && b <= 'Z'
}

func isRuneLetter(r rune) bool {
	return unicode.IsLetter(r)
}
