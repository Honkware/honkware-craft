package stack

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Honkware/lilskil/internal/output"
)

const probeTimeout = 2 * time.Second

var skipDirs = map[string]bool{
	".git": true, ".hg": true, ".svn": true, "node_modules": true,
	"vendor": true, "dist": true, "build": true, "target": true,
	".venv": true, "venv": true, "__pycache__": true, ".mypy_cache": true,
	".pytest_cache": true, ".ruff_cache": true, ".next": true, ".nuxt": true,
	"coverage": true,
}

type toolSpec struct {
	Name string
	Args []string
}

// toolchainSpecs lists all local toolchains probed concurrently.
var toolchainSpecs = []toolSpec{
	{"go", []string{"version"}},
	{"rustc", []string{"--version"}},
	{"cargo", []string{"--version"}},
	{"python3", []string{"--version"}},
	{"uv", []string{"--version"}},
	{"node", []string{"--version"}},
	{"npm", []string{"--version"}},
	{"pnpm", []string{"--version"}},
	{"bun", []string{"--version"}},
	{"git", []string{"--version"}},
	{"gh", []string{"--version"}},
	{"rg", []string{"--version"}},
	{"docker", []string{"--version"}},
	{"gcc", []string{"--version"}},
	{"cmake", []string{"--version"}},
	{"make", []string{"--version"}},
	{"java", []string{"-version"}},
	{"zig", []string{"version"}},
	{"playwright", nil},
	{"ruff", []string{"--version"}},
	{"sqlite3", []string{"--version"}},
}

var (
	versionRe   = regexp.MustCompile(`(\d+\.\d+(?:\.\d+)?)`)
	pep508Re    = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._-]*)(?:\[[^\]]*\])?(.*)$`)
	goModVerRe  = regexp.MustCompile(`(?m)^go\s+(\S+)`)
	goReqLineRe = regexp.MustCompile(`(?m)^\s*(?:require\s+)?([^\s/]+(?:/[^\s]+)+)\s+(v\S+)`)
	pyLegacyV1  = regexp.MustCompile(`(?:<\s*2(?:\.0+)?\b|==\s*1(?:\.\d+)*\b|~~?=\s*1\.|<=\s*1(?:\.\d+)*\b)`)
)

// ToolInfo holds probe results for a single local binary.
type ToolInfo struct {
	Installed bool   `json:"installed"`
	Version   string `json:"version,omitempty"`
	Path      string `json:"path,omitempty"`
	Raw       string `json:"raw,omitempty"`
}

// GPUInfo describes a detected GPU device.
type GPUInfo struct {
	Name   string `json:"name"`
	VRAMMB int    `json:"vram_mb,omitempty"`
}

// HardwareInfo holds host OS, CPU, RAM, and GPU metadata.
type HardwareInfo struct {
	OS             string    `json:"os"`
	Arch           string    `json:"arch"`
	CPUCores       int       `json:"cpu_cores"`
	RAMTotalGB     float64   `json:"ram_total_gb,omitempty"`
	RAMAvailableGB float64   `json:"ram_available_gb,omitempty"`
	GPUPresent     bool      `json:"gpu_present"`
	GPUs           []GPUInfo `json:"gpus,omitempty"`
}

// ManifestInfo describes a detected repository manifest.
type ManifestInfo struct {
	Ecosystem    string            `json:"ecosystem"`
	Manifest     string            `json:"manifest"`
	Lockfile     string            `json:"lockfile,omitempty"`
	Version      string            `json:"version,omitempty"`
	Module       string            `json:"module,omitempty"`
	TypeScript   bool              `json:"typescript,omitempty"`
	Dependencies map[string]string `json:"dependencies,omitempty"`
}

// RepoInfo summarizes detected manifests and classification for a repository.
type RepoInfo struct {
	Repo           string                  `json:"repo"`
	Classification string                  `json:"classification"`
	PrimaryStack   string                  `json:"primary_stack,omitempty"`
	Manifests      map[string]ManifestInfo `json:"manifests"`
	Summary        string                  `json:"summary"`
}

// ProbeResult is the top-level payload for default probe mode.
type ProbeResult struct {
	Repo            string                  `json:"repo"`
	Classification  string                  `json:"classification"`
	PrimaryStack    string                  `json:"primary_stack,omitempty"`
	Manifests       map[string]ManifestInfo `json:"manifests"`
	Summary         string                  `json:"summary"`
	ProbeDurationMS float64                 `json:"probe_duration_ms"`
	Hardware        HardwareInfo            `json:"hardware"`
	Toolchains      map[string]ToolInfo     `json:"toolchains"`
}

// DepFinding describes a single deprecated or bloated dependency finding.
type DepFinding struct {
	Manifest    string `json:"manifest"`
	Ecosystem   string `json:"ecosystem"`
	Package     string `json:"package"`
	Spec        string `json:"spec"`
	Section     string `json:"section"`
	Reason      string `json:"reason"`
	Replacement string `json:"replacement"`
}

// DepAuditResult is the top-level payload for --audit-deps mode.
type DepAuditResult struct {
	Target           string       `json:"target"`
	ManifestsScanned []string     `json:"manifests_scanned"`
	FindingsCount    int          `json:"findings_count"`
	Findings         []DepFinding `json:"findings"`
}

// ParetoAxes captures the 6 Pareto scoring axes (each 0..10).
type ParetoAxes struct {
	ColdStartPortability  float64 `json:"cold_start_portability"`
	RuntimeThroughput     float64 `json:"runtime_throughput"`
	EcosystemFit          float64 `json:"ecosystem_fit"`
	MaintenanceComplexity float64 `json:"maintenance_complexity"`
	MemoryFootprint       float64 `json:"memory_footprint"`
	AgentFriendliness     float64 `json:"agent_friendliness"`
}

// ScoredStack represents a candidate stack evaluated across all 6 Pareto axes.
type ScoredStack struct {
	ID                  string     `json:"id"`
	Name                string     `json:"name"`
	Language            string     `json:"language"`
	EditionOrRuntime    string     `json:"edition_or_runtime"`
	TotalScore          float64    `json:"total_score"`
	MaxScore            float64    `json:"max_score"`
	Axes                ParetoAxes `json:"axes"`
	MinimalLibraries    []string   `json:"minimal_libraries"`
	Storage             string     `json:"storage"`
	UILayer             string     `json:"ui_layer,omitempty"`
	RejectedLegacyTraps []string   `json:"rejected_legacy_traps"`
	HandoffNotes        string     `json:"handoff_notes"`
}

// RecommendResult is the top-level payload for --recommend mode.
type RecommendResult struct {
	Query               string       `json:"query"`
	Archetype           string       `json:"archetype"`
	Constraints         []string     `json:"constraints"`
	UnknownConstraints  []string     `json:"unknown_constraints,omitempty"`
	PrecedenceNote      string       `json:"precedence_note"`
	RepoContext         *RepoInfo    `json:"repo_context,omitempty"`
	ProbeDurationMS     float64      `json:"probe_duration_ms"`
	Hardware            HardwareInfo `json:"hardware"`
	OptimalStack        ScoredStack  `json:"optimal_stack"`
	RunnerUp            ScoredStack  `json:"runner_up"`
	RejectedLegacyTraps []string     `json:"rejected_legacy_traps"`
}

type depReplacement struct {
	Reason      string
	Replacement string
}

var jsDeprecatedDeps = map[string]depReplacement{
	"moment":             {"Legacy mutable date library in maintenance mode with large bundle footprint", "Intl.DateTimeFormat / Temporal (or date-fns v4)"},
	"moment-timezone":    {"Heavy timezone bundle superseded by built-in IANA Intl support", "Intl.DateTimeFormat(..., { timeZone }) / Temporal.ZonedDateTime"},
	"lodash":             {"Redundant utility bundle superseded by ES2024+ built-ins", "Object.groupBy, structuredClone, Array.toSorted, Set methods"},
	"lodash-es":          {"Redundant utility dependency for primitives covered by stdlib JS", "Object.groupBy, structuredClone, Array.toSorted, Set methods"},
	"underscore":         {"Legacy utility library superseded by standard JavaScript array/object methods", "Native Array, Object.groupBy, and Map/Set primitives"},
	"axios":              {"Redundant HTTP wrapper now covered by native fetch and AbortSignal", "Native fetch + AbortSignal.timeout(ms)"},
	"node-fetch":         {"Unneeded polyfill in Node 22+ and modern runtimes with built-in fetch", "Native global fetch"},
	"isomorphic-fetch":   {"Legacy universal fetch shim superseded by standard fetch across runtimes", "Native global fetch"},
	"request":            {"Deprecated unmaintained HTTP client with known security/maintenance risk", "Native fetch + AbortSignal.timeout(ms)"},
	"react-scripts":      {"Unmaintained Create React App toolchain locked to legacy Webpack configs", "Vite 6+ (SPA), Astro 5+ (static), or Next 15+/TanStack Start (SSR)"},
	"create-react-app":   {"Deprecated scaffolding package that should not be added to dependencies", "Vite 6+, Astro 5+, or Next 15+/TanStack Start"},
	"webpack":            {"Heavy legacy bundler configuration superseded by Vite/Rolldown or Bun", "Vite 6+, esbuild, or Bun bundler"},
	"webpack-cli":        {"Legacy Webpack CLI bundler overhead", "Vite 6+ or Bun bundler"},
	"webpack-dev-server": {"Legacy Webpack dev server replaced by native ESM dev servers", "Vite dev server or Bun dev server"},
	"jest":               {"Slow CJS/Babel transform test runner compared to native Node/Bun/Vitest", "node --test (node:test), bun test, or Vitest"},
	"ts-jest":            {"Slow TypeScript transpilation layer over Jest", "node --test --experimental-strip-types, bun test, or Vitest"},
	"babel-jest":         {"Legacy Babel test transform pipeline", "Vitest or native node:test / bun test"},
	"enzyme":             {"Unmaintained React 16/17 test renderer incompatible with React 19", "@testing-library/react, Vitest Browser Mode, or Playwright"},
	"uuid":               {"Extra dependency for RFC 4122 v4 UUID generation built into Web Crypto", "crypto.randomUUID()"},
	"dotenv":             {"Unneeded dependency on Node 20.12+/22+ and Bun with native .env loading", "node --env-file=.env / process.loadEnvFile() or native Bun .env"},
}

var pyDeprecatedDeps = map[string]depReplacement{
	"requests":      {"Sync-only HTTP client lacking native async TaskGroup / HTTP2 support", "httpx (async + strict timeouts) or stdlib urllib.request"},
	"poetry":        {"Slow Python-based solver replaced by single-binary uv + PEP 621 lockfiles", "uv + PEP 621 pyproject.toml + uv.lock"},
	"poetry-core":   {"Poetry build backend tied to legacy Poetry workflow", "uv + hatchling (or maturin for Rust extensions)"},
	"black":         {"Separate Python formatter superseded by unified ruff format", "ruff format"},
	"flake8":        {"Slow plugin-heavy linter superseded by ruff check", "ruff check"},
	"isort":         {"Separate import sorter superseded by ruff check --select I", "ruff check --select I"},
	"pylint":        {"Slow legacy linter with high false-positive ceremony", "ruff check + pyright/mypy/ty"},
	"pkg-resources": {"Deprecated setuptools runtime resource lookup with heavy import overhead", "stdlib importlib.metadata"},
	"tomli":         {"Backport TOML parser unnecessary on Python 3.11+", "stdlib tomllib"},
	"toml":          {"Unmaintained legacy TOML package", "stdlib tomllib (read) / tomli-w (write)"},
	"nose":          {"Unmaintained Python test runner broken on modern Python", "pytest"},
	"nose2":         {"Legacy unittest wrapper superseded by pytest", "pytest"},
}

var goDeprecatedDeps = map[string]depReplacement{
	"github.com/pkg/errors":      {"Archived error wrapper superseded by Go stdlib errors and fmt %w", "stdlib errors.Join / errors.Is / errors.As / fmt.Errorf(\"%w\", err)"},
	"github.com/gorilla/mux":     {"Third-party router superseded by Go 1.22+ stdlib ServeMux path/method patterns", "stdlib net/http.ServeMux (\"GET /items/{id}\", r.PathValue)"},
	"github.com/dgrijalva/jwt-go": {"Unmaintained JWT library with unresolved security advisories", "github.com/golang-jwt/jwt/v5"},
	"github.com/satori/go.uuid":  {"Archived UUID package", "github.com/google/uuid or stdlib crypto/rand"},
}

var rustDeprecatedDeps = map[string]depReplacement{
	"lazy_static": {"Macro-based global init superseded by Rust 1.80+ stdlib LazyLock", "std::sync::LazyLock / std::sync::OnceLock"},
	"once_cell":   {"Mostly superseded by stdlib OnceLock / LazyLock in Rust 2024", "std::sync::OnceLock / std::sync::LazyLock"},
	"structopt":   {"Deprecated CLI derive crate merged into clap v4", "clap v4 (derive) or flat std::env::args_os() loop"},
	"failure":     {"Deprecated error crate with broken backtrace ergonomics", "thiserror v2 (libraries) / anyhow (binaries)"},
	"error-chain": {"Deprecated macro error boilerplate crate", "thiserror v2 (libraries) / anyhow (binaries)"},
	"atty":        {"Unmaintained TTY check crate (RUSTSEC-2021-0145)", "std::io::IsTerminal"},
	"ansi_term":   {"Unmaintained ANSI styling crate", "anstream or inline ANSI escapes"},
	"tempdir":     {"Deprecated temporary directory crate", "tempfile"},
}

var validConstraints = map[string]bool{
	"single-binary":   true,
	"offline":         true,
	"low-latency":     true,
	"web-ui":          true,
	"ml":              true,
	"cli":             true,
	"zero-deps":       true,
	"high-throughput": true,
	"rapid-prototype": true,
	"gpu":             true,
	"strict-csp":      true,
	"edge-deploy":     true,
}

type candidateSpec struct {
	ID                  string
	Name                string
	Language            string
	EditionOrRuntime    string
	Archetypes          []string
	RequiredTools       []string
	Base                ParetoAxes
	MinimalLibraries    []string
	Storage             string
	UILayer             string
	RejectedLegacyTraps []string
	HandoffNotes        string
}

var candidateStacks = []candidateSpec{
	{
		ID:               "go-cli-service",
		Name:             "Go (1.24+) Single-Binary CLI & High-Concurrency Service",
		Language:         "go",
		EditionOrRuntime: "Go 1.24+ (CGO_ENABLED=0)",
		Archetypes:       []string{"cli_devtools", "high_concurrency_apis", "local_first_sqlite"},
		RequiredTools:    []string{"go"},
		Base: ParetoAxes{
			ColdStartPortability:  9.8,
			RuntimeThroughput:     8.8,
			EcosystemFit:          9.5,
			MaintenanceComplexity: 9.5,
			MemoryFootprint:       8.9,
			AgentFriendliness:     9.7,
		},
		MinimalLibraries:    []string{"stdlib net/http ServeMux", "flag", "log/slog", "encoding/json"},
		Storage:             "SQLite WAL STRICT (modernc.org/sqlite) or Postgres (pgx)",
		RejectedLegacyTraps: []string{"github.com/pkg/errors instead of stdlib errors/%w", "github.com/gorilla/mux instead of Go 1.22+ ServeMux"},
		HandoffNotes:        "Build static CGO_ENABLED=0 binaries with stdlib net/http, log/slog, and explicit table-driven tests.",
	},
	{
		ID:               "rust-systems",
		Name:             "Rust (2024 Edition) Low-Latency Systems & Single-Binary CLI",
		Language:         "rust",
		EditionOrRuntime: "Rust 2024 (edition = \"2024\")",
		Archetypes:       []string{"low_latency_systems", "cli_devtools", "data_etl_analytics"},
		RequiredTools:    []string{"rustc", "cargo"},
		Base: ParetoAxes{
			ColdStartPortability:  9.9,
			RuntimeThroughput:     9.9,
			EcosystemFit:          9.1,
			MaintenanceComplexity: 7.4,
			MemoryFootprint:       9.9,
			AgentFriendliness:     8.7,
		},
		MinimalLibraries:    []string{"std::env::args_os() or clap v4", "memchr", "bytemuck", "blake3"},
		Storage:             "mmap WAL / flat SoA arena / SQLite WAL STRICT",
		RejectedLegacyTraps: []string{"lazy_static! / once_cell instead of std::sync::LazyLock", "Python/Node wrappers on microsecond hot paths"},
		HandoffNotes:        "Pin Rust 2024 edition, keep hot datapaths zero-alloc with contiguous arenas, and pair parsers with oracle tests.",
	},
	{
		ID:               "go-embedded-ui",
		Name:             "Go (1.24+) Server + Zero-Build Vanilla HTML/CSS/JS UI",
		Language:         "go+web",
		EditionOrRuntime: "Go 1.24+ + Interop 2026 Vanilla HTML5/CSS/ESM",
		Archetypes:       []string{"embedded_binary_ui"},
		RequiredTools:    []string{"go"},
		Base: ParetoAxes{
			ColdStartPortability:  9.9,
			RuntimeThroughput:     8.7,
			EcosystemFit:          9.6,
			MaintenanceComplexity: 9.4,
			MemoryFootprint:       9.2,
			AgentFriendliness:     9.6,
		},
		MinimalLibraries:    []string{"stdlib net/http", "embed.FS", "Vanilla @layer CSS + fetch + EventSource (SSE)"},
		Storage:             "SQLite WAL STRICT or in-memory ring buffer",
		UILayer:             "Zero-build Vanilla HTML5/CSS/JS via embed.FS (strict style-src 'self' CSP)",
		RejectedLegacyTraps: []string{"Webpack/CRA build pipelines for an embedded admin UI", "Inline style= attributes breaking strict CSP"},
		HandoffNotes:        "Serve embedded assets via go:embed FS with net/http.ServeMux and verify UI tokens via lilskil ui gate.",
	},
	{
		ID:               "rust-embedded-ui",
		Name:             "Rust (2024) Server + Zero-Build Vanilla HTML/CSS/JS UI",
		Language:         "rust+web",
		EditionOrRuntime: "Rust 2024 + Interop 2026 Vanilla HTML5/CSS/ESM",
		Archetypes:       []string{"embedded_binary_ui", "low_latency_systems"},
		RequiredTools:    []string{"rustc", "cargo"},
		Base: ParetoAxes{
			ColdStartPortability:  9.9,
			RuntimeThroughput:     9.7,
			EcosystemFit:          9.3,
			MaintenanceComplexity: 7.8,
			MemoryFootprint:       9.8,
			AgentFriendliness:     8.8,
		},
		MinimalLibraries:    []string{"axum or tiny_http", "include_str! / rust-embed", "Vanilla @layer CSS + fetch + SSE"},
		Storage:             "In-memory ring buffer / SQLite WAL STRICT",
		UILayer:             "Zero-build Vanilla HTML5/CSS/JS embedded at compile time",
		RejectedLegacyTraps: []string{"Bundling Electron or 200MB node_modules inside a Rust binary"},
		HandoffNotes:        "Embed static HTML/CSS/ESM at compile time and enforce strict CSP headers.",
	},
	{
		ID:               "ts-fullstack-web",
		Name:             "TypeScript (5.8+) Full-Stack Web (Vite / Next 15+ / Bun)",
		Language:         "typescript",
		EditionOrRuntime: "TypeScript 5.8+ / Node 22+ or Bun 1.2+ / React 19",
		Archetypes:       []string{"web_ui", "fullstack_web", "realtime_multiplayer"},
		RequiredTools:    []string{"node", "pnpm", "bun"},
		Base: ParetoAxes{
			ColdStartPortability:  7.2,
			RuntimeThroughput:     8.2,
			EcosystemFit:          9.6,
			MaintenanceComplexity: 8.6,
			MemoryFootprint:       6.8,
			AgentFriendliness:     9.2,
		},
		MinimalLibraries:    []string{"Vite 6+ or Next.js 15+", "React 19", "Tailwind v4 @theme", "zod", "biome"},
		Storage:             "Postgres (Drizzle / parameterized SQL) or SQLite WAL",
		UILayer:             "SSR/SPA HTML + Tailwind v4 OKLCH tokens + native <dialog>/popover",
		RejectedLegacyTraps: []string{"moment + lodash + axios + webpack + eslint/prettier sprawl"},
		HandoffNotes:        "Use native fetch, Intl, Biome for lint+format, and verify layout with lilskil ui gate.",
	},
	{
		ID:               "python-ml-data",
		Name:             "Python (3.12+) ML, AI & Columnar Data Stack (uv + ruff)",
		Language:         "python",
		EditionOrRuntime: "Python 3.12+ (uv + ruff)",
		Archetypes:       []string{"ml_ai_compute", "data_etl_analytics"},
		RequiredTools:    []string{"python3", "uv", "ruff"},
		Base: ParetoAxes{
			ColdStartPortability:  6.4,
			RuntimeThroughput:     8.6,
			EcosystemFit:          9.8,
			MaintenanceComplexity: 9.0,
			MemoryFootprint:       6.5,
			AgentFriendliness:     9.3,
		},
		MinimalLibraries:    []string{"polars", "duckdb", "httpx", "pydantic>=2 or msgspec", "torch/vllm"},
		Storage:             "Parquet / Arrow IPC / DuckDB / SQLite WAL STRICT",
		RejectedLegacyTraps: []string{"requests inside async def", "black + flake8 + isort instead of ruff", "poetry instead of uv"},
		HandoffNotes:        "Use uv + PEP 621 pyproject.toml + ruff, push columnar scans to Polars/DuckDB, and validate kernels with naive oracles.",
	},
	{
		ID:               "cpp-zig-kernel",
		Name:             "C++23 / Zig (0.14+) Bare-Metal Systems Kernel",
		Language:         "cpp",
		EditionOrRuntime: "C++23 (gcc/clang) or Zig 0.14+",
		Archetypes:       []string{"low_latency_systems", "ml_ai_compute"},
		RequiredTools:    []string{"gcc", "cmake", "zig"},
		Base: ParetoAxes{
			ColdStartPortability:  9.5,
			RuntimeThroughput:     9.9,
			EcosystemFit:          8.2,
			MaintenanceComplexity: 6.5,
			MemoryFootprint:       9.9,
			AgentFriendliness:     7.2,
		},
		MinimalLibraries:    []string{"std::span", "std::expected", "io_uring / epoll"},
		Storage:             "mmap ring / flat arena",
		RejectedLegacyTraps: []string{"Raw pointer pairs instead of std::span", "Deep virtual OOP hierarchies"},
		HandoffNotes:        "Use std::span, contiguous arena allocators, and validate custom SIMD/lock-free code against an oracle.",
	},
}

// RunProbe is the CLI entrypoint for stack probing, 6-axis recommendation, and dependency auditing.
func RunProbe(args []string) int {
	return runProbeWithWriter(args, os.Stdout, os.Stderr)
}

func runProbeWithWriter(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("stack-probe", flag.ContinueOnError)
	fs.SetOutput(stderr)

	repoFlag := fs.String("repo", ".", "Repository directory to inspect")
	recommendFlag := fs.String("recommend", "", "Project description for 6-axis Pareto stack recommendation")
	constraintsFlag := fs.String("constraints", "", "Comma-separated constraints (single-binary,offline,low-latency,web-ui,ml,cli)")
	auditDepsFlag := fs.String("audit-deps", "", "Repo directory or manifest file to audit for deprecated/bloated deps")
	formatFlag := fs.String("format", "md", "Output format: md, text, or json")
	jsonFlag := fs.Bool("json", false, "Emit JSON output (shorthand for --format json)")

	if err := fs.Parse(args); err != nil {
		return 2
	}

	fmtMode := strings.ToLower(strings.TrimSpace(*formatFlag))
	if *jsonFlag {
		fmtMode = "json"
	}
	if fmtMode != "md" && fmtMode != "text" && fmtMode != "json" {
		fmt.Fprintf(stderr, "ERROR: unsupported --format %q (expected md, text, or json)\n", fmtMode)
		return 2
	}

	if *auditDepsFlag != "" {
		absTarget, err := filepath.Abs(*auditDepsFlag)
		if err != nil {
			fmt.Fprintf(stderr, "ERROR: %v\n", err)
			return 2
		}
		if _, err := os.Stat(absTarget); err != nil {
			fmt.Fprintf(stderr, "ERROR: path does not exist: %s\n", absTarget)
			return 2
		}
		res := AuditDependencies(absTarget)
		if fmtMode == "json" {
			_ = output.WriteJSON(stdout, res) // best-effort: stdout/temp I/O
		} else {
			fmt.Fprintln(stdout, formatAuditReport(res, fmtMode))
		}
		return 0
	}

	absRepo, err := filepath.Abs(*repoFlag)
	if err != nil {
		fmt.Fprintf(stderr, "ERROR: %v\n", err)
		return 2
	}
	if _, err := os.Stat(absRepo); err != nil {
		fmt.Fprintf(stderr, "ERROR: repo directory does not exist: %s\n", absRepo)
		return 2
	}

	if *recommendFlag != "" {
		explicitRepo := false
		for _, a := range args {
			if a == "--repo" || strings.HasPrefix(a, "--repo=") {
				explicitRepo = true
				break
			}
		}
		repoArg := ""
		if explicitRepo {
			repoArg = absRepo
		}
		res := RecommendStack(*recommendFlag, *constraintsFlag, repoArg)
		if fmtMode == "json" {
			_ = output.WriteJSON(stdout, res) // best-effort: stdout/temp I/O
		} else {
			fmt.Fprintln(stdout, formatRecommendReport(res, fmtMode))
		}
		return 0
	}

	res := ProbeEnvironment(absRepo)
	if fmtMode == "json" {
		_ = output.WriteJSON(stdout, res) // best-effort: stdout/temp I/O
	} else {
		fmt.Fprintln(stdout, formatProbeReport(res, fmtMode))
	}
	return 0
}

// ProbeEnvironment concurrently probes local toolchains, hardware, and repository manifests.
func ProbeEnvironment(repoDir string) ProbeResult {
	start := time.Now()
	var (
		wg         sync.WaitGroup
		mu         sync.Mutex
		toolchains = make(map[string]ToolInfo, len(toolchainSpecs))
		hw         HardwareInfo
		repoInfo   RepoInfo
	)

	wg.Add(1)
	go func() {
		defer wg.Done()
		hw = ProbeHardware()
	}()

	if repoDir != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			repoInfo = InspectRepo(repoDir)
		}()
	}

	for _, spec := range toolchainSpecs {
		spec := spec
		wg.Add(1)
		go func() {
			defer wg.Done()
			info := probeSingleTool(spec)
			mu.Lock()
			toolchains[spec.Name] = info
			mu.Unlock()
		}()
	}

	wg.Wait()
	elapsedMS := math.Round(float64(time.Since(start).Microseconds())/10.0) / 100.0

	return ProbeResult{
		Repo:            repoInfo.Repo,
		Classification:  repoInfo.Classification,
		PrimaryStack:    repoInfo.PrimaryStack,
		Manifests:       repoInfo.Manifests,
		Summary:         repoInfo.Summary,
		ProbeDurationMS: elapsedMS,
		Hardware:        hw,
		Toolchains:      toolchains,
	}
}

func probeSingleTool(spec toolSpec) ToolInfo {
	binPath, err := exec.LookPath(spec.Name)
	if err != nil {
		return ToolInfo{Installed: false}
	}
	if len(spec.Args) == 0 {
		return ToolInfo{Installed: true, Path: binPath}
	}

	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, binPath, spec.Args...)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	runErr := cmd.Run()

	raw := strings.TrimSpace(outBuf.String())
	if raw == "" {
		raw = strings.TrimSpace(errBuf.String())
	}
	firstLine := ""
	if raw != "" {
		if idx := strings.IndexByte(raw, '\n'); idx >= 0 {
			firstLine = strings.TrimSpace(raw[:idx])
		} else {
			firstLine = raw
		}
	}

	ver := ""
	if m := versionRe.FindStringSubmatch(firstLine); len(m) > 1 {
		ver = m[1]
	} else if firstLine != "" {
		ver = firstLine
	}

	installed := runErr == nil || firstLine != ""
	if ctx.Err() == context.DeadlineExceeded {
		installed = false
		ver = ""
		firstLine = "timeout"
	}

	return ToolInfo{
		Installed: installed,
		Version:   ver,
		Path:      binPath,
		Raw:       firstLine,
	}
}

// ProbeHardware inspects host OS, CPU, RAM, and NVIDIA GPUs if present.
func ProbeHardware() HardwareInfo {
	hw := HardwareInfo{
		OS:       runtime.GOOS,
		Arch:     runtime.GOARCH,
		CPUCores: runtime.NumCPU(),
	}

	// Read /proc/meminfo on Linux
	if data, err := os.ReadFile("/proc/meminfo"); err == nil {
		var totalKB, availKB int64
		sc := bufio.NewScanner(bytes.NewReader(data))
		for sc.Scan() {
			line := sc.Text()
			if strings.HasPrefix(line, "MemTotal:") {
				fields := strings.Fields(line)
				if len(fields) >= 2 {
					totalKB, _ = strconv.ParseInt(fields[1], 10, 64)
				}
			} else if strings.HasPrefix(line, "MemAvailable:") {
				fields := strings.Fields(line)
				if len(fields) >= 2 {
					availKB, _ = strconv.ParseInt(fields[1], 10, 64)
				}
			}
		}
		if totalKB > 0 {
			hw.RAMTotalGB = math.Round(float64(totalKB)/(1024*1024)*100) / 100
		}
		if availKB > 0 {
			hw.RAMAvailableGB = math.Round(float64(availKB)/(1024*1024)*100) / 100
		}
	}

	// Check /dev/nvidia* device nodes
	if matches, err := filepath.Glob("/dev/nvidia*"); err == nil {
		for _, m := range matches {
			if filepath.Base(m) != "nvidiactl" {
				hw.GPUPresent = true
				break
			}
		}
	}

	// Query nvidia-smi if available
	if smiPath, err := exec.LookPath("nvidia-smi"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
		defer cancel()
		cmd := exec.CommandContext(ctx, smiPath, "--query-gpu=name,memory.total", "--format=csv,noheader,nounits")
		if out, err := cmd.Output(); err == nil {
			sc := bufio.NewScanner(bytes.NewReader(out))
			for sc.Scan() {
				parts := strings.Split(sc.Text(), ",")
				if len(parts) >= 1 && strings.TrimSpace(parts[0]) != "" {
					gpu := GPUInfo{Name: strings.TrimSpace(parts[0])}
					if len(parts) >= 2 {
						gpu.VRAMMB, _ = strconv.Atoi(strings.TrimSpace(parts[1]))
					}
					hw.GPUs = append(hw.GPUs, gpu)
				}
			}
			if len(hw.GPUs) > 0 {
				hw.GPUPresent = true
			}
		}
	}

	return hw
}

func collectSearchDirs(root string) []string {
	dirs := []string{root}
	lvl1Entries, err := os.ReadDir(root)
	if err != nil {
		return dirs
	}
	var lvl1 []string
	for _, e := range lvl1Entries {
		name := e.Name()
		if e.IsDir() && !skipDirs[name] && !strings.HasPrefix(name, ".") {
			p := filepath.Join(root, name)
			lvl1 = append(lvl1, p)
			dirs = append(dirs, p)
		}
	}
	for _, d1 := range lvl1 {
		entries, err := os.ReadDir(d1)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() && !skipDirs[name] && !strings.HasPrefix(name, ".") {
				dirs = append(dirs, filepath.Join(d1, name))
			}
		}
	}
	return dirs
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func relPosix(base, p string) string {
	rel, err := filepath.Rel(base, p)
	if err != nil {
		return filepath.Base(p)
	}
	return filepath.ToSlash(rel)
}

// InspectRepo detects repository manifests and classifies greenfield/brownfield/hybrid.
func InspectRepo(repoDir string) RepoInfo {
	searchDirs := collectSearchDirs(repoDir)
	manifests := make(map[string]ManifestInfo)

	// 1. Go (go.mod)
	for _, d := range searchDirs {
		p := filepath.Join(d, "go.mod")
		if fileExists(p) {
			info := ManifestInfo{
				Ecosystem: "go",
				Manifest:  relPosix(repoDir, p),
			}
			if raw, err := output.ReadFilePooled(p); err == nil {
				txt := string(raw)
				if m := goModVerRe.FindStringSubmatch(txt); len(m) > 1 {
					info.Version = m[1]
				}
				for _, ln := range strings.Split(txt, "\n") {
					if strings.HasPrefix(ln, "module ") {
						info.Module = strings.TrimSpace(strings.TrimPrefix(ln, "module "))
						break
					}
				}
			}
			if fileExists(filepath.Join(d, "go.sum")) {
				info.Lockfile = relPosix(repoDir, filepath.Join(d, "go.sum"))
			}
			manifests["go"] = info
			break
		}
	}

	// 2. Rust (Cargo.toml)
	for _, d := range searchDirs {
		p := filepath.Join(d, "Cargo.toml")
		if fileExists(p) {
			info := ManifestInfo{
				Ecosystem: "rust",
				Manifest:  relPosix(repoDir, p),
			}
			if raw, err := output.ReadFilePooled(p); err == nil {
				sections := parseSimpleTOML(string(raw))
				if ed := sections["package"]["edition"]; ed != "" {
					info.Version = ed
				} else if ed := sections["workspace.package"]["edition"]; ed != "" {
					info.Version = ed
				}
				deps := make(map[string]string)
				for _, sec := range []string{"dependencies", "workspace.dependencies"} {
					for k, v := range sections[sec] {
						if len(deps) < 35 {
							deps[k] = v
						}
					}
				}
				if len(deps) > 0 {
					info.Dependencies = deps
				}
			}
			for _, ld := range []string{d, repoDir} {
				if fileExists(filepath.Join(ld, "Cargo.lock")) {
					info.Lockfile = relPosix(repoDir, filepath.Join(ld, "Cargo.lock"))
					break
				}
			}
			manifests["rust"] = info
			break
		}
	}

	// 3. JS/TS (package.json)
	for _, d := range searchDirs {
		p := filepath.Join(d, "package.json")
		if fileExists(p) {
			info := ManifestInfo{
				Ecosystem: "js_ts",
				Manifest:  relPosix(repoDir, p),
			}
			if fileExists(filepath.Join(d, "tsconfig.json")) || fileExists(filepath.Join(repoDir, "tsconfig.json")) {
				info.TypeScript = true
			}
			for _, ld := range []string{d, repoDir} {
				for _, lf := range []string{"pnpm-lock.yaml", "bun.lock", "bun.lockb", "package-lock.json", "yarn.lock"} {
					if fileExists(filepath.Join(ld, lf)) {
						info.Lockfile = relPosix(repoDir, filepath.Join(ld, lf))
						break
					}
				}
				if info.Lockfile != "" {
					break
				}
			}
			if raw, err := output.ReadFilePooled(p); err == nil {
				var pj map[string]any
				if json.Unmarshal(raw, &pj) == nil {
					deps := make(map[string]string)
					for _, sec := range []string{"dependencies", "devDependencies"} {
						if block, ok := pj[sec].(map[string]any); ok {
							for k, v := range block {
								if len(deps) < 35 {
									deps[k] = fmt.Sprint(v)
								}
							}
						}
					}
					if len(deps) > 0 {
						info.Dependencies = deps
					}
				}
			}
			manifests["js_ts"] = info
			break
		}
	}

	// 4. Python (pyproject.toml / requirements.txt)
	var pyDir, reqDir string
	for _, d := range searchDirs {
		if pyDir == "" && fileExists(filepath.Join(d, "pyproject.toml")) {
			pyDir = d
		}
		if reqDir == "" && fileExists(filepath.Join(d, "requirements.txt")) {
			reqDir = d
		}
	}
	if pyDir != "" || reqDir != "" {
		basePy := pyDir
		if basePy == "" {
			basePy = reqDir
		}
		info := ManifestInfo{Ecosystem: "python"}
		deps := make(map[string]string)
		if pyDir != "" {
			p := filepath.Join(pyDir, "pyproject.toml")
			info.Manifest = relPosix(repoDir, p)
			if raw, err := output.ReadFilePooled(p); err == nil {
				sections := parseSimpleTOML(string(raw))
				if rp := sections["project"]["requires-python"]; rp != "" {
					info.Version = rp
				}
				for k, v := range parsePEP508Array(sections["project"]["dependencies"]) {
					deps[k] = v
				}
			}
		}
		if reqDir != "" {
			rp := filepath.Join(reqDir, "requirements.txt")
			if info.Manifest == "" {
				info.Manifest = relPosix(repoDir, rp)
			}
			if raw, err := output.ReadFilePooled(rp); err == nil {
				for k, v := range parsePEP508Lines(strings.Split(string(raw), "\n")) {
					deps[k] = v
				}
			}
		}
		for _, ld := range []string{basePy, repoDir} {
			for _, lf := range []string{"uv.lock", "poetry.lock"} {
				if fileExists(filepath.Join(ld, lf)) {
					info.Lockfile = relPosix(repoDir, filepath.Join(ld, lf))
					break
				}
			}
			if info.Lockfile != "" {
				break
			}
		}
		if len(deps) > 0 {
			info.Dependencies = deps
		}
		manifests["python"] = info
	}

	// 5. C/C++ (CMakeLists.txt)
	for _, d := range searchDirs {
		p := filepath.Join(d, "CMakeLists.txt")
		if fileExists(p) {
			manifests["cmake"] = ManifestInfo{
				Ecosystem: "cmake",
				Manifest:  relPosix(repoDir, p),
			}
			break
		}
	}

	ecosystems := make([]string, 0, len(manifests))
	for k := range manifests {
		ecosystems = append(ecosystems, k)
	}
	sort.Strings(ecosystems)

	classification := "greenfield"
	primaryStack := ""
	if len(ecosystems) == 1 {
		classification = "brownfield"
		primaryStack = ecosystems[0]
	} else if len(ecosystems) >= 2 {
		classification = "hybrid"
		primaryStack = ecosystems[0]
	}

	summaryParts := []string{classification}
	if primaryStack != "" {
		summaryParts = append(summaryParts, primaryStack)
		m := manifests[primaryStack]
		if m.Version != "" {
			summaryParts = append(summaryParts, "ver "+m.Version)
		}
		if m.Lockfile != "" {
			summaryParts = append(summaryParts, m.Lockfile)
		}
	}

	return RepoInfo{
		Repo:           repoDir,
		Classification: classification,
		PrimaryStack:   primaryStack,
		Manifests:      manifests,
		Summary:        strings.Join(summaryParts, " "),
	}
}

// parseSimpleTOML extracts section -> key -> raw value (including multiline arrays) from TOML files.
func parseSimpleTOML(content string) map[string]map[string]string {
	sections := make(map[string]map[string]string)
	curSec := ""
	sections[curSec] = make(map[string]string)

	lines := strings.Split(content, "\n")
	for i := 0; i < len(lines); i++ {
		line := stripTOMLComment(lines[i])
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") && !strings.HasPrefix(line, "[[") {
			curSec = strings.TrimSpace(line[1 : len(line)-1])
			if _, ok := sections[curSec]; !ok {
				sections[curSec] = make(map[string]string)
			}
			continue
		}
		eqIdx := strings.IndexByte(line, '=')
		if eqIdx <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:eqIdx])
		key = strings.Trim(key, `"'`)
		val := strings.TrimSpace(line[eqIdx+1:])

		// Accumulate multiline arrays or inline tables
		if (strings.HasPrefix(val, "[") && !hasBalancedBrackets(val, '[', ']')) ||
			(strings.HasPrefix(val, "{") && !hasBalancedBrackets(val, '{', '}')) {
			openCh := val[0]
			closeCh := byte(']')
			if openCh == '{' {
				closeCh = '}'
			}
			var sb strings.Builder
			sb.WriteString(val)
			for i+1 < len(lines) && !hasBalancedBrackets(sb.String(), openCh, closeCh) {
				i++
				next := strings.TrimSpace(stripTOMLComment(lines[i]))
				if next != "" {
					sb.WriteByte(' ')
					sb.WriteString(next)
				}
			}
			val = sb.String()
		}

		// Unquote simple string values
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}
		sections[curSec][key] = val
	}
	return sections
}

func stripTOMLComment(line string) string {
	var quote byte
	for i := 0; i < len(line); i++ {
		c := line[i]
		if quote != 0 {
			if c == '\\' && quote == '"' && i+1 < len(line) {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			continue
		}
		if c == '#' {
			return line[:i]
		}
	}
	return line
}

func hasBalancedBrackets(s string, openCh, closeCh byte) bool {
	depth := 0
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && quote == '"' && i+1 < len(s) {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			continue
		}
		if c == openCh {
			depth++
		} else if c == closeCh {
			depth--
		}
	}
	return depth <= 0
}

func parsePEP508Array(raw string) map[string]string {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "[") {
		return nil
	}
	raw = strings.TrimSuffix(strings.TrimPrefix(raw, "["), "]")
	var items []string
	var cur strings.Builder
	var quote byte
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if quote != 0 {
			if c == quote {
				quote = 0
				items = append(items, cur.String())
				cur.Reset()
			} else {
				cur.WriteByte(c)
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
		}
	}
	return parsePEP508Lines(items)
}

func parsePEP508Lines(lines []string) map[string]string {
	out := make(map[string]string)
	for _, raw := range lines {
		if idx := strings.IndexByte(raw, '#'); idx >= 0 {
			raw = raw[:idx]
		}
		if idx := strings.IndexByte(raw, ';'); idx >= 0 {
			raw = raw[:idx]
		}
		cleaned := strings.TrimSpace(raw)
		if cleaned == "" || strings.HasPrefix(cleaned, "-") {
			continue
		}
		if m := pep508Re.FindStringSubmatch(cleaned); len(m) == 3 {
			pkg := strings.ReplaceAll(strings.ToLower(m[1]), "_", "-")
			spec := strings.TrimSpace(m[2])
			if spec == "" {
				spec = "*"
			}
			out[pkg] = spec
		}
	}
	return out
}

// RecommendStack scores 2026 stacks across 6 Pareto axes respecting constraints and live probe data.
func RecommendStack(query, constraintsRaw, repoDir string) RecommendResult {
	constraints := make(map[string]bool)
	var unknown []string
	if constraintsRaw != "" {
		for _, tok := range strings.Split(constraintsRaw, ",") {
			norm := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(tok)), "_", "-")
			if norm == "" {
				continue
			}
			if validConstraints[norm] {
				constraints[norm] = true
			} else {
				unknown = append(unknown, norm)
			}
		}
	}

	probe := ProbeEnvironment(repoDir)
	var repoCtx *RepoInfo
	if repoDir != "" {
		ri := RepoInfo{
			Repo:           probe.Repo,
			Classification: probe.Classification,
			PrimaryStack:   probe.PrimaryStack,
			Manifests:      probe.Manifests,
			Summary:        probe.Summary,
		}
		repoCtx = &ri
	}

	topArch, archScores, explicitLang := classifyWorkload(query, constraints)
	ranked := make([]ScoredStack, 0, len(candidateStacks))
	for _, cand := range candidateStacks {
		ranked = append(ranked, scoreCandidate(cand, topArch, archScores, explicitLang, constraints, probe, repoCtx))
	}

	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].TotalScore != ranked[j].TotalScore {
			return ranked[i].TotalScore > ranked[j].TotalScore
		}
		return ranked[i].Axes.RuntimeThroughput > ranked[j].Axes.RuntimeThroughput
	})

	sortedConstraints := make([]string, 0, len(constraints))
	for c := range constraints {
		sortedConstraints = append(sortedConstraints, c)
	}
	sort.Strings(sortedConstraints)

	precedence := "Greenfield selection: no existing manifest lockfile constrains the runtime."
	if repoCtx != nil && repoCtx.Classification != "greenfield" && repoCtx.Classification != "" {
		precedence = fmt.Sprintf("Repo classifies as %s (%s); preserve existing toolchain/manifests unless building a justified polyglot boundary.", repoCtx.Classification, repoCtx.Summary)
	}

	winner := ranked[0]
	runnerUp := ranked[1]
	return RecommendResult{
		Query:               query,
		Archetype:           topArch,
		Constraints:         sortedConstraints,
		UnknownConstraints:  unknown,
		PrecedenceNote:      precedence,
		RepoContext:         repoCtx,
		ProbeDurationMS:     probe.ProbeDurationMS,
		Hardware:            probe.Hardware,
		OptimalStack:        winner,
		RunnerUp:            runnerUp,
		RejectedLegacyTraps: winner.RejectedLegacyTraps,
	}
}

func classifyWorkload(query string, constraints map[string]bool) (string, map[string]float64, string) {
	q := strings.ToLower(query)
	explicitLang := ""
	switch {
	case regexp.MustCompile(`\brust\b`).MatchString(q):
		explicitLang = "rust"
	case regexp.MustCompile(`\bgo\b|\bgolang\b`).MatchString(q):
		explicitLang = "go"
	case regexp.MustCompile(`\bpython\b`).MatchString(q):
		explicitLang = "python"
	case regexp.MustCompile(`\btypescript\b|\bnext\.?js\b|\breact\b|\bvite\b`).MatchString(q):
		explicitLang = "typescript"
	case regexp.MustCompile(`\bc\+\+\b|\bzig\b`).MatchString(q):
		explicitLang = "cpp"
	}

	scores := map[string]float64{
		"cli_devtools":          0,
		"low_latency_systems":   0,
		"high_concurrency_apis": 0,
		"embedded_binary_ui":    0,
		"web_ui":                0,
		"fullstack_web":         0,
		"data_etl_analytics":    0,
		"ml_ai_compute":         0,
		"local_first_sqlite":    0,
		"realtime_multiplayer":  0,
	}

	type rule struct {
		arch   string
		re     *regexp.Regexp
		weight float64
	}
	rules := []rule{
		{"low_latency_systems", regexp.MustCompile(`\b(hft|arbitrage|orderbook|matching engine|low-latency|low latency|microsecond|nanosecond|sub-ms|zero-alloc|lock-free|ring buffer|mmap)\b`), 4.5},
		{"cli_devtools", regexp.MustCompile(`\b(cli|subcommand|command-line|command line|terminal|tui|linter|formatter|scanner|single binary|devtools)\b`), 4.2},
		{"embedded_binary_ui", regexp.MustCompile(`\b(embedded.*ui|inspector ui|admin ui|telemetry|strict csp|zero-build)\b`), 5.0},
		{"web_ui", regexp.MustCompile(`\b(web ui|dashboard|frontend|spa|saas|storefront|e-commerce|checkout|portal|landing page)\b`), 4.4},
		{"fullstack_web", regexp.MustCompile(`\b(fullstack|full-stack|ssr|auth|billing|marketplace)\b`), 4.0},
		{"data_etl_analytics", regexp.MustCompile(`\b(etl|parquet|polars|duckdb|pyarrow|dataframe|data pipeline|analytics|columnar|csv)\b`), 4.5},
		{"ml_ai_compute", regexp.MustCompile(`\b(ml|machine learning|llm|agent|rag|inference|cuda|triton|pytorch|training|embedding|gpu kernel)\b`), 4.8},
		{"local_first_sqlite", regexp.MustCompile(`\b(local-first|offline-first|sqlite|desktop app)\b`), 4.2},
		{"realtime_multiplayer", regexp.MustCompile(`\b(multiplayer|collaborative|whiteboard|canvas|crdt|webgl|realtime)\b`), 4.2},
		{"high_concurrency_apis", regexp.MustCompile(`\b(api|microservice|gateway|grpc|rest|webhook|proxy|http server|backend)\b`), 3.8},
	}
	for _, r := range rules {
		hits := len(r.re.FindAllString(q, -1))
		if hits > 0 {
			extra := float64(min(hits-1, 3)) * 1.2
			scores[r.arch] += r.weight + extra
		}
	}

	if constraints["cli"] {
		scores["cli_devtools"] += 3.0
	}
	if constraints["single-binary"] {
		scores["cli_devtools"] += 1.6
		scores["embedded_binary_ui"] += 1.2
	}
	if constraints["low-latency"] {
		scores["low_latency_systems"] += 2.5
	}
	if constraints["web-ui"] {
		scores["web_ui"] += 3.2
		scores["embedded_binary_ui"] += 1.5
	}
	if constraints["ml"] || constraints["gpu"] {
		scores["ml_ai_compute"] += 3.5
	}
	if constraints["strict-csp"] {
		scores["embedded_binary_ui"] += 2.2
	}

	topArch := "high_concurrency_apis"
	bestScore := -1.0
	for arch, sc := range scores {
		if sc > bestScore || (sc == bestScore && arch < topArch) {
			bestScore = sc
			topArch = arch
		}
	}
	if bestScore <= 0 {
		if constraints["web-ui"] || constraints["rapid-prototype"] {
			topArch = "web_ui"
		} else if constraints["cli"] {
			topArch = "cli_devtools"
		} else if constraints["ml"] {
			topArch = "ml_ai_compute"
		} else {
			topArch = "high_concurrency_apis"
		}
	}
	return topArch, scores, explicitLang
}

func clampScore(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 10 {
		return 10
	}
	return math.Round(v*100) / 100
}

func scoreCandidate(
	cand candidateSpec,
	topArch string,
	archScores map[string]float64,
	explicitLang string,
	constraints map[string]bool,
	probe ProbeResult,
	repoCtx *RepoInfo,
) ScoredStack {
	coldStart := cand.Base.ColdStartPortability
	throughput := cand.Base.RuntimeThroughput
	ecoFit := cand.Base.EcosystemFit
	maint := cand.Base.MaintenanceComplexity
	mem := cand.Base.MemoryFootprint
	agent := cand.Base.AgentFriendliness

	inPrimary := len(cand.Archetypes) > 0 && cand.Archetypes[0] == topArch
	inSecondary := false
	for i := 1; i < len(cand.Archetypes); i++ {
		if cand.Archetypes[i] == topArch {
			inSecondary = true
			break
		}
	}
	matched := inPrimary || inSecondary

	if inSecondary {
		ecoFit -= 1.2
		throughput -= 0.8
	} else if !inPrimary {
		bestSec := 0.0
		for _, a := range cand.Archetypes {
			if archScores[a] > bestSec {
				bestSec = archScores[a]
			}
		}
		if bestSec >= 3.5 {
			ecoFit = math.Min(ecoFit, 7.0)
			throughput = math.Min(throughput, 7.0)
		} else {
			ecoFit = math.Min(ecoFit*0.42, 4.0)
			throughput = math.Min(throughput*0.40, 3.8)
			coldStart = math.Min(coldStart, 6.5)
		}
	}

	if explicitLang != "" {
		if strings.Contains(cand.Language, explicitLang) {
			ecoFit += 1.5
			agent += 0.5
		} else if matched {
			ecoFit -= 1.2
		}
	}

	// Constraint adjustments
	isCompiledSingleBin := cand.Language == "go" || cand.Language == "rust" || cand.Language == "go+web" || cand.Language == "rust+web" || cand.Language == "cpp"
	if constraints["single-binary"] {
		if isCompiledSingleBin {
			coldStart += 0.5
		} else {
			coldStart -= 3.5
			ecoFit -= 1.2
		}
	}
	if constraints["offline"] {
		if isCompiledSingleBin {
			coldStart += 0.4
			maint += 0.3
		} else if cand.Language == "typescript" {
			coldStart -= 0.8
		}
	}
	if constraints["low-latency"] {
		if strings.HasPrefix(cand.Language, "rust") || cand.Language == "cpp" {
			throughput += 0.6
			mem += 0.4
		} else if cand.Language == "python" {
			throughput -= 2.0
		}
	}
	if constraints["web-ui"] {
		if cand.UILayer != "" {
			ecoFit += 1.0
		} else {
			ecoFit -= 2.5
		}
	}
	if constraints["ml"] {
		if cand.Language == "python" {
			ecoFit += 1.2
		} else if cand.Language != "cpp" {
			ecoFit -= 1.8
		}
	}
	if constraints["cli"] {
		if cand.ID == "go-cli-service" || cand.ID == "rust-systems" {
			coldStart += 0.5
			ecoFit += 0.8
		} else {
			coldStart -= 1.5
		}
	}
	if constraints["zero-deps"] {
		if cand.ID == "go-cli-service" || cand.ID == "go-embedded-ui" || cand.ID == "rust-systems" || cand.ID == "rust-embedded-ui" {
			maint += 0.5
			ecoFit += 0.6
		} else {
			ecoFit -= 1.8
		}
	}

	// Live toolchain readiness nudges agent-friendliness
	if len(cand.RequiredTools) > 0 {
		found := 0
		for _, t := range cand.RequiredTools {
			if info, ok := probe.Toolchains[t]; ok && info.Installed {
				found++
			}
		}
		ratio := float64(found) / float64(len(cand.RequiredTools))
		agent += (ratio - 0.5) * 1.4
	}

	// Brownfield/hybrid repo context boost
	if repoCtx != nil && (repoCtx.Classification == "brownfield" || repoCtx.Classification == "hybrid") && repoCtx.PrimaryStack != "" {
		primary := repoCtx.PrimaryStack
		if primary == "js_ts" {
			primary = "typescript"
		}
		if cand.Language == primary || strings.Contains(cand.Language, primary) {
			ecoFit += 1.5
			maint += 1.5
			agent += 0.8
		} else if repoCtx.Classification == "brownfield" && explicitLang == "" {
			maint -= 1.8
		}
	}

	axes := ParetoAxes{
		ColdStartPortability:  clampScore(coldStart),
		RuntimeThroughput:     clampScore(throughput),
		EcosystemFit:          clampScore(ecoFit),
		MaintenanceComplexity: clampScore(maint),
		MemoryFootprint:       clampScore(mem),
		AgentFriendliness:     clampScore(agent),
	}
	total := math.Round((axes.ColdStartPortability+axes.RuntimeThroughput+axes.EcosystemFit+axes.MaintenanceComplexity+axes.MemoryFootprint+axes.AgentFriendliness)*100) / 100

	return ScoredStack{
		ID:                  cand.ID,
		Name:                cand.Name,
		Language:            cand.Language,
		EditionOrRuntime:    cand.EditionOrRuntime,
		TotalScore:          total,
		MaxScore:            60.0,
		Axes:                axes,
		MinimalLibraries:    cand.MinimalLibraries,
		Storage:             cand.Storage,
		UILayer:             cand.UILayer,
		RejectedLegacyTraps: cand.RejectedLegacyTraps,
		HandoffNotes:        cand.HandoffNotes,
	}
}

// AuditDependencies scans manifests under target (file or directory) for deprecated/bloated deps.
func AuditDependencies(target string) DepAuditResult {
	st, err := os.Stat(target)
	if err != nil {
		return DepAuditResult{Target: target}
	}

	var manifests []string
	base := target
	if !st.IsDir() {
		manifests = []string{target}
		base = filepath.Dir(target)
	} else {
		manifests = collectAuditManifests(target)
	}

	var findings []DepFinding
	scanned := make([]string, 0, len(manifests))
	for _, m := range manifests {
		scanned = append(scanned, relPosix(base, m))
		findings = append(findings, auditSingleManifest(m, base)...)
	}

	if st.IsDir() && fileExists(filepath.Join(target, "setup.py")) {
		findings = append(findings, DepFinding{
			Manifest:    "setup.py",
			Ecosystem:   "python",
			Package:     "setup.py",
			Spec:        "legacy script",
			Section:     "packaging",
			Reason:      "Imperative setup.py build script superseded by declarative PEP 621 pyproject.toml",
			Replacement: "pyproject.toml + uv + hatchling (or maturin)",
		})
	}

	return DepAuditResult{
		Target:           target,
		ManifestsScanned: scanned,
		FindingsCount:    len(findings),
		Findings:         findings,
	}
}

func collectAuditManifests(root string) []string {
	var found []string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error { // best-effort: non-fatal walk/scan
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != root && (skipDirs[name] || strings.HasPrefix(name, ".")) {
				return filepath.SkipDir
			}
			rel, _ := filepath.Rel(root, p)
			if rel != "." && strings.Count(filepath.ToSlash(rel), "/")+1 > 3 {
				return filepath.SkipDir
			}
			return nil
		}
		if name == "package.json" || name == "pyproject.toml" || name == "Cargo.toml" || name == "go.mod" ||
			(strings.HasPrefix(name, "requirements") && strings.HasSuffix(name, ".txt")) {
			found = append(found, p)
		}
		return nil
	})
	sort.Strings(found)
	return found
}

func auditSingleManifest(path, base string) []DepFinding {
	rel := relPosix(base, path)
	name := filepath.Base(path)
	rawBytes, err := output.ReadFilePooled(path)
	if err != nil {
		return nil
	}
	raw := string(rawBytes)
	var findings []DepFinding

	switch {
	case name == "package.json":
		var pj map[string]any
		if json.Unmarshal(rawBytes, &pj) != nil {
			return nil
		}
		allJS := make(map[string]string)
		for _, sec := range []string{"dependencies", "devDependencies", "peerDependencies", "optionalDependencies"} {
			block, ok := pj[sec].(map[string]any)
			if !ok {
				continue
			}
			keys := make([]string, 0, len(block))
			for k := range block {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, pkg := range keys {
				spec := fmt.Sprint(block[pkg])
				pkgLow := strings.ToLower(strings.TrimSpace(pkg))
				allJS[pkgLow] = spec
				hit, ok := jsDeprecatedDeps[pkgLow]
				if !ok && strings.HasPrefix(pkgLow, "enzyme-adapter-") {
					hit = jsDeprecatedDeps["enzyme"]
					ok = true
				}
				if ok {
					findings = append(findings, DepFinding{
						Manifest:    rel,
						Ecosystem:   "js_ts",
						Package:     pkg,
						Spec:        spec,
						Section:     sec,
						Reason:      hit.Reason,
						Replacement: hit.Replacement,
					})
				}
			}
		}
		// Flag eslint + prettier combo -> biome
		if _, hasESLint := allJS["eslint"]; hasESLint {
			if _, hasPrettier := allJS["prettier"]; hasPrettier {
				findings = append(findings, DepFinding{
					Manifest:    rel,
					Ecosystem:   "js_ts",
					Package:     "eslint+prettier",
					Spec:        allJS["eslint"] + " / " + allJS["prettier"],
					Section:     "devDependencies",
					Reason:      "Separate ESLint + Prettier toolchain adds config/plugin overhead",
					Replacement: "biome (unified Rust linter + formatter)",
				})
			}
		}

	case name == "pyproject.toml":
		sections := parseSimpleTOML(raw)
		type depSec struct {
			name string
			deps map[string]string
		}
		var depSections []depSec
		if d := parsePEP508Array(sections["project"]["dependencies"]); len(d) > 0 {
			depSections = append(depSections, depSec{"project.dependencies", d})
		}
		for secName, kv := range sections {
			if secName == "project.optional-dependencies" || secName == "dependency-groups" {
				for grp, arr := range kv {
					if d := parsePEP508Array(arr); len(d) > 0 {
						depSections = append(depSections, depSec{secName + "." + grp, d})
					}
				}
			}
		}
		if d := parsePEP508Array(sections["build-system"]["requires"]); len(d) > 0 {
			depSections = append(depSections, depSec{"build-system.requires", d})
		}
		if _, hasPoetry := sections["tool.poetry"]; hasPoetry {
			hit := pyDeprecatedDeps["poetry"]
			findings = append(findings, DepFinding{
				Manifest:    rel,
				Ecosystem:   "python",
				Package:     "poetry",
				Spec:        "[tool.poetry]",
				Section:     "tool.poetry",
				Reason:      hit.Reason,
				Replacement: hit.Replacement,
			})
		}
		if pDeps, ok := sections["tool.poetry.dependencies"]; ok {
			mapped := make(map[string]string)
			for k, v := range pDeps {
				kl := strings.ReplaceAll(strings.ToLower(k), "_", "-")
				if kl != "python" {
					mapped[kl] = v
				}
			}
			depSections = append(depSections, depSec{"tool.poetry.dependencies", mapped})
		}
		for _, ds := range depSections {
			findings = append(findings, checkPythonDeps(rel, ds.name, ds.deps)...)
		}

	case strings.HasPrefix(name, "requirements") && strings.HasSuffix(name, ".txt"):
		deps := parsePEP508Lines(strings.Split(raw, "\n"))
		findings = append(findings, checkPythonDeps(rel, "requirements", deps)...)

	case name == "go.mod":
		for _, m := range goReqLineRe.FindAllStringSubmatch(raw, -1) {
			modPath, ver := m[1], m[2]
			if hit, ok := goDeprecatedDeps[modPath]; ok {
				findings = append(findings, DepFinding{
					Manifest:    rel,
					Ecosystem:   "go",
					Package:     modPath,
					Spec:        ver,
					Section:     "require",
					Reason:      hit.Reason,
					Replacement: hit.Replacement,
				})
			}
		}

	case name == "Cargo.toml":
		sections := parseSimpleTOML(raw)
		for _, secName := range []string{"dependencies", "dev-dependencies", "build-dependencies", "workspace.dependencies"} {
			block, ok := sections[secName]
			if !ok {
				continue
			}
			keys := make([]string, 0, len(block))
			for k := range block {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, pkg := range keys {
				spec := block[pkg]
				if hit, ok := rustDeprecatedDeps[pkg]; ok {
					findings = append(findings, DepFinding{
						Manifest:    rel,
						Ecosystem:   "rust",
						Package:     pkg,
						Spec:        spec,
						Section:     secName,
						Reason:      hit.Reason,
						Replacement: hit.Replacement,
					})
				}
			}
		}
	}

	return findings
}

func checkPythonDeps(rel, secName string, deps map[string]string) []DepFinding {
	keys := make([]string, 0, len(deps))
	for k := range deps {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []DepFinding
	for _, pkg := range keys {
		spec := deps[pkg]
		if pkg == "pydantic" && pyLegacyV1.MatchString(spec) {
			out = append(out, DepFinding{
				Manifest:    rel,
				Ecosystem:   "python",
				Package:     "pydantic",
				Spec:        spec,
				Section:     secName,
				Reason:      "Pydantic v1 is EOL and orders of magnitude slower than Pydantic v2 / msgspec",
				Replacement: "pydantic>=2 or msgspec.Struct",
			})
			continue
		}
		if hit, ok := pyDeprecatedDeps[pkg]; ok {
			out = append(out, DepFinding{
				Manifest:    rel,
				Ecosystem:   "python",
				Package:     pkg,
				Spec:        spec,
				Section:     secName,
				Reason:      hit.Reason,
				Replacement: hit.Replacement,
			})
		}
	}
	return out
}

func formatProbeReport(res ProbeResult, fmtMode string) string {
	var installed, missing []string
	names := make([]string, 0, len(res.Toolchains))
	for k := range res.Toolchains {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		t := res.Toolchains[k]
		if t.Installed {
			if fmtMode == "md" {
				installed = append(installed, fmt.Sprintf("`%s %s`", k, t.Version))
			} else {
				installed = append(installed, fmt.Sprintf("%s %s", k, t.Version))
			}
		} else {
			if fmtMode == "md" {
				missing = append(missing, fmt.Sprintf("`%s`", k))
			} else {
				missing = append(missing, k)
			}
		}
	}

	var sb strings.Builder
	if fmtMode == "md" {
		fmt.Fprintf(&sb, "## Stack Probe: `%s` (%.2fms)\n", res.Classification, res.ProbeDurationMS)
		fmt.Fprintf(&sb, "- Repo: `%s`\n", res.Repo)
		fmt.Fprintf(&sb, "- Summary: %s\n", res.Summary)
		fmt.Fprintf(&sb, "- Hardware: %s/%s, %d cores, %.2f GB RAM, GPU=%v\n",
			res.Hardware.OS, res.Hardware.Arch, res.Hardware.CPUCores, res.Hardware.RAMTotalGB, res.Hardware.GPUPresent)
		fmt.Fprintf(&sb, "- Installed toolchains: %s\n", joinOrNone(installed))
		fmt.Fprintf(&sb, "- Missing toolchains: %s", joinOrNone(missing))
	} else {
		fmt.Fprintf(&sb, "Stack Probe: %s (%.2fms)\n", res.Classification, res.ProbeDurationMS)
		fmt.Fprintf(&sb, "Repo: %s\n", res.Repo)
		fmt.Fprintf(&sb, "Summary: %s\n", res.Summary)
		fmt.Fprintf(&sb, "Hardware: %s/%s, %d cores, %.2f GB RAM, GPU=%v\n",
			res.Hardware.OS, res.Hardware.Arch, res.Hardware.CPUCores, res.Hardware.RAMTotalGB, res.Hardware.GPUPresent)
		fmt.Fprintf(&sb, "Installed: %s\n", joinOrNone(installed))
		fmt.Fprintf(&sb, "Missing: %s", joinOrNone(missing))
	}
	return sb.String()
}

func formatRecommendReport(res RecommendResult, fmtMode string) string {
	win := res.OptimalStack
	run := res.RunnerUp
	var sb strings.Builder
	if fmtMode == "md" {
		fmt.Fprintf(&sb, "## Stack Recommendation (`%s`)\n", res.Archetype)
		fmt.Fprintf(&sb, "- Optimal Stack: **%s** (`%.2f/%.0f`)\n", win.Name, win.TotalScore, win.MaxScore)
		fmt.Fprintf(&sb, "- Runtime / Edition: `%s`\n", win.EditionOrRuntime)
		fmt.Fprintf(&sb, "- Runner-Up: %s (`%.2f/%.0f`)\n", run.Name, run.TotalScore, run.MaxScore)
		fmt.Fprintf(&sb, "- Precedence: %s\n\n", res.PrecedenceNote)
		sb.WriteString("| Axis | Score (0-10) |\n|---|---|\n")
		fmt.Fprintf(&sb, "| `cold_start_portability` | %.2f |\n", win.Axes.ColdStartPortability)
		fmt.Fprintf(&sb, "| `runtime_throughput` | %.2f |\n", win.Axes.RuntimeThroughput)
		fmt.Fprintf(&sb, "| `ecosystem_fit` | %.2f |\n", win.Axes.EcosystemFit)
		fmt.Fprintf(&sb, "| `maintenance_complexity` | %.2f |\n", win.Axes.MaintenanceComplexity)
		fmt.Fprintf(&sb, "| `memory_footprint` | %.2f |\n", win.Axes.MemoryFootprint)
		fmt.Fprintf(&sb, "| `agent_friendliness` | %.2f |\n\n", win.Axes.AgentFriendliness)
		fmt.Fprintf(&sb, "- Minimal Libraries: %s\n", strings.Join(win.MinimalLibraries, ", "))
		fmt.Fprintf(&sb, "- Storage: %s\n", win.Storage)
		fmt.Fprintf(&sb, "- Rejected Legacy Traps: %s", strings.Join(res.RejectedLegacyTraps, "; "))
	} else {
		fmt.Fprintf(&sb, "Stack Recommendation (%s)\n", res.Archetype)
		fmt.Fprintf(&sb, "Optimal: %s (%.2f/%.0f)\n", win.Name, win.TotalScore, win.MaxScore)
		fmt.Fprintf(&sb, "Runner-Up: %s (%.2f/%.0f)\n", run.Name, run.TotalScore, run.MaxScore)
		fmt.Fprintf(&sb, "Axes: cold_start=%.2f throughput=%.2f ecosystem=%.2f maint=%.2f mem=%.2f agent=%.2f\n",
			win.Axes.ColdStartPortability, win.Axes.RuntimeThroughput, win.Axes.EcosystemFit,
			win.Axes.MaintenanceComplexity, win.Axes.MemoryFootprint, win.Axes.AgentFriendliness)
		fmt.Fprintf(&sb, "Libraries: %s", strings.Join(win.MinimalLibraries, ", "))
	}
	return sb.String()
}

func formatAuditReport(res DepAuditResult, fmtMode string) string {
	if len(res.Findings) == 0 {
		return fmt.Sprintf("OK: 0 deprecated or bloated dependencies found across %d manifests in %s.", len(res.ManifestsScanned), res.Target)
	}
	var sb strings.Builder
	if fmtMode == "md" {
		fmt.Fprintf(&sb, "## Dependency Audit (%d findings in `%s`)\n\n", res.FindingsCount, res.Target)
		sb.WriteString("| Manifest | Package | Spec | Replacement |\n|---|---|---|---|\n")
		for _, f := range res.Findings {
			fmt.Fprintf(&sb, "| `%s` | `%s` | `%s` | %s |\n", f.Manifest, f.Package, f.Spec, f.Replacement)
		}
	} else {
		fmt.Fprintf(&sb, "Dependency Audit (%d findings in %s)\n", res.FindingsCount, res.Target)
		for _, f := range res.Findings {
			fmt.Fprintf(&sb, "- %s: %s (%s) -> %s\n", f.Manifest, f.Package, f.Spec, f.Replacement)
		}
	}
	return strings.TrimRight(sb.String(), "\n")
}

func joinOrNone(items []string) string {
	if len(items) == 0 {
		return "none"
	}
	return strings.Join(items, ", ")
}
