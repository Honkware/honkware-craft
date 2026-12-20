package tokenlean

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func captureStdout(t *testing.T, fn func() int) (int, string) {
	t.Helper()
	orig := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout = w
	code := fn()
	_ = w.Close()
	os.Stdout = orig
	data, err := io.ReadAll(r)
	_ = r.Close()
	if err != nil {
		t.Fatalf("read stdout: %v", err)
	}
	return code, string(data)
}

func TestMapDiscoverySymbolsRankingAndModes(t *testing.T) {
	dir := t.TempDir()

	// Create skipped directories that must never be indexed.
	if err := os.MkdirAll(filepath.Join(dir, "node_modules", "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "node_modules", "pkg", "ignored.js"), []byte("export function IgnoredNoise() {}\n"), 0o644)

	// Create Go, Rust, Python, TS, C++ files with cross-file references.
	goSrc := `package demo

import "fmt"

type Engine struct {
	Name string
}

func StartEngine(e *Engine) {
	fmt.Println(e.Name)
}
`
	rsSrc := `pub struct WorkerPool {
    size: usize,
}

pub fn spawn_workers(pool: &WorkerPool) -> usize {
    pool.size
}
`
	pySrc := `class Scheduler:
    def run_batch(self):
        return 42

def helper_func():
    return Scheduler().run_batch()
`
	tsSrc := `export interface QueryPlan {
  cost: number;
}

export const runQuery = (plan: QueryPlan) => {
  return plan.cost;
};
`
	cppSrc := `struct PacketHeader {
    int length;
};

int parse_packet(PacketHeader* h) {
    return h->length;
}
`
	callerGo := `package demo

func MainEntry() {
	e := &Engine{Name: "alpha"}
	StartEngine(e)
}
`
	files := map[string]string{
		"engine.go":    goSrc,
		"caller.go":    callerGo,
		"worker.rs":    rsSrc,
		"sched.py":     pySrc,
		"query.ts":     tsSrc,
		"packet.cpp":   cppSrc,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Default map JSON with query & focus
	code, out := captureStdout(t, func() int {
		return RunMap([]string{"--root", dir, "--query", "StartEngine", "--focus", "engine.go", "--no-dirty-boost", "--json"})
	})
	if code != 0 {
		t.Fatalf("RunMap failed with code %d", code)
	}
	var mapRes struct {
		TotalFiles int `json:"total_files"`
		Files      []struct {
			Path    string       `json:"path"`
			Symbols []SymbolSpan `json:"symbols"`
		} `json:"files"`
	}
	if err := json.Unmarshal([]byte(out), &mapRes); err != nil {
		t.Fatalf("invalid map json: %v\n%s", err, out)
	}
	if mapRes.TotalFiles != 6 {
		t.Fatalf("expected 6 files (node_modules skipped), got %d", mapRes.TotalFiles)
	}
	if len(mapRes.Files) == 0 || mapRes.Files[0].Path != "engine.go" {
		t.Fatalf("expected engine.go ranked #1, got %+v", mapRes.Files)
	}

	// 2. --outline
	code, out = captureStdout(t, func() int {
		return RunMap([]string{"--root", dir, "--outline", "worker.rs", "--json"})
	})
	if code != 0 || !strings.Contains(out, "WorkerPool") || !strings.Contains(out, "spawn_workers") {
		t.Fatalf("outline failed (code=%d): %s", code, out)
	}

	// 3. --slice by symbol and by line range
	code, out = captureStdout(t, func() int {
		return RunMap([]string{"--root", dir, "--slice", "engine.go:StartEngine"})
	})
	if code != 0 || !strings.Contains(out, "fmt.Println(e.Name)") {
		t.Fatalf("slice by symbol failed (code=%d): %s", code, out)
	}
	code, out = captureStdout(t, func() int {
		return RunMap([]string{"--root", dir, "--slice", "sched.py:L1-L3"})
	})
	if code != 0 || !strings.Contains(out, "class Scheduler:") {
		t.Fatalf("slice by line range failed (code=%d): %s", code, out)
	}

	// 4. --impact
	code, out = captureStdout(t, func() int {
		return RunMap([]string{"--root", dir, "--impact", "StartEngine", "--json"})
	})
	if code != 0 || !strings.Contains(out, "caller.go") || !strings.Contains(out, "engine.go") {
		t.Fatalf("impact failed (code=%d): %s", code, out)
	}
}

func TestFilterCleaningProgressDrainAndExitCode(t *testing.T) {
	// Test ANSI CSI/OSC and CR spinner collapsing
	cleaned := stripANSIAndCR("spin1\r\x1b[32mPASS\x1b[0m \x1b]0;title\x07done")
	if cleaned != "PASS done" {
		t.Fatalf("unexpected stripANSIAndCR: %q", cleaned)
	}

	// Test ASCII & Unicode progress bars vs failure anchors
	if !isPureProgressBar("[=========>    ] 65%") {
		t.Fatal("expected ASCII progress bar to be dropped")
	}
	if !isPureProgressBar("Downloading ███████▎  74% | 12MB/16MB") {
		t.Fatal("expected Unicode block progress bar to be dropped")
	}
	if !isPureProgressBar("Installing ━━━━━━╸   80% 10/12") {
		t.Fatal("expected Unicode bar progress meter to be dropped")
	}
	if isPureProgressBar("error: failed at ██████ 80% | panic") {
		t.Fatal("failure anchor must NOT be dropped as progress bar")
	}
	if isPureProgressBar("summary: ██████ 100% | 10 passed in 2s") {
		t.Fatal("summary line must NOT be dropped as progress bar")
	}

	// Test Drain template clustering
	k1 := drainTemplateKey("worker 0xdeadbeef req 550e8400-e29b-41d4-a716-446655440000 took 12.4ms")
	k2 := drainTemplateKey("worker 0xcafebabe req 123e4567-e89b-12d3-a456-426614174000 took 99.1ms")
	if k1 != k2 || !strings.Contains(k1, "<HEX>") || !strings.Contains(k1, "<UUID>") || !strings.Contains(k1, "<NUM>") {
		t.Fatalf("drain template mismatch: %q vs %q", k1, k2)
	}

	// Test filterCommandLines preserves workspace failure & elides vendor frames
	lines := make([]string, 0, 50)
	for i := 0; i < 30; i++ {
		lines = append(lines, "PASS test_ok_"+string(rune('a'+(i%26))))
	}
	lines = append(lines, "Downloading ████████ 50% | 5/10")
	lines = append(lines, "--- FAIL: TestAuth (0.01s)")
	lines = append(lines, "    at node_modules/lib/index.js:10")
	lines = append(lines, "    at src/auth.ts:42")
	lines = append(lines, "Expected: 200")
	lines = append(lines, "Received: 500")
	filtered := filterCommandLines(lines, 1, 20)
	joined := strings.Join(filtered, "\n")
	if !strings.Contains(joined, "--- FAIL: TestAuth") || !strings.Contains(joined, "src/auth.ts:42") {
		t.Fatalf("workspace failure not preserved:\n%s", joined)
	}
	if strings.Contains(joined, "node_modules/lib/index.js") {
		t.Fatalf("vendor frame was not elided:\n%s", joined)
	}

	// Test RunFilter child exit code preservation & raw log creation
	rawLog := filepath.Join(t.TempDir(), "raw.log")
	code, _ := captureStdout(t, func() int {
		return RunFilter([]string{"--max-lines", "20", "--raw-log", rawLog, "--", "sh", "-c", "echo hello; exit 7"})
	})
	if code != 7 {
		t.Fatalf("expected exit code 7, got %d", code)
	}
	rawBytes, err := os.ReadFile(rawLog)
	if err != nil || !strings.Contains(string(rawBytes), "hello") {
		t.Fatalf("raw log missing expected content: err=%v content=%q", err, string(rawBytes))
	}
}

func TestProfileTranscriptAllHostsAndMetrics(t *testing.T) {
	dir := t.TempDir()
	transcript := filepath.Join(dir, "session.jsonl")

	// Mix Antigravity, Claude Code, OpenAI Codex, Cursor, and OpenCode records.
	// Includes:
	// - 4 reads of /repo/main.go (triggers duplicate_file_count=1 and reread_thrash_count=1)
	// - 5 writes via TargetFile to /repo/out.go (MUST NOT count as reads or reread thrash!)
	// - Prose mentioning "sleep 10" and "schedule" (MUST NOT count as sleep_poll_count!)
	// - Actual sleep poll via run_command, manage_task status, swarm status, schedule tool -> 4 sleep polls
	// - Actual swarm model switch -> 1 model switch
	// - Consecutive error turns -> 1 retry streak
	// - Additive cache schema (cache_read_input_tokens + cache_creation_input_tokens)
	records := []string{
		`{"toolName":"view_file","AbsolutePath":"/repo/main.go","usage":{"input_tokens":100,"cache_read_input_tokens":700,"cache_creation_input_tokens":200}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"read_file","input":{"file_path":"/repo/main.go"}}]}}`,
		`{"type":"function_call","name":"read","arguments":"{\"path\":\"/repo/main.go\"}"}`,
		`{"parts":[{"type":"tool-invocation","tool":"view_file","state":{"input":{"AbsolutePath":"/repo/main.go","StartLine":1,"EndLine":20}}}]}`,
		`{"toolName":"write_to_file","TargetFile":"/repo/out.go"}`,
		`{"toolName":"replace_file_content","TargetFile":"/repo/out.go"}`,
		`{"toolName":"replace_file_content","TargetFile":"/repo/out.go"}`,
		`{"toolName":"replace_file_content","TargetFile":"/repo/out.go"}`,
		`{"toolName":"edit_file","TargetFile":"/repo/out.go"}`,
		`{"role":"assistant","content":"Do not run sleep 10 or call schedule or swarm status in prose."}`,
		`{"toolName":"run_command","CommandLine":"sleep 5 && echo hi"}`,
		`{"toolName":"manage_task","Action":"status","TaskId":"t1"}`,
		`{"toolName":"swarm","action":"status"}`,
		`{"toolName":"schedule","cron":"* * * * *"}`,
		`{"toolName":"swarm","action":"model","model":"pro"}`,
		`{"type":"tool_result","is_error":true,"content":"command exited with code 1"}`,
		`{"type":"tool_result","is_error":true,"content":"command exited with code 2"}`,
	}
	if err := os.WriteFile(transcript, []byte(strings.Join(records, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	code, out := captureStdout(t, func() int {
		return RunProfile([]string{"--transcript", transcript, "--json"})
	})
	if code != 0 {
		t.Fatalf("RunProfile failed with code %d", code)
	}
	var res transcriptSummary
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, out)
	}

	if res.DuplicateFileCount != 1 {
		t.Errorf("expected duplicate_file_count=1, got %d", res.DuplicateFileCount)
	}
	if res.RereadThrashCount != 1 {
		t.Errorf("expected reread_thrash_count=1 (TargetFile writes must not count), got %d", res.RereadThrashCount)
	}
	if res.SleepPollCount != 4 {
		t.Errorf("expected sleep_poll_count=4, got %d", res.SleepPollCount)
	}
	if res.ModelSwitches != 1 {
		t.Errorf("expected model_switches=1, got %d", res.ModelSwitches)
	}
	if res.RetryStreaks != 1 {
		t.Errorf("expected retry_streaks=1, got %d", res.RetryStreaks)
	}
	if res.SequentialUnbatchedReads != 2 {
		t.Errorf("expected sequential_unbatched_reads=2 (3 consecutive full reads -> 3-1=2), got %d", res.SequentialUnbatchedReads)
	}
	// Additive cache: 700 / (100 + 700 + 200) = 0.7
	if res.LoggedCacheHitRatio < 0.69 || res.LoggedCacheHitRatio > 0.71 {
		t.Errorf("expected additive cache hit ratio ~0.70, got %.4f", res.LoggedCacheHitRatio)
	}
	if res.QuadraticCarryTokens <= res.UniqueTokens {
		t.Errorf("expected quadratic carry (%d) > unique (%d)", res.QuadraticCarryTokens, res.UniqueTokens)
	}

	// Verify subset cache schema (OpenAI/Codex: prompt_tokens=1000, cached_tokens=600 -> 0.60)
	subsetPath := filepath.Join(dir, "subset.jsonl")
	_ = os.WriteFile(subsetPath, []byte(`{"usage":{"prompt_tokens":1000,"prompt_tokens_details":{"cached_tokens":600}}}`+"\n"), 0o644)
	code, out = captureStdout(t, func() int {
		return RunProfile([]string{"--transcript", subsetPath, "--json"})
	})
	if code != 0 {
		t.Fatalf("subset RunProfile failed: %d", code)
	}
	var subRes transcriptSummary
	if err := json.Unmarshal([]byte(out), &subRes); err != nil {
		t.Fatal(err)
	}
	if subRes.LoggedCacheHitRatio < 0.59 || subRes.LoggedCacheHitRatio > 0.61 {
		t.Errorf("expected subset cache hit ratio ~0.60, got %.4f", subRes.LoggedCacheHitRatio)
	}
}
