package tokenlean

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/Honkware/lilskil/internal/output"
)

// estimateBPETokens provides a fast, zero-dependency BPE token approximation (~4 chars/token
// adjusted for punctuation and code indentation).
func estimateBPETokens(text string) int {
	if len(text) == 0 {
		return 0
	}
	words := 0
	punct := 0
	inWord := false
	for i := 0; i < len(text); i++ {
		c := text[i]
		isAlnum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
		if isAlnum {
			if !inWord {
				words++
				inWord = true
			}
		} else {
			inWord = false
			if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
				punct++
			}
		}
	}
	charEst := (len(text) + 3) / 4
	tokEst := words + punct/2
	if tokEst > charEst {
		return (charEst + tokEst) / 2
	}
	return charEst
}

type fileProfileRow struct {
	Path        string `json:"path"`
	Bytes       int    `json:"bytes"`
	Lines       int    `json:"lines"`
	Tokens      int    `json:"tokens"`
	CarryTokens int    `json:"carry_tokens"`
}

func collectProfileTargets(inputs []string) []string {
	var out []string
	seen := make(map[string]bool)
	add := func(p string) {
		clean := filepath.Clean(p)
		if !seen[clean] {
			seen[clean] = true
			out = append(out, clean)
		}
	}
	for _, inp := range inputs {
		st, err := os.Stat(inp)
		if err != nil {
			continue
		}
		if !st.IsDir() {
			add(inp)
			continue
		}
		_ = filepath.WalkDir(inp, func(path string, d fs.DirEntry, err error) error { // best-effort: non-fatal walk/scan
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if path != inp && (skipDirs[d.Name()] || strings.HasPrefix(d.Name(), ".")) {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Type().IsRegular() {
				add(path)
			}
			return nil
		})
	}
	return out
}

func profileFilesMode(inputs []string, topN, turns int, asJSON bool) int {
	targets := collectProfileTargets(inputs)
	if len(targets) == 0 {
		fmt.Fprintln(os.Stderr, "error: no readable files found")
		return 1
	}

	rows := make([]fileProfileRow, 0, len(targets))
	totalTokens := 0
	for _, p := range targets {
		raw, err := output.ReadFilePooled(p)
		if err != nil {
			continue
		}
		tok := estimateBPETokens(string(raw))
		lines := 1
		for _, b := range raw {
			if b == '\n' {
				lines++
			}
		}
		totalTokens += tok
		rows = append(rows, fileProfileRow{
			Path:        filepath.ToSlash(p),
			Bytes:       len(raw),
			Lines:       lines,
			Tokens:      tok,
			CarryTokens: tok * turns,
		})
	}

	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Tokens != rows[j].Tokens {
			return rows[i].Tokens > rows[j].Tokens
		}
		return rows[i].Path < rows[j].Path
	})

	shown := rows
	if len(shown) > topN {
		shown = shown[:topN]
	}

	if asJSON {
		_ = output.WriteJSON(os.Stdout, map[string]any{ // best-effort: stdout/temp I/O
			"files_count":        len(rows),
			"turns":              turns,
			"total_tokens":       totalTokens,
			"total_carry_tokens": totalTokens * turns,
			"top_files":          shown,
		})
		return 0
	}

	fmt.Printf("# file_profile: %d files | ~%d tok | ~%d carry tok over %d turns\n", len(rows), totalTokens, totalTokens*turns, turns)
	for _, r := range shown {
		fmt.Printf("  ~%7d tok (~%9d carry) | %5dL | %s\n", r.Tokens, r.CarryTokens, r.Lines, r.Path)
	}
	return 0
}

type parsedToolCall struct {
	Name string
	Args map[string]any
}

type usageDelta struct {
	InputTokens    uint64
	CachedTokens   uint64
	CacheWriteToks uint64
	AdditiveSchema bool
}

type stepRecord struct {
	Turn           int
	Tool           string
	Target         string
	Tokens         int
	IsFullRead     bool
	ReadTargets    []string
	IsSleepPoll    bool
	ModelSwitches  int
	IsError        bool
}

var readToolNames = map[string]bool{
	"view_file":     true,
	"read":          true,
	"read_file":     true,
	"open_file":     true,
	"cat":           true,
	"read_notebook": true,
}

var writeToolNames = map[string]bool{
	"write_to_file":              true,
	"replace_file_content":       true,
	"multi_replace_file_content": true,
	"edit_file":                  true,
	"edit":                       true,
	"write":                      true,
	"create_file":                true,
	"str_replace_editor":         true,
	"apply_patch":                true,
	"patch_file":                 true,
	"notebook_edit":              true,
}

var shellToolNames = map[string]bool{
	"run_command":      true,
	"bash":             true,
	"shell":            true,
	"exec":             true,
	"terminal":         true,
	"execute_command":  true,
	"run_terminal_cmd": true,
}

func asUint64(v any) (uint64, bool) {
	switch n := v.(type) {
	case float64:
		if n >= 0 {
			return uint64(n), true
		}
	case json.Number:
		if u, err := strconv.ParseUint(n.String(), 10, 64); err == nil {
			return u, true
		}
		if f, err := strconv.ParseFloat(n.String(), 64); err == nil && f >= 0 {
			return uint64(f), true
		}
	case int64:
		if n >= 0 {
			return uint64(n), true
		}
	case int:
		if n >= 0 {
			return uint64(n), true
		}
	}
	return 0, false
}

func asString(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok
}

func parseArgsValue(v any) map[string]any {
	if v == nil {
		return nil
	}
	if m, ok := v.(map[string]any); ok {
		return m
	}
	if s, ok := v.(string); ok {
		s = strings.TrimSpace(s)
		if strings.HasPrefix(s, "{") {
			var m map[string]any
			if err := json.Unmarshal([]byte(s), &m); err == nil {
				return m
			}
		}
	}
	return nil
}

// walkTranscriptValue recursively extracts token usage, structured tool calls, and error flags
// from a parsed JSON transcript record across Antigravity, Claude Code, Codex, Cursor, and OpenCode.
func walkTranscriptValue(v any, usage *usageDelta, calls *[]parsedToolCall, isErr *bool) {
	switch x := v.(type) {
	case map[string]any:
		// 1. Token usage fields
		if u, ok := asUint64(x["input_tokens"]); ok {
			usage.InputTokens += u
		} else if u, ok := asUint64(x["prompt_tokens"]); ok {
			usage.InputTokens += u
		}
		if u, ok := asUint64(x["cache_read_tokens"]); ok {
			usage.AdditiveSchema = true
			usage.CachedTokens += u
		} else if u, ok := asUint64(x["cache_read_input_tokens"]); ok {
			usage.AdditiveSchema = true
			usage.CachedTokens += u
		} else if u, ok := asUint64(x["cached_tokens"]); ok {
			usage.CachedTokens += u
		} else if u, ok := asUint64(x["prompt_cache_hit_tokens"]); ok {
			usage.CachedTokens += u
		}
		if u, ok := asUint64(x["cache_creation_input_tokens"]); ok {
			usage.AdditiveSchema = true
			usage.CacheWriteToks += u
		}

		// 2. Error indicators
		if b, ok := x["is_error"].(bool); ok && b {
			*isErr = true
		}
		if b, ok := x["isError"].(bool); ok && b {
			*isErr = true
		}
		if ec, ok := x["exit_code"].(float64); ok && ec != 0 {
			*isErr = true
		}
		if ec, ok := x["exitCode"].(float64); ok && ec != 0 {
			*isErr = true
		}
		if s, ok := x["content"].(string); ok {
			if strings.Contains(s, "exited with code ") && !strings.Contains(s, "exited with code 0") {
				*isErr = true
			}
		}
		if s, ok := x["output"].(string); ok {
			if strings.Contains(s, "exited with code ") && !strings.Contains(s, "exited with code 0") {
				*isErr = true
			}
		}

		// 3. Tool call detection (all 5 host schemas)
		// OpenAI/Codex nested function object: {"type":"function","function":{"name":"...","arguments":"{...}"}}
		if fnObj, ok := x["function"].(map[string]any); ok {
			if name, ok := asString(fnObj["name"]); ok && name != "" {
				args := parseArgsValue(fnObj["arguments"])
				if args == nil {
					args = parseArgsValue(fnObj["args"])
				}
				*calls = append(*calls, parsedToolCall{Name: name, Args: args})
			}
		}

		// Direct tool call object: Antigravity, Claude Code (tool_use), Codex (function_call), Cursor, OpenCode
		var directName string
		if s, ok := asString(x["toolName"]); ok && s != "" {
			directName = s
		} else if s, ok := asString(x["tool_name"]); ok && s != "" {
			directName = s
		} else if s, ok := asString(x["tool"]); ok && s != "" {
			directName = s
		} else if s, ok := asString(x["name"]); ok && s != "" {
			typ, _ := asString(x["type"])
			_, hasArgs := x["args"]
			_, hasArguments := x["arguments"]
			_, hasInput := x["input"]
			_, hasParams := x["parameters"]
			if typ == "tool_use" || typ == "function_call" || typ == "tool_call" ||
				typ == "tool-invocation" || typ == "tool" ||
				hasArgs || hasArguments || hasInput || hasParams {
				directName = s
			}
		}

		if directName != "" {
			var args map[string]any
			for _, k := range []string{"input", "args", "arguments", "parameters"} {
				if m := parseArgsValue(x[k]); m != nil {
					args = m
					break
				}
			}
			// OpenCode state wrapper: {"tool":"read","state":{"input":{...}}}
			if args == nil {
				if st, ok := x["state"].(map[string]any); ok {
					for _, k := range []string{"input", "args", "arguments"} {
						if m := parseArgsValue(st[k]); m != nil {
							args = m
							break
						}
					}
				}
			}
			// Flat Antigravity-style record where toolName and its args live on the same map
			if args == nil {
				args = x
			}
			*calls = append(*calls, parsedToolCall{Name: directName, Args: args})
		}

		// Recurse into children (skip raw "function" if we already parsed it above? No, still safe for usage)
		for k, val := range x {
			if k == "function" {
				continue
			}
			walkTranscriptValue(val, usage, calls, isErr)
		}

	case []any:
		for _, elem := range x {
			walkTranscriptValue(elem, usage, calls, isErr)
		}
	}
}

func extractReadPath(args map[string]any) string {
	if args == nil {
		return ""
	}
	// Never read TargetFile (that belongs to write/edit tools).
	for _, k := range []string{"AbsolutePath", "Path", "file_path", "path", "filePath", "filename"} {
		if s, ok := asString(args[k]); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func hasSliceParams(args map[string]any) bool {
	if args == nil {
		return false
	}
	for _, k := range []string{"StartLine", "EndLine", "offset", "limit", "start_line", "end_line", "line_range"} {
		if _, ok := args[k]; ok {
			return true
		}
	}
	return false
}

func extractCommandArg(args map[string]any) string {
	if args == nil {
		return ""
	}
	for _, k := range []string{"CommandLine", "command", "cmd"} {
		if s, ok := asString(args[k]); ok && s != "" {
			return s
		}
	}
	return ""
}

func extractActionArg(args map[string]any) string {
	if args == nil {
		return ""
	}
	for _, k := range []string{"Action", "action"} {
		if s, ok := asString(args[k]); ok && s != "" {
			return strings.ToLower(strings.TrimSpace(s))
		}
	}
	return ""
}

func isSleepCommand(cmd string) bool {
	low := strings.ToLower(strings.TrimSpace(cmd))
	return low == "sleep" || strings.HasPrefix(low, "sleep ") ||
		strings.HasPrefix(low, "sleep\t") || strings.Contains(low, " sleep ") ||
		strings.Contains(low, ";sleep ") || strings.Contains(low, "&& sleep ")
}

type transcriptSummary struct {
	Turns                    int                `json:"turns"`
	UniqueTokens             int                `json:"unique_tokens"`
	QuadraticCarryTokens     int                `json:"quadratic_carry_tokens"`
	RecoverableCarryTokens   int                `json:"recoverable_carry_tokens"`
	DuplicateFileCount       int                `json:"duplicate_file_count"`
	RereadThrashCount        int                `json:"reread_thrash_count"`
	SleepPollCount           int                `json:"sleep_poll_count"`
	ModelSwitches            int                `json:"model_switches"`
	SequentialUnbatchedReads int                `json:"sequential_unbatched_reads"`
	RetryStreaks             int                `json:"retry_streaks"`
	LoggedCacheHitRatio      float64            `json:"logged_cache_hit_ratio"`
	DuplicateReads           []duplicateReadRow `json:"duplicate_reads"`
}

type duplicateReadRow struct {
	Path        string `json:"path"`
	Count       int    `json:"count"`
	RawWasted   int    `json:"raw_wasted"`
	CarryWasted int    `json:"carry_wasted"`
}

func analyzeTranscript(pathStr string, topN int) (transcriptSummary, []stepRecord, uint64, uint64, uint64, bool, []duplicateReadRow, []int, error) {
	f, err := os.Open(pathStr)
	if err != nil {
		return transcriptSummary{}, nil, 0, 0, 0, false, nil, nil, err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)

	var steps []stepRecord
	var turnTokens []int
	var loggedInput uint64
	var loggedCached uint64
	var loggedCacheWrite uint64
	additiveCache := false

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		turnIdx := len(turnTokens) + 1
		estTok := estimateBPETokens(line)
		turnTokens = append(turnTokens, estTok)

		var parsed any
		if err := json.Unmarshal([]byte(line), &parsed); err != nil {
			steps = append(steps, stepRecord{
				Turn:   turnIdx,
				Tool:   "turn",
				Tokens: estTok,
			})
			continue
		}

		var usage usageDelta
		var calls []parsedToolCall
		isErr := false
		walkTranscriptValue(parsed, &usage, &calls, &isErr)

		loggedInput += usage.InputTokens
		loggedCached += usage.CachedTokens
		loggedCacheWrite += usage.CacheWriteToks
		if usage.AdditiveSchema {
			additiveCache = true
		}

		toolLabel := "turn"
		targetDesc := ""
		isFullRead := false
		var readTargets []string
		readSeen := make(map[string]bool)
		isSleep := false
		modelSwitches := 0

		for _, c := range calls {
			lowName := strings.ToLower(c.Name)
			if toolLabel == "turn" {
				toolLabel = c.Name
			}

			if writeToolNames[lowName] {
				// Never count write/edit tool calls or TargetFile as reads.
				if targetDesc == "" {
					if tf, ok := asString(c.Args["TargetFile"]); ok && tf != "" {
						targetDesc = tf
					} else if fp := extractReadPath(c.Args); fp != "" {
						targetDesc = fp
					}
				}
				continue
			}

			if readToolNames[lowName] {
				rp := extractReadPath(c.Args)
				if rp != "" {
					if !readSeen[rp] {
						readSeen[rp] = true
						readTargets = append(readTargets, rp)
					}
					sliced := hasSliceParams(c.Args)
					if !sliced {
						isFullRead = true
					}
					if targetDesc == "" {
						if sliced {
							targetDesc = rp + " [sliced]"
						} else {
							targetDesc = rp
						}
					}
				}
				continue
			}

			if shellToolNames[lowName] {
				cmdStr := extractCommandArg(c.Args)
				if cmdStr != "" {
					if isSleepCommand(cmdStr) {
						isSleep = true
					}
					if targetDesc == "" {
						if len(cmdStr) > 72 {
							targetDesc = cmdStr[:72]
						} else {
							targetDesc = cmdStr
						}
					}
				}
				continue
			}

			if lowName == "manage_task" {
				if extractActionArg(c.Args) == "status" {
					isSleep = true
				}
				continue
			}

			if lowName == "swarm" {
				act := extractActionArg(c.Args)
				if act == "status" {
					isSleep = true
				} else if act == "model" {
					modelSwitches++
				}
				continue
			}

			if lowName == "schedule" {
				isSleep = true
				continue
			}
		}

		steps = append(steps, stepRecord{
			Turn:          turnIdx,
			Tool:          toolLabel,
			Target:        targetDesc,
			Tokens:        estTok,
			IsFullRead:    isFullRead && len(readTargets) == 1,
			ReadTargets:   readTargets,
			IsSleepPoll:   isSleep,
			ModelSwitches: modelSwitches,
			IsError:       isErr,
		})
	}
	if err := scanner.Err(); err != nil {
		return transcriptSummary{}, nil, 0, 0, 0, false, nil, nil, err
	}

	totalTurns := len(turnTokens)
	uniqueTokens := 0
	quadraticCarry := 0
	runningPrefix := 0
	for _, t := range turnTokens {
		uniqueTokens += t
		runningPrefix += t
		quadraticCarry += runningPrefix
	}

	type readOcc struct {
		turn   int
		tokens int
	}
	fullReadMap := make(map[string][]readOcc)
	allReadMap := make(map[string][]readOcc)
	for _, st := range steps {
		if st.IsFullRead && len(st.ReadTargets) == 1 {
			p := st.ReadTargets[0]
			fullReadMap[p] = append(fullReadMap[p], readOcc{turn: st.Turn, tokens: st.Tokens})
		}
		for _, p := range st.ReadTargets {
			allReadMap[p] = append(allReadMap[p], readOcc{turn: st.Turn, tokens: st.Tokens})
		}
	}

	var dupReads []duplicateReadRow
	recoverableCarry := 0
	for p, occs := range fullReadMap {
		if len(occs) >= 2 {
			rawW, carryW := 0, 0
			for _, o := range occs[1:] {
				rawW += o.tokens
				carryW += o.tokens * (totalTurns - o.turn + 1)
			}
			recoverableCarry += carryW
			dupReads = append(dupReads, duplicateReadRow{
				Path:        p,
				Count:       len(occs),
				RawWasted:   rawW,
				CarryWasted: carryW,
			})
		}
	}
	sort.Slice(dupReads, func(i, j int) bool {
		if dupReads[i].CarryWasted != dupReads[j].CarryWasted {
			return dupReads[i].CarryWasted > dupReads[j].CarryWasted
		}
		return dupReads[i].Path < dupReads[j].Path
	})

	var rereadThrash []duplicateReadRow
	for p, occs := range allReadMap {
		if len(occs) >= 4 {
			rawW, carryW := 0, 0
			for _, o := range occs[1:] {
				rawW += o.tokens
				carryW += o.tokens * (totalTurns - o.turn + 1)
			}
			rereadThrash = append(rereadThrash, duplicateReadRow{
				Path:        p,
				Count:       len(occs),
				RawWasted:   rawW,
				CarryWasted: carryW,
			})
		}
	}
	sort.Slice(rereadThrash, func(i, j int) bool {
		if rereadThrash[i].Count != rereadThrash[j].Count {
			return rereadThrash[i].Count > rereadThrash[j].Count
		}
		return rereadThrash[i].CarryWasted > rereadThrash[j].CarryWasted
	})

	var sleepTurns []int
	totalSwitches := 0
	retryStreaks := 0
	prevErr := false
	seqUnbatched := 0
	curReadRun := 0

	for _, st := range steps {
		if st.IsSleepPoll {
			sleepTurns = append(sleepTurns, st.Turn)
		}
		totalSwitches += st.ModelSwitches
		if st.IsError && prevErr {
			retryStreaks++
		}
		prevErr = st.IsError

		if st.IsFullRead {
			curReadRun++
		} else {
			if curReadRun >= 3 {
				seqUnbatched += curReadRun - 1
			}
			curReadRun = 0
		}
		if st.Tokens > 1500 && !st.IsFullRead {
			carry := st.Tokens * (totalTurns - st.Turn + 1)
			recoverableCarry += (carry * 7) / 10
		}
	}
	if curReadRun >= 3 {
		seqUnbatched += curReadRun - 1
	}

	var totalPrompt uint64
	if additiveCache || loggedCached > loggedInput {
		totalPrompt = loggedInput + loggedCached + loggedCacheWrite
	} else {
		totalPrompt = loggedInput
	}
	cacheRatio := 0.0
	if totalPrompt > 0 {
		cacheRatio = math.Round((float64(loggedCached)/float64(totalPrompt))*10000) / 10000
	}

	topDups := dupReads
	if len(topDups) > topN {
		topDups = topDups[:topN]
	}
	if topDups == nil {
		topDups = []duplicateReadRow{}
	}

	summary := transcriptSummary{
		Turns:                    totalTurns,
		UniqueTokens:             uniqueTokens,
		QuadraticCarryTokens:     quadraticCarry,
		RecoverableCarryTokens:   recoverableCarry,
		DuplicateFileCount:       len(dupReads),
		RereadThrashCount:        len(rereadThrash),
		SleepPollCount:           len(sleepTurns),
		ModelSwitches:            totalSwitches,
		SequentialUnbatchedReads: seqUnbatched,
		RetryStreaks:             retryStreaks,
		LoggedCacheHitRatio:      cacheRatio,
		DuplicateReads:           topDups,
	}
	return summary, steps, loggedInput, loggedCached, totalPrompt, additiveCache, rereadThrash, sleepTurns, nil
}

func profileTranscriptMode(pathStr string, topN int, asJSON bool) int {
	summary, steps, loggedInput, loggedCached, totalPrompt, additiveCache, rereadThrash, sleepTurns, err := analyzeTranscript(pathStr, topN)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: open transcript %q: %v\n", pathStr, err)
		return 1
	}
	if summary.Turns == 0 {
		if asJSON {
			_ = output.WriteJSON(os.Stdout, summary) // best-effort: stdout/temp I/O
		} else {
			fmt.Printf("# transcript_profile: %s is empty\n", pathStr)
		}
		return 0
	}
	if asJSON {
		_ = output.WriteJSON(os.Stdout, summary) // best-effort: stdout/temp I/O
		return 0
	}

	fmt.Printf("# transcript_profile: %s (%d records | ~%d unique tok | ~%d cumulative carry tok)\n",
		pathStr, summary.Turns, summary.UniqueTokens, summary.QuadraticCarryTokens)
	if totalPrompt > 0 {
		pct := (loggedCached * 100) / totalPrompt
		if additiveCache {
			fmt.Printf("  logged_usage: uncached_in=%d tok, cached=%d tok (%d%% prefix hit)\n", loggedInput, loggedCached, pct)
		} else {
			fmt.Printf("  logged_usage: input=%d tok, cached=%d tok (%d%% prefix hit)\n", loggedInput, loggedCached, pct)
		}
	}
	switchNote := ""
	if summary.ModelSwitches > 0 {
		switchNote = fmt.Sprintf(" | %d model switches", summary.ModelSwitches)
	}
	fmt.Printf("  diagnostics: %d duplicate full reads | %d reread thrash files | %d sleep/status polls%s | %d unbatched sequential reads | %d consecutive error retries\n",
		summary.DuplicateFileCount, summary.RereadThrashCount, summary.SleepPollCount, switchNote,
		summary.SequentialUnbatchedReads, summary.RetryStreaks)

	if len(summary.DuplicateReads) > 0 {
		fmt.Println("  duplicate_file_reads (ranked by cumulative carry waste):")
		for _, d := range summary.DuplicateReads {
			fmt.Printf("    x%d reads | ~%d raw tok (~%d carry tok) | %s\n", d.Count, d.RawWasted, d.CarryWasted, d.Path)
		}
	}
	if len(rereadThrash) > 0 {
		fmt.Println("  reread_thrash (>=4 reads of same file; use --outline once):")
		limit := min(len(rereadThrash), topN)
		for _, r := range rereadThrash[:limit] {
			fmt.Printf("    x%d reads | ~%d raw tok (~%d carry tok) | %s\n", r.Count, r.RawWasted, r.CarryWasted, r.Path)
		}
	}
	if len(sleepTurns) > 0 {
		limit := min(len(sleepTurns), 10)
		var labels []string
		for _, t := range sleepTurns[:limit] {
			labels = append(labels, fmt.Sprintf("T%d", t))
		}
		fmt.Printf("  sleep_or_status_polls: %d turns (%s)\n", len(sleepTurns), strings.Join(labels, ", "))
	}

	type heavyStep struct {
		carry int
		step  stepRecord
	}
	heavy := make([]heavyStep, len(steps))
	for i, st := range steps {
		heavy[i] = heavyStep{
			carry: st.Tokens * (summary.Turns - st.Turn + 1),
			step:  st,
		}
	}
	sort.Slice(heavy, func(i, j int) bool { return heavy[i].carry > heavy[j].carry })
	fmt.Println("  top_carry_cost_steps (tokens * remaining_turns):")
	limit := min(len(heavy), topN)
	for _, h := range heavy[:limit] {
		tgt := h.step.Target
		if tgt == "" {
			tgt = "-"
		}
		fmt.Printf("    T%-4d %-16s ~%7d tok (~%9d carry) | %s\n", h.step.Turn, h.step.Tool, h.step.Tokens, h.carry, tgt)
	}
	return 0
}

// RunProfile executes `lilskil profile` on source files or agent JSONL transcripts.
func RunProfile(args []string) int {
	var files []string
	transcript := ""
	topN := 10
	turns := 20
	format := "text"

	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-h" || a == "--help":
			fmt.Println("usage: lilskil profile [--files PATH...] [--transcript JSONL] [--top N] [--turns N] [--format text|json] [--json] [FILES...]")
			return 0
		case a == "--files":
			for i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				files = append(files, args[i])
			}
		case strings.HasPrefix(a, "--files="):
			for _, p := range strings.Split(strings.TrimPrefix(a, "--files="), ",") {
				if p = strings.TrimSpace(p); p != "" {
					files = append(files, p)
				}
			}
		case a == "--transcript" && i+1 < len(args):
			i++
			transcript = args[i]
		case strings.HasPrefix(a, "--transcript="):
			transcript = strings.TrimPrefix(a, "--transcript=")
		case a == "--top" && i+1 < len(args):
			i++
			if v, err := strconv.Atoi(args[i]); err == nil && v > 0 {
				topN = v
			}
		case strings.HasPrefix(a, "--top="):
			if v, err := strconv.Atoi(strings.TrimPrefix(a, "--top=")); err == nil && v > 0 {
				topN = v
			}
		case a == "--turns" && i+1 < len(args):
			i++
			if v, err := strconv.Atoi(args[i]); err == nil && v > 0 {
				turns = v
			}
		case strings.HasPrefix(a, "--turns="):
			if v, err := strconv.Atoi(strings.TrimPrefix(a, "--turns=")); err == nil && v > 0 {
				turns = v
			}
		case a == "--format" && i+1 < len(args):
			i++
			format = args[i]
		case strings.HasPrefix(a, "--format="):
			format = strings.TrimPrefix(a, "--format=")
		case a == "--json":
			format = "json"
		case strings.HasPrefix(a, "-"):
			fmt.Fprintf(os.Stderr, "error: unknown flag %q\n", a)
			return 2
		default:
			files = append(files, a)
		}
	}

	asJSON := format == "json"
	if transcript != "" {
		return profileTranscriptMode(transcript, topN, asJSON)
	}
	if len(files) == 0 {
		fmt.Fprintln(os.Stderr, "error: specify --transcript <jsonl> or one or more file paths")
		return 2
	}
	return profileFilesMode(files, topN, turns, asJSON)
}
