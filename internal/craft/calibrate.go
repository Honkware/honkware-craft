package craft

import (
	"bytes"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/Honkware/lilskil/internal/output"
)

type calibrateReport struct {
	Repo       string         `json:"repo"`
	Manifests  []string       `json:"manifests"`
	CodeStyle  codeStyleStats `json:"code_style"`
	GitVoice   gitVoiceStats  `json:"git_voice"`
}

type codeStyleStats struct {
	FilesSampled    int            `json:"files_sampled"`
	TotalLines      int            `json:"total_lines"`
	CommentLines    int            `json:"comment_lines"`
	CommentDensity  float64        `json:"comment_density"`
	SnakeCaseHits   int            `json:"snake_case_hits"`
	CamelCaseHits   int            `json:"camel_case_hits"`
	DominantCasing  string         `json:"dominant_casing"`
	Extensions      map[string]int `json:"extensions"`
}

type gitVoiceStats struct {
	CommitsSampled     int      `json:"commits_sampled"`
	ConventionalRatio  float64  `json:"conventional_ratio"`
	BodyRatio          float64  `json:"body_ratio"`
	MedianSubjectLen   int      `json:"median_subject_len"`
	SampleSubjects     []string `json:"sample_subjects,omitempty"`
}

func probeManifests(root string) []string {
	candidates := []string{
		"go.mod", "Cargo.toml", "package.json", "pyproject.toml",
		"requirements.txt", "CMakeLists.txt", "Makefile", "plugin.json",
		"Gemfile", "pom.xml", "build.gradle",
	}
	var found []string
	for _, name := range candidates {
		if st, err := os.Stat(filepath.Join(root, name)); err == nil && !st.IsDir() {
			found = append(found, name)
		}
	}
	return found
}

func countCasingInText(src []byte) (snake, camel int) {
	n := len(src)
	i := 0
	for i < n {
		c := src[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' {
			start := i
			i++
			for i < n && ((src[i] >= 'a' && src[i] <= 'z') || (src[i] >= 'A' && src[i] <= 'Z') || (src[i] >= '0' && src[i] <= '9') || src[i] == '_') {
				i++
			}
			tok := src[start:i]
			if len(tok) < 4 || len(tok) > 48 {
				continue
			}
			hasUnder := false
			hasLower := false
			hasUpper := false
			for k := 1; k < len(tok)-1; k++ {
				if tok[k] == '_' {
					hasUnder = true
				}
			}
			for _, b := range tok {
				if b >= 'a' && b <= 'z' {
					hasLower = true
				} else if b >= 'A' && b <= 'Z' {
					hasUpper = true
				}
			}
			if hasUnder && hasLower && !hasUpper {
				snake++
			} else if !hasUnder && hasLower && hasUpper && tok[0] >= 'a' && tok[0] <= 'z' {
				camel++
			}
		} else {
			i++
		}
	}
	return snake, camel
}

func probeCodeStyle(root string, maxFiles int) codeStyleStats {
	type fpath struct {
		abs string
		ext string
	}
	var files []fpath
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error { // best-effort: non-fatal walk/scan
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != root && (auditSkipDirs[d.Name()] || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if !codeExts[ext] {
			return nil
		}
		files = append(files, fpath{abs: path, ext: ext})
		return nil
	})
	sort.Slice(files, func(i, j int) bool { return files[i].abs < files[j].abs })
	if len(files) > maxFiles {
		files = files[:maxFiles]
	}

	stats := codeStyleStats{
		Extensions: make(map[string]int),
	}
	if len(files) == 0 {
		stats.DominantCasing = "unknown"
		return stats
	}

	type fileRes struct {
		ext      string
		lines    int
		comments int
		snake    int
		camel    int
	}
	results := make([]fileRes, len(files))
	valid := make([]bool, len(files))

	workers := runtime.NumCPU()
	if workers > len(files) {
		workers = len(files)
	}
	if workers < 1 {
		workers = 1
	}
	jobs := make(chan int, len(files))
	for i := range files {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for idx := range jobs {
				fp := files[idx]
				raw, err := output.ReadFilePooled(fp.abs)
				if err != nil {
					continue
				}
				probe := min(len(raw), 512)
				if bytes.IndexByte(raw[:probe], 0) >= 0 {
					continue
				}
				isHash := fp.ext == ".py"
				lines := strings.Split(string(raw), "\n")
				cLines := 0
				for _, l := range lines {
					t := strings.TrimSpace(l)
					if isHash {
						if strings.HasPrefix(t, "#") {
							cLines++
						}
					} else {
						if strings.HasPrefix(t, "//") || strings.HasPrefix(t, "/*") || strings.HasPrefix(t, "*") {
							cLines++
						}
					}
				}
				_, masked := extractCommentsAndMasked(raw, isHash)
				sn, cm := countCasingInText(masked)
				results[idx] = fileRes{
					ext:      fp.ext,
					lines:    len(lines),
					comments: cLines,
					snake:    sn,
					camel:    cm,
				}
				valid[idx] = true
			}
		}()
	}
	wg.Wait()

	for i, r := range results {
		if !valid[i] {
			continue
		}
		stats.FilesSampled++
		stats.TotalLines += r.lines
		stats.CommentLines += r.comments
		stats.SnakeCaseHits += r.snake
		stats.CamelCaseHits += r.camel
		stats.Extensions[r.ext]++
	}
	if stats.TotalLines > 0 {
		stats.CommentDensity = math.Round((float64(stats.CommentLines)/float64(stats.TotalLines))*10000) / 10000
	}
	switch {
	case stats.SnakeCaseHits == 0 && stats.CamelCaseHits == 0:
		stats.DominantCasing = "unknown"
	case stats.SnakeCaseHits > stats.CamelCaseHits*2:
		stats.DominantCasing = "snake_case"
	case stats.CamelCaseHits > stats.SnakeCaseHits*2:
		stats.DominantCasing = "camelCase"
	default:
		stats.DominantCasing = "mixed"
	}
	return stats
}

func isConventionalSubject(s string) bool {
	colon := strings.IndexByte(s, ':')
	if colon <= 0 || colon > 28 {
		return false
	}
	head := s[:colon]
	if idx := strings.IndexByte(head, '('); idx > 0 && strings.HasSuffix(head, ")") {
		head = head[:idx]
	}
	head = strings.TrimSuffix(head, "!")
	switch strings.ToLower(head) {
	case "feat", "fix", "chore", "docs", "refactor", "test", "perf", "ci", "build", "style", "revert":
		return true
	}
	return false
}

func probeGitVoice(root string, limit int) gitVoiceStats {
	var gv gitVoiceStats
	rc, out := runGit(root, "log", "-n", strconv.Itoa(limit), "--format=%s%x1f%b%x1e")
	if rc != 0 {
		return gv
	}
	var subjLens []int
	convCount := 0
	bodyCount := 0
	for _, rec := range strings.Split(out, "\x1e") {
		rec = strings.TrimSpace(rec)
		if rec == "" {
			continue
		}
		parts := strings.SplitN(rec, "\x1f", 2)
		subj := strings.TrimSpace(parts[0])
		body := ""
		if len(parts) > 1 {
			body = strings.TrimSpace(parts[1])
		}
		if subj == "" {
			continue
		}
		gv.CommitsSampled++
		subjLens = append(subjLens, len(subj))
		if isConventionalSubject(subj) {
			convCount++
		}
		if body != "" {
			bodyCount++
		}
		if len(gv.SampleSubjects) < 5 {
			gv.SampleSubjects = append(gv.SampleSubjects, subj)
		}
	}
	if gv.CommitsSampled > 0 {
		gv.ConventionalRatio = math.Round((float64(convCount)/float64(gv.CommitsSampled))*1000) / 1000
		gv.BodyRatio = math.Round((float64(bodyCount)/float64(gv.CommitsSampled))*1000) / 1000
		sort.Ints(subjLens)
		gv.MedianSubjectLen = subjLens[len(subjLens)/2]
	}
	return gv
}

// RunCalibrate executes `lilskil calibrate` to profile repo manifests, code style, and commit voice.
func RunCalibrate(args []string) int {
	repoDir := "."
	commits := 30
	maxFiles := 200
	format := "text"

	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-h" || a == "--help":
			fmt.Println("usage: lilskil calibrate [--repo DIR] [--commits N] [--max-files N] [--format text|json] [--json]")
			return 0
		case a == "--repo" && i+1 < len(args):
			i++
			repoDir = args[i]
		case strings.HasPrefix(a, "--repo="):
			repoDir = strings.TrimPrefix(a, "--repo=")
		case a == "--commits" && i+1 < len(args):
			i++
			if v, err := strconv.Atoi(args[i]); err == nil && v > 0 {
				commits = v
			}
		case strings.HasPrefix(a, "--commits="):
			if v, err := strconv.Atoi(strings.TrimPrefix(a, "--commits=")); err == nil && v > 0 {
				commits = v
			}
		case a == "--max-files" && i+1 < len(args):
			i++
			if v, err := strconv.Atoi(args[i]); err == nil && v > 0 {
				maxFiles = v
			}
		case strings.HasPrefix(a, "--max-files="):
			if v, err := strconv.Atoi(strings.TrimPrefix(a, "--max-files=")); err == nil && v > 0 {
				maxFiles = v
			}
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

	var rep calibrateReport
	rep.Repo = absRepo
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		rep.Manifests = probeManifests(absRepo)
	}()
	go func() {
		defer wg.Done()
		rep.CodeStyle = probeCodeStyle(absRepo, maxFiles)
	}()
	go func() {
		defer wg.Done()
		rep.GitVoice = probeGitVoice(absRepo, commits)
	}()
	wg.Wait()

	if format == "json" {
		_ = output.WriteJSON(os.Stdout, rep) // best-effort: stdout/temp I/O
		return 0
	}

	fmt.Printf("# calibrate: %s\n", rep.Repo)
	fmt.Printf("  manifests: %s\n", strings.Join(rep.Manifests, ", "))
	fmt.Printf("  code_style: %d files | %d lines | comment_density=%.2f%% | casing=%s (snake=%d, camel=%d)\n",
		rep.CodeStyle.FilesSampled, rep.CodeStyle.TotalLines, rep.CodeStyle.CommentDensity*100,
		rep.CodeStyle.DominantCasing, rep.CodeStyle.SnakeCaseHits, rep.CodeStyle.CamelCaseHits)
	fmt.Printf("  git_voice: %d commits | conventional=%.0f%% | body=%.0f%% | median_subject=%d chars\n",
		rep.GitVoice.CommitsSampled, rep.GitVoice.ConventionalRatio*100,
		rep.GitVoice.BodyRatio*100, rep.GitVoice.MedianSubjectLen)
	return 0
}
