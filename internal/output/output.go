package output

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"sync"
)

// Severity represents finding severity across all lilskil auditors.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
	SeverityInfo    Severity = "info"
)

// Finding is the unified diagnostic record emitted by all lilskil tools.
type Finding struct {
	RuleID   string   `json:"rule_id"`
	Severity Severity `json:"severity"`
	File     string   `json:"file,omitempty"`
	Line     int      `json:"line,omitempty"`
	Message  string   `json:"message"`
}

// Envelope is the standard machine-readable JSON response across tools.
type Envelope struct {
	OK       bool           `json:"ok"`
	Tool     string         `json:"tool"`
	Findings []Finding      `json:"findings,omitempty"`
	Errors   []string       `json:"errors,omitempty"`
	Warnings []string       `json:"warnings,omitempty"`
	Metrics  map[string]any `json:"metrics,omitempty"`
}

// BufPool recycles byte buffers for zero-allocation file reads and scans.
var BufPool = sync.Pool{
	New: func() any {
		b := make([]byte, 0, 64*1024)
		return &b
	},
}

// GetBuf borrows a reset byte slice from BufPool.
func GetBuf() *[]byte {
	bp := BufPool.Get().(*[]byte)
	*bp = (*bp)[:0]
	return bp
}

// PutBuf returns a byte slice to BufPool if under 4 MiB.
func PutBuf(bp *[]byte) {
	if cap(*bp) <= 4*1024*1024 {
		BufPool.Put(bp)
	}
}

// WriteJSON writes v as indented JSON to w.
func WriteJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// EmitFindings formats findings as text, json, or sarif and returns exit code.
func EmitFindings(w io.Writer, tool, format string, findings []Finding, strict bool, metrics map[string]any) int {
	errCount := 0
	warnCount := 0
	errStrings := make([]string, 0)
	warnStrings := make([]string, 0)

	for _, f := range findings {
		loc := ""
		if f.File != "" {
			if f.Line > 0 {
				loc = fmt.Sprintf("%s:%d", f.File, f.Line)
			} else {
				loc = f.File
			}
		}
		summary := f.RuleID
		if loc != "" {
			summary += ": " + loc
		}
		if f.Message != "" {
			summary += " (" + f.Message + ")"
		}
		if f.Severity == SeverityError {
			errCount++
			errStrings = append(errStrings, summary)
		} else if f.Severity == SeverityWarning {
			warnCount++
			warnStrings = append(warnStrings, summary)
		}
	}

	ok := errCount == 0 && (!strict || warnCount == 0)

	switch format {
	case "json":
		env := Envelope{
			OK:       ok,
			Tool:     tool,
			Findings: findings,
			Errors:   errStrings,
			Warnings: warnStrings,
			Metrics:  metrics,
		}
		_ = WriteJSON(w, env) // best-effort: stdout/temp I/O
	case "sarif":
		_ = WriteJSON(w, BuildSARIF(tool, findings)) // best-effort: stdout/temp I/O
	default:
		if len(findings) == 0 {
			fmt.Fprintf(w, "OK: zero %s findings\n", tool)
		} else {
			for _, f := range findings {
				prefix := "WARN"
				if f.Severity == SeverityError {
					prefix = "ERR"
				} else if f.Severity == SeverityInfo {
					prefix = "INFO"
				}
				if f.File != "" && f.Line > 0 {
					fmt.Fprintf(w, "[%s] %s %s:%d: %s\n", prefix, f.RuleID, f.File, f.Line, f.Message)
				} else if f.File != "" {
					fmt.Fprintf(w, "[%s] %s %s: %s\n", prefix, f.RuleID, f.File, f.Message)
				} else {
					fmt.Fprintf(w, "[%s] %s: %s\n", prefix, f.RuleID, f.Message)
				}
			}
			fmt.Fprintf(w, "summary: %d errors, %d warnings\n", errCount, warnCount)
		}
	}

	if !ok {
		return 1
	}
	return 0
}

// BuildSARIF constructs a SARIF 2.1.0 log object for CI/IDE ingestion.
func BuildSARIF(tool string, findings []Finding) map[string]any {
	ruleSet := make(map[string]struct{})
	for _, f := range findings {
		ruleSet[f.RuleID] = struct{}{}
	}
	ruleIDs := make([]string, 0, len(ruleSet))
	for id := range ruleSet {
		ruleIDs = append(ruleIDs, id)
	}
	sort.Strings(ruleIDs)

	rules := make([]map[string]any, 0, len(ruleIDs))
	for _, id := range ruleIDs {
		rules = append(rules, map[string]any{
			"id":               id,
			"shortDescription": map[string]any{"text": id},
		})
	}

	results := make([]map[string]any, 0, len(findings))
	for _, f := range findings {
		level := "warning"
		if f.Severity == SeverityError {
			level = "error"
		} else if f.Severity == SeverityInfo {
			level = "note"
		}
		res := map[string]any{
			"ruleId":  f.RuleID,
			"level":   level,
			"message": map[string]any{"text": f.Message},
		}
		if f.File != "" {
			line := f.Line
			if line <= 0 {
				line = 1
			}
			res["locations"] = []map[string]any{
				{
					"physicalLocation": map[string]any{
						"artifactLocation": map[string]any{"uri": f.File},
						"region":           map[string]any{"startLine": line},
					},
				},
			}
		}
		results = append(results, res)
	}

	return map[string]any{
		"$schema": "https://json.schemastore.org/sarif-2.1.0.json",
		"version": "2.1.0",
		"runs": []map[string]any{
			{
				"tool": map[string]any{
					"driver": map[string]any{
						"name":  tool,
						"rules": rules,
					},
				},
				"results": results,
			},
		},
	}
}

// ReadFilePooled reads a file into a pooled buffer and returns a copy or slice.
func ReadFilePooled(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var buf bytes.Buffer
	if st, err := f.Stat(); err == nil && st.Size() > 0 && st.Size() < 32*1024*1024 {
		buf.Grow(int(st.Size()))
	}
	if _, err := buf.ReadFrom(f); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
