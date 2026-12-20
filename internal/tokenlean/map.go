package tokenlean

import (
	"bytes"
	"fmt"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/Honkware/lilskil/internal/output"
)

type langKind uint8

const (
	langUnknown langKind = iota
	langGo
	langRust
	langPython
	langTS
	langJS
	langC
	langCPP
)

var skipDirs = map[string]bool{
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
	".nuxt":         true,
	".cache":        true,
	"coverage":      true,
	".mypy_cache":   true,
	".pytest_cache": true,
	".tox":          true,
	".eggs":         true,
	".idea":         true,
	".vscode":       true,
}

var controlKeywords = map[string]bool{
	"if": true, "else": true, "for": true, "while": true, "switch": true,
	"case": true, "return": true, "match": true, "loop": true, "break": true,
	"continue": true, "catch": true, "try": true, "finally": true, "throw": true,
	"new": true, "delete": true, "sizeof": true, "typeof": true, "import": true,
	"export": true, "from": true, "as": true, "in": true, "of": true, "is": true,
	"and": true, "or": true, "not": true, "with": true, "yield": true, "await": true,
	"async": true, "defer": true, "go": true, "select": true, "range": true,
	"true": true, "false": true, "null": true, "nil": true, "None": true,
	"self": true, "this": true, "super": true, "pub": true, "const": true,
	"let": true, "var": true, "mut": true, "static": true, "extern": true,
	"struct": true, "enum": true, "trait": true, "impl": true, "type": true,
	"interface": true, "class": true, "def": true, "fn": true, "func": true,
	"function": true, "package": true, "module": true, "namespace": true,
	"use": true, "mod": true, "where": true, "do": true, "elif": true,
	"except": true, "raise": true, "pass": true, "lambda": true,
}

// SymbolSpan describes a top-level or member symbol extracted from a source file.
type SymbolSpan struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	Signature string `json:"signature"`
	Exported  bool   `json:"exported"`
}

// FileNode holds parsed metadata for a single repository source file.
type FileNode struct {
	Index       int
	RelPath     string
	AbsPath     string
	Lang        langKind
	Lines       int
	Bytes       int
	IsDirty     bool
	IsTest      bool
	Symbols     []SymbolSpan
	Imports     []string
	IdentCounts map[string]int
	PathTokens  []string
	SymTokens   []string
}

// CSRGraph is a flat integer-indexed Compressed Sparse Row directed weighted graph.
type CSRGraph struct {
	N       int
	Offsets []int
	Targets []int
	Weights []float64
}

func detectLang(path string) langKind {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".go":
		return langGo
	case ".rs":
		return langRust
	case ".py", ".pyi":
		return langPython
	case ".ts", ".tsx", ".mts", ".cts":
		return langTS
	case ".js", ".jsx", ".mjs", ".cjs":
		return langJS
	case ".c", ".h":
		return langC
	case ".cc", ".cpp", ".cxx", ".hpp", ".hh", ".hxx":
		return langCPP
	default:
		return langUnknown
	}
}

func isTestRel(rel string) bool {
	low := strings.ToLower(filepath.ToSlash(rel))
	base := filepath.Base(low)
	if strings.Contains(low, "/test/") || strings.Contains(low, "/tests/") ||
		strings.Contains(low, "/__tests__/") || strings.HasPrefix(low, "tests/") ||
		strings.HasPrefix(low, "test/") {
		return true
	}
	if strings.HasSuffix(base, "_test.go") || strings.HasSuffix(base, "_test.rs") ||
		strings.HasPrefix(base, "test_") || strings.HasSuffix(base, "_test.py") ||
		strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") {
		return true
	}
	return false
}

func isIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func isIdentCont(b byte) bool {
	return isIdentStart(b) || (b >= '0' && b <= '9')
}

// splitIdentifier splits camelCase, PascalCase, snake_case, and kebab-case into lowercase terms.
func splitIdentifier(ident string) []string {
	var out []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() >= 2 {
			out = append(out, strings.ToLower(cur.String()))
		}
		cur.Reset()
	}
	for i := 0; i < len(ident); i++ {
		c := ident[i]
		if !isIdentCont(c) || c == '_' {
			flush()
			continue
		}
		if c >= 'A' && c <= 'Z' && cur.Len() > 0 {
			prev := ident[i-1]
			nextLower := i+1 < len(ident) && ident[i+1] >= 'a' && ident[i+1] <= 'z'
			if (prev >= 'a' && prev <= 'z') || (prev >= '0' && prev <= '9') || nextLower {
				flush()
			}
		}
		cur.WriteByte(c)
	}
	flush()
	return out
}

// maskSourceBytes replaces comments and string literals with spaces while preserving newlines
// so line numbers and structural brace/indent scanning remain exact.
func maskSourceBytes(src []byte, lang langKind) []byte {
	out := make([]byte, len(src))
	n := len(src)
	i := 0
	isHash := lang == langPython
	for i < n {
		c := src[i]
		if isHash {
			if c == '#' {
				for i < n && src[i] != '\n' {
					out[i] = ' '
					i++
				}
				continue
			}
			// Python triple quotes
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
			// Line comment //
			if c == '/' && i+1 < n && src[i+1] == '/' {
				for i < n && src[i] != '\n' {
					out[i] = ' '
					i++
				}
				continue
			}
			// Block comment /* ... */
			if c == '/' && i+1 < n && src[i+1] == '*' {
				out[i], out[i+1] = ' ', ' '
				i += 2
				depth := 1
				for i < n && depth > 0 {
					if lang == langRust && src[i] == '/' && i+1 < n && src[i+1] == '*' {
						out[i], out[i+1] = ' ', ' '
						i += 2
						depth++
						continue
					}
					if src[i] == '*' && i+1 < n && src[i+1] == '/' {
						out[i], out[i+1] = ' ', ' '
						i += 2
						depth--
						continue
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
			// Raw strings: Go/JS/TS backtick
			if c == '`' && (lang == langGo || lang == langTS || lang == langJS) {
				out[i] = ' '
				i++
				for i < n {
					if src[i] == '\\' && lang != langGo && i+1 < n {
						out[i] = ' '
						if src[i+1] == '\n' {
							out[i+1] = '\n'
						} else {
							out[i+1] = ' '
						}
						i += 2
						continue
					}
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
			// Rust char literal vs lifetime ('a)
			if c == '\'' && lang == langRust {
				if i+2 < n && src[i+1] != '\\' && src[i+2] == '\'' {
					out[i], out[i+1], out[i+2] = ' ', ' ', ' '
					i += 3
					continue
				}
				if i+3 < n && src[i+1] == '\\' && src[i+3] == '\'' {
					out[i], out[i+1], out[i+2], out[i+3] = ' ', ' ', ' ', ' '
					i += 4
					continue
				}
				out[i] = c
				i++
				continue
			}
		}

		// Standard quoted string
		if c == '"' || (c == '\'' && lang != langRust) {
			q := c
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
				if src[i] == q {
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

func findBraceSpanEnd(maskedLines []string, startIdx int) int {
	depth := 0
	seenOpen := false
	limit := len(maskedLines)
	for i := startIdx; i < limit; i++ {
		line := maskedLines[i]
		for j := 0; j < len(line); j++ {
			switch line[j] {
			case '{':
				depth++
				seenOpen = true
			case '}':
				if depth > 0 {
					depth--
				}
				if seenOpen && depth == 0 {
					return i + 1
				}
			}
		}
		if !seenOpen && i > startIdx+6 {
			return startIdx + 1
		}
		if !seenOpen && strings.ContainsRune(line, ';') {
			return i + 1
		}
	}
	return startIdx + 1
}

func leadingSpaces(line string) int {
	n := 0
	for i := 0; i < len(line); i++ {
		if line[i] == ' ' {
			n++
		} else if line[i] == '\t' {
			n += 4
		} else {
			break
		}
	}
	return n
}

func findIndentSpanEnd(rawLines, maskedLines []string, startIdx, baseIndent int) int {
	lastBody := startIdx
	for i := startIdx + 1; i < len(rawLines); i++ {
		trimmed := strings.TrimSpace(maskedLines[i])
		if trimmed == "" {
			continue
		}
		ind := leadingSpaces(rawLines[i])
		if ind <= baseIndent {
			break
		}
		lastBody = i
	}
	return lastBody + 1
}

func attachLeadingAttrs(rawLines []string, declIdx int) int {
	start := declIdx
	for start > 0 {
		prev := strings.TrimSpace(rawLines[start-1])
		if strings.HasPrefix(prev, "#[") || strings.HasPrefix(prev, "@") ||
			strings.HasPrefix(prev, "///") || strings.HasPrefix(prev, "// ") ||
			strings.HasPrefix(prev, "//") && start == declIdx {
			start--
		} else {
			break
		}
	}
	return start + 1
}

func compactSignature(rawLines []string, startIdx int) string {
	var parts []string
	for i := startIdx; i < len(rawLines) && i < startIdx+4; i++ {
		t := strings.TrimSpace(rawLines[i])
		if t == "" {
			break
		}
		if idx := strings.IndexByte(t, '{'); idx >= 0 {
			head := strings.TrimSpace(t[:idx])
			if head != "" {
				parts = append(parts, head)
			}
			break
		}
		parts = append(parts, t)
		if strings.HasSuffix(t, ":") || strings.HasSuffix(t, ";") {
			break
		}
	}
	sig := strings.Join(parts, " ")
	if len(sig) > 120 {
		sig = sig[:117] + "..."
	}
	return sig
}

func extractIdentFrom(s string) string {
	i := 0
	for i < len(s) && !isIdentStart(s[i]) {
		i++
	}
	if i >= len(s) {
		return ""
	}
	j := i + 1
	for j < len(s) && isIdentCont(s[j]) {
		j++
	}
	return s[i:j]
}

func extractSymbolsAndImports(raw, masked []byte, lang langKind) ([]SymbolSpan, []string) {
	rawLines := strings.Split(string(raw), "\n")
	maskedLines := strings.Split(string(masked), "\n")
	var syms []SymbolSpan
	var imports []string

	switch lang {
	case langGo:
		inImportBlock := false
		for i, ml := range maskedLines {
			t := strings.TrimSpace(ml)
			rt := strings.TrimSpace(rawLines[i])
			if strings.HasPrefix(rt, "import (") {
				inImportBlock = true
				continue
			}
			if inImportBlock {
				if strings.HasPrefix(rt, ")") {
					inImportBlock = false
					continue
				}
				if q := extractQuoted(rt); q != "" {
					imports = append(imports, q)
				}
				continue
			}
			if strings.HasPrefix(rt, "import ") {
				if q := extractQuoted(rt); q != "" {
					imports = append(imports, q)
				}
				continue
			}
			if strings.HasPrefix(t, "func ") {
				rest := strings.TrimSpace(t[5:])
				if strings.HasPrefix(rest, "(") {
					if closeIdx := strings.IndexByte(rest, ')'); closeIdx >= 0 {
						rest = strings.TrimSpace(rest[closeIdx+1:])
					}
				}
				name := extractIdentFrom(rest)
				if name != "" {
					syms = append(syms, SymbolSpan{
						Name:      name,
						Kind:      "func",
						StartLine: i + 1,
						EndLine:   findBraceSpanEnd(maskedLines, i),
						Signature: compactSignature(rawLines, i),
						Exported:  name[0] >= 'A' && name[0] <= 'Z',
					})
				}
			} else if strings.HasPrefix(t, "type ") {
				rest := strings.TrimSpace(t[5:])
				name := extractIdentFrom(rest)
				if name != "" {
					kind := "type"
					if strings.Contains(rest, "struct") {
						kind = "struct"
					} else if strings.Contains(rest, "interface") {
						kind = "interface"
					}
					endL := i + 1
					if strings.ContainsRune(t, '{') {
						endL = findBraceSpanEnd(maskedLines, i)
					}
					syms = append(syms, SymbolSpan{
						Name:      name,
						Kind:      kind,
						StartLine: i + 1,
						EndLine:   endL,
						Signature: compactSignature(rawLines, i),
						Exported:  name[0] >= 'A' && name[0] <= 'Z',
					})
				}
			}
		}

	case langRust:
		for i, ml := range maskedLines {
			t := strings.TrimSpace(ml)
			rt := strings.TrimSpace(rawLines[i])
			if strings.HasPrefix(rt, "use ") || strings.HasPrefix(rt, "pub use ") {
				imp := strings.TrimPrefix(strings.TrimPrefix(rt, "pub "), "use ")
				imp = strings.TrimSuffix(strings.TrimSpace(imp), ";")
				if imp != "" {
					imports = append(imports, imp)
				}
			}
			if strings.HasPrefix(rt, "mod ") || strings.HasPrefix(rt, "pub mod ") {
				rest := strings.TrimPrefix(strings.TrimPrefix(rt, "pub "), "mod ")
				if name := extractIdentFrom(rest); name != "" {
					imports = append(imports, name)
				}
			}
			exported := strings.HasPrefix(t, "pub ") || strings.HasPrefix(t, "pub(")
			clean := stripRustVisibility(t)
			for _, kw := range []struct {
				prefix string
				kind   string
			}{
				{"async fn ", "fn"},
				{"unsafe fn ", "fn"},
				{"const fn ", "fn"},
				{"fn ", "fn"},
				{"struct ", "struct"},
				{"enum ", "enum"},
				{"trait ", "trait"},
				{"type ", "type"},
			} {
				if strings.HasPrefix(clean, kw.prefix) {
					name := extractIdentFrom(clean[len(kw.prefix):])
					if name != "" {
						endL := i + 1
						if kw.kind != "type" {
							endL = findBraceSpanEnd(maskedLines, i)
						}
						syms = append(syms, SymbolSpan{
							Name:      name,
							Kind:      kw.kind,
							StartLine: attachLeadingAttrs(rawLines, i),
							EndLine:   endL,
							Signature: compactSignature(rawLines, i),
							Exported:  exported,
						})
					}
					break
				}
			}
		}

	case langPython:
		for i, ml := range maskedLines {
			t := strings.TrimSpace(ml)
			rt := strings.TrimSpace(rawLines[i])
			if strings.HasPrefix(rt, "import ") {
				for _, part := range strings.Split(rt[7:], ",") {
					mod := strings.Fields(strings.TrimSpace(part))
					if len(mod) > 0 {
						imports = append(imports, mod[0])
					}
				}
			} else if strings.HasPrefix(rt, "from ") {
				fields := strings.Fields(rt)
				if len(fields) >= 2 {
					imports = append(imports, fields[1])
				}
			}
			ind := leadingSpaces(rawLines[i])
			if strings.HasPrefix(t, "def ") || strings.HasPrefix(t, "async def ") {
				rest := strings.TrimPrefix(strings.TrimPrefix(t, "async "), "def ")
				name := extractIdentFrom(rest)
				if name != "" {
					syms = append(syms, SymbolSpan{
						Name:      name,
						Kind:      "def",
						StartLine: attachLeadingAttrs(rawLines, i),
						EndLine:   findIndentSpanEnd(rawLines, maskedLines, i, ind),
						Signature: compactSignature(rawLines, i),
						Exported:  !strings.HasPrefix(name, "_"),
					})
				}
			} else if strings.HasPrefix(t, "class ") {
				name := extractIdentFrom(t[6:])
				if name != "" {
					syms = append(syms, SymbolSpan{
						Name:      name,
						Kind:      "class",
						StartLine: attachLeadingAttrs(rawLines, i),
						EndLine:   findIndentSpanEnd(rawLines, maskedLines, i, ind),
						Signature: compactSignature(rawLines, i),
						Exported:  !strings.HasPrefix(name, "_"),
					})
				}
			}
		}

	case langTS, langJS:
		for i, ml := range maskedLines {
			t := strings.TrimSpace(ml)
			rt := strings.TrimSpace(rawLines[i])
			if strings.HasPrefix(rt, "import ") || strings.Contains(rt, "require(") {
				if q := extractQuoted(rt); q != "" {
					imports = append(imports, q)
				}
			}
			exported := strings.HasPrefix(t, "export ")
			clean := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(t, "export "), "default "))
			clean = strings.TrimSpace(strings.TrimPrefix(clean, "declare "))
			clean = strings.TrimSpace(strings.TrimPrefix(clean, "async "))
			matched := false
			for _, kw := range []struct {
				prefix string
				kind   string
			}{
				{"function ", "function"},
				{"class ", "class"},
				{"interface ", "interface"},
				{"type ", "type"},
				{"enum ", "enum"},
			} {
				if strings.HasPrefix(clean, kw.prefix) {
					name := extractIdentFrom(clean[len(kw.prefix):])
					if name != "" {
						endL := i + 1
						if kw.kind != "type" || strings.ContainsRune(t, '{') {
							endL = findBraceSpanEnd(maskedLines, i)
						}
						syms = append(syms, SymbolSpan{
							Name:      name,
							Kind:      kw.kind,
							StartLine: i + 1,
							EndLine:   endL,
							Signature: compactSignature(rawLines, i),
							Exported:  exported,
						})
					}
					matched = true
					break
				}
			}
			if !matched && (strings.HasPrefix(clean, "const ") || strings.HasPrefix(clean, "let ")) && strings.Contains(t, "=>") {
				rest := strings.TrimSpace(clean[strings.IndexByte(clean, ' ')+1:])
				name := extractIdentFrom(rest)
				if name != "" {
					syms = append(syms, SymbolSpan{
						Name:      name,
						Kind:      "const",
						StartLine: i + 1,
						EndLine:   findBraceSpanEnd(maskedLines, i),
						Signature: compactSignature(rawLines, i),
						Exported:  exported,
					})
				}
			}
		}

	case langC, langCPP:
		for i, ml := range maskedLines {
			t := strings.TrimSpace(ml)
			rt := strings.TrimSpace(rawLines[i])
			if strings.HasPrefix(rt, "#include ") {
				if q := extractQuoted(rt); q != "" {
					imports = append(imports, q)
				}
				continue
			}
			if strings.HasPrefix(t, "class ") || strings.HasPrefix(t, "struct ") || strings.HasPrefix(t, "enum ") {
				kw := t[:strings.IndexByte(t, ' ')]
				rest := strings.TrimSpace(t[len(kw):])
				rest = strings.TrimPrefix(rest, "class ")
				name := extractIdentFrom(rest)
				if name != "" && !strings.HasSuffix(t, ";") {
					syms = append(syms, SymbolSpan{
						Name:      name,
						Kind:      kw,
						StartLine: i + 1,
						EndLine:   findBraceSpanEnd(maskedLines, i),
						Signature: compactSignature(rawLines, i),
						Exported:  true,
					})
				}
				continue
			}
			// Top-level C/C++ function definition (indent == 0, has '(' and '{' on this or next line)
			if leadingSpaces(rawLines[i]) == 0 && strings.ContainsRune(t, '(') && !strings.HasPrefix(t, "#") {
				parenIdx := strings.IndexByte(t, '(')
				prefix := strings.TrimSpace(t[:parenIdx])
				fields := strings.Fields(prefix)
				if len(fields) >= 2 {
					cand := strings.TrimLeft(fields[len(fields)-1], "*&")
					if idx := strings.LastIndex(cand, "::"); idx >= 0 {
						cand = cand[idx+2:]
					}
					if cand != "" && isIdentStart(cand[0]) && !controlKeywords[cand] {
						hasBrace := strings.ContainsRune(t, '{') || (i+1 < len(maskedLines) && strings.HasPrefix(strings.TrimSpace(maskedLines[i+1]), "{"))
						if hasBrace && !strings.HasSuffix(t, ";") {
							syms = append(syms, SymbolSpan{
								Name:      cand,
								Kind:      "func",
								StartLine: i + 1,
								EndLine:   findBraceSpanEnd(maskedLines, i),
								Signature: compactSignature(rawLines, i),
								Exported:  !strings.HasPrefix(t, "static "),
							})
						}
					}
				}
			}
		}
	}

	return syms, imports
}

func stripRustVisibility(t string) string {
	if strings.HasPrefix(t, "pub(") {
		if idx := strings.IndexByte(t, ')'); idx >= 0 {
			return strings.TrimSpace(t[idx+1:])
		}
	}
	return strings.TrimSpace(strings.TrimPrefix(t, "pub "))
}

func extractQuoted(s string) string {
	for _, q := range []byte{'"', '\''} {
		a := strings.IndexByte(s, q)
		if a >= 0 {
			b := strings.IndexByte(s[a+1:], q)
			if b > 0 {
				return s[a+1 : a+1+b]
			}
		}
	}
	return ""
}

func collectIdentifiers(masked []byte) map[string]int {
	counts := make(map[string]int, 64)
	n := len(masked)
	i := 0
	for i < n {
		if isIdentStart(masked[i]) {
			start := i
			i++
			for i < n && isIdentCont(masked[i]) {
				i++
			}
			if i-start >= 3 && i-start <= 64 {
				tok := string(masked[start:i])
				if !controlKeywords[tok] {
					counts[tok]++
				}
			}
		} else {
			i++
		}
	}
	return counts
}

func detectDirtyFiles(root string) map[string]bool {
	dirty := make(map[string]bool)
	cmd := exec.Command("git", "status", "--porcelain")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return dirty
	}
	for _, line := range strings.Split(string(out), "\n") {
		if len(line) < 4 {
			continue
		}
		p := strings.TrimSpace(line[3:])
		if idx := strings.Index(p, " -> "); idx >= 0 {
			p = strings.TrimSpace(p[idx+4:])
		}
		p = strings.Trim(p, `"`)
		if p != "" {
			dirty[filepath.ToSlash(p)] = true
		}
	}
	return dirty
}

type discoveredFile struct {
	rel  string
	abs  string
	lang langKind
}

func discoverSourceFiles(root string) []discoveredFile {
	var files []discoveredFile
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error { // best-effort: non-fatal walk/scan
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (skipDirs[name] || strings.HasPrefix(name, ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		lang := detectLang(name)
		if lang == langUnknown {
			return nil
		}
		if info, err := d.Info(); err == nil && info.Size() > 2*1024*1024 {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		files = append(files, discoveredFile{
			rel:  filepath.ToSlash(rel),
			abs:  path,
			lang: lang,
		})
		return nil
	})
	sort.Slice(files, func(i, j int) bool { return files[i].rel < files[j].rel })
	return files
}

func loadRepoParallel(root string, dirtyBoost bool) []FileNode {
	discovered := discoverSourceFiles(root)
	if len(discovered) == 0 {
		return nil
	}
	var dirty map[string]bool
	if dirtyBoost {
		dirty = detectDirtyFiles(root)
	}

	nodes := make([]FileNode, len(discovered))
	valid := make([]bool, len(discovered))

	workers := runtime.NumCPU()
	if workers > len(discovered) {
		workers = len(discovered)
	}
	if workers < 1 {
		workers = 1
	}

	jobs := make(chan int, len(discovered))
	for i := range discovered {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for idx := range jobs {
				df := discovered[idx]
				raw, err := output.ReadFilePooled(df.abs)
				if err != nil {
					continue
				}
				// Skip binary files containing NUL in first 512 bytes.
				probe := len(raw)
				if probe > 512 {
					probe = 512
				}
				if bytes.IndexByte(raw[:probe], 0) >= 0 {
					continue
				}
				masked := maskSourceBytes(raw, df.lang)
				syms, imps := extractSymbolsAndImports(raw, masked, df.lang)
				idents := collectIdentifiers(masked)

				var symToks []string
				for _, s := range syms {
					symToks = append(symToks, splitIdentifier(s.Name)...)
				}
				pathToks := splitIdentifier(strings.ReplaceAll(df.rel, "/", " "))

				nodes[idx] = FileNode{
					RelPath:     df.rel,
					AbsPath:     df.abs,
					Lang:        df.lang,
					Lines:       bytes.Count(raw, []byte{'\n'}) + 1,
					Bytes:       len(raw),
					IsDirty:     dirty[df.rel],
					IsTest:      isTestRel(df.rel),
					Symbols:     syms,
					Imports:     imps,
					IdentCounts: idents,
					PathTokens:  pathToks,
					SymTokens:   symToks,
				}
				valid[idx] = true
			}
		}()
	}
	wg.Wait()

	out := make([]FileNode, 0, len(discovered))
	for i := range nodes {
		if valid[i] {
			nodes[i].Index = len(out)
			out = append(out, nodes[i])
		}
	}
	return out
}

// buildCSRGraph builds a flat integer-indexed CSR dependency graph across files
// based on import paths and cross-file symbol references.
func buildCSRGraph(nodes []FileNode) CSRGraph {
	n := len(nodes)
	if n == 0 {
		return CSRGraph{}
	}

	// Map symbol name -> defining file indices (skip ubiquitous symbols > 8 defs).
	symDefs := make(map[string][]int, n*4)
	stemToFiles := make(map[string][]int, n)
	for i := range nodes {
		stem := strings.TrimSuffix(filepath.Base(nodes[i].RelPath), filepath.Ext(nodes[i].RelPath))
		stemToFiles[stem] = append(stemToFiles[stem], i)
		for _, s := range nodes[i].Symbols {
			if len(s.Name) >= 3 {
				symDefs[s.Name] = append(symDefs[s.Name], i)
			}
		}
	}

	type edge struct {
		to int
		w  float64
	}
	adj := make([][]edge, n)

	for i := range nodes {
		weights := make(map[int]float64)
		// Import edges
		for _, imp := range nodes[i].Imports {
			base := filepath.Base(strings.TrimRight(imp, "/"))
			base = strings.TrimSuffix(base, filepath.Ext(base))
			if idx := strings.LastIndex(base, "::"); idx >= 0 {
				base = base[idx+2:]
			}
			if idx := strings.LastIndex(base, "."); idx >= 0 {
				base = base[idx+1:]
			}
			for _, target := range stemToFiles[base] {
				if target != i {
					weights[target] += 3.0
				}
			}
		}
		// Symbol reference edges
		for ident, cnt := range nodes[i].IdentCounts {
			defs := symDefs[ident]
			if len(defs) == 0 || len(defs) > 8 {
				continue
			}
			w := math.Log1p(float64(cnt)) / float64(len(defs))
			for _, target := range defs {
				if target != i {
					weights[target] += w
				}
			}
		}
		if len(weights) > 0 {
			edges := make([]edge, 0, len(weights))
			for to, w := range weights {
				edges = append(edges, edge{to: to, w: w})
			}
			sort.Slice(edges, func(a, b int) bool { return edges[a].to < edges[b].to })
			adj[i] = edges
		}
	}

	offsets := make([]int, n+1)
	totalEdges := 0
	for i := 0; i < n; i++ {
		offsets[i] = totalEdges
		totalEdges += len(adj[i])
	}
	offsets[n] = totalEdges

	targets := make([]int, totalEdges)
	weights := make([]float64, totalEdges)
	pos := 0
	for i := 0; i < n; i++ {
		for _, e := range adj[i] {
			targets[pos] = e.to
			weights[pos] = e.w
			pos++
		}
	}

	return CSRGraph{
		N:       n,
		Offsets: offsets,
		Targets: targets,
		Weights: weights,
	}
}

// personalizedPageRankCSR computes Personalized PageRank over a flat CSR graph.
func personalizedPageRankCSR(csr CSRGraph, personalization []float64, alpha float64, maxIter int) []float64 {
	n := csr.N
	if n == 0 {
		return nil
	}
	p := make([]float64, n)
	var pSum float64
	for i := 0; i < n; i++ {
		if i < len(personalization) && personalization[i] > 0 {
			p[i] = personalization[i]
			pSum += personalization[i]
		}
	}
	if pSum <= 0 {
		for i := range p {
			p[i] = 1.0 / float64(n)
		}
	} else {
		for i := range p {
			p[i] /= pSum
		}
	}

	outSum := make([]float64, n)
	for i := 0; i < n; i++ {
		var s float64
		for e := csr.Offsets[i]; e < csr.Offsets[i+1]; e++ {
			s += csr.Weights[e]
		}
		outSum[i] = s
	}

	rank := make([]float64, n)
	copy(rank, p)
	next := make([]float64, n)

	for iter := 0; iter < maxIter; iter++ {
		for i := range next {
			next[i] = (1.0 - alpha) * p[i]
		}
		var dangling float64
		for i := 0; i < n; i++ {
			if outSum[i] <= 0 {
				dangling += rank[i]
				continue
			}
			scale := alpha * rank[i] / outSum[i]
			for e := csr.Offsets[i]; e < csr.Offsets[i+1]; e++ {
				next[csr.Targets[e]] += scale * csr.Weights[e]
			}
		}
		if dangling > 0 {
			for i := 0; i < n; i++ {
				next[i] += alpha * dangling * p[i]
			}
		}
		var diff float64
		for i := 0; i < n; i++ {
			diff += math.Abs(next[i] - rank[i])
		}
		rank, next = next, rank
		if diff < 1e-6 {
			break
		}
	}
	return rank
}

// computeBM25F scores repository files across path, symbol, and identifier fields.
func computeBM25F(nodes []FileNode, queryTerms []string) []float64 {
	n := len(nodes)
	scores := make([]float64, n)
	if n == 0 || len(queryTerms) == 0 {
		return scores
	}

	// Field weights: path=3.0, symbol=2.5, identifier=1.0
	const (
		wPath  = 3.0
		wSym   = 2.5
		wIdent = 1.0
		k1     = 1.2
		bField = 0.75
	)

	var avgPath, avgSym, avgIdent float64
	for i := range nodes {
		avgPath += float64(len(nodes[i].PathTokens))
		avgSym += float64(len(nodes[i].SymTokens))
		avgIdent += float64(len(nodes[i].IdentCounts))
	}
	avgPath = math.Max(1, avgPath/float64(n))
	avgSym = math.Max(1, avgSym/float64(n))
	avgIdent = math.Max(1, avgIdent/float64(n))

	// Pre-index lowercased term frequencies per file for the query terms.
	qSet := make(map[string]bool, len(queryTerms))
	for _, qt := range queryTerms {
		qSet[qt] = true
	}

	df := make(map[string]int, len(queryTerms))
	tfPath := make([]map[string]int, n)
	tfSym := make([]map[string]int, n)
	tfIdent := make([]map[string]int, n)

	for i := range nodes {
		seen := make(map[string]bool)
		mp := make(map[string]int)
		for _, tok := range nodes[i].PathTokens {
			if qSet[tok] {
				mp[tok]++
				seen[tok] = true
			}
		}
		ms := make(map[string]int)
		for _, tok := range nodes[i].SymTokens {
			if qSet[tok] {
				ms[tok]++
				seen[tok] = true
			}
		}
		mi := make(map[string]int)
		for ident, cnt := range nodes[i].IdentCounts {
			low := strings.ToLower(ident)
			if qSet[low] {
				mi[low] += cnt
				seen[low] = true
			}
			for _, part := range splitIdentifier(ident) {
				if qSet[part] {
					mi[part] += cnt
					seen[part] = true
				}
			}
		}
		tfPath[i], tfSym[i], tfIdent[i] = mp, ms, mi
		for tok := range seen {
			df[tok]++
		}
	}

	for _, qt := range queryTerms {
		docFreq := df[qt]
		if docFreq == 0 {
			continue
		}
		idf := math.Log(1.0 + (float64(n)-float64(docFreq)+0.5)/(float64(docFreq)+0.5))
		for i := range nodes {
			pNorm := 1.0 - bField + bField*(float64(len(nodes[i].PathTokens))/avgPath)
			sNorm := 1.0 - bField + bField*(float64(len(nodes[i].SymTokens))/avgSym)
			iNorm := 1.0 - bField + bField*(float64(len(nodes[i].IdentCounts))/avgIdent)

			pseudoTF := wPath*float64(tfPath[i][qt])/pNorm +
				wSym*float64(tfSym[i][qt])/sNorm +
				wIdent*float64(tfIdent[i][qt])/iNorm
			if pseudoTF > 0 {
				scores[i] += idf * (pseudoTF / (k1 + pseudoTF))
			}
		}
	}
	return scores
}

func resolveCandidatePath(cand, root string) (string, bool) {
	if filepath.IsAbs(cand) {
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return cand, true
		}
		return "", false
	}
	joined := filepath.Join(root, cand)
	if st, err := os.Stat(joined); err == nil && !st.IsDir() {
		return joined, true
	}
	if st, err := os.Stat(cand); err == nil && !st.IsDir() {
		abs, err := filepath.Abs(cand)
		if err == nil {
			return abs, true
		}
	}
	return "", false
}

func runOutline(target, root string, asJSON bool) int {
	abs, ok := resolveCandidatePath(target, root)
	if !ok {
		fmt.Fprintf(os.Stderr, "error: file not found: %s\n", target)
		return 1
	}
	raw, err := output.ReadFilePooled(abs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: read %s: %v\n", target, err)
		return 1
	}
	lang := detectLang(abs)
	masked := maskSourceBytes(raw, lang)
	syms, _ := extractSymbolsAndImports(raw, masked, lang)
	rel, err := filepath.Rel(root, abs)
	if err != nil {
		rel = target
	}
	rel = filepath.ToSlash(rel)

	if asJSON {
		_ = output.WriteJSON(os.Stdout, map[string]any{ // best-effort: stdout/temp I/O
			"file":    rel,
			"lines":   bytes.Count(raw, []byte{'\n'}) + 1,
			"symbols": syms,
		})
		return 0
	}

	fmt.Printf("# outline: %s (%d lines, %d symbols)\n", rel, bytes.Count(raw, []byte{'\n'})+1, len(syms))
	for _, s := range syms {
		fmt.Printf("  L%d-L%d  %-9s %s\n", s.StartLine, s.EndLine, s.Kind, s.Signature)
	}
	return 0
}

func parseLineRange(sel string) (int, int, bool) {
	s := strings.TrimSpace(sel)
	parts := strings.Split(s, "-")
	if len(parts) != 2 {
		return 0, 0, false
	}
	p0 := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(parts[0]), "L"), "l")
	p1 := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(parts[1]), "L"), "l")
	a, err1 := strconv.Atoi(p0)
	b, err2 := strconv.Atoi(p1)
	if err1 != nil || err2 != nil || a < 1 || b < a {
		return 0, 0, false
	}
	return a, b, true
}

func runSlice(spec, root string, asJSON bool) int {
	colon := strings.LastIndexByte(spec, ':')
	if colon <= 0 || colon == len(spec)-1 {
		fmt.Fprintf(os.Stderr, "error: --slice expects <file>:<symbol_or_Lstart-Lend>, got %q\n", spec)
		return 2
	}
	filePart := spec[:colon]
	selPart := spec[colon+1:]

	abs, ok := resolveCandidatePath(filePart, root)
	if !ok {
		fmt.Fprintf(os.Stderr, "error: file not found: %s\n", filePart)
		return 1
	}
	raw, err := output.ReadFilePooled(abs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: read %s: %v\n", filePart, err)
		return 1
	}
	lines := strings.Split(string(raw), "\n")
	startLine, endLine := 0, 0

	if a, b, ok := parseLineRange(selPart); ok {
		startLine, endLine = a, b
	} else {
		lang := detectLang(abs)
		masked := maskSourceBytes(raw, lang)
		syms, _ := extractSymbolsAndImports(raw, masked, lang)
		for _, s := range syms {
			if s.Name == selPart {
				startLine, endLine = s.StartLine, s.EndLine
				break
			}
		}
		if startLine == 0 {
			for _, s := range syms {
				if strings.EqualFold(s.Name, selPart) {
					startLine, endLine = s.StartLine, s.EndLine
					break
				}
			}
		}
	}

	if startLine < 1 || startLine > len(lines) {
		fmt.Fprintf(os.Stderr, "error: symbol or range %q not found in %s\n", selPart, filePart)
		return 1
	}
	if endLine > len(lines) {
		endLine = len(lines)
	}

	rel, err := filepath.Rel(root, abs)
	if err != nil {
		rel = filePart
	}
	rel = filepath.ToSlash(rel)
	sliced := strings.Join(lines[startLine-1:endLine], "\n")

	if asJSON {
		_ = output.WriteJSON(os.Stdout, map[string]any{ // best-effort: stdout/temp I/O
			"file":       rel,
			"selector":   selPart,
			"start_line": startLine,
			"end_line":   endLine,
			"content":    sliced,
		})
		return 0
	}

	fmt.Printf("# slice: %s:L%d-L%d (%s)\n", rel, startLine, endLine, selPart)
	for i := startLine; i <= endLine; i++ {
		fmt.Printf("%4d | %s\n", i, lines[i-1])
	}
	return 0
}

func runImpact(target, root string, maxTokens int, asJSON bool) int {
	nodes := loadRepoParallel(root, false)
	if len(nodes) == 0 {
		fmt.Fprintf(os.Stderr, "error: no source files discovered under %s\n", root)
		return 1
	}

	normTarget := filepath.ToSlash(strings.TrimPrefix(target, "./"))
	type impactRef struct {
		File   string `json:"file"`
		Reason string `json:"reason"`
		Count  int    `json:"count"`
	}

	var defs []impactRef
	var refs []impactRef

	// Determine if target matches a file path or a symbol name.
	targetIdx := -1
	for i := range nodes {
		if nodes[i].RelPath == normTarget || strings.HasSuffix(nodes[i].RelPath, "/"+normTarget) {
			targetIdx = i
			break
		}
	}

	if targetIdx >= 0 {
		tNode := nodes[targetIdx]
		stem := strings.TrimSuffix(filepath.Base(tNode.RelPath), filepath.Ext(tNode.RelPath))
		exportedSyms := make(map[string]bool)
		for _, s := range tNode.Symbols {
			if s.Exported && len(s.Name) >= 3 {
				exportedSyms[s.Name] = true
			}
		}
		defs = append(defs, impactRef{File: tNode.RelPath, Reason: "target_file", Count: len(tNode.Symbols)})
		for i := range nodes {
			if i == targetIdx {
				continue
			}
			impHit := false
			for _, imp := range nodes[i].Imports {
				if strings.Contains(imp, stem) {
					impHit = true
					break
				}
			}
			symHits := 0
			for sym := range exportedSyms {
				symHits += nodes[i].IdentCounts[sym]
			}
			if impHit || symHits > 0 {
				reason := "symbol_ref"
				if impHit && symHits > 0 {
					reason = "import+symbol_ref"
				} else if impHit {
					reason = "import"
				}
				refs = append(refs, impactRef{File: nodes[i].RelPath, Reason: reason, Count: symHits + 1})
			}
		}
	} else {
		for i := range nodes {
			for _, s := range nodes[i].Symbols {
				if s.Name == target {
					defs = append(defs, impactRef{
						File:   fmt.Sprintf("%s:L%d-L%d", nodes[i].RelPath, s.StartLine, s.EndLine),
						Reason: "definition:" + s.Kind,
						Count:  1,
					})
				}
			}
			if cnt := nodes[i].IdentCounts[target]; cnt > 0 {
				refs = append(refs, impactRef{
					File:   nodes[i].RelPath,
					Reason: "reference",
					Count:  cnt,
				})
			}
		}
	}

	sort.Slice(refs, func(i, j int) bool {
		if refs[i].Count != refs[j].Count {
			return refs[i].Count > refs[j].Count
		}
		return refs[i].File < refs[j].File
	})

	if asJSON {
		_ = output.WriteJSON(os.Stdout, map[string]any{ // best-effort: stdout/temp I/O
			"target":      target,
			"definitions": defs,
			"references":  refs,
		})
		return 0
	}

	fmt.Printf("# impact: %s (%d definitions, %d referencing files)\n", target, len(defs), len(refs))
	usedTokens := 20
	for _, d := range defs {
		line := fmt.Sprintf("  DEF  %s (%s)", d.File, d.Reason)
		fmt.Println(line)
		usedTokens += len(line)/4 + 1
	}
	for _, r := range refs {
		line := fmt.Sprintf("  REF  %s (%s, x%d)", r.File, r.Reason, r.Count)
		cost := len(line)/4 + 1
		if usedTokens+cost > maxTokens {
			fmt.Printf("  ... truncated (%d more refs)\n", len(refs))
			break
		}
		fmt.Println(line)
		usedTokens += cost
	}
	return 0
}

// RunMap executes `lilskil map` (repo mapping, outline, slice, and impact analysis).
func RunMap(args []string) int {
	rootDir := "."
	var focusFiles []string
	query := ""
	maxTokens := 1500
	noDirtyBoost := false
	outlineTarget := ""
	sliceSpec := ""
	impactTarget := ""
	bundleQuery := ""
	multiSlices := ""
	diffImpact := false
	diffBase := "HEAD"
	format := "text"

	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-h" || a == "--help":
			fmt.Println("usage: lilskil map [--root DIR] [--focus FILE]... [--query TEXT] [--bundle QUERY] [--slices FILE:SPEC,...] [--diff-impact [BASE]] [--max-tokens N] [--no-dirty-boost] [--outline FILE] [--slice FILE:SPEC] [--impact TARGET] [--format text|json] [--json]")
			return 0
		case a == "--root" && i+1 < len(args):
			i++
			rootDir = args[i]
		case strings.HasPrefix(a, "--root="):
			rootDir = strings.TrimPrefix(a, "--root=")
		case a == "--focus" && i+1 < len(args):
			i++
			for _, f := range strings.Split(args[i], ",") {
				if f = strings.TrimSpace(f); f != "" {
					focusFiles = append(focusFiles, filepath.ToSlash(strings.TrimPrefix(f, "./")))
				}
			}
		case strings.HasPrefix(a, "--focus="):
			for _, f := range strings.Split(strings.TrimPrefix(a, "--focus="), ",") {
				if f = strings.TrimSpace(f); f != "" {
					focusFiles = append(focusFiles, filepath.ToSlash(strings.TrimPrefix(f, "./")))
				}
			}
		case a == "--query" && i+1 < len(args):
			i++
			query = args[i]
		case strings.HasPrefix(a, "--query="):
			query = strings.TrimPrefix(a, "--query=")
		case a == "--bundle" && i+1 < len(args):
			i++
			bundleQuery = args[i]
		case strings.HasPrefix(a, "--bundle="):
			bundleQuery = strings.TrimPrefix(a, "--bundle=")
		case a == "--slices" && i+1 < len(args):
			i++
			multiSlices = args[i]
		case strings.HasPrefix(a, "--slices="):
			multiSlices = strings.TrimPrefix(a, "--slices=")
		case a == "--diff-impact":
			diffImpact = true
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				diffBase = args[i]
			}
		case strings.HasPrefix(a, "--diff-impact="):
			diffImpact = true
			diffBase = strings.TrimPrefix(a, "--diff-impact=")
		case a == "--max-tokens" && i+1 < len(args):
			i++
			if v, err := strconv.Atoi(args[i]); err == nil && v > 0 {
				maxTokens = v
			}
		case strings.HasPrefix(a, "--max-tokens="):
			if v, err := strconv.Atoi(strings.TrimPrefix(a, "--max-tokens=")); err == nil && v > 0 {
				maxTokens = v
			}
		case a == "--no-dirty-boost":
			noDirtyBoost = true
		case a == "--outline" && i+1 < len(args):
			i++
			outlineTarget = args[i]
		case strings.HasPrefix(a, "--outline="):
			outlineTarget = strings.TrimPrefix(a, "--outline=")
		case a == "--slice" && i+1 < len(args):
			i++
			sliceSpec = args[i]
		case strings.HasPrefix(a, "--slice="):
			sliceSpec = strings.TrimPrefix(a, "--slice=")
		case a == "--impact" && i+1 < len(args):
			i++
			impactTarget = args[i]
		case strings.HasPrefix(a, "--impact="):
			impactTarget = strings.TrimPrefix(a, "--impact=")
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

	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: resolve root %s: %v\n", rootDir, err)
		return 2
	}
	asJSON := format == "json"

	if outlineTarget != "" {
		return runOutline(outlineTarget, absRoot, asJSON)
	}
	if multiSlices != "" {
		return runMultiSlices(multiSlices, absRoot, asJSON)
	}
	if sliceSpec != "" {
		return runSlice(sliceSpec, absRoot, asJSON)
	}
	if diffImpact {
		return runDiffImpact(diffBase, absRoot, maxTokens, asJSON)
	}
	if bundleQuery != "" {
		return runBundle(bundleQuery, absRoot, focusFiles, maxTokens, noDirtyBoost, asJSON)
	}
	if impactTarget != "" {
		return runImpact(impactTarget, absRoot, maxTokens, asJSON)
	}

	nodes := loadRepoParallel(absRoot, !noDirtyBoost)
	if len(nodes) == 0 {
		if asJSON {
			_ = output.WriteJSON(os.Stdout, map[string]any{"root": absRoot, "files": []any{}}) // best-effort: stdout/temp I/O
		} else {
			fmt.Printf("# repo_map: %s (0 source files)\n", absRoot)
		}
		return 0
	}

	csr := buildCSRGraph(nodes)
	qTerms := splitIdentifier(query)
	bm25 := computeBM25F(nodes, qTerms)

	focusSet := make(map[string]bool, len(focusFiles))
	for _, f := range focusFiles {
		focusSet[f] = true
	}

	pers := make([]float64, len(nodes))
	for i := range nodes {
		w := 1.0
		if nodes[i].IsTest {
			w *= 0.35
		}
		if focusSet[nodes[i].RelPath] {
			w += 10.0
		}
		if nodes[i].IsDirty && !noDirtyBoost {
			w += 3.0
		}
		if bm25[i] > 0 {
			w += bm25[i] * 4.0
		}
		pers[i] = w
	}

	ppr := personalizedPageRankCSR(csr, pers, 0.85, 30)

	type rankedFile struct {
		node  FileNode
		score float64
	}
	ranked := make([]rankedFile, len(nodes))
	for i := range nodes {
		s := ppr[i]
		if bm25[i] > 0 {
			s += bm25[i] * 0.25
		}
		if focusSet[nodes[i].RelPath] {
			s += 1.0
		}
		if nodes[i].IsDirty && !noDirtyBoost {
			s *= 1.35
		}
		ranked[i] = rankedFile{node: nodes[i], score: s}
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score > ranked[j].score
		}
		return ranked[i].node.RelPath < ranked[j].node.RelPath
	})

	type mapFileOut struct {
		Path    string       `json:"path"`
		Lines   int          `json:"lines"`
		Score   float64      `json:"score"`
		Dirty   bool         `json:"dirty,omitempty"`
		Symbols []SymbolSpan `json:"symbols,omitempty"`
	}

	var emitted []mapFileOut
	usedTokens := 20
	for _, rf := range ranked {
		headerCost := len(rf.node.RelPath)/4 + 8
		if usedTokens+headerCost > maxTokens && len(emitted) > 0 {
			break
		}
		usedTokens += headerCost
		var keptSyms []SymbolSpan
		for _, s := range rf.node.Symbols {
			symCost := (len(s.Signature)+16)/4 + 2
			if usedTokens+symCost > maxTokens {
				break
			}
			keptSyms = append(keptSyms, s)
			usedTokens += symCost
		}
		emitted = append(emitted, mapFileOut{
			Path:    rf.node.RelPath,
			Lines:   rf.node.Lines,
			Score:   math.Round(rf.score*10000) / 10000,
			Dirty:   rf.node.IsDirty,
			Symbols: keptSyms,
		})
	}

	if asJSON {
		_ = output.WriteJSON(os.Stdout, map[string]any{ // best-effort: stdout/temp I/O
			"root":         absRoot,
			"total_files":  len(nodes),
			"shown_files":  len(emitted),
			"budget_token": maxTokens,
			"files":        emitted,
		})
		return 0
	}

	fmt.Printf("# repo_map: %d/%d files (~%d/%d tok)\n", len(emitted), len(nodes), usedTokens, maxTokens)
	for _, mf := range emitted {
		dirtyTag := ""
		if mf.Dirty {
			dirtyTag = " [dirty]"
		}
		fmt.Printf("%s (%dL)%s\n", mf.Path, mf.Lines, dirtyTag)
		for _, s := range mf.Symbols {
			fmt.Printf("  L%d-%d %s\n", s.StartLine, s.EndLine, s.Signature)
		}
	}
	return 0
}
