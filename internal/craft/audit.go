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
	".go": true, ".rs": true, ".py": true, ".ts": true, ".tsx": true,
	".js": true, ".jsx": true, ".mjs": true, ".cjs": true,
	".c": true, ".h": true, ".cc": true, ".cpp": true, ".hpp": true,
}

var docExts = map[string]bool{
	".md": true, ".rst": true, ".txt": true, ".adoc": true,
}

var aiWatchwords = []string{
	"delve", "tapestry", "testament", "paramount", "multifaceted",
	"ever-evolving", "groundbreaking", "meticulous", "seamlessly",
	"pivotal", "foster", "underscore", "realm",
}

var (
	reSecretAWS     = regexp.MustCompile(`AKIA[0-9A-Z]{16}`)
	reSecretGHP     = regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{30,}`)
	reSecretSK      = regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}\b`)
	reSecretPrivKey = regexp.MustCompile(`-----BEGIN (?:RSA |EC |OPENSSH |DSA |PGP )?PRIVATE KEY-----`)
	reBoldBullet    = regexp.MustCompile(`^\s*[-*]\s+\*\*[^*]+\*\*\s*:`)
	reAITrailer     = regexp.MustCompile(`(?i)^\s*(co-authored-by\s*:.*(claude|anthropic|openai|chatgpt|gpt-|copilot|gemini|cursor|aider|devin|\[bot\]|noreply@anthropic\.com)|generated-by\s*:|generated with\s+.*(claude|gpt|copilot|gemini|ai))`)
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

// maskRustCommentsAndStrings replaces comments and string/char literals with spaces
// while preserving newlines so byte offsets and line numbers remain exact.
func maskCodeCommentsAndStrings(src []byte, isPython bool) []byte {
	out := make([]byte, len(src))
	n := len(src)
	i := 0
	for i < n {
		c := src[i]
		if isPython {
			if c == '#' {
				for i < n && src[i] != '\n' {
					out[i] = ' '
					i++
				}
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
					} else {
						out[i] = ' '
					}
					i++
				}
				continue
			}
		} else {
			if c == '/' && i+1 < n && src[i+1] == '/' {
				for i < n && src[i] != '\n' {
					out[i] = ' '
					i++
				}
				continue
			}
			if c == '/' && i+1 < n && src[i+1] == '*' {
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
					} else {
						out[i] = ' '
					}
					i++
				}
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
					} else {
						out[i] = ' '
					}
					i++
				}
				continue
			}
		}
		if c == '"' {
			out[i] = ' '
			i++
			for i < n {
				if src[i] == '\\' && i+1 < n {
					out[i] = ' '
					if src[i+1] == '\n' {
						out[i+1] = '\n'
					} else {
						out[i+1] = ' '
					}
					i += 2
					continue
				}
				if src[i] == '"' {
					out[i] = ' '
					i++
					break
				}
				if src[i] == '\n' {
					out[i] = '\n'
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
	return out
}

// skipRustCfgTestAndDropRanges returns a boolean mask of 0-based line numbers inside
// balanced #[cfg(test)] items or `impl ... Drop for ... { ... }` blocks.
// Crucially, this does NOT truncate the rest of the file after #[cfg(test)] — any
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

	// 1. Commit log forensics (AI trailers, committer<author, future, :00 clustering, uniform intervals, email mismatch)
	wg.Add(1)
	go func() {
		defer wg.Done()
		logRange := "HEAD"
		if sinceRev != "" {
			logRange = sinceRev + "..HEAD"
		}
		rc, out := runGit(repo, "log", logRange, "--format=%H%x1f%at%x1f%ct%x1f%ae%x1f%B%x1e")
		if rc != 0 {
			return
		}
		_, cfgEmailRaw := runGit(repo, "config", "user.email")
		cfgEmail := strings.ToLower(strings.TrimSpace(cfgEmailRaw))

		nowUnix := time.Now().Unix()
		var authorTimes []int64
		zeroSecCount := 0
		emailMismatchReported := false

		for _, rec := range strings.Split(out, "\x1e") {
			rec = strings.TrimSpace(rec)
			if rec == "" {
				continue
			}
			parts := strings.SplitN(rec, "\x1f", 5)
			if len(parts) < 5 {
				continue
			}
			sha := parts[0]
			shortSHA := sha
			if len(shortSHA) > 10 {
				shortSHA = shortSHA[:10]
			}
			at, errA := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
			ct, errC := strconv.ParseInt(strings.TrimSpace(parts[2]), 10, 64)
			ae := strings.ToLower(strings.TrimSpace(parts[3]))
			body := parts[4]

			if errA == nil && errC == nil {
				authorTimes = append(authorTimes, at)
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
				if at%60 == 0 {
					zeroSecCount++
				}
			}

			// AI trailers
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

			// EMAIL_MISMATCH (whitelisting noreply@github.com / users.noreply.github.com)
			if !emailMismatchReported && cfgEmail != "" && ae != "" && ae != cfgEmail {
				isNoReply := ae == "noreply@github.com" || strings.HasSuffix(ae, "@users.noreply.github.com")
				if !isNoReply {
					emailMismatchReported = true
					addFinding(output.Finding{
						RuleID:   "EMAIL_MISMATCH",
						Severity: output.SeverityWarning,
						Message:  fmt.Sprintf("commit %s author email %q differs from git config user.email %q", shortSHA, ae, cfgEmail),
					})
				}
			}
		}

		// :00-second clustering check
		if len(authorTimes) >= 5 && float64(zeroSecCount)/float64(len(authorTimes)) >= 0.20 {
			addFinding(output.Finding{
				RuleID:   "ZERO_SECOND_CLUSTERING",
				Severity: output.SeverityWarning,
				Message:  fmt.Sprintf("%d/%d commits land on :00 seconds (synthetic timestamp rounding)", zeroSecCount, len(authorTimes)),
			})
		}

		// Uniform intervals check
		if len(authorTimes) >= 5 {
			sorted := make([]int64, len(authorTimes))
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

	// 4. C6: Go pseudo-version dependency timestamp causality (NO dirty-tree fallback!)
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
				// No introducing commit found; intentionally do NOT fall back to dirty tree or HEAD.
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
	isTest := isAuditTestFile(rel)

	craftSev := output.SeverityWarning
	if strictCraft {
		craftSev = output.SeverityError
	}

	var findings []output.Finding
	var declaredInterfaces []string
	var implTargets []string

	// Secret checks (all text files)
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
	}

	// Prose/doc checks
	if isDoc {
		inFence := false
		boldStreak := 0
		boldStart := 0
		for i, line := range lines {
			trim := strings.TrimSpace(line)
			if strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~") {
				inFence = !inFence
				boldStreak = 0
				continue
			}
			if inFence {
				continue
			}
			// Strip inline backtick spans before prose checks
			prose := stripInlineCode(line)
			if strings.ContainsRune(prose, '\u2014') {
				findings = append(findings, output.Finding{
					RuleID:   "EM_DASH",
					Severity: output.SeverityWarning,
					File:     rel,
					Line:     i + 1,
					Message:  "em-dash (—) in prose; prefer commas, parentheses, or periods",
				})
			}
			low := strings.ToLower(prose)
			for _, w := range aiWatchwords {
				if containsWordCI(low, w) {
					findings = append(findings, output.Finding{
						RuleID:   "AI_WATCHWORD",
						Severity: output.SeverityWarning,
						File:     rel,
						Line:     i + 1,
						Message:  fmt.Sprintf("AI-slop watchword %q in prose", w),
					})
					break
				}
			}
			if hasEmoji(prose) {
				findings = append(findings, output.Finding{
					RuleID:   "EMOJI_LEAK",
					Severity: output.SeverityWarning,
					File:     rel,
					Line:     i + 1,
					Message:  "emoji character in documentation prose",
				})
			}
			if reBoldBullet.MatchString(line) {
				if boldStreak == 0 {
					boldStart = i + 1
				}
				boldStreak++
				if boldStreak == 4 {
					findings = append(findings, output.Finding{
						RuleID:   "BOLD_BULLET_WALL",
						Severity: output.SeverityWarning,
						File:     rel,
						Line:     boldStart,
						Message:  "4+ consecutive bold-lead bullet items",
					})
				}
			} else if trim != "" {
				boldStreak = 0
			}
		}
		return findings, nil, nil
	}

	if !isCode {
		return findings, nil, nil
	}

	// Code-level prose & smart-quote checks
	for i, line := range lines {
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

	isPy := ext == ".py"
	maskedBytes := maskCodeCommentsAndStrings(raw, isPy)
	masked := string(maskedBytes)
	maskedLines := strings.Split(masked, "\n")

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
				// Inspect indented body lines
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
			// Extract balanced catch body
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
				if inner == "" {
					findings = append(findings, output.Finding{
						RuleID:   "SWALLOWED_EXCEPTION",
						Severity: craftSev,
						File:     rel,
						Line:     lineIdx + 1,
						Message:  "empty catch block swallows error without ignore/best-effort note",
					})
				}
			}
		}
	}

	// FRAGMENTED_TINY_HELPERS check
	tinyCount, totalFns := countTinyPrivateHelpers(maskedLines, ext)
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

func stripInlineCode(line string) string {
	var b strings.Builder
	inCode := false
	for i := 0; i < len(line); i++ {
		if line[i] == '`' {
			inCode = !inCode
			continue
		}
		if !inCode {
			b.WriteByte(line[i])
		}
	}
	return b.String()
}

func countTinyPrivateHelpers(maskedLines []string, ext string) (int, int) {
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
	_ = filepath.WalkDir(absRepo, func(path string, d fs.DirEntry, err error) error {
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
		if !codeExts[ext] && !docExts[ext] {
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
