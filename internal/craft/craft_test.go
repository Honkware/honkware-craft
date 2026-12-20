package craft

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Honkware/lilskil/internal/output"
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

func runGitTest(t *testing.T, dir string, env []string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

func TestAuditRustBalancedCfgTestDropAndSwallowed(t *testing.T) {
	dir := t.TempDir()

	rsCode := `struct Guard;

impl Drop for Guard {
    fn drop(&mut self) {
        let _ = cleanup_resource();
    }
}

#[cfg(test)]
mod tests {
    #[test]
    fn inside_test() {
        let _ = test_helper_call();
    }
}

// Production code AFTER inline #[cfg(test)] mod tests MUST still be audited!
pub fn prod_after_test() {
    let _ = libc::close(3);
    let _ = writeln!(buf, "ok");
    // best-effort: flush optional cache
    let _ = flush_cache();
    let _ = critical_save();
}
`
	if err := os.WriteFile(filepath.Join(dir, "lib.rs"), []byte(rsCode), 0o644); err != nil {
		t.Fatal(err)
	}

	code, out := captureStdout(t, func() int {
		return RunAudit([]string{"--repo", dir, "--skip-git", "--all-files", "--json"})
	})
	if code != 0 {
		t.Fatalf("expected warning-only exit 0 without --strict, got %d\n%s", code, out)
	}

	var env output.Envelope
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, out)
	}

	var swallowedLines []int
	for _, f := range env.Findings {
		if f.RuleID == "SWALLOWED_EXCEPTION" {
			swallowedLines = append(swallowedLines, f.Line)
		}
	}
	// Only `let _ = critical_save();` (line 23) should be flagged!
	if len(swallowedLines) != 1 || swallowedLines[0] != 23 {
		t.Fatalf("expected exactly 1 SWALLOWED_EXCEPTION on line 23 (prod_after_test), got lines %v (findings=%+v)", swallowedLines, env.Findings)
	}
}

func TestAuditProseSecretsCraftAndSARIF(t *testing.T) {
	dir := t.TempDir()

	// Prose file with em-dash, AI watchword, bold bullet wall, emoji
	md := "# Guide\n\n" +
		"We delve into this \u2014 seamlessly \U0001F680.\n\n" +
		"- **First**: item one\n" +
		"- **Second**: item two\n" +
		"- **Third**: item three\n" +
		"- **Fourth**: item four\n"
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte(md), 0o644); err != nil {
		t.Fatal(err)
	}

	// Code file with smart quotes, secret, and swallowed exception
	py := "KEY = \"AKIA" + "IOSFODNN7EXAMPLE\"\n" +
		"MSG = \u201chello\u201d\n" +
		"def run():\n" +
		"    try:\n" +
		"        work()\n" +
		"    except Exception:\n" +
		"        pass\n"
	if err := os.WriteFile(filepath.Join(dir, "app.py"), []byte(py), 0o644); err != nil {
		t.Fatal(err)
	}

	// File with fragmented tiny helpers
	goTiny := `package tiny

func a() int { return 1 }
func b() int { return 2 }
func c() int { return 3 }
func d() int { return 4 }
func e() int { return 5 }
`
	_ = os.WriteFile(filepath.Join(dir, "tiny.go"), []byte(goTiny), 0o644)

	// Single-impl Rust trait
	rsTrait := `pub trait Engine { fn run(&self); }
pub struct RealEngine;
impl Engine for RealEngine { fn run(&self) {} }
`
	_ = os.WriteFile(filepath.Join(dir, "engine.rs"), []byte(rsTrait), 0o644)

	code, out := captureStdout(t, func() int {
		return RunAudit([]string{"--repo", dir, "--skip-git", "--all-files", "--json"})
	})
	if code != 1 {
		t.Fatalf("expected exit 1 due to SECRET_LEAK and SMART_QUOTES_IN_CODE, got %d", code)
	}
	var env output.Envelope
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("invalid json: %v", err)
	}

	rules := make(map[string]bool)
	for _, f := range env.Findings {
		rules[f.RuleID] = true
	}
	for _, want := range []string{
		"EM_DASH", "AI_WATCHWORD", "BOLD_BULLET_WALL", "EMOJI_LEAK",
		"SECRET_LEAK", "SMART_QUOTES_IN_CODE", "SWALLOWED_EXCEPTION",
		"FRAGMENTED_TINY_HELPERS", "SINGLE_IMPL_ABSTRACTION",
	} {
		if !rules[want] {
			t.Errorf("missing expected rule %s; got rules=%v", want, rules)
		}
	}

	// Verify SARIF output format
	_, sarifOut := captureStdout(t, func() int {
		return RunAudit([]string{"--repo", dir, "--skip-git", "--all-files", "--format", "sarif"})
	})
	if !strings.Contains(sarifOut, `"version": "2.1.0"`) || !strings.Contains(sarifOut, "SECRET_LEAK") {
		t.Fatalf("unexpected SARIF output:\n%s", sarifOut)
	}
}

func TestAuditGitForensicsAndGoPseudoVersionCausality(t *testing.T) {
	dir := t.TempDir()
	runGitTest(t, dir, nil, "init", "-b", "main")
	runGitTest(t, dir, nil, "config", "user.name", "Dev")
	runGitTest(t, dir, nil, "config", "user.email", "dev@example.com")

	// Commit 1: valid commit with noreply@github.com (must be whitelisted for EMAIL_MISMATCH)
	// and a Go pseudo-version that POSTDATES the commit (2025-06-01 vs commit in 2024-01-01).
	goMod := `module example.com/test

go 1.24

require (
	example.com/a v0.0.0-20250601120000-abcdef123456
	example.com/b v1.2.3-0.20250602120000-123456abcdef
)
`
	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0o644)
	runGitTest(t, dir, nil, "add", "go.mod")
	runGitTest(t, dir, []string{
		"GIT_AUTHOR_EMAIL=noreply@github.com",
		"GIT_AUTHOR_DATE=2024-01-01T10:00:13Z",
		"GIT_COMMITTER_DATE=2024-01-01T10:00:13Z",
	}, "commit", "-m", "init module")

	// Commit 2: committer < author + AI trailer
	_ = os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644)
	runGitTest(t, dir, nil, "add", "main.go")
	runGitTest(t, dir, []string{
		"GIT_AUTHOR_DATE=2024-01-02T12:00:17Z",
		"GIT_COMMITTER_DATE=2024-01-02T11:00:17Z",
	}, "commit", "-m", "add main\n\nCo-"+"Authored-By: Claude <noreply@anthropic.com>")

	// Also add an uncommitted pseudo-version in go.mod (dirty tree); MUST NOT trigger DEP_TIMESTAMP_PARADOX
	// because there is NO dirty-tree fallback!
	dirtyGoMod := goMod + "// dirty\nrequire example.com/c v0.0.0-20260101000000-fedcba987654\n"
	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte(dirtyGoMod), 0o644)

	code, out := captureStdout(t, func() int {
		return RunAudit([]string{"--repo", dir, "--json"})
	})
	if code != 1 {
		t.Fatalf("expected audit exit 1, got %d\n%s", code, out)
	}
	var env output.Envelope
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("invalid json: %v", err)
	}

	depParadoxCount := 0
	hasAI := false
	hasCommBeforeAuth := false
	hasEmailMismatch := false
	for _, f := range env.Findings {
		switch f.RuleID {
		case "DEP_TIMESTAMP_PARADOX":
			depParadoxCount++
			if !strings.Contains(f.Message, "postdates") {
				t.Errorf("expected 'postdates' wording in DEP_TIMESTAMP_PARADOX, got %q", f.Message)
			}
			if strings.Contains(f.Message, "fedcba987654") {
				t.Errorf("dirty-tree uncommitted pseudo-version must not trigger DEP_TIMESTAMP_PARADOX: %q", f.Message)
			}
		case "AI_TRAILER":
			hasAI = true
		case "COMMITTER_BEFORE_AUTHOR":
			hasCommBeforeAuth = true
		case "EMAIL_MISMATCH":
			hasEmailMismatch = true
		}
	}
	if depParadoxCount != 2 {
		t.Errorf("expected 2 DEP_TIMESTAMP_PARADOX findings (both - and . forms), got %d", depParadoxCount)
	}
	if !hasAI {
		t.Error("expected AI_TRAILER finding")
	}
	if !hasCommBeforeAuth {
		t.Error("expected COMMITTER_BEFORE_AUTHOR finding")
	}
	if hasEmailMismatch {
		t.Error("noreply@github.com should be whitelisted and not trigger EMAIL_MISMATCH")
	}
}

func TestAuditRestoredAndNewV41Rules(t *testing.T) {
	dir := t.TempDir()

	// Prose file testing EM_DASH (Error), SLASH_SEPARATOR_CLICHE, 3-item numbered BOLD_BULLET_WALL,
	// NEGATED_CONTRAST_BOOKEND, CHAT_LEFTOVER, AI_WATCHWORD cluster, and CommonMark multi-backtick stripping.
	md := "# Guide\n\n" +
		"## // OVERVIEW\n\n" +
		"STATUS // LIVE\n\n" +
		"See https://example.com/docs and `` `" + "not " + "just foo, it's bar` `` in code.\n\n" +
		"This tool is " + "not " + "just fast, it's reliable.\n\n" +
		"Great " + "question! We del" + "ve into a tape" + "stry of seam" + "lessly built parts \u2014 today.\n\n" +
		"1. **One:** first item\n" +
		"2. **Two:** second item\n" +
		"3. **Three:** third item\n"
	if err := os.WriteFile(filepath.Join(dir, "NOTES.md"), []byte(md), 0o644); err != nil {
		t.Fatal(err)
	}

	// Clean prose file where bad phrase only appears in double-backtick inline code and URL
	cleanMD := "# Ref\n\nDocs live at https://example.com and avoid `` `" + "not " + "just X, it's Y` `` patterns.\n"
	if err := os.WriteFile(filepath.Join(dir, "CLEAN.md"), []byte(cleanMD), 0o644); err != nil {
		t.Fatal(err)
	}

	// UI file with em-dash and AI attribution text
	html := "<div>Bad \u2014 text</div>\n<!-- " + "Generated " + "with Claude -->\n"
	if err := os.WriteFile(filepath.Join(dir, "page.html"), []byte(html), 0o644); err != nil {
		t.Fatal(err)
	}

	// Code file with banner wall, narration comment, teacher note, watchword adverb,
	// em-dash in comment, naming slop, and process_data
	goSlop := "package utils\n\n" +
		"/" + "/ " + strings.Repeat("=", 10) + "\n" +
		"/" + "/ Step 1: setup state \u2014 fast\n" +
		"/" + "/ Note: handles errors grace" + "fully\n" +
		"type JobManager struct{}\n" +
		"func processData() {}\n"
	if err := os.WriteFile(filepath.Join(dir, "app_utils.go"), []byte(goSlop), 0o644); err != nil {
		t.Fatal(err)
	}

	// JS file with console-only catch block
	jsCode := "try { run(); } catch (e) { console.error(e); }\n"
	if err := os.WriteFile(filepath.Join(dir, "swallow.js"), []byte(jsCode), 0o644); err != nil {
		t.Fatal(err)
	}

	// Python file with uniform templated docstrings (5/5)
	pyDocs := strings.Repeat("def fn_x():\n    \"\"\"Doc.\n\n    Args:\n        a: val\n    Returns:\n        int\n    \"\"\"\n    return 1\n\n", 5)
	if err := os.WriteFile(filepath.Join(dir, "docs.py"), []byte(pyDocs), 0o644); err != nil {
		t.Fatal(err)
	}

	code, out := captureStdout(t, func() int {
		return RunAudit([]string{"--repo", dir, "--skip-git", "--all-files", "--json"})
	})
	if code != 1 {
		t.Fatalf("expected exit 1 for EM_DASH and AI_ATTRIBUTION_TEXT errors, got %d\n%s", code, out)
	}
	var env output.Envelope
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("invalid json: %v", err)
	}

	ruleSev := make(map[string]output.Severity)
	for _, f := range env.Findings {
		if f.File == "CLEAN.md" {
			t.Errorf("unexpected false positive on CLEAN.md: %+v", f)
		}
		ruleSev[f.RuleID] = f.Severity
	}
	for _, want := range []string{
		"EM_DASH", "AI_ATTRIBUTION_TEXT", "SLASH_SEPARATOR_CLICHE",
		"BOLD_BULLET_WALL", "NEGATED_CONTRAST_BOOKEND", "CHAT_LEFTOVER",
		"AI_WATCHWORD", "BANNER_COMMENT_WALL", "NARRATION_COMMENT",
		"COMMENT_WATCHWORD", "PROCESS_NAMING_SLOP", "UNIFORM_DOCSTRING_TEXTURE",
		"SWALLOWED_EXCEPTION",
	} {
		if _, ok := ruleSev[want]; !ok {
			t.Errorf("missing expected rule %q; got=%v (findings=%+v)", want, ruleSev, env.Findings)
		}
	}
	if ruleSev["EM_DASH"] != output.SeverityError {
		t.Errorf("expected EM_DASH severity=error, got %q", ruleSev["EM_DASH"])
	}

	// Verify git message rules: EM_DASH_IN_MSG, CURLY_QUOTE_IN_MSG, EMOJI_IN_MSG,
	// DUPLICATE_TIMESTAMPS, AUTHOR_COMMITTER_GAP, NON_MONOTONIC_COMMITTER, COMMIT_MSG_CLICHE
	gdir := t.TempDir()
	runGitTest(t, gdir, nil, "init", "-b", "main")
	runGitTest(t, gdir, nil, "config", "user.name", "Dev")
	runGitTest(t, gdir, nil, "config", "user.email", "dev@example.com")

	_ = os.WriteFile(filepath.Join(gdir, "a.txt"), []byte("1\n"), 0o644)
	runGitTest(t, gdir, nil, "add", "a.txt")
	runGitTest(t, gdir, []string{
		"GIT_AUTHOR_DATE=2025-01-01T10:00:11Z",
		"GIT_COMMITTER_DATE=2025-01-05T10:00:11Z",
	}, "commit", "-m", "compre"+"hensive init \u2014 \u201chi\u201d \U0001F680")

	_ = os.WriteFile(filepath.Join(gdir, "b.txt"), []byte("2\n"), 0o644)
	runGitTest(t, gdir, nil, "add", "b.txt")
	runGitTest(t, gdir, []string{
		"GIT_AUTHOR_DATE=2025-01-01T10:00:11Z",
		"GIT_COMMITTER_DATE=2025-01-02T10:00:11Z",
	}, "commit", "-m", "stream"+"line core")

	_, gOut := captureStdout(t, func() int {
		return RunAudit([]string{"--repo", gdir, "--json"})
	})
	var gEnv output.Envelope
	if err := json.Unmarshal([]byte(gOut), &gEnv); err != nil {
		t.Fatalf("invalid git json: %v", err)
	}
	gRules := make(map[string]bool)
	for _, f := range gEnv.Findings {
		gRules[f.RuleID] = true
	}
	for _, want := range []string{
		"EM_DASH_IN_MSG", "CURLY_QUOTE_IN_MSG", "EMOJI_IN_MSG",
		"DUPLICATE_TIMESTAMPS", "AUTHOR_COMMITTER_GAP",
		"NON_MONOTONIC_COMMITTER", "COMMIT_MSG_CLICHE",
	} {
		if !gRules[want] {
			t.Errorf("missing expected git rule %q; got=%v", want, gRules)
		}
	}
}

func TestCalibrateAndScheduleWithAfterRepo(t *testing.T) {
	dir := t.TempDir()
	runGitTest(t, dir, nil, "init", "-b", "main")
	runGitTest(t, dir, nil, "config", "user.name", "Dev")
	runGitTest(t, dir, nil, "config", "user.email", "dev@example.com")

	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/cal\n\ngo 1.24\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "app.go"), []byte("package app\n// comment\nfunc computeValue() int { localCount := 1; return localCount }\n"), 0o644)
	runGitTest(t, dir, nil, "add", ".")
	tipTime := time.Date(2025, 3, 10, 12, 0, 0, 0, time.UTC)
	runGitTest(t, dir, []string{
		"GIT_AUTHOR_DATE=" + tipTime.Format(time.RFC3339),
		"GIT_COMMITTER_DATE=" + tipTime.Format(time.RFC3339),
	}, "commit", "-m", "feat(core): initial commit")

	// 1. Calibrate
	code, out := captureStdout(t, func() int {
		return RunCalibrate([]string{"--repo", dir, "--json"})
	})
	if code != 0 {
		t.Fatalf("RunCalibrate failed: %d", code)
	}
	var rep calibrateReport
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("invalid calibrate json: %v\n%s", err, out)
	}
	if len(rep.Manifests) == 0 || rep.Manifests[0] != "go.mod" {
		t.Errorf("expected go.mod in manifests, got %v", rep.Manifests)
	}
	if rep.CodeStyle.DominantCasing != "camelCase" {
		t.Errorf("expected camelCase, got %s", rep.CodeStyle.DominantCasing)
	}
	if rep.GitVoice.ConventionalRatio < 0.99 {
		t.Errorf("expected conventional ratio 1.0, got %.2f", rep.GitVoice.ConventionalRatio)
	}

	// 2. Schedule with --after-repo clamping strictly >= tip + 300s
	code, out = captureStdout(t, func() int {
		return RunSchedule([]string{
			"--start", "2025-03-01",
			"--end", "2025-03-20",
			"--count", "12",
			"--tz", "UTC",
			"--profile", "indie",
			"--amend-rate", "0.3",
			"--seed", "42",
			"--after-repo", dir,
		})
	})
	if code != 0 {
		t.Fatalf("RunSchedule failed: %d\n%s", code, out)
	}
	var slots []scheduleSlot
	if err := json.Unmarshal([]byte(out), &slots); err != nil {
		t.Fatalf("invalid schedule json: %v\n%s", err, out)
	}
	if len(slots) != 12 {
		t.Fatalf("expected 12 schedule slots, got %d", len(slots))
	}

	minAllowed := tipTime.Unix() + 300
	var prev int64
	for i, sl := range slots {
		at, err := time.Parse("2006-01-02T15:04:05-0700", sl.AuthorDate)
		if err != nil {
			t.Fatalf("slot %d bad author_date %q: %v", i, sl.AuthorDate, err)
		}
		ct, err := time.Parse("2006-01-02T15:04:05-0700", sl.CommitterDate)
		if err != nil {
			t.Fatalf("slot %d bad committer_date %q: %v", i, sl.CommitterDate, err)
		}
		if at.Unix() < minAllowed {
			t.Errorf("slot %d author_date (%d) violates --after-repo clamp (%d)", i, at.Unix(), minAllowed)
		}
		if ct.Unix() < at.Unix() {
			t.Errorf("slot %d committer_date (%d) < author_date (%d)", i, ct.Unix(), at.Unix())
		}
		if i > 0 && at.Unix() <= prev {
			t.Errorf("slot %d not strictly monotonic (%d <= %d)", i, at.Unix(), prev)
		}
		prev = at.Unix()
	}
}
