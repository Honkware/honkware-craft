package bench

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRooflineWithMeasuredBW(t *testing.T) {
	var out, errOut bytes.Buffer
	code := runBenchWithIO([]string{
		"roofline",
		"--measure-bw",
		"--bytes", "2097152",
		"--threads", "2",
		"--json",
	}, &out, &errOut)
	if code != 0 {
		t.Fatalf("roofline exit code = %d, stderr = %s", code, errOut.String())
	}

	var res RooflineResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal roofline JSON: %v", err)
	}
	if !res.OK || !res.MeasuredBW {
		t.Fatalf("expected ok=true, measured_bw=true; got %+v", res)
	}
	if res.CopyGBs <= 0 || res.TriadGBs <= 0 || res.EffectiveBWGBs <= 0 {
		t.Errorf("expected positive measured bandwidths, got copy=%.2f triad=%.2f eff=%.2f",
			res.CopyGBs, res.TriadGBs, res.EffectiveBWGBs)
	}
	if res.PeakFP64GFLOPs <= 0 || res.DRAMFloorMs <= 0 || res.RidgePointFlopsPerBy <= 0 {
		t.Errorf("expected positive analytical roofline floors, got %+v", res)
	}
}

func TestBenchOracleGateAbort(t *testing.T) {
	var out, errOut bytes.Buffer
	marker := filepath.Join(t.TempDir(), "should-not-exist")
	code := runBenchWithIO([]string{
		"bench",
		"--oracle-cmd", "exit 1",
		"--cmd", "touch " + marker,
		"--runs", "3",
		"--warmup", "0",
		"--json",
	}, &out, &errOut)
	if code == 0 {
		t.Fatalf("expected non-zero exit code when oracle fails")
	}
	var rec LedgerRecord
	if err := json.Unmarshal(out.Bytes(), &rec); err != nil {
		t.Fatalf("unmarshal bench JSON: %v", err)
	}
	if rec.OK || rec.OraclePassed {
		t.Fatalf("expected ok=false, oracle_passed=false; got %+v", rec)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("candidate command should not have executed after oracle failure")
	}
}

func TestBenchInterleavedABAndLedger(t *testing.T) {
	ledgerPath := filepath.Join(t.TempDir(), "rounds.jsonl")
	var out, errOut bytes.Buffer

	code := runBenchWithIO([]string{
		"bench",
		"--oracle-cmd", "true",
		"--baseline-cmd", "sleep 0.025",
		"--cmd", "true",
		"--runs", "5",
		"--warmup", "1",
		"--label", "round-1-fast",
		"--ledger", ledgerPath,
		"--json",
	}, &out, &errOut)
	if code != 0 {
		t.Fatalf("bench exit code = %d, stderr = %s, stdout = %s", code, errOut.String(), out.String())
	}

	var rec LedgerRecord
	if err := json.Unmarshal(out.Bytes(), &rec); err != nil {
		t.Fatalf("unmarshal bench JSON: %v", err)
	}
	if !rec.OK || !rec.OraclePassed {
		t.Fatalf("expected ok=true and oracle_passed=true, got %+v", rec)
	}
	if rec.Candidate == nil || rec.Baseline == nil || rec.Comparison == nil {
		t.Fatalf("expected candidate, baseline, and comparison stats, got %+v", rec)
	}
	if rec.Candidate.Runs != 5 || rec.Baseline.Runs != 5 {
		t.Errorf("expected 5 runs each, got cand=%d base=%d", rec.Candidate.Runs, rec.Baseline.Runs)
	}
	if rec.Comparison.Speedup <= 1.5 {
		t.Errorf("expected speedup > 1.5x (sleep 25ms vs true), got %.4fx", rec.Comparison.Speedup)
	}
	if rec.Comparison.CI95Low <= 0 || rec.Comparison.CI95Low > rec.Comparison.CI95High {
		t.Errorf("invalid 95%% bootstrap CI: [%.4f, %.4f]", rec.Comparison.CI95Low, rec.Comparison.CI95High)
	}
	if rec.Comparison.PValue < 0 || rec.Comparison.PValue > 1 {
		t.Errorf("invalid permutation p-value: %.4f", rec.Comparison.PValue)
	}

	data, err := os.ReadFile(ledgerPath)
	if err != nil || !strings.Contains(string(data), "round-1-fast") {
		t.Fatalf("ledger file not written properly: err=%v content=%q", err, string(data))
	}
}

func TestStatsAndBootstrapCIAndPermutationP(t *testing.T) {
	// Clean 2x speedup with low variance (CV < 10%).
	base := ComputeSeriesStats([]float64{100, 101, 99, 100.5, 99.5, 100.2, 99.8}, 1024)
	cand := ComputeSeriesStats([]float64{50, 50.5, 49.5, 50.2, 49.8, 50.1, 49.9}, 900)

	if base.NoisyEnv || cand.NoisyEnv {
		t.Errorf("expected low-variance series not to be flagged noisy: base=%.2f%% cand=%.2f%%", base.CVPct, cand.CVPct)
	}
	comp := CompareAB(base, cand)
	if comp.Speedup < 1.95 || comp.Speedup > 2.05 {
		t.Errorf("expected ~2.0x speedup, got %.4fx", comp.Speedup)
	}
	if comp.CI95Low <= 1.9 || comp.CI95High >= 2.1 {
		t.Errorf("unexpected tight CI for 2x speedup: [%.4f, %.4f]", comp.CI95Low, comp.CI95High)
	}
	if comp.PValue >= 0.05 {
		t.Errorf("expected significant p < 0.05, got %.4f", comp.PValue)
	}
	if comp.Verdict != "improved" {
		t.Errorf("expected verdict=improved, got %q", comp.Verdict)
	}

	// Noisy environment detection (CV > 10%).
	noisy := ComputeSeriesStats([]float64{10, 50, 10, 60, 12, 55, 15}, 512)
	if !noisy.NoisyEnv || noisy.CVPct <= 10.0 {
		t.Errorf("expected noisy_env=true for high-CV samples, got noisy=%v cv=%.2f%%", noisy.NoisyEnv, noisy.CVPct)
	}

	// Monte-Carlo permutation path (n > 11).
	longBase := []float64{100, 101, 99, 100, 101, 99, 100, 101, 99, 100, 101, 99}
	longCand := []float64{50, 51, 49, 50, 51, 49, 50, 51, 49, 50, 51, 49}
	pMC := pairedPermutationPValue(longBase, longCand)
	if pMC >= 0.01 {
		t.Errorf("expected MC permutation p < 0.01 for 12-sample 2x speedup, got %.4f", pMC)
	}
}

func TestLOCErosionGuard(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available in PATH")
	}

	repo := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}

	runGit("init")
	if err := os.WriteFile(filepath.Join(repo, "app.go"), []byte("package app\nfunc Add(a, b int) int {\n\treturn a + b\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testSrc := "package app\nimport \"testing\"\nfunc TestAdd(t *testing.T) {\n\tif Add(1, 2) != 3 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\nfunc TestAddZero(t *testing.T) {\n\tif Add(0, 0) != 0 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n"
	if err := os.WriteFile(filepath.Join(repo, "app_test.go"), []byte(testSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", ".")
	runGit("commit", "-m", "initial")

	// 1. No test drop: must exit 0.
	var out1, err1 bytes.Buffer
	code := runBenchWithIO([]string{"loc", "--repo", repo, "--base", "HEAD", "--strict-no-test-drop", "--json"}, &out1, &err1)
	if code != 0 {
		t.Fatalf("expected exit 0 when no tests dropped, got %d: %s", code, err1.String())
	}

	// 2. Delete one test function -> test LOC drops -> must exit 1 under --strict-no-test-drop.
	shortTest := "package app\nimport \"testing\"\nfunc TestAdd(t *testing.T) {\n\t_ = Add(1, 2)\n}\n"
	if err := os.WriteFile(filepath.Join(repo, "app_test.go"), []byte(shortTest), 0o644); err != nil {
		t.Fatal(err)
	}

	var out2, err2 bytes.Buffer
	code = runBenchWithIO([]string{"loc", "--repo", repo, "--base", "HEAD", "--strict-no-test-drop", "--json"}, &out2, &err2)
	if code != 1 {
		t.Fatalf("expected exit 1 under --strict-no-test-drop when test LOC dropped, got %d", code)
	}
	var rep LOCReport
	if err := json.Unmarshal(out2.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal loc JSON: %v", err)
	}
	if rep.OK || !rep.TestDropped || rep.TestDelta >= 0 {
		t.Fatalf("expected ok=false, test_dropped=true, test_delta<0; got %+v", rep)
	}
}

func TestReportLedgerSummary(t *testing.T) {
	ledgerPath := filepath.Join(t.TempDir(), "bench.jsonl")
	records := []LedgerRecord{
		{
			Timestamp:    "2026-12-20T00:00:00Z",
			OK:           true,
			Tool:         "bench",
			Label:        "round-1-simd",
			Cmd:          "cand1",
			BaselineCmd:  "base",
			OraclePassed: true,
			Baseline:     &SeriesStats{MedianMs: 100.0},
			Candidate:    &SeriesStats{MedianMs: 60.0},
			Comparison:   &ABComparison{Speedup: 1.6667, Verdict: "improved"},
		},
		{
			Timestamp:    "2026-12-20T00:05:00Z",
			OK:           true,
			Tool:         "bench",
			Label:        "round-2-regressed",
			Cmd:          "cand2",
			BaselineCmd:  "base",
			OraclePassed: true,
			Baseline:     &SeriesStats{MedianMs: 100.0},
			Candidate:    &SeriesStats{MedianMs: 120.0},
			Comparison:   &ABComparison{Speedup: 0.8333, Verdict: "regressed"},
		},
		{
			Timestamp:    "2026-12-20T00:10:00Z",
			OK:           true,
			Tool:         "bench",
			Label:        "round-3-best",
			Cmd:          "cand3",
			BaselineCmd:  "base",
			OraclePassed: true,
			Baseline:     &SeriesStats{MedianMs: 100.0},
			Candidate:    &SeriesStats{MedianMs: 25.0},
			Comparison:   &ABComparison{Speedup: 4.0, Verdict: "improved"},
		},
	}

	var buf bytes.Buffer
	for _, r := range records {
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		buf.Write(b)
		buf.WriteByte('\n')
	}
	if err := os.WriteFile(ledgerPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	// JSON output check.
	var outJSON, errOut bytes.Buffer
	code := runBenchWithIO([]string{"report", "--ledger", ledgerPath, "--json"}, &outJSON, &errOut)
	if code != 0 {
		t.Fatalf("report exit code = %d, stderr = %s", code, errOut.String())
	}
	var sum ReportSummary
	if err := json.Unmarshal(outJSON.Bytes(), &sum); err != nil {
		t.Fatalf("unmarshal report JSON: %v", err)
	}
	if sum.TotalRounds != 3 {
		t.Errorf("expected 3 rounds, got %d", sum.TotalRounds)
	}
	if sum.BestRoundLabel != "round-3-best" || sum.BestMedianMs != 25.0 {
		t.Errorf("expected best round 'round-3-best' at 25ms, got %q at %.3f", sum.BestRoundLabel, sum.BestMedianMs)
	}
	if sum.CumulativeSpeedup != 4.0 {
		t.Errorf("expected cumulative speedup 4.0x, got %.4fx", sum.CumulativeSpeedup)
	}
	if sum.RevertedRounds != 1 {
		t.Errorf("expected 1 reverted round, got %d", sum.RevertedRounds)
	}

	// Markdown output check.
	var outMD bytes.Buffer
	code = runBenchWithIO([]string{"report", "--ledger", ledgerPath, "--format", "md"}, &outMD, &errOut)
	if code != 0 || !strings.Contains(outMD.String(), "round-3-best") {
		t.Fatalf("markdown report failed: code=%d out=%s", code, outMD.String())
	}
}
