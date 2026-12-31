package audit_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/m-ujaffer/asdlc-tui/internal/audit"
	"github.com/m-ujaffer/asdlc-tui/internal/harness"
	"github.com/m-ujaffer/asdlc-tui/internal/manifest"
	"github.com/m-ujaffer/asdlc-tui/internal/plugin"
	"github.com/m-ujaffer/asdlc-tui/internal/testkit"
)

func run(t *testing.T, dir string, only ...string) *audit.Report {
	t.Helper()
	r, _, err := audit.Run(t.Context(), dir, testkit.Engine(t).Host, only)
	return testkit.Must(t, r, err)
}

func TestNewRepositoryPasses(t *testing.T) {
	r := run(t, testkit.Repo(t, testkit.Engine(t), testkit.Spec()))
	if r.Status != plugin.Pass || len(r.Findings) != len(audit.RuleNames()) || r.ComponentID != "demo-agent" {
		t.Errorf("got %+v", r)
	}
}

// Each case breaks one thing and names the finding it must cause.
func TestFindings(t *testing.T) {
	everyAgent := testkit.Spec()
	everyAgent.Harnesses = harness.IDs()
	source := testkit.Repo(t, testkit.Engine(t), everyAgent)
	replace := func(file, old, new string) func(*testing.T, string) {
		return func(t *testing.T, dir string) {
			t.Helper()
			text := testkit.Read(t, dir, file)
			if !strings.Contains(text, old) {
				t.Fatalf("%s does not contain %q", file, old)
			}
			testkit.Write(t, strings.Replace(text, old, new, 1), dir, file)
		}
	}
	write := func(file, text string) func(*testing.T, string) {
		return func(t *testing.T, dir string) { t.Helper(); testkit.Write(t, text, dir, file) }
	}
	remove := func(file string) func(*testing.T, string) {
		return func(t *testing.T, dir string) {
			t.Helper()
			if err := os.Remove(filepath.Join(dir, file)); err != nil {
				t.Fatal(err)
			}
		}
	}
	directory := func(file string) func(*testing.T, string) {
		return func(t *testing.T, dir string) {
			t.Helper()
			remove(file)(t, dir)
			if err := os.Mkdir(filepath.Join(dir, file), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	link := "links:\n  - {requirement_id: SR-9, model_element_id: demo-agent, source_path: src, test_case_id: Makefile::x, status: verified}\n"
	trace := "api_version: asdlc.dev/v1\nkind: Traceability\n" + link
	const slice, traceFile = "model/component-slice.yaml", "model/traceability.yaml"
	for _, c := range []struct {
		rule, want string
		damage     func(*testing.T, string)
	}{
		{"managed-files", "is missing. Run", remove("SECURITY.md")},
		{"managed-files", "was changed locally", write("SECURITY.md", "x")},
		{"managed-files", "Cannot read", directory("SECURITY.md")},
		{"managed-files", "policy checksum", replace(manifest.File, "checksum: sha256:", "checksum: sha256:0")},
		{"required-files", "baseline file is missing", remove("AGENTS.md")},
		{"required-files", "baseline file is missing", remove("CLAUDE.md")},
		{"required-files", "baseline file is missing", remove(".codex/hooks.json")},
		{"agent-guide", "The limit is under 200", write("AGENTS.md", strings.Repeat("x\n", 200))},
		{"agent-guide", "", remove("AGENTS.md")},
		{"agent-guardrails", "not valid JSON", write(".claude/settings.json", "{")},
		{"agent-guardrails", "deny rule Read(.env) is missing", write(".claude/settings.json", `{"disableAllHooks": true}`)},
		{"agent-guardrails", "wrong shape", write(".claude/settings.json", `{"permissions": 1}`)},
		{"agent-guardrails", "Claude Code does not run the stop_check hook", write(".claude/settings.json", `{"hooks": {}}`)},
		{"agent-guardrails", "Codex does not run the guard hook", write(".codex/hooks.json", "{}")},
		{"agent-guardrails", "GitHub Copilot does not run the guard hook", write(".github/hooks/asdlc.json", "{}")},
		{"agent-guardrails", "Gemini CLI does not run the guard hook", write(".gemini/settings.json", "{}")},
		{"agent-guardrails", "Grok Build does not run the guard hook", write(".grok/hooks/asdlc.json", "{}")},
		{"agent-guardrails", "OpenCode does not run the guard hook", remove(".opencode/plugins/guardrails/index.ts")},
		{"agent-guardrails", "All hooks are disabled", write(".claude/settings.json", `{"disableAllHooks": true}`)},
		{"agent-guardrails", "Local settings disable", write(".claude/settings.local.json", `{"disableAllHooks": true}`)},
		{"agent-guardrails", "", remove(".claude/settings.json")},
		{"mcp-config", "not valid JSON", write(".mcp.json", "{")},
		{"mcp-config", "seems to hold a token", write(".mcp.json", `{"mcpServers": {"a": {"args": ["ghp_abc"]}}}`)},
		{"mcp-config", "sets API_KEY without", write(".mcp.json", `{"mcpServers": {"a": {"env": {"API_KEY": "abc", "MODE": "x"}}}}`)},
		{"mcp-config", "", write(".mcp.json", `{"mcpServers": {"a": {"headers": {"Authorization": "Bearer ${TOKEN}"}}}}`)},
		{"mcp-config", "", remove(".mcp.json")},
		{"mcp-config", "sets API_KEY without", write("opencode.json", `{"mcp": {"servers": {"a": {"environment": {"API_KEY": "abc"}}}}}`)},
		{"codeowners", "has no CODEOWNERS", remove(".github/CODEOWNERS")},
		{"codeowners", "/src/core/ needs review", write(".github/CODEOWNERS", "# x\n* @acme-architect\n")},
		{"make-targets", `"verify-model" is missing`, replace("Makefile", "\nverify-model:", "\nverify:")},
		{"make-targets", "", remove("Makefile")},
		{"fleet-catalog", "not valid YAML", write("control-tower.yaml", "[")},
		{"fleet-catalog", `metadata.key is "other"`, replace("control-tower.yaml", "key: demo-agent", "key: other")},
		{"fleet-catalog", "", remove("control-tower.yaml")},
		{"committed-secrets", "does not ignore .env", write(".gitignore", "x\n")},
		{"committed-secrets", "tracked by Git", write(".git/index", "\x00\x04.env\x00")},
		{"committed-secrets", "", write(".git/index", "\x00\x0c.env.example\x00")},
		{"template-version", "is not available here", replace(manifest.File, "- id: base", "- id: gone")},
		{"template-version", "Run asdlc-init sync", replace(manifest.File, "- id: base\n      version: ", "- id: base\n      version: 0")},
		{"model", "not valid", write(slice, "kind: x")},
		{"model", "not valid", remove(traceFile)},
		{"model", "unknown model element", write(traceFile, strings.Replace(trace, "element_id: demo-agent", "element_id: x", 1))},
		{"model", `source path "../x" does not exist`, write(traceFile, strings.Replace(trace, "source_path: src", "source_path: ../x", 1))},
		{"model", `test file "gone" does not exist`, write(traceFile, strings.Replace(trace, "Makefile::x", "gone::x", 1))},
		{"model", "unknown status", write(traceFile, strings.Replace(trace, "verified", "hoped", 1))},
		{"model", "1 requirement(s) are planned", write(traceFile, strings.Replace(trace, "verified", "planned", 1))},
		{"model", "", write(traceFile, trace)},
		{"model", "Requirement SR-1 has no mapped test", replace(slice, "requirements: []", "requirements: [{id: SR-1, text: Fast}]")},
		{"model", "Interface I has no contract", replace(slice, "exposes: []", "exposes: [{id: I, name: abc, protocol: openapi, version: '', contract: contracts/no.yaml}]")},
	} {
		dir := t.TempDir()
		if err := os.CopyFS(dir, os.DirFS(source)); err != nil {
			t.Fatal(err)
		}
		c.damage(t, dir)
		r := run(t, dir, c.rule)
		found := c.want == "" && r.Status == plugin.Pass
		for _, f := range r.Findings {
			found = found || c.want != "" && f.Status != plugin.Pass && f.Rule == c.rule && strings.Contains(f.Message, c.want)
		}
		if !found {
			t.Errorf("%s: want %q, got %+v", c.rule, c.want, r)
		}
	}
}

func TestStatus(t *testing.T) {
	for want, statuses := range map[string][]string{"pass": {"pass"}, "warn": {"warn", "pass"}, "fail": {"warn", "fail", "pass"}} {
		r := audit.Report{}
		for _, s := range statuses {
			r.Findings = append(r.Findings, plugin.Finding{Status: s})
		}
		if r.Settle(); r.Status != want {
			t.Errorf("%v gave %s", statuses, r.Status)
		}
	}
}

func TestPluginRules(t *testing.T) {
	t.Setenv("ASDLC_HOME", t.TempDir())
	store, err := plugin.DefaultStore()
	testkit.Must(t, store, err)
	entry, err := store.Install(t.Context(), testkit.Plugin(t))
	testkit.Must(t, entry, err)
	e := testkit.Engine(t)
	if err := e.Host.LoadStore(t.Context(), store); err != nil {
		t.Fatal(err)
	}
	defer e.Host.Close(t.Context())
	dir := testkit.Repo(t, e, testkit.Spec())
	r, _, err := audit.Run(t.Context(), dir, e.Host, nil)
	if last := testkit.Must(t, r, err).Findings[len(r.Findings)-1]; last.Rule != "test-plugin/seen" || last.Message == "0 files" {
		t.Errorf("got %+v", last)
	}
	text := testkit.Read(t, dir, manifest.File)
	testkit.Write(t, strings.Replace(text, "description: Answers questions", "description: Audit-crash", 1), dir, manifest.File)
	if _, _, err := audit.Run(t.Context(), dir, e.Host, nil); err == nil || !strings.Contains(err.Error(), "it broke") {
		t.Errorf("got %v", err)
	}
}

func TestRunErrors(t *testing.T) {
	h := testkit.Engine(t).Host
	if _, _, err := audit.Run(t.Context(), ".", h, []string{"guess"}); err == nil || !strings.Contains(err.Error(), "unknown rule") {
		t.Errorf("got %v", err)
	}
	if _, _, err := audit.Run(t.Context(), t.TempDir(), h, nil); err == nil {
		t.Error("a directory without a manifest was audited")
	}
}
