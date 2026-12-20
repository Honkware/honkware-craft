package validate

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/Honkware/lilskil/internal/output"
)

var (
	skillNameRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	mdLinkRe    = regexp.MustCompile(`\[[^\]]+\]\(([^)#]+)\)`)
	shVerRe     = regexp.MustCompile(`(?m)^VERSION="([^"]+)"$`)
)

// Run executes `lilskil validate` to check agentskills.io compliance,
// multi-host manifest parity, token budgets, and AGENTS.md sync.
func Run(args []string) int {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	repoDir := fs.String("repo", ".", "Repository root to validate")
	format := fs.String("format", "text", "Output format: text, json, sarif")
	strict := fs.Bool("strict", false, "Treat warnings as errors")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	root, err := filepath.Abs(*repoDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 2
	}

	var findings []output.Finding
	metrics := map[string]any{}

	// 1. Validate root plugin.json (Antigravity + Open Agent Plugins)
	rootPlugin, err := readJSONMap(filepath.Join(root, "plugin.json"))
	if err != nil {
		findings = append(findings, output.Finding{
			RuleID:   "MANIFEST_MISSING",
			Severity: output.SeverityError,
			File:     "plugin.json",
			Message:  fmt.Sprintf("cannot read plugin.json: %v", err),
		})
	}
	expectedVersion, _ := rootPlugin["version"].(string)
	if expectedVersion == "" {
		findings = append(findings, output.Finding{
			RuleID:   "MANIFEST_VERSION",
			Severity: output.SeverityError,
			File:     "plugin.json",
			Message:  "missing version field",
		})
	}

	// 2. Validate multi-host manifests share identical version
	otherManifests := []string{
		".claude-plugin/plugin.json",
		".claude-plugin/marketplace.json",
		".cursor-plugin/plugin.json",
		".cursor-plugin/marketplace.json",
		"gemini-extension.json",
	}
	for _, rel := range otherManifests {
		m, err := readJSONMap(filepath.Join(root, rel))
		if err != nil {
			findings = append(findings, output.Finding{
				RuleID:   "MANIFEST_MISSING",
				Severity: output.SeverityError,
				File:     rel,
				Message:  fmt.Sprintf("missing or invalid JSON manifest: %v", err),
			})
			continue
		}
		ver := extractManifestVersion(m)
		if expectedVersion != "" && ver != expectedVersion {
			findings = append(findings, output.Finding{
				RuleID:   "MANIFEST_VERSION_DRIFT",
				Severity: output.SeverityError,
				File:     rel,
				Message:  fmt.Sprintf("version %q does not match plugin.json %q", ver, expectedVersion),
			})
		}
	}

	// 3. Validate root AGENTS.md and rules/AGENTS.md exist, match, and stay <= 500 tokens
	rootAgents, err1 := os.ReadFile(filepath.Join(root, "AGENTS.md"))
	ruleAgents, err2 := os.ReadFile(filepath.Join(root, "rules/AGENTS.md"))
	if err1 != nil {
		findings = append(findings, output.Finding{
			RuleID:   "AGENTS_MD_MISSING",
			Severity: output.SeverityError,
			File:     "AGENTS.md",
			Message:  "missing root AGENTS.md for Codex, Claude Code, Cursor, Copilot, and OpenCode",
		})
	}
	if err2 != nil {
		findings = append(findings, output.Finding{
			RuleID:   "AGENTS_MD_MISSING",
			Severity: output.SeverityError,
			File:     "rules/AGENTS.md",
			Message:  "missing rules/AGENTS.md for Antigravity and Gemini CLI",
		})
	}
	if err1 == nil && err2 == nil {
		if !bytes.Equal(bytes.TrimSpace(rootAgents), bytes.TrimSpace(ruleAgents)) {
			findings = append(findings, output.Finding{
				RuleID:   "AGENTS_MD_DRIFT",
				Severity: output.SeverityError,
				File:     "rules/AGENTS.md",
				Message:  "AGENTS.md and rules/AGENTS.md have diverged; keep them byte-identical",
			})
		}
		tok := estimateTokens(string(rootAgents))
		metrics["agents_md_tokens"] = tok
		if tok > 700 {
			findings = append(findings, output.Finding{
				RuleID:   "TOKEN_BUDGET_EXCEEDED",
				Severity: output.SeverityWarning,
				File:     "AGENTS.md",
				Message:  fmt.Sprintf("AGENTS.md is ~%d tokens (budget <= 700)", tok),
			})
		}
	}

	// Ensure no CLAUDE.md shadows AGENTS.md natively
	if _, err := os.Stat(filepath.Join(root, "CLAUDE.md")); err == nil {
		findings = append(findings, output.Finding{
			RuleID:   "CLAUDE_MD_SHADOW",
			Severity: output.SeverityWarning,
			File:     "CLAUDE.md",
			Message:  "CLAUDE.md shadows native AGENTS.md loading in Claude Code v2.1.277+; remove it or use @AGENTS.md",
		})
	}

	// 4. Validate every skill under skills/ against agentskills.io spec
	skillsDir := filepath.Join(root, "skills")
	entries, err := os.ReadDir(skillsDir)
	if err != nil {
		findings = append(findings, output.Finding{
			RuleID:   "SKILLS_DIR_MISSING",
			Severity: output.SeverityError,
			File:     "skills",
			Message:  fmt.Sprintf("cannot read skills/: %v", err),
		})
	}
	var skillNames []string
	skillTokens := map[string]int{}
	for _, ent := range entries {
		if !ent.IsDir() || strings.HasPrefix(ent.Name(), ".") {
			continue
		}
		dirName := ent.Name()
		skillNames = append(skillNames, dirName)
		skillPath := filepath.Join(skillsDir, dirName, "SKILL.md")
		relSkill := filepath.ToSlash(filepath.Join("skills", dirName, "SKILL.md"))
		raw, err := os.ReadFile(skillPath)
		if err != nil {
			findings = append(findings, output.Finding{
				RuleID:   "SKILL_MD_MISSING",
				Severity: output.SeverityError,
				File:     relSkill,
				Message:  "missing SKILL.md",
			})
			continue
		}
		fm, body, ok := parseFrontmatter(string(raw))
		if !ok {
			findings = append(findings, output.Finding{
				RuleID:   "SKILL_FRONTMATTER_INVALID",
				Severity: output.SeverityError,
				File:     relSkill,
				Line:     1,
				Message:  "SKILL.md must begin with YAML frontmatter delimited by ---",
			})
			continue
		}
		name := fm["name"]
		desc := fm["description"]
		if name == "" || len(name) > 64 || !skillNameRe.MatchString(name) {
			findings = append(findings, output.Finding{
				RuleID:   "SKILL_NAME_INVALID",
				Severity: output.SeverityError,
				File:     relSkill,
				Line:     2,
				Message:  fmt.Sprintf("invalid skill name %q (must be 1-64 lowercase alphanumeric + single hyphens)", name),
			})
		} else if name != dirName {
			findings = append(findings, output.Finding{
				RuleID:   "SKILL_NAME_MISMATCH",
				Severity: output.SeverityError,
				File:     relSkill,
				Line:     2,
				Message:  fmt.Sprintf("frontmatter name %q must match directory %q", name, dirName),
			})
		}
		if desc == "" || len(desc) > 1024 {
			findings = append(findings, output.Finding{
				RuleID:   "SKILL_DESCRIPTION_INVALID",
				Severity: output.SeverityError,
				File:     relSkill,
				Line:     3,
				Message:  fmt.Sprintf("description length %d must be 1..1024 characters", len(desc)),
			})
		}

		// Token & line budget (agentskills.io recommends < 500 lines / < 5000 tokens)
		tok := estimateTokens(string(raw))
		skillTokens[dirName] = tok
		if tok > 2800 {
			findings = append(findings, output.Finding{
				RuleID:   "TOKEN_BUDGET_EXCEEDED",
				Severity: output.SeverityWarning,
				File:     relSkill,
				Message:  fmt.Sprintf("SKILL.md is ~%d tokens (budget <= 2800; move deep playbooks to references/)", tok),
			})
		}

		// Verify bootstrap script VERSION matches plugin.json when present
		shPath := filepath.Join(skillsDir, dirName, "scripts", "lilskil.sh")
		if shBytes, err := os.ReadFile(shPath); err == nil && expectedVersion != "" {
			if m := shVerRe.FindStringSubmatch(string(shBytes)); len(m) != 2 || m[1] != expectedVersion {
				foundVer := ""
				if len(m) == 2 {
					foundVer = m[1]
				}
				findings = append(findings, output.Finding{
					RuleID:   "SCRIPT_VERSION_DRIFT",
					Severity: output.SeverityError,
					File:     filepath.ToSlash(filepath.Join("skills", dirName, "scripts", "lilskil.sh")),
					Message:  fmt.Sprintf("lilskil.sh VERSION %q does not match plugin.json %q", foundVer, expectedVersion),
				})
			}
		}

		// Verify relative markdown links resolve inside the skill folder (standalone install safety)
		for _, match := range mdLinkRe.FindAllStringSubmatch(body, -1) {
			target := strings.TrimSpace(match[1])
			if target == "" || strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") || strings.HasPrefix(target, "mailto:") {
				continue
			}
			resolved := filepath.Join(skillsDir, dirName, target)
			if _, err := os.Stat(resolved); err != nil {
				findings = append(findings, output.Finding{
					RuleID:   "BROKEN_SKILL_LINK",
					Severity: output.SeverityError,
					File:     relSkill,
					Message:  fmt.Sprintf("relative link %q does not exist inside skill directory", target),
				})
			}
		}
	}
	sort.Strings(skillNames)
	metrics["skills_count"] = len(skillNames)
	metrics["skill_tokens"] = skillTokens

	return output.EmitFindings(os.Stdout, "validate", *format, findings, *strict, metrics)
}

func readJSONMap(path string) (map[string]any, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}

func extractManifestVersion(m map[string]any) string {
	if v, ok := m["version"].(string); ok && v != "" {
		return v
	}
	if meta, ok := m["metadata"].(map[string]any); ok {
		if v, ok := meta["version"].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

func parseFrontmatter(text string) (map[string]string, string, bool) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if !strings.HasPrefix(text, "---\n") {
		return nil, "", false
	}
	rest := text[4:]
	idx := strings.Index(rest, "\n---\n")
	if idx < 0 {
		return nil, "", false
	}
	fmRaw := rest[:idx]
	body := rest[idx+5:]
	fm := make(map[string]string)
	var curKey string
	for _, line := range strings.Split(fmRaw, "\n") {
		if strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		if (strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "\t")) && curKey != "" {
			if fm[curKey] != "" {
				fm[curKey] += " "
			}
			fm[curKey] += strings.TrimSpace(line)
			continue
		}
		if colon := strings.IndexByte(line, ':'); colon > 0 {
			k := strings.TrimSpace(line[:colon])
			v := strings.TrimSpace(line[colon+1:])
			v = strings.Trim(v, `"'`)
			if v == ">-" || v == ">" || v == "|" || v == "|-" {
				v = ""
			}
			fm[k] = v
			curKey = k
		}
	}
	return fm, body, true
}

func estimateTokens(s string) int {
	// Fast BPE approximation (~3.7 chars/token on technical markdown)
	return (len(s) + 3) / 4
}
