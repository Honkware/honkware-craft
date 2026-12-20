package bench

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Honkware/lilskil/internal/output"
)

var (
	codeExts = map[string]struct{}{
		".c": {}, ".cc": {}, ".cpp": {}, ".cu": {}, ".cuh": {}, ".go": {}, ".h": {}, ".hpp": {},
		".java": {}, ".js": {}, ".jsx": {}, ".kt": {}, ".mjs": {}, ".mojo": {}, ".py": {},
		".rb": {}, ".rs": {}, ".swift": {}, ".ts": {}, ".tsx": {}, ".zig": {},
	}
	skipDirs = map[string]struct{}{
		".git": {}, "target": {}, "node_modules": {}, "__pycache__": {}, ".venv": {}, "venv": {},
		"dist": {}, "build": {}, ".next": {}, ".mypy_cache": {}, ".pytest_cache": {}, ".ruff_cache": {},
		"vendor": {},
	}
	lockFiles = map[string]struct{}{
		"cargo.lock": {}, "package-lock.json": {}, "pnpm-lock.yaml": {}, "yarn.lock": {},
		"bun.lock": {}, "uv.lock": {}, "poetry.lock": {}, "go.sum": {},
	}
	testDirNames = map[string]struct{}{
		"test": {}, "tests": {}, "__tests__": {}, "spec": {}, "specs": {},
	}
	testFnPatterns = []*regexp.Regexp{
		regexp.MustCompile(`^\s*(?:async\s+)?def\s+test_[A-Za-z0-9_]+`),
		regexp.MustCompile(`^\s*#\[(?:tokio::|async_std::)?test(?:\s*\([^\)]*\))?\]`),
		regexp.MustCompile(`^\s*func\s+Test[A-Za-z0-9_]*\s*\(`),
		regexp.MustCompile(`^\s*(?:it|test)(?:\.only|\.skip)?\s*\(`),
	}
)

// RunBench is the exported CLI entrypoint for `lilskil bench` subcommands:
// roofline, bench, loc, report.
func RunBench(args []string) int {
	return runBenchWithIO(args, os.Stdout, os.Stderr)
}

func runBenchWithIO(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "bench: usage: bench <roofline|bench|loc|report> [flags]")
		return 2
	}
	sub := strings.ToLower(strings.TrimSpace(args[0]))
	rest := args[1:]
	switch sub {
	case "roofline":
		return runRoofline(rest, stdout, stderr)
	case "bench":
		return runMicrobench(rest, stdout, stderr)
	case "loc":
		return runLOC(rest, stdout, stderr)
	case "report":
		return runReport(rest, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "bench: unknown subcommand %q (supported: roofline, bench, loc, report)\n", sub)
		return 2
	}
}

// ============================================================================
// 1. ROOFLINE SUBCOMMAND
// ============================================================================

// RooflineResult captures hardware capabilities, optional STREAM bandwidth, and analytical floors.
type RooflineResult struct {
	OK                   bool               `json:"ok"`
	Tool                 string             `json:"tool"`
	OS                   string             `json:"os"`
	Arch                 string             `json:"arch"`
	CPUModel             string             `json:"cpu_model"`
	LogicalCores         int                `json:"logical_cores"`
	ActiveThreads        int                `json:"active_threads"`
	EstimatedGHz         float64            `json:"estimated_ghz"`
	RAMGB                float64            `json:"ram_gb,omitempty"`
	SIMDFlags            []string           `json:"simd_flags,omitempty"`
	CachesKB             map[string]float64 `json:"caches_kb,omitempty"`
	WorkloadBytes        int64              `json:"workload_bytes"`
	MeasuredBW           bool               `json:"measured_bw"`
	CopyGBs              float64            `json:"copy_gb_s,omitempty"`
	TriadGBs             float64            `json:"triad_gb_s,omitempty"`
	EffectiveBWGBs       float64            `json:"effective_bw_gb_s"`
	PeakFP64GFLOPs       float64            `json:"peak_fp64_gflops"`
	DRAMFloorMs          float64            `json:"dram_floor_ms"`
	RidgePointFlopsPerBy float64            `json:"ridge_point_flops_per_byte"`
}

func runRoofline(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("bench roofline", flag.ContinueOnError)
	fs.SetOutput(stderr)

	measureBW := fs.Bool("measure-bw", false, "Run native Go STREAM copy/triad memory bandwidth benchmark")
	bytesFlag := fs.Int64("bytes", 64*1024*1024, "Working set size in bytes")
	threadsFlag := fs.Int("threads", runtime.NumCPU(), "Number of threads/goroutines")
	format := fs.String("format", "text", "Output format: text, json")
	jsonFlag := fs.Bool("json", false, "Shortcut for --format json")

	if err := fs.Parse(args); err != nil {
		return 2
	}

	effFormat := strings.ToLower(strings.TrimSpace(*format))
	if *jsonFlag {
		effFormat = "json"
	}
	threads := *threadsFlag
	if threads <= 0 {
		threads = runtime.NumCPU()
	}
	workloadBytes := *bytesFlag
	if workloadBytes <= 0 {
		workloadBytes = 64 * 1024 * 1024
	}

	res := computeRoofline(workloadBytes, threads, *measureBW)

	if effFormat == "json" {
		_ = output.WriteJSON(stdout, res) // best-effort: stdout/temp I/O
	} else {
		fmt.Fprintf(stdout, "Roofline Hardware Profile (%s/%s)\n", res.OS, res.Arch)
		fmt.Fprintf(stdout, "  CPU:            %s (%d logical cores, %d active threads, ~%.2f GHz)\n",
			res.CPUModel, res.LogicalCores, res.ActiveThreads, res.EstimatedGHz)
		if res.RAMGB > 0 {
			fmt.Fprintf(stdout, "  RAM:            %.2f GB\n", res.RAMGB)
		}
		if len(res.SIMDFlags) > 0 {
			fmt.Fprintf(stdout, "  SIMD:           %s\n", strings.Join(res.SIMDFlags, ", "))
		}
		if res.MeasuredBW {
			fmt.Fprintf(stdout, "  STREAM Copy:    %.2f GB/s\n", res.CopyGBs)
			fmt.Fprintf(stdout, "  STREAM Triad:   %.2f GB/s\n", res.TriadGBs)
		}
		fmt.Fprintf(stdout, "  Effective BW:   %.2f GB/s\n", res.EffectiveBWGBs)
		fmt.Fprintf(stdout, "  Peak FP64:      %.2f GFLOP/s\n", res.PeakFP64GFLOPs)
		fmt.Fprintf(stdout, "  DRAM Floor:     %.3f ms (for %d bytes)\n", res.DRAMFloorMs, res.WorkloadBytes)
		fmt.Fprintf(stdout, "  Ridge Point:    %.2f FLOPs/byte\n", res.RidgePointFlopsPerBy)
	}
	return 0
}

func computeRoofline(workloadBytes int64, threads int, measureBW bool) RooflineResult {
	res := RooflineResult{
		OK:            true,
		Tool:          "bench-roofline",
		OS:            runtime.GOOS,
		Arch:          runtime.GOARCH,
		CPUModel:      runtime.GOARCH,
		LogicalCores:  runtime.NumCPU(),
		ActiveThreads: threads,
		EstimatedGHz:  3.0,
		CachesKB:      make(map[string]float64),
		WorkloadBytes: workloadBytes,
		MeasuredBW:    measureBW,
	}

	if runtime.GOOS == "linux" {
		probeLinuxHardware(&res)
	}

	// Estimate effective memory bandwidth if not measured.
	effBW := math.Min(float64(threads)*12.0, 80.0)
	if measureBW {
		copyGBs, triadGBs := measureStreamBW(workloadBytes, threads)
		res.CopyGBs = round2(copyGBs)
		res.TriadGBs = round2(triadGBs)
		if copyGBs > triadGBs {
			effBW = copyGBs
		} else {
			effBW = triadGBs
		}
		if effBW <= 0 {
			effBW = 1.0
		}
	}
	res.EffectiveBWGBs = round2(effBW)

	// Estimate peak FP64 GFLOP/s using SIMD lane width * 2 (FMA) * cores * GHz.
	flopsPerCycle := 4.0 // SSE2/NEON baseline (2 DP * 2 FMA)
	for _, f := range res.SIMDFlags {
		switch f {
		case "avx512f":
			flopsPerCycle = 16.0
		case "avx2":
			if flopsPerCycle < 8.0 {
				flopsPerCycle = 8.0
			}
		}
	}
	peakFP64 := float64(threads) * res.EstimatedGHz * flopsPerCycle
	res.PeakFP64GFLOPs = round2(peakFP64)
	res.DRAMFloorMs = round3((float64(workloadBytes) / (effBW * 1e9)) * 1000.0)
	res.RidgePointFlopsPerBy = round2(peakFP64 / effBW)
	return res
}

func probeLinuxHardware(res *RooflineResult) {
	interestingSIMD := []string{"avx512f", "avx2", "fma", "sse4_2", "neon", "asimd", "sve", "sve2"}
	if data, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		flagSet := make(map[string]struct{})
		for _, line := range strings.Split(string(data), "\n") {
			parts := strings.SplitN(line, ":", 2)
			if len(parts) != 2 {
				continue
			}
			k := strings.TrimSpace(parts[0])
			v := strings.TrimSpace(parts[1])
			switch k {
			case "model name":
				if res.CPUModel == runtime.GOARCH && v != "" {
					res.CPUModel = v
				}
			case "cpu MHz":
				if res.EstimatedGHz == 3.0 {
					if mhz, err := strconv.ParseFloat(v, 64); err == nil && mhz > 100 {
						res.EstimatedGHz = round2(mhz / 1000.0)
					}
				}
			case "flags", "Features":
				if len(flagSet) == 0 {
					for _, tok := range strings.Fields(strings.ToLower(v)) {
						flagSet[tok] = struct{}{}
					}
				}
			}
		}
		for _, f := range interestingSIMD {
			if _, ok := flagSet[f]; ok {
				res.SIMDFlags = append(res.SIMDFlags, f)
			}
		}
	}

	if data, err := os.ReadFile("/proc/meminfo"); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, "MemTotal:") {
				fields := strings.Fields(line)
				if len(fields) >= 2 {
					if kb, err := strconv.ParseFloat(fields[1], 64); err == nil {
						res.RAMGB = round2(kb / (1024.0 * 1024.0))
					}
				}
				break
			}
		}
	}

	cacheBase := "/sys/devices/system/cpu/cpu0/cache"
	if entries, err := os.ReadDir(cacheBase); err == nil {
		for _, e := range entries {
			if !strings.HasPrefix(e.Name(), "index") {
				continue
			}
			dir := filepath.Join(cacheBase, e.Name())
			lvlB, err1 := os.ReadFile(filepath.Join(dir, "level"))
			typeB, err2 := os.ReadFile(filepath.Join(dir, "type"))
			sizeB, err3 := os.ReadFile(filepath.Join(dir, "size"))
			if err1 != nil || err2 != nil || err3 != nil {
				continue
			}
			kb := parseSizeKB(string(sizeB))
			if kb <= 0 {
				continue
			}
			lvl := strings.TrimSpace(string(lvlB))
			ctype := strings.ToLower(strings.TrimSpace(string(typeB)))
			shortType := "u"
			if ctype == "data" {
				shortType = "d"
			} else if ctype == "instruction" {
				shortType = "i"
			}
			res.CachesKB[fmt.Sprintf("l%s_%s_kb", lvl, shortType)] = kb
		}
	}
}

func parseSizeKB(s string) float64 {
	s = strings.TrimSpace(strings.ToUpper(s))
	if s == "" {
		return 0
	}
	mult := 1.0
	switch {
	case strings.HasSuffix(s, "K"):
		s = strings.TrimSuffix(s, "K")
	case strings.HasSuffix(s, "M"):
		s = strings.TrimSuffix(s, "M")
		mult = 1024.0
	case strings.HasSuffix(s, "G"):
		s = strings.TrimSuffix(s, "G")
		mult = 1024.0 * 1024.0
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0
	}
	return v * mult
}

// measureStreamBW runs native Go STREAM Copy (a[i]=b[i]) and Triad (a[i]=b[i]+s*c[i])
// across `threads` goroutines on []float64 slices totaling ~totalBytes.
func measureStreamBW(totalBytes int64, threads int) (copyGBs, triadGBs float64) {
	if threads < 1 {
		threads = 1
	}
	// 3 arrays of float64 (8 bytes each) => 24 bytes per element.
	n := int(totalBytes / 24)
	if n < 4096 {
		n = 4096
	}
	a := make([]float64, n)
	b := make([]float64, n)
	c := make([]float64, n)
	for i := 0; i < n; i++ {
		b[i] = 1.5
		c[i] = 2.5
	}

	const scalar = 3.0
	const passes = 3
	var sink float64

	runParallel := func(fn func(start, end int)) time.Duration {
		t0 := time.Now()
		var wg sync.WaitGroup
		chunk := (n + threads - 1) / threads
		for t := 0; t < threads; t++ {
			lo := t * chunk
			if lo >= n {
				break
			}
			hi := lo + chunk
			if hi > n {
				hi = n
			}
			wg.Add(1)
			go func(s, e int) {
				defer wg.Done()
				fn(s, e)
			}(lo, hi)
		}
		wg.Wait()
		return time.Since(t0)
	}

	bestCopy := time.Duration(math.MaxInt64)
	for p := 0; p < passes; p++ {
		d := runParallel(func(s, e int) {
			for i := s; i < e; i++ {
				a[i] = b[i]
			}
		})
		if d < bestCopy {
			bestCopy = d
		}
		sink += a[p%n]
	}

	bestTriad := time.Duration(math.MaxInt64)
	for p := 0; p < passes; p++ {
		d := runParallel(func(s, e int) {
			for i := s; i < e; i++ {
				a[i] = b[i] + scalar*c[i]
			}
		})
		if d < bestTriad {
			bestTriad = d
		}
		sink += a[(p+1)%n]
	}
	_ = sink

	if bestCopy > 0 {
		copyGBs = (float64(n) * 2.0 * 8.0) / (bestCopy.Seconds() * 1e9)
	}
	if bestTriad > 0 {
		triadGBs = (float64(n) * 3.0 * 8.0) / (bestTriad.Seconds() * 1e9)
	}
	return copyGBs, triadGBs
}

// ============================================================================
// 2. BENCH SUBCOMMAND (Oracle-gated, Interleaved A/B/B/A, Bootstrap CI, Perm p)
// ============================================================================

// SeriesStats holds robust summary statistics for a single command series.
type SeriesStats struct {
	Runs      int       `json:"runs"`
	SamplesMs []float64 `json:"samples_ms"`
	MedianMs  float64   `json:"median_ms"`
	MinMs     float64   `json:"min_ms"`
	MaxMs     float64   `json:"max_ms"`
	MeanMs    float64   `json:"mean_ms"`
	P95Ms     float64   `json:"p95_ms"`
	IQRMs     float64   `json:"iqr_ms"`
	MADMs     float64   `json:"mad_ms"`
	CVPct     float64   `json:"cv_pct"`
	NoisyEnv  bool      `json:"noisy_env"`
	PeakRSSKB int64     `json:"peak_rss_kb"`
}

// ABComparison holds paired statistical comparison between baseline (A) and candidate (B).
type ABComparison struct {
	Speedup  float64 `json:"speedup"`
	DeltaPct float64 `json:"delta_pct"`
	CI95Low  float64 `json:"ci95_low"`
	CI95High float64 `json:"ci95_high"`
	PValue   float64 `json:"p_value"`
	Verdict  string  `json:"verdict"`
}

// LedgerRecord is the JSONL schema emitted and appended to --ledger.
type LedgerRecord struct {
	Timestamp    string        `json:"timestamp"`
	OK           bool          `json:"ok"`
	Tool         string        `json:"tool"`
	Label        string        `json:"label,omitempty"`
	Cmd          string        `json:"cmd"`
	BaselineCmd  string        `json:"baseline_cmd,omitempty"`
	OracleCmd    string        `json:"oracle_cmd,omitempty"`
	OraclePassed bool          `json:"oracle_passed"`
	Candidate    *SeriesStats  `json:"candidate,omitempty"`
	Baseline     *SeriesStats  `json:"baseline,omitempty"`
	Comparison   *ABComparison `json:"comparison,omitempty"`
	Error        string        `json:"error,omitempty"`
}

func runMicrobench(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("bench bench", flag.ContinueOnError)
	fs.SetOutput(stderr)

	baselineCmd := fs.String("baseline-cmd", "", "Baseline command (A) for interleaved A/B/B/A comparison")
	cmdStr := fs.String("cmd", "", "Candidate command (B) to benchmark")
	oracleCmd := fs.String("oracle-cmd", "", "Correctness oracle command run before timing")
	runs := fs.Int("runs", 7, "Number of timed runs")
	warmup := fs.Int("warmup", 1, "Number of warmup runs")
	ledgerPath := fs.String("ledger", "", "Path to JSONL ledger file to append results")
	label := fs.String("label", "", "Label for this benchmark round")
	format := fs.String("format", "text", "Output format: text, json")
	jsonFlag := fs.Bool("json", false, "Shortcut for --format json")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*cmdStr) == "" {
		fmt.Fprintln(stderr, "bench: --cmd is required")
		return 2
	}
	if *runs <= 0 {
		*runs = 7
	}
	if *warmup < 0 {
		*warmup = 0
	}
	effFormat := strings.ToLower(strings.TrimSpace(*format))
	if *jsonFlag {
		effFormat = "json"
	}

	rec := LedgerRecord{
		Timestamp:    time.Now().UTC().Format(time.RFC3339),
		Tool:         "bench",
		Label:        strings.TrimSpace(*label),
		Cmd:          *cmdStr,
		BaselineCmd:  strings.TrimSpace(*baselineCmd),
		OracleCmd:    strings.TrimSpace(*oracleCmd),
		OraclePassed: true,
	}

	// 1. Oracle correctness gate.
	if rec.OracleCmd != "" {
		if _, _, err := execTimedShell(rec.OracleCmd); err != nil {
			rec.OK = false
			rec.OraclePassed = false
			rec.Error = fmt.Sprintf("oracle failed: %v", err)
			emitBenchRecord(stdout, rec, effFormat)
			return 1
		}
	}

	// 2. Warmup runs.
	for i := 0; i < *warmup; i++ {
		if rec.BaselineCmd != "" {
			if _, _, err := execTimedShell(rec.BaselineCmd); err != nil {
				rec.OK = false
				rec.Error = fmt.Sprintf("baseline warmup failed: %v", err)
				emitBenchRecord(stdout, rec, effFormat)
				return 1
			}
		}
		if _, _, err := execTimedShell(rec.Cmd); err != nil {
			rec.OK = false
			rec.Error = fmt.Sprintf("candidate warmup failed: %v", err)
			emitBenchRecord(stdout, rec, effFormat)
			return 1
		}
	}

	// 3. Timed runs (interleaved A/B/B/A when baseline is provided).
	candSamples := make([]float64, *runs)
	var candPeakRSS int64
	var baseSamples []float64
	var basePeakRSS int64
	if rec.BaselineCmd != "" {
		baseSamples = make([]float64, *runs)
	}

	for i := 0; i < *runs; i++ {
		if rec.BaselineCmd == "" {
			ms, rss, err := execTimedShell(rec.Cmd)
			if err != nil {
				rec.OK = false
				rec.Error = fmt.Sprintf("candidate run %d failed: %v", i+1, err)
				emitBenchRecord(stdout, rec, effFormat)
				return 1
			}
			candSamples[i] = ms
			if rss > candPeakRSS {
				candPeakRSS = rss
			}
			continue
		}

		// Interleaved A/B/B/A order: even -> A then B, odd -> B then A.
		if i%2 == 0 {
			msA, rssA, err := execTimedShell(rec.BaselineCmd)
			if err != nil {
				rec.OK = false
				rec.Error = fmt.Sprintf("baseline run %d failed: %v", i+1, err)
				emitBenchRecord(stdout, rec, effFormat)
				return 1
			}
			baseSamples[i] = msA
			if rssA > basePeakRSS {
				basePeakRSS = rssA
			}

			msB, rssB, err := execTimedShell(rec.Cmd)
			if err != nil {
				rec.OK = false
				rec.Error = fmt.Sprintf("candidate run %d failed: %v", i+1, err)
				emitBenchRecord(stdout, rec, effFormat)
				return 1
			}
			candSamples[i] = msB
			if rssB > candPeakRSS {
				candPeakRSS = rssB
			}
		} else {
			msB, rssB, err := execTimedShell(rec.Cmd)
			if err != nil {
				rec.OK = false
				rec.Error = fmt.Sprintf("candidate run %d failed: %v", i+1, err)
				emitBenchRecord(stdout, rec, effFormat)
				return 1
			}
			candSamples[i] = msB
			if rssB > candPeakRSS {
				candPeakRSS = rssB
			}

			msA, rssA, err := execTimedShell(rec.BaselineCmd)
			if err != nil {
				rec.OK = false
				rec.Error = fmt.Sprintf("baseline run %d failed: %v", i+1, err)
				emitBenchRecord(stdout, rec, effFormat)
				return 1
			}
			baseSamples[i] = msA
			if rssA > basePeakRSS {
				basePeakRSS = rssA
			}
		}
	}

	candStats := ComputeSeriesStats(candSamples, candPeakRSS)
	rec.Candidate = &candStats

	if rec.BaselineCmd != "" {
		baseStats := ComputeSeriesStats(baseSamples, basePeakRSS)
		rec.Baseline = &baseStats
		comp := CompareAB(baseStats, candStats)
		rec.Comparison = &comp
	}
	rec.OK = true

	if strings.TrimSpace(*ledgerPath) != "" {
		if err := appendLedger(*ledgerPath, rec); err != nil {
			fmt.Fprintf(stderr, "bench: failed to append ledger %s: %v\n", *ledgerPath, err)
		}
	}

	emitBenchRecord(stdout, rec, effFormat)
	return 0
}

func execTimedShell(cmdLine string) (elapsedMs float64, peakRSSKB int64, err error) {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/C", cmdLine)
	} else {
		cmd = exec.Command("sh", "-c", cmdLine)
	}
	var stderrBuf bytes.Buffer
	cmd.Stdout = io.Discard
	cmd.Stderr = &stderrBuf

	start := time.Now()
	runErr := cmd.Run()
	elapsedMs = float64(time.Since(start).Nanoseconds()) / 1e6

	if cmd.ProcessState != nil {
		peakRSSKB = extractPeakRSSKB(cmd.ProcessState.SysUsage())
	}
	if runErr != nil {
		msg := strings.TrimSpace(stderrBuf.String())
		if msg != "" {
			return elapsedMs, peakRSSKB, fmt.Errorf("%w: %s", runErr, msg)
		}
		return elapsedMs, peakRSSKB, runErr
	}
	return elapsedMs, peakRSSKB, nil
}

// extractPeakRSSKB inspects ProcessState.SysUsage() via reflection for Maxrss
// so this file compiles cleanly on Unix and Windows without build-tag splits.
func extractPeakRSSKB(sysUsage any) int64 {
	if sysUsage == nil {
		return 0
	}
	v := reflect.ValueOf(sysUsage)
	if v.Kind() == reflect.Ptr {
		if v.IsNil() {
			return 0
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return 0
	}
	f := v.FieldByName("Maxrss")
	if !f.IsValid() {
		return 0
	}
	var raw int64
	switch f.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		raw = f.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		raw = int64(f.Uint())
	default:
		return 0
	}
	if raw <= 0 {
		return 0
	}
	if runtime.GOOS == "darwin" {
		return raw / 1024
	}
	return raw
}

// ComputeSeriesStats computes median, min, max, mean, p95, IQR, MAD, CV, and noisy_env flag.
func ComputeSeriesStats(samples []float64, peakRSSKB int64) SeriesStats {
	n := len(samples)
	if n == 0 {
		return SeriesStats{}
	}
	sorted := make([]float64, n)
	copy(sorted, samples)
	sort.Float64s(sorted)

	sum := 0.0
	for _, x := range sorted {
		sum += x
	}
	mean := sum / float64(n)
	med := percentileSorted(sorted, 50)
	q1 := percentileSorted(sorted, 25)
	q3 := percentileSorted(sorted, 75)
	p95 := percentileSorted(sorted, 95)

	absDevs := make([]float64, n)
	varSum := 0.0
	for i, x := range sorted {
		absDevs[i] = math.Abs(x - med)
		d := x - mean
		varSum += d * d
	}
	sort.Float64s(absDevs)
	mad := percentileSorted(absDevs, 50)

	stddev := 0.0
	if n > 1 {
		stddev = math.Sqrt(varSum / float64(n-1))
	}
	cvPct := 0.0
	if mean > 0 {
		cvPct = (stddev / mean) * 100.0
	}

	roundedSamples := make([]float64, n)
	for i, x := range samples {
		roundedSamples[i] = round3(x)
	}

	return SeriesStats{
		Runs:      n,
		SamplesMs: roundedSamples,
		MedianMs:  round3(med),
		MinMs:     round3(sorted[0]),
		MaxMs:     round3(sorted[n-1]),
		MeanMs:    round3(mean),
		P95Ms:     round3(p95),
		IQRMs:     round3(q3 - q1),
		MADMs:     round3(mad),
		CVPct:     round2(cvPct),
		NoisyEnv:  cvPct > 10.0,
		PeakRSSKB: peakRSSKB,
	}
}

// CompareAB computes speedup ratio, 95% bootstrap CI (1000 resamples), and exact/MC permutation p-value.
func CompareAB(base, cand SeriesStats) ABComparison {
	speedup := 1.0
	deltaPct := 0.0
	if cand.MedianMs > 0 && base.MedianMs > 0 {
		speedup = base.MedianMs / cand.MedianMs
		deltaPct = ((cand.MedianMs - base.MedianMs) / base.MedianMs) * 100.0
	}

	ciLow, ciHigh := bootstrapSpeedupCI(base.SamplesMs, cand.SamplesMs, 1000)
	pVal := pairedPermutationPValue(base.SamplesMs, cand.SamplesMs)

	verdict := "inconclusive"
	if base.NoisyEnv || cand.NoisyEnv {
		verdict = "noisy"
	} else if speedup > 1.0 && pVal < 0.05 && ciLow > 1.0 {
		verdict = "improved"
	} else if speedup < 1.0 && pVal < 0.05 && ciHigh < 1.0 {
		verdict = "regressed"
	}

	return ABComparison{
		Speedup:  round4(speedup),
		DeltaPct: round2(deltaPct),
		CI95Low:  round4(ciLow),
		CI95High: round4(ciHigh),
		PValue:   round4(pVal),
		Verdict:  verdict,
	}
}

func bootstrapSpeedupCI(base, cand []float64, resamples int) (low, high float64) {
	if len(base) == 0 || len(cand) == 0 {
		return 1.0, 1.0
	}
	rng := rand.New(rand.NewPCG(42, 1337))
	ratios := make([]float64, 0, resamples)
	bBuf := make([]float64, len(base))
	cBuf := make([]float64, len(cand))

	for r := 0; r < resamples; r++ {
		for i := range bBuf {
			bBuf[i] = base[rng.IntN(len(base))]
		}
		for i := range cBuf {
			cBuf[i] = cand[rng.IntN(len(cand))]
		}
		sort.Float64s(bBuf)
		sort.Float64s(cBuf)
		mb := percentileSorted(bBuf, 50)
		mc := percentileSorted(cBuf, 50)
		if mc > 0 {
			ratios = append(ratios, mb/mc)
		}
	}
	if len(ratios) == 0 {
		return 1.0, 1.0
	}
	sort.Float64s(ratios)
	return percentileSorted(ratios, 2.5), percentileSorted(ratios, 97.5)
}

func pairedPermutationPValue(base, cand []float64) float64 {
	n := min(len(base), len(cand))
	if n == 0 {
		return 1.0
	}
	diffs := make([]float64, n)
	obsSum := 0.0
	for i := 0; i < n; i++ {
		d := cand[i] - base[i]
		diffs[i] = d
		obsSum += d
	}
	obs := math.Abs(obsSum)
	if obs == 0 {
		return 1.0
	}

	// Exact Fisher paired sign-flip enumeration when 2^n <= 2048 (n <= 11).
	if n <= 11 {
		total := 1 << n
		extreme := 0
		for mask := 0; mask < total; mask++ {
			s := 0.0
			for i := 0; i < n; i++ {
				if (mask>>i)&1 == 1 {
					s -= diffs[i]
				} else {
					s += diffs[i]
				}
			}
			if math.Abs(s) >= obs-1e-12 {
				extreme++
			}
		}
		return float64(extreme) / float64(total)
	}

	// Monte-Carlo paired sign-flip permutation test for larger n.
	const perms = 2000
	rng := rand.New(rand.NewPCG(99, 2026))
	extreme := 0
	for p := 0; p < perms; p++ {
		s := 0.0
		for i := 0; i < n; i++ {
			if rng.IntN(2) == 1 {
				s -= diffs[i]
			} else {
				s += diffs[i]
			}
		}
		if math.Abs(s) >= obs-1e-12 {
			extreme++
		}
	}
	return float64(extreme+1) / float64(perms+1)
}

func appendLedger(path string, rec LedgerRecord) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	line, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	_, err = f.Write(append(line, '\n'))
	return err
}

func emitBenchRecord(w io.Writer, rec LedgerRecord, format string) {
	if format == "json" {
		_ = output.WriteJSON(w, rec) // best-effort: stdout/temp I/O
		return
	}
	if !rec.OK {
		fmt.Fprintf(w, "BENCH FAILED: %s\n", rec.Error)
		return
	}
	if rec.Label != "" {
		fmt.Fprintf(w, "Benchmark Round: %s\n", rec.Label)
	}
	if rec.Candidate != nil {
		c := rec.Candidate
		fmt.Fprintf(w, "  Candidate: median=%.3fms min=%.3fms p95=%.3fms IQR=%.3fms MAD=%.3fms CV=%.2f%% noisy=%v RSS=%dKB\n",
			c.MedianMs, c.MinMs, c.P95Ms, c.IQRMs, c.MADMs, c.CVPct, c.NoisyEnv, c.PeakRSSKB)
	}
	if rec.Baseline != nil {
		b := rec.Baseline
		fmt.Fprintf(w, "  Baseline:  median=%.3fms min=%.3fms p95=%.3fms IQR=%.3fms MAD=%.3fms CV=%.2f%% noisy=%v RSS=%dKB\n",
			b.MedianMs, b.MinMs, b.P95Ms, b.IQRMs, b.MADMs, b.CVPct, b.NoisyEnv, b.PeakRSSKB)
	}
	if rec.Comparison != nil {
		cmp := rec.Comparison
		fmt.Fprintf(w, "  A/B Result: speedup=%.4fx (%.2f%%) 95%% CI=[%.4fx, %.4fx] p=%.4f verdict=%s\n",
			cmp.Speedup, cmp.DeltaPct, cmp.CI95Low, cmp.CI95High, cmp.PValue, cmp.Verdict)
	}
}

// ============================================================================
// 3. LOC SUBCOMMAND (Source vs Test LOC + Test Erosion Guard)
// ============================================================================

// LOCCounts summarizes source and test file/line/function counts.
type LOCCounts struct {
	SourceFiles int `json:"source_files"`
	SourceLOC   int `json:"source_loc"`
	TestFiles   int `json:"test_files"`
	TestLOC     int `json:"test_loc"`
	TestFuncs   int `json:"test_funcs"`
}

// LOCReport compares working tree LOC against a git base ref.
type LOCReport struct {
	OK               bool       `json:"ok"`
	Tool             string     `json:"tool"`
	Repo             string     `json:"repo"`
	BaseRef          string     `json:"base_ref"`
	BaseAvailable    bool       `json:"base_available"`
	Current          LOCCounts  `json:"current"`
	Base             *LOCCounts `json:"base,omitempty"`
	SourceDelta      int        `json:"source_delta"`
	TestDelta        int        `json:"test_delta"`
	TestFuncDelta    int        `json:"test_func_delta"`
	TestDropped      bool       `json:"test_dropped"`
	StrictNoTestDrop bool       `json:"strict_no_test_drop"`
}

func runLOC(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("bench loc", flag.ContinueOnError)
	fs.SetOutput(stderr)

	baseRef := fs.String("base", "HEAD", "Git revision to compare against")
	repoDir := fs.String("repo", ".", "Repository directory")
	strictNoTestDrop := fs.Bool("strict-no-test-drop", false, "Exit 1 if test LOC decreased compared to --base")
	format := fs.String("format", "text", "Output format: text, json")
	jsonFlag := fs.Bool("json", false, "Shortcut for --format json")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	effFormat := strings.ToLower(strings.TrimSpace(*format))
	if *jsonFlag {
		effFormat = "json"
	}

	absRepo, err := filepath.Abs(*repoDir)
	if err != nil {
		fmt.Fprintf(stderr, "bench loc: %v\n", err)
		return 2
	}

	cur, err := countWorkingTreeLOC(absRepo)
	if err != nil {
		fmt.Fprintf(stderr, "bench loc: %v\n", err)
		return 1
	}

	rep := LOCReport{
		OK:               true,
		Tool:             "bench-loc",
		Repo:             absRepo,
		BaseRef:          *baseRef,
		Current:          cur,
		StrictNoTestDrop: *strictNoTestDrop,
	}

	if baseCounts, ok := countGitRefLOC(absRepo, *baseRef); ok {
		rep.BaseAvailable = true
		rep.Base = &baseCounts
		rep.SourceDelta = cur.SourceLOC - baseCounts.SourceLOC
		rep.TestDelta = cur.TestLOC - baseCounts.TestLOC
		rep.TestFuncDelta = cur.TestFuncs - baseCounts.TestFuncs
		rep.TestDropped = rep.TestDelta < 0
	}

	if rep.StrictNoTestDrop && rep.TestDropped {
		rep.OK = false
	}

	if effFormat == "json" {
		_ = output.WriteJSON(stdout, rep) // best-effort: stdout/temp I/O
	} else {
		fmt.Fprintf(stdout, "LOC Audit (%s vs %s)\n", rep.Repo, rep.BaseRef)
		fmt.Fprintf(stdout, "  Current: source=%d LOC (%d files), test=%d LOC (%d files, %d test funcs)\n",
			rep.Current.SourceLOC, rep.Current.SourceFiles, rep.Current.TestLOC, rep.Current.TestFiles, rep.Current.TestFuncs)
		if rep.BaseAvailable && rep.Base != nil {
			fmt.Fprintf(stdout, "  Base:    source=%d LOC (%d files), test=%d LOC (%d files, %d test funcs)\n",
				rep.Base.SourceLOC, rep.Base.SourceFiles, rep.Base.TestLOC, rep.Base.TestFiles, rep.Base.TestFuncs)
			fmt.Fprintf(stdout, "  Delta:   source=%+d LOC, test=%+d LOC, test_funcs=%+d (test_dropped=%v)\n",
				rep.SourceDelta, rep.TestDelta, rep.TestFuncDelta, rep.TestDropped)
		} else {
			fmt.Fprintf(stdout, "  Base:    unavailable (git ref %q not resolved)\n", rep.BaseRef)
		}
		if !rep.OK {
			fmt.Fprintf(stdout, "  FAIL:    test LOC dropped by %d under --strict-no-test-drop\n", -rep.TestDelta)
		}
	}

	if !rep.OK {
		return 1
	}
	return 0
}

func countWorkingTreeLOC(root string) (LOCCounts, error) {
	var counts LOCCounts
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if _, skip := skipDirs[name]; skip {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		if !isCountableCodeFile(rel) {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		loc, tfns := countContentLOC(data)
		if isTestFilePath(rel) {
			counts.TestFiles++
			counts.TestLOC += loc
			counts.TestFuncs += tfns
		} else {
			counts.SourceFiles++
			counts.SourceLOC += loc
		}
		return nil
	})
	return counts, err
}

func countGitRefLOC(repo, ref string) (LOCCounts, bool) {
	cmd := exec.Command("git", "-C", repo, "ls-tree", "-r", "--name-only", ref)
	out, err := cmd.Output()
	if err != nil {
		return LOCCounts{}, false
	}
	var counts LOCCounts
	for _, rel := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		rel = strings.TrimSpace(rel)
		if rel == "" || !isCountableCodeFile(rel) {
			continue
		}
		// Skip files inside ignored directories.
		skip := false
		for _, seg := range strings.Split(filepath.ToSlash(rel), "/") {
			if _, s := skipDirs[seg]; s {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		show := exec.Command("git", "-C", repo, "show", fmt.Sprintf("%s:%s", ref, rel))
		data, err := show.Output()
		if err != nil {
			continue
		}
		loc, tfns := countContentLOC(data)
		if isTestFilePath(rel) {
			counts.TestFiles++
			counts.TestLOC += loc
			counts.TestFuncs += tfns
		} else {
			counts.SourceFiles++
			counts.SourceLOC += loc
		}
	}
	return counts, true
}

func isCountableCodeFile(rel string) bool {
	base := strings.ToLower(filepath.Base(rel))
	if _, lock := lockFiles[base]; lock {
		return false
	}
	ext := strings.ToLower(filepath.Ext(base))
	_, ok := codeExts[ext]
	return ok
}

func isTestFilePath(rel string) bool {
	slash := strings.ToLower(filepath.ToSlash(rel))
	parts := strings.Split(slash, "/")
	for _, p := range parts[:len(parts)-1] {
		if _, ok := testDirNames[p]; ok {
			return true
		}
	}
	base := parts[len(parts)-1]
	return strings.HasSuffix(base, "_test.go") ||
		strings.HasPrefix(base, "test_") ||
		strings.Contains(base, "_test.") ||
		strings.Contains(base, ".test.") ||
		strings.Contains(base, ".spec.")
}

func countContentLOC(data []byte) (loc int, testFuncs int) {
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		loc++
		for _, pat := range testFnPatterns {
			if pat.MatchString(line) {
				testFuncs++
				break
			}
		}
	}
	return loc, testFuncs
}

// ============================================================================
// 4. REPORT SUBCOMMAND (JSONL Ledger Summary)
// ============================================================================

// ReportSummary summarizes a multi-round JSONL benchmark ledger.
type ReportSummary struct {
	OK                bool           `json:"ok"`
	Tool              string         `json:"tool"`
	Ledger            string         `json:"ledger"`
	TotalRounds       int            `json:"total_rounds"`
	BaselineMs        float64        `json:"baseline_ms"`
	BestRoundLabel    string         `json:"best_round_label"`
	BestRoundIndex    int            `json:"best_round_index"`
	BestMedianMs      float64        `json:"best_median_ms"`
	CumulativeSpeedup float64        `json:"cumulative_speedup"`
	RevertedRounds    int            `json:"reverted_rounds"`
	RevertedLabels    []string       `json:"reverted_labels,omitempty"`
	Rounds            []LedgerRecord `json:"rounds"`
}

func runReport(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("bench report", flag.ContinueOnError)
	fs.SetOutput(stderr)

	ledgerPath := fs.String("ledger", "", "Path to JSONL benchmark ledger")
	format := fs.String("format", "md", "Output format: md, text, json")
	jsonFlag := fs.Bool("json", false, "Shortcut for --format json")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*ledgerPath) == "" {
		fmt.Fprintln(stderr, "bench report: --ledger is required")
		return 2
	}
	effFormat := strings.ToLower(strings.TrimSpace(*format))
	if *jsonFlag {
		effFormat = "json"
	}

	summary, err := summarizeLedger(*ledgerPath)
	if err != nil {
		fmt.Fprintf(stderr, "bench report: %v\n", err)
		return 1
	}

	switch effFormat {
	case "json":
		_ = output.WriteJSON(stdout, summary) // best-effort: stdout/temp I/O
	case "text":
		fmt.Fprintf(stdout, "Benchmark Ledger Report: %s\n", summary.Ledger)
		fmt.Fprintf(stdout, "  Rounds:             %d\n", summary.TotalRounds)
		fmt.Fprintf(stdout, "  Baseline Median:    %.3f ms\n", summary.BaselineMs)
		fmt.Fprintf(stdout, "  Best Round:         #%d (%s): %.3f ms\n", summary.BestRoundIndex, summary.BestRoundLabel, summary.BestMedianMs)
		fmt.Fprintf(stdout, "  Cumulative Speedup: %.4fx\n", summary.CumulativeSpeedup)
		fmt.Fprintf(stdout, "  Reverted Rounds:    %d\n", summary.RevertedRounds)
	default: // md
		fmt.Fprintf(stdout, "# Benchmark Ledger Report\n\n")
		fmt.Fprintf(stdout, "- **Ledger:** `%s`\n", summary.Ledger)
		fmt.Fprintf(stdout, "- **Total Rounds:** %d\n", summary.TotalRounds)
		fmt.Fprintf(stdout, "- **Baseline Median:** `%.3f ms`\n", summary.BaselineMs)
		fmt.Fprintf(stdout, "- **Best Round:** `#%d` (%s) at `%.3f ms`\n", summary.BestRoundIndex, summary.BestRoundLabel, summary.BestMedianMs)
		fmt.Fprintf(stdout, "- **Cumulative Speedup:** `%.4fx`\n", summary.CumulativeSpeedup)
		fmt.Fprintf(stdout, "- **Reverted/Regressed Rounds:** %d\n\n", summary.RevertedRounds)
		fmt.Fprintf(stdout, "| # | Label | Candidate (ms) | Baseline (ms) | Speedup | Verdict |\n")
		fmt.Fprintf(stdout, "|---:|---|---:|---:|---:|---|\n")
		for i, r := range summary.Rounds {
			lbl := r.Label
			if lbl == "" {
				lbl = fmt.Sprintf("round-%d", i+1)
			}
			cMed := 0.0
			if r.Candidate != nil {
				cMed = r.Candidate.MedianMs
			}
			bMed := 0.0
			if r.Baseline != nil {
				bMed = r.Baseline.MedianMs
			}
			sp := 1.0
			verd := "single"
			if r.Comparison != nil {
				sp = r.Comparison.Speedup
				verd = r.Comparison.Verdict
			}
			fmt.Fprintf(stdout, "| %d | %s | %.3f | %.3f | %.4fx | %s |\n", i+1, lbl, cMed, bMed, sp, verd)
		}
	}
	return 0
}

func summarizeLedger(path string) (ReportSummary, error) {
	f, err := os.Open(path)
	if err != nil {
		return ReportSummary{}, err
	}
	defer f.Close()

	var rounds []LedgerRecord
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var rec LedgerRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			continue
		}
		rounds = append(rounds, rec)
	}
	if err := scanner.Err(); err != nil {
		return ReportSummary{}, err
	}
	if len(rounds) == 0 {
		return ReportSummary{}, errors.New("ledger contains no valid records")
	}

	baselineMs := 0.0
	for _, r := range rounds {
		if r.Baseline != nil && r.Baseline.MedianMs > 0 {
			baselineMs = r.Baseline.MedianMs
			break
		}
		if r.Candidate != nil && r.Candidate.MedianMs > 0 {
			baselineMs = r.Candidate.MedianMs
			break
		}
	}

	bestIdx := 0
	bestLabel := ""
	bestMed := math.MaxFloat64
	reverted := 0
	var revertedLabels []string

	for i, r := range rounds {
		lbl := r.Label
		if lbl == "" {
			lbl = fmt.Sprintf("round-%d", i+1)
		}
		if r.Candidate != nil && r.Candidate.MedianMs > 0 && r.Candidate.MedianMs < bestMed {
			bestMed = r.Candidate.MedianMs
			bestIdx = i + 1
			bestLabel = lbl
		}
		if r.Comparison != nil && (r.Comparison.Verdict == "regressed" || r.Comparison.Speedup < 1.0) {
			reverted++
			revertedLabels = append(revertedLabels, lbl)
		}
	}
	if bestMed == math.MaxFloat64 {
		bestMed = 0
	}
	cumSpeedup := 1.0
	if baselineMs > 0 && bestMed > 0 {
		cumSpeedup = baselineMs / bestMed
	}

	return ReportSummary{
		OK:                true,
		Tool:              "bench-report",
		Ledger:            path,
		TotalRounds:       len(rounds),
		BaselineMs:        round3(baselineMs),
		BestRoundLabel:    bestLabel,
		BestRoundIndex:    bestIdx,
		BestMedianMs:      round3(bestMed),
		CumulativeSpeedup: round4(cumSpeedup),
		RevertedRounds:    reverted,
		RevertedLabels:    revertedLabels,
		Rounds:            rounds,
	}, nil
}

// ============================================================================
// Math helpers
// ============================================================================

func percentileSorted(sorted []float64, p float64) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n == 1 {
		return sorted[0]
	}
	rank := (p / 100.0) * float64(n-1)
	lo := int(math.Floor(rank))
	hi := int(math.Ceil(rank))
	if lo == hi {
		return sorted[lo]
	}
	frac := rank - float64(lo)
	return sorted[lo]*(1.0-frac) + sorted[hi]*frac
}

func medianUnsorted(vals []float64) float64 {
	cp := make([]float64, len(vals))
	copy(cp, vals)
	sort.Float64s(cp)
	return percentileSorted(cp, 50)
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round3(v float64) float64 { return math.Round(v*1000) / 1000 }
func round4(v float64) float64 { return math.Round(v*10000) / 10000 }
