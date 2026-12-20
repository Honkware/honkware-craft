package tokenlean

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Honkware/lilskil/internal/output"
)

// runMultiSlices extracts multiple file:symbol or file:Lstart-Lend slices in 1 call.
func runMultiSlices(specsCSV, absRoot string, asJSON bool) int {
	rawSpecs := strings.Split(specsCSV, ",")
	var specs []string
	for _, s := range rawSpecs {
		if s = strings.TrimSpace(s); s != "" {
			specs = append(specs, s)
		}
	}
	if len(specs) == 0 {
		fmt.Fprintln(os.Stderr, "error: --slices requires at least one file:spec entry")
		return 2
	}
	rc := 0
	for _, sp := range specs {
		if code := runSlice(sp, absRoot, asJSON); code != 0 {
			rc = code
		}
	}
	return rc
}

// runBundle returns a 1-turn compound context pack: ranked matching files,
// verbatim top matching symbol bodies, and 1-hop importers/tests within maxTokens.
func runBundle(bundleQuery, absRoot string, focusFiles []string, maxTokens int, noDirtyBoost, asJSON bool) int {
	nodes := loadRepoParallel(absRoot, !noDirtyBoost)
	if len(nodes) == 0 {
		if asJSON {
			_ = output.WriteJSON(os.Stdout, map[string]any{"query": bundleQuery, "entries": []any{}}) // best-effort: stdout/temp I/O
		} else {
			fmt.Printf("# context_bundle: %q (0 source files)\n", bundleQuery)
		}
		return 0
	}

	csr := buildCSRGraph(nodes)
	qTerms := splitIdentifier(bundleQuery)
	bm25 := computeBM25F(nodes, qTerms)

	focusSet := make(map[string]bool, len(focusFiles))
	for _, f := range focusFiles {
		focusSet[f] = true
	}

	pers := make([]float64, len(nodes))
	for i := range nodes {
		w := 1.0
		if nodes[i].IsTest {
			w *= 0.4
		}
		if focusSet[nodes[i].RelPath] {
			w += 10.0
		}
		if nodes[i].IsDirty && !noDirtyBoost {
			w += 2.5
		}
		if bm25[i] > 0 {
			w += bm25[i] * 6.0
		}
		pers[i] = w
	}
	ppr := personalizedPageRankCSR(csr, pers, 0.85, 30)

	type scored struct {
		idx   int
		score float64
	}
	ranked := make([]scored, len(nodes))
	for i := range nodes {
		s := ppr[i] + bm25[i]*0.5
		if focusSet[nodes[i].RelPath] {
			s += 2.0
		}
		ranked[i] = scored{idx: i, score: s}
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score > ranked[j].score
		}
		return nodes[ranked[i].idx].RelPath < nodes[ranked[j].idx].RelPath
	})

	// Build reverse adjacency for 1-hop callers/importers.
	importers := make([][]int, len(nodes))
	for u := 0; u < csr.N; u++ {
		for e := csr.Offsets[u]; e < csr.Offsets[u+1]; e++ {
			v := csr.Targets[e]
			if v >= 0 && v < len(nodes) && u != v {
				importers[v] = append(importers[v], u)
			}
		}
	}

	termSet := make(map[string]bool, len(qTerms))
	for _, t := range qTerms {
		termSet[strings.ToLower(t)] = true
	}

	type bundleSnippet struct {
		File      string   `json:"file"`
		Symbol    string   `json:"symbol"`
		StartLine int      `json:"start_line"`
		EndLine   int      `json:"end_line"`
		Callers   []string `json:"callers,omitempty"`
		Code      string   `json:"code"`
	}

	var snippets []bundleSnippet
	usedTokens := 30
	maxFiles := 6
	if len(ranked) < maxFiles {
		maxFiles = len(ranked)
	}

	for _, r := range ranked[:maxFiles] {
		node := nodes[r.idx]
		raw, err := output.ReadFilePooled(node.AbsPath)
		if err != nil {
			continue
		}
		lines := strings.Split(string(raw), "\n")

		// Pick symbols matching query terms first, otherwise top exported symbols.
		var chosen []SymbolSpan
		for _, sym := range node.Symbols {
			low := strings.ToLower(sym.Name + " " + sym.Signature)
			matched := false
			for t := range termSet {
				if strings.Contains(low, t) {
					matched = true
					break
				}
			}
			if matched {
				chosen = append(chosen, sym)
			}
		}
		if len(chosen) == 0 && len(node.Symbols) > 0 {
			limit := 2
			if len(node.Symbols) < limit {
				limit = len(node.Symbols)
			}
			chosen = append(chosen, node.Symbols[:limit]...)
		}

		var callerPaths []string
		for _, impIdx := range importers[r.idx] {
			if len(callerPaths) >= 5 {
				break
			}
			callerPaths = append(callerPaths, nodes[impIdx].RelPath)
		}

		for _, sym := range chosen {
			sLine := sym.StartLine
			eLine := sym.EndLine
			if sLine < 1 {
				sLine = 1
			}
			if eLine < sLine {
				eLine = sLine
			}
			if eLine-sLine > 60 {
				eLine = sLine + 60
			}
			if eLine > len(lines) {
				eLine = len(lines)
			}
			var sb strings.Builder
			for ln := sLine; ln <= eLine; ln++ {
				fmt.Fprintf(&sb, "%d: %s\n", ln, lines[ln-1])
			}
			code := sb.String()
			cost := len(code)/4 + 24
			if usedTokens+cost > maxTokens && len(snippets) > 0 {
				break
			}
			usedTokens += cost
			snippets = append(snippets, bundleSnippet{
				File:      node.RelPath,
				Symbol:    sym.Name,
				StartLine: sLine,
				EndLine:   eLine,
				Callers:   callerPaths,
				Code:      code,
			})
		}
		if usedTokens >= maxTokens {
			break
		}
	}

	if asJSON {
		_ = output.WriteJSON(os.Stdout, map[string]any{ // best-effort: stdout/temp I/O
			"query":       bundleQuery,
			"used_tokens": usedTokens,
			"max_tokens":  maxTokens,
			"snippets":    snippets,
		})
		return 0
	}

	fmt.Printf("# context_bundle: %q (%d snippets | ~%d/%d tok)\n", bundleQuery, len(snippets), usedTokens, maxTokens)
	for _, sn := range snippets {
		fmt.Printf("\n## %s:%d-%d (%s)\n", sn.File, sn.StartLine, sn.EndLine, sn.Symbol)
		if len(sn.Callers) > 0 {
			fmt.Printf("# callers: %s\n", strings.Join(sn.Callers, ", "))
		}
		fmt.Print(sn.Code)
	}
	return 0
}

// runDiffImpact computes the 1-turn blast radius of git diff changes:
// modified files + their 1-hop importers + related test files.
func runDiffImpact(baseRef, absRoot string, maxTokens int, asJSON bool) int {
	if baseRef == "" || baseRef == "auto" {
		baseRef = "HEAD"
	}
	cmd := exec.Command("git", "diff", "--name-only", baseRef)
	cmd.Dir = absRoot
	out, err := cmd.Output()
	if err != nil {
		// Fall back to unstaged/staged status if baseRef doesn't exist
		cmd2 := exec.Command("git", "status", "--porcelain")
		cmd2.Dir = absRoot
		out, _ = cmd2.Output()
	}

	changedSet := make(map[string]bool)
	for _, ln := range strings.Split(string(out), "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		if len(ln) > 3 && (ln[2] == ' ' || ln[1] == ' ') {
			fields := strings.Fields(ln)
			if len(fields) >= 2 {
				ln = fields[len(fields)-1]
			}
		}
		changedSet[filepath.ToSlash(strings.TrimPrefix(ln, "./"))] = true
	}

	nodes := loadRepoParallel(absRoot, false)
	csr := buildCSRGraph(nodes)
	importers := make([][]int, len(nodes))
	for u := 0; u < csr.N; u++ {
		for e := csr.Offsets[u]; e < csr.Offsets[u+1]; e++ {
			v := csr.Targets[e]
			if v >= 0 && v < len(nodes) && u != v {
				importers[v] = append(importers[v], u)
			}
		}
	}

	type impactEntry struct {
		File      string       `json:"file"`
		Symbols   []SymbolSpan `json:"symbols,omitempty"`
		Importers []string     `json:"importers,omitempty"`
		Tests     []string     `json:"tests,omitempty"`
	}

	var entries []impactEntry
	for i, n := range nodes {
		if !changedSet[n.RelPath] {
			continue
		}
		var imps, tests []string
		for _, u := range importers[i] {
			if nodes[u].IsTest {
				tests = append(tests, nodes[u].RelPath)
			} else {
				imps = append(imps, nodes[u].RelPath)
			}
		}
		sort.Strings(imps)
		sort.Strings(tests)
		entries = append(entries, impactEntry{
			File:      n.RelPath,
			Symbols:   n.Symbols,
			Importers: imps,
			Tests:     tests,
		})
	}

	if asJSON {
		_ = output.WriteJSON(os.Stdout, map[string]any{ // best-effort: stdout/temp I/O
			"base":          baseRef,
			"changed_files": len(entries),
			"entries":       entries,
		})
		return 0
	}

	fmt.Printf("# diff_impact: base=%s (%d changed source files)\n", baseRef, len(entries))
	for _, e := range entries {
		fmt.Printf("\n%s (%d symbols)\n", e.File, len(e.Symbols))
		if len(e.Importers) > 0 {
			fmt.Printf("  importers: %s\n", strings.Join(e.Importers, ", "))
		}
		if len(e.Tests) > 0 {
			fmt.Printf("  tests: %s\n", strings.Join(e.Tests, ", "))
		}
	}
	return 0
}
