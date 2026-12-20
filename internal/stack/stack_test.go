package stack

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProbeEnvironmentConcurrent(t *testing.T) {
	tmp := t.TempDir()
	res := ProbeEnvironment(tmp)

	if res.Hardware.OS == "" || res.Hardware.Arch == "" || res.Hardware.CPUCores < 1 {
		t.Fatalf("invalid hardware info: %+v", res.Hardware)
	}
	if res.Classification != "greenfield" {
		t.Fatalf("expected greenfield for empty dir, got %q", res.Classification)
	}
	goInfo, ok := res.Toolchains["go"]
	if !ok || !goInfo.Installed || goInfo.Version == "" {
		t.Fatalf("expected go toolchain to be detected as installed, got %+v", goInfo)
	}
	for _, required := range []string{
		"go", "rustc", "cargo", "python3", "uv", "node", "npm", "pnpm", "bun",
		"git", "gh", "rg", "docker", "gcc", "cmake", "make", "java", "zig", "playwright",
	} {
		if _, exists := res.Toolchains[required]; !exists {
			t.Errorf("missing expected toolchain probe entry %q", required)
		}
	}
}

func TestInspectRepoManifests(t *testing.T) {
	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "go.mod"), []byte("module example.com/app\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "CMakeLists.txt"), []byte("cmake_minimum_required(VERSION 3.28)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "package.json"), []byte(`{"name":"web","dependencies":{"vite":"^6.0.0"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "pyproject.toml"), []byte("[project]\nname = \"ml\"\nrequires-python = \">=3.12\"\ndependencies = [\"polars>=1.0\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "Cargo.toml"), []byte("[package]\nname = \"core\"\nedition = \"2024\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	info := InspectRepo(tmp)
	if info.Classification != "hybrid" {
		t.Fatalf("expected hybrid classification, got %q", info.Classification)
	}
	for _, eco := range []string{"go", "cmake", "js_ts", "python", "rust"} {
		if _, ok := info.Manifests[eco]; !ok {
			t.Errorf("expected manifest for ecosystem %q", eco)
		}
	}
	if info.Manifests["go"].Version != "1.24" {
		t.Errorf("expected go version 1.24, got %q", info.Manifests["go"].Version)
	}
	if info.Manifests["rust"].Version != "2024" {
		t.Errorf("expected rust edition 2024, got %q", info.Manifests["rust"].Version)
	}
}

func TestRecommendStackParetoConstraints(t *testing.T) {
	tests := []struct {
		name        string
		desc        string
		constraints string
		wantLang    string
	}{
		{
			name:        "single binary offline cli",
			desc:        "fast static CLI scanner",
			constraints: "single-binary,offline,cli",
			wantLang:    "go",
		},
		{
			name:        "low latency rust systems",
			desc:        "microsecond orderbook matching engine",
			constraints: "low-latency,single-binary",
			wantLang:    "rust",
		},
		{
			name:        "ml data pipeline",
			desc:        "columnar parquet analytics and LLM inference harness",
			constraints: "ml",
			wantLang:    "python",
		},
		{
			name:        "web ui dashboard",
			desc:        "interactive SaaS storefront dashboard",
			constraints: "web-ui",
			wantLang:    "typescript",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res := RecommendStack(tc.desc, tc.constraints, "")
			if res.OptimalStack.TotalScore <= 0 || res.OptimalStack.TotalScore > 60 {
				t.Fatalf("invalid total score %.2f", res.OptimalStack.TotalScore)
			}
			if res.OptimalStack.TotalScore < res.RunnerUp.TotalScore {
				t.Fatalf("optimal score %.2f < runner-up %.2f", res.OptimalStack.TotalScore, res.RunnerUp.TotalScore)
			}
			if !strings.Contains(res.OptimalStack.Language, tc.wantLang) {
				t.Errorf("expected winner language containing %q, got %q (%s)", tc.wantLang, res.OptimalStack.Language, res.OptimalStack.Name)
			}
			ax := res.OptimalStack.Axes
			for _, v := range []float64{
				ax.ColdStartPortability, ax.RuntimeThroughput, ax.EcosystemFit,
				ax.MaintenanceComplexity, ax.MemoryFootprint, ax.AgentFriendliness,
			} {
				if v < 0 || v > 10 {
					t.Errorf("axis score %.2f out of [0,10]", v)
				}
			}
		})
	}
}

func TestAuditDependenciesMultiEcosystem(t *testing.T) {
	tmp := t.TempDir()

	// package.json with legacy bloat + eslint/prettier combo
	pkgJSON := `{
  "dependencies": {
    "moment": "^2.30.1",
    "lodash": "^4.17.21",
    "axios": "^1.7.0"
  },
  "devDependencies": {
    "webpack": "^5.90.0",
    "eslint": "^9.0.0",
    "prettier": "^3.3.0"
  }
}`
	if err := os.WriteFile(filepath.Join(tmp, "package.json"), []byte(pkgJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	// pyproject.toml + requirements.txt
	pyproject := `[project]
name = "demo"
dependencies = [
  "requests>=2.31",
  "pydantic<2.0",
]

[dependency-groups]
dev = ["black", "flake8", "isort"]
`
	if err := os.WriteFile(filepath.Join(tmp, "pyproject.toml"), []byte(pyproject), 0o644); err != nil {
		t.Fatal(err)
	}

	// go.mod
	goMod := `module example.com/legacy

go 1.24

require (
	github.com/pkg/errors v0.9.1
	github.com/gorilla/mux v1.8.1
)
`
	if err := os.WriteFile(filepath.Join(tmp, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}

	// Cargo.toml
	cargoToml := `[package]
name = "legacy-rs"
edition = "2024"

[dependencies]
lazy_static = "1.4"
structopt = "0.3"
`
	if err := os.WriteFile(filepath.Join(tmp, "Cargo.toml"), []byte(cargoToml), 0o644); err != nil {
		t.Fatal(err)
	}

	res := AuditDependencies(tmp)
	foundPkgs := make(map[string]bool)
	for _, f := range res.Findings {
		foundPkgs[f.Package] = true
	}

	expected := []string{
		"moment", "lodash", "axios", "webpack", "eslint+prettier",
		"requests", "pydantic", "black", "flake8", "isort",
		"github.com/pkg/errors", "github.com/gorilla/mux",
		"lazy_static", "structopt",
	}
	for _, pkg := range expected {
		if !foundPkgs[pkg] {
			t.Errorf("expected deprecated dep %q to be flagged; got findings: %+v", pkg, res.Findings)
		}
	}
}

func TestRunProbeCLI(t *testing.T) {
	tmp := t.TempDir()
	var out, errBuf bytes.Buffer

	code := runProbeWithWriter([]string{"--repo", tmp, "--json"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr: %s)", code, errBuf.String())
	}
	var parsed ProbeResult
	if err := json.Unmarshal(out.Bytes(), &parsed); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, out.String())
	}
	if parsed.Classification != "greenfield" {
		t.Errorf("expected greenfield, got %q", parsed.Classification)
	}

	out.Reset()
	errBuf.Reset()
	code = runProbeWithWriter([]string{"--recommend", "single binary CLI", "--constraints", "single-binary,cli", "--format", "text"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("recommend exit %d: %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "Stack Recommendation") {
		t.Errorf("unexpected recommend text output: %s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	code = runProbeWithWriter([]string{"--audit-deps", filepath.Join(tmp, "nonexistent")}, &out, &errBuf)
	if code != 2 {
		t.Errorf("expected exit 2 for missing audit path, got %d", code)
	}
}
