package tokenlean

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

func stripANSIAndCR(rawLine string) string {
	trimmed := strings.TrimRight(rawLine, "\r")
	active := ""
	if idx := strings.LastIndexByte(trimmed, '\r'); idx >= 0 {
		segs := strings.Split(trimmed, "\r")
		for i := len(segs) - 1; i >= 0; i-- {
			if strings.TrimSpace(segs[i]) != "" {
				active = segs[i]
				break
			}
		}
	} else {
		active = trimmed
	}

	b := []byte(active)
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); {
		if b[i] == 0x1b && i+1 < len(b) {
			next := b[i+1]
			if next == '[' {
				// ANSI CSI sequence: ESC [ ... final byte 0x40..=0x7E
				i += 2
				for i < len(b) && !(b[i] >= 0x40 && b[i] <= 0x7e) {
					i++
				}
				if i < len(b) {
					i++
				}
				continue
			}
			if next == ']' {
				// ANSI OSC sequence: ESC ] ... BEL or ST (ESC \)
				i += 2
				for i < len(b) {
					if b[i] == 0x07 {
						i++
						break
					}
					if b[i] == 0x1b && i+1 < len(b) && b[i+1] == '\\' {
						i += 2
						break
					}
					i++
				}
				continue
			}
		}
		out = append(out, b[i])
		i++
	}
	return strings.TrimRight(string(out), " \t")
}

func isFailureAnchor(line string) bool {
	t := strings.TrimLeft(line, " \t")
	low := strings.ToLower(t)
	if strings.HasPrefix(t, "Traceback (most recent call last):") ||
		strings.HasPrefix(t, "E   ") ||
		strings.HasPrefix(t, "E\t") ||
		strings.HasPrefix(t, "--- FAIL:") ||
		strings.HasPrefix(t, "FAIL ") ||
		strings.HasPrefix(t, "FAIL\t") ||
		strings.HasPrefix(t, "FAILED ") ||
		strings.HasPrefix(t, "panic:") ||
		(strings.HasPrefix(t, "thread '") && strings.Contains(t, "' panicked at")) ||
		(strings.HasPrefix(t, "____") && strings.HasSuffix(t, "____")) ||
		strings.HasPrefix(t, "error[E") ||
		strings.HasPrefix(t, "error:") ||
		strings.HasPrefix(t, "fatal error:") ||
		strings.HasPrefix(t, "CMake Error") ||
		strings.Contains(t, ": error:") ||
		strings.Contains(t, ": fatal error:") ||
		strings.Contains(t, "error TS") ||
		strings.Contains(t, "AssertionError") ||
		strings.Contains(t, "undefined reference to") ||
		strings.HasPrefix(t, "Expected:") ||
		strings.HasPrefix(t, "Received:") {
		return true
	}
	if (strings.Contains(low, "assertion") && strings.Contains(low, "failed")) ||
		strings.HasPrefix(low, "error ") {
		return true
	}
	return false
}

func isSummaryLine(line string) bool {
	low := strings.ToLower(line)
	return strings.Contains(low, "test result:") ||
		strings.Contains(low, "test files") ||
		(strings.Contains(low, "passed") && (strings.Contains(low, "failed") || strings.Contains(low, " in "))) ||
		(strings.HasPrefix(strings.TrimSpace(low), "ran ") && strings.Contains(low, " test")) ||
		strings.HasPrefix(low, "ok  \t") ||
		strings.Contains(low, "built in ") ||
		strings.Contains(low, "finished ") ||
		strings.Contains(low, "summary:")
}

func isPureProgressBar(line string) bool {
	t := strings.TrimSpace(line)
	if t == "" {
		return true
	}
	// Pure ASCII bar
	if len(t) >= 10 && (strings.ContainsRune(t, '[') || strings.ContainsRune(t, '%')) {
		allBar := true
		for i := 0; i < len(t); i++ {
			c := t[i]
			if !((c >= '0' && c <= '9') || c == '=' || c == '>' || c == '#' || c == '-' || c == ' ' || c == '[' || c == ']' || c == '%') {
				allBar = false
				break
			}
		}
		if allBar {
			return true
		}
	}
	// Unicode block/bar progress meters (tqdm, rich, pip, hf-xet, uv, cargo, docker)
	if !isFailureAnchor(t) && !isSummaryLine(t) {
		barUnicode := 0
		for _, r := range t {
			if (r >= '\u2580' && r <= '\u259f') || r == '\u2501' || r == '\u2578' {
				barUnicode++
			}
		}
		if (barUnicode >= 4 && (strings.ContainsRune(t, '%') || strings.ContainsRune(t, '|') || strings.ContainsRune(t, '/'))) ||
			(barUnicode >= 2 && strings.ContainsRune(t, '%') && strings.ContainsRune(t, '|')) {
			return true
		}
	}
	return false
}

func isPassingTestLine(line string) bool {
	t := strings.TrimLeft(line, " \t")
	return strings.HasPrefix(t, "\u2713 ") ||
		strings.HasPrefix(t, "\u2714 ") ||
		strings.HasPrefix(t, "PASS ") ||
		strings.HasPrefix(t, "PASSED ") ||
		strings.HasPrefix(t, "[PASS]") ||
		(strings.HasPrefix(t, "ok ") && (strings.ContainsRune(t, '\t') || strings.Contains(t, "  "))) ||
		(strings.HasPrefix(t, "test ") && strings.HasSuffix(t, " ... ok"))
}

func isVendorStackFrame(line string) bool {
	t := strings.TrimLeft(line, " \t")
	isFrame := strings.HasPrefix(t, "at ") ||
		strings.HasPrefix(t, `File "`) ||
		strings.HasPrefix(t, "--> ") ||
		(len(t) > 0 && t[0] >= '0' && t[0] <= '9' && strings.Contains(t, ": "))
	if !isFrame {
		return false
	}
	return strings.Contains(t, "node_modules/") ||
		strings.Contains(t, "site-packages/") ||
		strings.Contains(t, "dist-packages/") ||
		strings.Contains(t, ".cargo/registry/") ||
		strings.Contains(t, "/rustc/") ||
		strings.Contains(t, "go/pkg/mod/")
}

func isASCIIHex(s string) bool {
	if len(s) == 0 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func hasASCIIDigit(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' {
			return true
		}
	}
	return false
}

func isUUIDToken(s string) bool {
	if len(s) != 36 {
		return false
	}
	dashes := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '-' {
			dashes++
			continue
		}
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return dashes == 4
}

func isNumericLike(s string) bool {
	if !hasASCIIDigit(s) {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= '0' && c <= '9') ||
			c == '.' || c == '-' || c == ':' || c == '+' || c == '/' ||
			c == 'T' || c == 'Z' || c == '%' || c == 'm' || c == 's' ||
			c == 'u' || c == 'n' || c == 'K' || c == 'M' || c == 'G' || c == 'B' {
			continue
		}
		return false
	}
	return true
}

func drainTemplateKey(line string) string {
	fields := strings.Fields(line)
	tokens := make([]string, 0, len(fields))
	for _, rawTok := range fields {
		clean := strings.Trim(rawTok, `,;()[]{}"'`)
		switch {
		case clean == "":
			tokens = append(tokens, rawTok)
		case strings.HasPrefix(clean, "0x") && len(clean) > 2 && isASCIIHex(clean[2:]):
			tokens = append(tokens, "<HEX>")
		case isUUIDToken(clean):
			tokens = append(tokens, "<UUID>")
		case len(clean) >= 8 && isASCIIHex(clean) && hasASCIIDigit(clean):
			tokens = append(tokens, "<HEX>")
		case isNumericLike(clean):
			tokens = append(tokens, "<NUM>")
		default:
			tokens = append(tokens, rawTok)
		}
	}
	return fmt.Sprintf("%d:%s", len(tokens), strings.Join(tokens, " "))
}

// filterCommandLines cleans, deduplicates, elides vendor frames, and caps command output
// while preserving workspace failures and summary lines verbatim.
func filterCommandLines(rawLines []string, exitCode int, maxLines int) []string {
	cleaned := make([]string, 0, len(rawLines))
	for _, rl := range rawLines {
		cl := stripANSIAndCR(rl)
		if cl == "" {
			continue
		}
		cleaned = append(cleaned, cl)
	}

	if len(cleaned) <= min(maxLines, 25) {
		return cleaned
	}

	n := len(cleaned)
	inErrorSpan := make([]bool, n)
	pyTB := false
	rustErr := false
	tailBudget := 0

	for i, line := range cleaned {
		t := strings.TrimLeft(line, " \t")
		if strings.HasPrefix(t, "Traceback (most recent call last):") {
			pyTB = true
			inErrorSpan[i] = true
			continue
		}
		if pyTB {
			inErrorSpan[i] = true
			if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") &&
				!strings.HasPrefix(t, "File ") {
				pyTB = false
			}
			continue
		}
		if strings.HasPrefix(t, "error[E") || strings.HasPrefix(t, "error:") {
			rustErr = true
			inErrorSpan[i] = true
			tailBudget = 6
			continue
		}
		if rustErr {
			if strings.HasPrefix(t, "-->") || strings.HasPrefix(t, "|") ||
				strings.HasPrefix(t, "=") || strings.HasPrefix(t, "help:") ||
				strings.HasPrefix(t, "note:") || (len(t) > 0 && t[0] >= '0' && t[0] <= '9' && strings.Contains(t, "|")) {
				inErrorSpan[i] = true
				tailBudget = 3
				continue
			}
			rustErr = false
		}
		if isFailureAnchor(line) {
			inErrorSpan[i] = true
			tailBudget = 6
			continue
		}
		if tailBudget > 0 {
			inErrorSpan[i] = true
			tailBudget--
		}
	}

	type cluster struct {
		sample string
		count  int
		order  int
	}
	var out []string
	vendorElided := 0
	passingDropped := 0
	progressDropped := 0

	flushVendor := func() {
		if vendorElided > 0 {
			out = append(out, fmt.Sprintf("  ... (%d vendor stack frames elided)", vendorElided))
			vendorElided = 0
		}
	}

	// Track repeated non-error lines via Drain templates.
	clusters := make(map[string]*cluster)
	var clusterOrder []string
	var errorAndSummary []string

	for i, line := range cleaned {
		if inErrorSpan[i] {
			if isVendorStackFrame(line) {
				vendorElided++
				continue
			}
			flushVendor()
			errorAndSummary = append(errorAndSummary, line)
			continue
		}
		flushVendor()
		if isSummaryLine(line) {
			errorAndSummary = append(errorAndSummary, line)
			continue
		}
		if isPureProgressBar(line) {
			progressDropped++
			continue
		}
		if isPassingTestLine(line) {
			passingDropped++
			continue
		}
		if isVendorStackFrame(line) {
			vendorElided++
			continue
		}
		key := drainTemplateKey(line)
		if c, ok := clusters[key]; ok {
			c.count++
		} else {
			clusters[key] = &cluster{sample: line, count: 1, order: len(clusterOrder)}
			clusterOrder = append(clusterOrder, key)
		}
	}
	flushVendor()

	if exitCode != 0 && len(errorAndSummary) > 0 {
		out = append(out, errorAndSummary...)
		// Add a few deduplicated context lines if budget permits.
		rem := maxLines - len(out) - 2
		for _, k := range clusterOrder {
			if rem <= 0 {
				break
			}
			c := clusters[k]
			if c.count > 1 {
				out = append(out, fmt.Sprintf("%s  [x%d similar]", c.sample, c.count))
			} else {
				out = append(out, c.sample)
			}
			rem--
		}
	} else {
		// Emit deduplicated stream + summary lines
		for _, k := range clusterOrder {
			c := clusters[k]
			if c.count > 1 {
				out = append(out, fmt.Sprintf("%s  [x%d similar]", c.sample, c.count))
			} else {
				out = append(out, c.sample)
			}
		}
		out = append(out, errorAndSummary...)
	}

	if passingDropped > 0 || progressDropped > 0 {
		out = append(out, fmt.Sprintf("[filter: dropped %d passing lines, %d progress lines]", passingDropped, progressDropped))
	}

	if len(out) > maxLines {
		head := maxLines / 2
		tail := maxLines - head - 1
		if tail < 1 {
			tail = 1
		}
		omitted := len(out) - head - tail
		capped := make([]string, 0, maxLines)
		capped = append(capped, out[:head]...)
		capped = append(capped, fmt.Sprintf("... (%d lines omitted to fit --max-lines %d)", omitted, maxLines))
		capped = append(capped, out[len(out)-tail:]...)
		out = capped
	}
	return out
}

// RunFilter executes `lilskil filter` around a child command (or --stdin pipe), preserving exit code.
func RunFilter(args []string) int {
	maxLines := 80
	rawLog := fmt.Sprintf("/tmp/lilskil_filtered_%d.log", os.Getpid())
	useStdin := false
	var cmdArgs []string

	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			cmdArgs = args[i+1:]
			break
		}
		switch {
		case a == "-h" || a == "--help":
			fmt.Println("usage: lilskil filter [--max-lines N] [--raw-log PATH] [--stdin | -- <command...>]")
			return 0
		case a == "--stdin":
			useStdin = true
		case a == "--max-lines" && i+1 < len(args):
			i++
			if v, err := strconv.Atoi(args[i]); err == nil && v > 0 {
				maxLines = v
			}
		case strings.HasPrefix(a, "--max-lines="):
			if v, err := strconv.Atoi(strings.TrimPrefix(a, "--max-lines=")); err == nil && v > 0 {
				maxLines = v
			}
		case a == "--raw-log" && i+1 < len(args):
			i++
			rawLog = args[i]
		case strings.HasPrefix(a, "--raw-log="):
			rawLog = strings.TrimPrefix(a, "--raw-log=")
		default:
			cmdArgs = args[i:]
			i = len(args)
		}
	}

	var rawBytes []byte
	exitCode := 0

	if useStdin {
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(os.Stdin)
		rawBytes = buf.Bytes()
	} else {
		if len(cmdArgs) == 0 {
			fmt.Fprintln(os.Stderr, "error: filter requires --stdin or a command after --")
			return 2
		}
		cmd := exec.Command(cmdArgs[0], cmdArgs[1:]...)
		var combined bytes.Buffer
		cmd.Stdout = &combined
		cmd.Stderr = &combined
		err := cmd.Run()
		if err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				exitCode = exitErr.ExitCode()
			} else {
				fmt.Fprintf(os.Stderr, "error: failed to run %q: %v\n", cmdArgs[0], err)
				return 127
			}
		}
		rawBytes = combined.Bytes()
		_ = os.WriteFile(rawLog, rawBytes, 0o644) // best-effort: stdout/temp I/O
	}

	rawLines := strings.Split(string(rawBytes), "\n")
	filtered := filterCommandLines(rawLines, exitCode, maxLines)
	for _, line := range filtered {
		fmt.Println(line)
	}
	if !useStdin && len(filtered) < len(rawLines) {
		fmt.Printf("[raw_log: %s (%d -> %d lines, exit=%d)]\n", rawLog, len(rawLines), len(filtered), exitCode)
	}
	return exitCode
}
