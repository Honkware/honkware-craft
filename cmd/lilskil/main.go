package main

import (
	"fmt"
	"os"
	"runtime/debug"
	"strings"

	"github.com/Honkware/lilskil/internal/bench"
	"github.com/Honkware/lilskil/internal/craft"
	"github.com/Honkware/lilskil/internal/intel"
	"github.com/Honkware/lilskil/internal/stack"
	"github.com/Honkware/lilskil/internal/tokenlean"
	"github.com/Honkware/lilskil/internal/ui"
	"github.com/Honkware/lilskil/internal/validate"
)

const version = "4.1.0"

func main() {
	// Tune GC for short-lived CLI workloads to avoid unnecessary pause overhead.
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(400)
	}

	if len(os.Args) < 2 {
		printUsage()
		os.Exit(2)
	}

	cmd := os.Args[1]
	args := os.Args[2:]

	var rc int
	switch cmd {
	case "-v", "--version", "version":
		fmt.Printf("lilskil %s\n", version)
		rc = 0
	case "-h", "--help", "help":
		printUsage()
		rc = 0
	case "orient":
		rc = runOrient(args)
	case "check":
		rc = runCheck(args)
	case "map", "repo-map":
		rc = tokenlean.RunMap(args)
	case "filter", "run-filtered":
		rc = tokenlean.RunFilter(args)
	case "profile", "context-profiler":
		rc = tokenlean.RunProfile(args)
	case "audit", "forensic-audit":
		rc = craft.RunAudit(args)
	case "calibrate", "calibrate-repo":
		rc = craft.RunCalibrate(args)
	case "schedule", "schedule-gen":
		rc = craft.RunSchedule(args)
	case "probe", "stack-probe":
		rc = stack.RunProbe(args)
	case "palette", "ui-palette":
		rc = ui.RunPalette(args)
	case "ui-gate", "gate":
		rc = ui.RunGate(args)
	case "pulse", "social-pulse":
		rc = intel.RunPulse(args)
	case "knitter":
		rc = intel.RunKnitter(args)
	case "bench", "floor-bench":
		rc = bench.RunBench(args)
	case "validate":
		rc = validate.Run(args)
	default:
		fmt.Fprintf(os.Stderr, "error: unknown command %q\n\n", cmd)
		printUsage()
		rc = 2
	}
	os.Exit(rc)
}

// runOrient performs 1-turn cold-start onboarding: probe + calibrate + ranked repo map.
func runOrient(args []string) int {
	repo := "."
	query := ""
	maxTokens := "1200"
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "-h" || args[i] == "--help":
			fmt.Println("usage: lilskil orient [--repo DIR] [--query TEXT] [--max-tokens N]")
			return 0
		case args[i] == "--repo" && i+1 < len(args):
			i++
			repo = args[i]
		case strings.HasPrefix(args[i], "--repo="):
			repo = strings.TrimPrefix(args[i], "--repo=")
		case args[i] == "--query" && i+1 < len(args):
			i++
			query = args[i]
		case strings.HasPrefix(args[i], "--query="):
			query = strings.TrimPrefix(args[i], "--query=")
		case args[i] == "--max-tokens" && i+1 < len(args):
			i++
			maxTokens = args[i]
		case strings.HasPrefix(args[i], "--max-tokens="):
			maxTokens = strings.TrimPrefix(args[i], "--max-tokens=")
		}
	}

	fmt.Println("=== 1. STACK & TOOLCHAIN PROBE ===")
	rc1 := stack.RunProbe([]string{"--repo", repo, "--format", "md"})
	fmt.Println("\n=== 2. REPO CALIBRATION ===")
	rc2 := craft.RunCalibrate([]string{"--repo", repo})
	fmt.Println("\n=== 3. RANKED REPO MAP ===")
	mapArgs := []string{"--root", repo, "--max-tokens", maxTokens}
	if query != "" {
		mapArgs = append(mapArgs, "--query", query)
	}
	rc3 := tokenlean.RunMap(mapArgs)
	if rc1 != 0 {
		return rc1
	}
	if rc2 != 0 {
		return rc2
	}
	return rc3
}

// runCheck performs a 1-turn unified preflight gate: audit + optional validate + optional ui-gate.
func runCheck(args []string) int {
	repo := "."
	since := "auto"
	uiPath := ""
	strict := false
	staticOnly := false
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "-h" || args[i] == "--help":
			fmt.Println("usage: lilskil check [--repo DIR] [--since REV|auto] [--ui-path DIR] [--static-only] [--strict]")
			return 0
		case args[i] == "--repo" && i+1 < len(args):
			i++
			repo = args[i]
		case strings.HasPrefix(args[i], "--repo="):
			repo = strings.TrimPrefix(args[i], "--repo=")
		case args[i] == "--since" && i+1 < len(args):
			i++
			since = args[i]
		case strings.HasPrefix(args[i], "--since="):
			since = strings.TrimPrefix(args[i], "--since=")
		case args[i] == "--ui-path" && i+1 < len(args):
			i++
			uiPath = args[i]
		case strings.HasPrefix(args[i], "--ui-path="):
			uiPath = strings.TrimPrefix(args[i], "--ui-path=")
		case args[i] == "--static-only":
			staticOnly = true
		case args[i] == "--strict":
			strict = true
		}
	}

	rc := 0
	fmt.Println("=== 1. FORENSIC & CRAFT AUDIT ===")
	auditArgs := []string{"--repo", repo, "--since", since}
	if strict {
		auditArgs = append(auditArgs, "--strict")
	}
	if code := craft.RunAudit(auditArgs); code != 0 {
		rc = code
	}

	// If this repo is a skill/plugin repo, also validate cross-agent manifests.
	if _, err := os.Stat(repo + "/plugin.json"); err == nil {
		fmt.Println("\n=== 2. CROSS-AGENT MANIFEST & SKILL VALIDATION ===")
		valArgs := []string{"--repo", repo}
		if strict {
			valArgs = append(valArgs, "--strict")
		}
		if code := validate.Run(valArgs); code != 0 {
			rc = code
		}
	}

	if uiPath != "" {
		fmt.Println("\n=== 3. ANTI-SLOP UI GATE ===")
		uiArgs := []string{"--path", uiPath}
		if staticOnly {
			uiArgs = append(uiArgs, "--static-only")
		}
		if strict {
			uiArgs = append(uiArgs, "--strict")
		}
		if code := ui.RunGate(uiArgs); code != 0 {
			rc = code
		}
	}
	return rc
}

func printUsage() {
	fmt.Print(`lilskil: universal zero-dependency engineering CLI for AI coding agents

Usage:
  lilskil <command> [flags]

1-Turn Compound Commands:
  orient     1-turn repo onboarding (probe + calibrate + ranked map)
  check      1-turn unified preflight (audit + manifest validate + optional ui-gate)

Core Commands:
  map        CSR PageRank + BM25F map, --bundle, --slices, --diff-impact, --outline, --slice, --impact
  filter     Failure-preserving Drain log & Unicode progress-bar filter (or --stdin pipe)
  profile    Multi-harness JSONL transcript & BPE file context profiler
  audit      Polyglot code-craft, prose, secret, and git forensics (SARIF/JSON/text)
  calibrate  Pin repo manifests, casing, comment density, and commit voice
  schedule   Hawkes-process circadian commit schedule generator (--after-repo)
  probe      Parallel toolchain/hardware probe, 6-axis stack recommender, dep auditor
  palette    OKLCH + APCA/WCAG perceptual UI token solver & auditor
  ui-gate    Static + headless Chromium anti-slop UI verification gate
  pulse      Concurrent multi-source technical/social pulse & primary-artifact inspect
  knitter    Polite Nitter RSS reader with boolean filtering & local JSONL archive
  bench      Hardware roofline, oracle-gated interleaved A/B bench, LOC guard, report
  validate   Verify agentskills.io compliance, multi-host manifests, and token budgets
  version    Print version
`)
}
