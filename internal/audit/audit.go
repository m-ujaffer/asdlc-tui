// Package audit compares a repository with its manifest, its model and the
// organization's standards.
package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/m-ujaffer/asdlc-tui/internal/harness"
	"github.com/m-ujaffer/asdlc-tui/internal/layer"
	"github.com/m-ujaffer/asdlc-tui/internal/manifest"
	"github.com/m-ujaffer/asdlc-tui/internal/model"
	"github.com/m-ujaffer/asdlc-tui/internal/plugin"
	"github.com/m-ujaffer/asdlc-tui/internal/yamlx"
)

// Report is the result of an audit.
type Report struct {
	ComponentID string           `json:"component_id"`
	Status      string           `json:"status"`
	Findings    []plugin.Finding `json:"findings"`
}

// Repo is the repository under audit.
type Repo struct {
	Dir      string
	Manifest *manifest.Manifest
	Host     *plugin.Host
}

// Rule is a built-in check.
type rule struct {
	name string
	run  func(*Repo) []plugin.Finding
}

var rules = []rule{
	{"managed-files", managedFiles},
	{"required-files", requiredFiles},
	{"agent-guide", agentGuide},
	{"agent-guardrails", guardrails},
	{"mcp-config", mcpConfig},
	{"codeowners", codeowners},
	{"make-targets", makeTargets},
	{"fleet-catalog", fleetCatalog},
	{"committed-secrets", committedSecrets},
	{"template-version", templateVersion},
	{"model", modelRule},
}

// RuleNames lists the built-in rules.
func RuleNames() []string {
	names := make([]string, len(rules))
	for i, r := range rules {
		names[i] = r.name
	}
	return names
}

// Run audits a repository. With only set, just those built-in rules run.
func Run(ctx context.Context, dir string, host *plugin.Host, only []string) (*Report, *manifest.Manifest, error) {
	for _, o := range only {
		if !slices.Contains(RuleNames(), o) {
			return nil, nil, fmt.Errorf("unknown rule %q. Rules: %s", o, strings.Join(RuleNames(), ", "))
		}
	}
	m, err := manifest.Load(dir)
	if err != nil {
		return nil, nil, err
	}
	repo := &Repo{Dir: dir, Manifest: m, Host: host}
	r := &Report{ComponentID: m.ComponentID}
	for _, b := range rules {
		if len(only) > 0 && !slices.Contains(only, b.name) {
			continue
		}
		findings := b.run(repo)
		if len(findings) == 0 {
			findings = []plugin.Finding{{Status: plugin.Pass, Message: "No problems found"}}
		}
		for _, f := range findings {
			f.Rule = b.name
			r.Findings = append(r.Findings, f)
		}
	}
	if len(only) == 0 {
		req := plugin.AuditRequest{Spec: m.Spec, Files: repo.snapshot()}
		for _, a := range host.Auditors {
			f, err := a.Audit(ctx, req)
			if err != nil {
				return nil, nil, err
			}
			r.Findings = append(r.Findings, f...)
		}
	}
	r.Settle()
	return r, m, nil
}

// Settle derives the overall status from the findings.
func (r *Report) Settle() {
	r.Status = plugin.Pass
	for _, f := range r.Findings {
		if f.Status == plugin.Fail {
			r.Status = plugin.Fail
			return
		}
		if f.Status == plugin.Warn {
			r.Status = plugin.Warn
		}
	}
}

func fail(path, format string, args ...any) plugin.Finding {
	return plugin.Finding{Status: plugin.Fail, Path: path, Message: fmt.Sprintf(format, args...)}
}

func warn(path, format string, args ...any) plugin.Finding {
	return plugin.Finding{Status: plugin.Warn, Path: path, Message: fmt.Sprintf(format, args...)}
}

func (r *Repo) read(name string) ([]byte, error) {
	return os.ReadFile(filepath.Join(r.Dir, filepath.FromSlash(name)))
}

func (r *Repo) exists(name string) bool {
	_, err := os.Stat(filepath.Join(r.Dir, filepath.FromSlash(name)))
	return err == nil
}

// snapshot gathers managed files and model documents for plugin rules.
func (r *Repo) snapshot() []plugin.TextFile {
	names := []string{manifest.TowerFile, "model/component-slice.yaml", "model/traceability.yaml", "Makefile"}
	for _, f := range r.Manifest.ManagedFiles {
		names = append(names, f.Path)
	}
	var out []plugin.TextFile
	for _, n := range names {
		if data, err := r.read(n); err == nil {
			out = append(out, plugin.TextFile{Path: n, Content: string(data)})
		}
	}
	return out
}

func managedFiles(r *Repo) []plugin.Finding {
	var out []plugin.Finding
	for _, f := range r.Manifest.ManagedFiles {
		data, err := r.read(f.Path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			out = append(out, fail(f.Path, "The governance file is missing. Run asdlc-init sync"))
		case err != nil:
			out = append(out, fail(f.Path, "Cannot read the governance file: %v", err))
		case manifest.Sum(data) != f.SHA256:
			out = append(out, fail(f.Path, "The governance file was changed locally. Run asdlc-init sync to review it"))
		}
	}
	if got := manifest.Checksum(r.Manifest.ManagedFiles); got != r.Manifest.Policy.Checksum {
		out = append(out, fail(manifest.File, "The policy checksum does not match the managed file list"))
	}
	return out
}

func requiredFiles(r *Repo) []plugin.Finding {
	required := []string{
		"AGENTS.md", ".agents/hooks/guard.py", ".editorconfig", "lefthook.yml", "Makefile",
		"SECURITY.md", ".gitignore", ".env.example", ".devcontainer/devcontainer.json", manifest.TowerFile,
		"docs/adr/0000-template.md", "docs/adr/0001-initial-architecture.md",
		"model/component-slice.yaml", "model/traceability.yaml",
	}
	for _, h := range r.harnesses() {
		required = append(required, h.Config)
		if h.ID == harness.ClaudeCode {
			required = append(required, "CLAUDE.md") // it does not read AGENTS.md by itself
		}
	}
	var out []plugin.Finding
	for _, f := range required {
		if !r.exists(f) {
			out = append(out, fail(f, "The baseline file is missing"))
		}
	}
	return out
}

const maxGuideLines = 200

func agentGuide(r *Repo) []plugin.Finding {
	data, err := r.read("AGENTS.md")
	if err != nil {
		return nil // required-files reports it
	}
	if n := strings.Count(string(data), "\n"); n >= maxGuideLines {
		return []plugin.Finding{fail("AGENTS.md", "The file has %d lines. The limit is under %d", n, maxGuideLines)}
	}
	return nil
}

// harnesses lists the coding agents that the repository is set up for.
func (r *Repo) harnesses() []harness.Harness {
	var out []harness.Harness
	for _, id := range r.Manifest.Spec.Harnesses {
		if h, ok := harness.Get(id); ok {
			out = append(out, h)
		}
	}
	return out
}

// openCodePlugin runs the hooks, because OpenCode has no hook settings.
const openCodePlugin = ".opencode/plugins/guardrails/index.ts"

// guardrails checks that every coding agent runs the shared hooks.
func guardrails(r *Repo) []plugin.Finding {
	var out []plugin.Finding
	for _, h := range r.harnesses() {
		data, err := r.read(h.Config)
		if err != nil {
			continue // required-files reports it
		}
		if !json.Valid(data) {
			out = append(out, fail(h.Config, "The file is not valid JSON"))
			continue
		}
		path, format, hooks := h.Config, ".agents/hooks/%s.py", []string{"guard", "format_file", "telemetry", "stop_check"}
		if h.ID == harness.OpenCode {
			path, format, hooks = openCodePlugin, `hook("%s"`, hooks[:3]
			data, _ = r.read(path) // a missing file fails every check below
		}
		for _, name := range hooks {
			if !strings.Contains(string(data), fmt.Sprintf(format, name)) {
				out = append(out, fail(path, "%s does not run the %s hook", h.Title, name))
			}
		}
		if h.ID == harness.ClaudeCode {
			out = append(out, claudeSettings(r, h.Config, data)...)
		}
	}
	return out
}

type settings struct {
	Permissions struct {
		Deny []string `json:"deny"`
	} `json:"permissions"`
	DisableAllHooks bool `json:"disableAllHooks"`
}

func claudeSettings(r *Repo, path string, data []byte) []plugin.Finding {
	var s settings
	if err := json.Unmarshal(data, &s); err != nil {
		return []plugin.Finding{fail(path, "The settings have the wrong shape: %v", err)}
	}
	var out []plugin.Finding
	for _, rule := range []string{"Read(.env)", "Edit(.env)", "Read(secrets/**)", "Edit(*.tfstate)"} {
		if !slices.Contains(s.Permissions.Deny, rule) {
			out = append(out, fail(path, "The deny rule %s is missing", rule))
		}
	}
	if s.DisableAllHooks {
		out = append(out, fail(path, "All hooks are disabled"))
	}
	if data, err := r.read(".claude/settings.local.json"); err == nil && strings.Contains(string(data), `"disableAllHooks": true`) {
		out = append(out, warn(".claude/settings.local.json", "Local settings disable the guardrail hooks"))
	}
	return out
}

var tokenRe = regexp.MustCompile(`(?i)(ghp_|github_pat_|sk-[a-z0-9-]{16}|xox[baprs]-|AKIA[0-9A-Z]{16}|glpat-|eyJ[A-Za-z0-9_-]{20})`)

type mcpServer struct {
	Env         map[string]string `json:"env"`
	Environment map[string]string `json:"environment"`
	Headers     map[string]string `json:"headers"`
}

func mcpConfig(r *Repo) []plugin.Finding {
	var out []plugin.Finding
	for _, path := range []string{".mcp.json", ".cursor/mcp.json", "opencode.json"} {
		data, err := r.read(path)
		if err != nil {
			continue // not every coding agent uses it
		}
		var doc struct {
			Servers map[string]mcpServer `json:"mcpServers"`
			MCP     struct {
				Servers map[string]mcpServer `json:"servers"`
			} `json:"mcp"` // OpenCode
		}
		if err := json.Unmarshal(data, &doc); err != nil {
			out = append(out, fail(path, "The file is not valid JSON: %v", err))
			continue
		}
		if tokenRe.Match(data) {
			out = append(out, fail(path, "The file seems to hold a token. Use a placeholder for an environment variable"))
		}
		for _, servers := range []map[string]mcpServer{doc.Servers, doc.MCP.Servers} {
			for name, s := range servers {
				for _, values := range []map[string]string{s.Env, s.Environment, s.Headers} {
					for key, value := range values {
						if secretName(key) && !strings.Contains(value, "${") && !strings.Contains(value, "{env:") {
							out = append(out, fail(path, "Server %s sets %s without a placeholder for an environment variable", name, key))
						}
					}
				}
			}
		}
	}
	return out
}

func secretName(k string) bool {
	k = strings.ToLower(k)
	return slices.ContainsFunc([]string{"token", "secret", "password", "key", "authorization"}, func(s string) bool { return strings.Contains(k, s) })
}

func codeownersPath(r *Repo) string {
	for _, p := range []string{".github/CODEOWNERS", "CODEOWNERS", ".gitlab/CODEOWNERS", "docs/CODEOWNERS"} {
		if r.exists(p) {
			return p
		}
	}
	return ""
}

func codeowners(r *Repo) []plugin.Finding {
	path := codeownersPath(r)
	if path == "" {
		return []plugin.Finding{fail("CODEOWNERS", "The repository has no CODEOWNERS file")}
	}
	data, _ := r.read(path) // it exists; an unreadable file fails every gate below
	owners := map[string][]string{}
	for _, line := range strings.Split(string(data), "\n") {
		if f := strings.Fields(line); len(f) > 1 && !strings.HasPrefix(f[0], "#") {
			owners[f[0]] = f[1:]
		}
	}
	architect := r.Manifest.Spec.Repo.Architect
	var out []plugin.Finding
	for _, gate := range []string{"/AGENTS.md", "/.agents/", "/model/", "/src/core/", "/infra/", "/docs/adr/"} {
		if !slices.Contains(owners[gate], architect) {
			out = append(out, fail(path, "%s needs review by the Solution Architect %s", gate, architect))
		}
	}
	return out
}

func makeTargets(r *Repo) []plugin.Finding {
	data, err := r.read("Makefile")
	if err != nil {
		return nil // required-files reports it
	}
	var out []plugin.Finding
	for _, t := range []string{"setup", "lint", "test", "verify-model", "security", "build", "run", "verify-all"} {
		if !regexp.MustCompile(`(?m)^` + t + `:`).Match(data) {
			out = append(out, fail("Makefile", "The target %q is missing", t))
		}
	}
	return out
}

func fleetCatalog(r *Repo) []plugin.Finding {
	data, err := r.read(manifest.TowerFile)
	if err != nil {
		return nil // required-files reports it
	}
	var doc struct {
		APIVersion string `yaml:"apiVersion"`
		Metadata   struct {
			Key string `yaml:"key"`
		} `yaml:"metadata"`
		Spec struct {
			Team  string `yaml:"team"`
			ASDLC struct {
				Autonomy string `yaml:"autonomy_level"`
				Domain   string `yaml:"domain"`
			} `yaml:"asdlc"`
		} `yaml:"spec"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return []plugin.Finding{fail(manifest.TowerFile, "The file is not valid YAML: %v", err)}
	}
	var out []plugin.Finding
	m := r.Manifest
	for _, c := range []struct{ field, got, want string }{
		{"metadata.key", doc.Metadata.Key, m.ComponentID},
		{"spec.team", doc.Spec.Team, m.OwnerSquad},
		{"spec.asdlc.domain", doc.Spec.ASDLC.Domain, m.Domain},
		{"spec.asdlc.autonomy_level", doc.Spec.ASDLC.Autonomy, m.AutonomyLevel},
	} {
		if c.got != c.want {
			out = append(out, fail(manifest.TowerFile, "%s is %q, and the manifest says %q", c.field, c.got, c.want))
		}
	}
	return out
}

func committedSecrets(r *Repo) []plugin.Finding {
	var out []plugin.Finding
	ignore, _ := r.read(".gitignore") // a missing file is reported by required-files
	lines := strings.Split(string(ignore), "\n")
	if !slices.Contains(lines, ".env") && !slices.Contains(lines, ".env*") {
		out = append(out, fail(".gitignore", "The file does not ignore .env"))
	}
	if index, err := r.read(".git/index"); err == nil {
		// The index stores paths as plain bytes that end in NUL.
		if regexp.MustCompile(`[^A-Za-z0-9_./-]\.env\x00`).Match(index) {
			out = append(out, fail(".env", "The file is tracked by Git. Remove it and rotate its secrets"))
		}
	}
	return out
}

func templateVersion(r *Repo) []plugin.Finding {
	known := map[string]string{}
	for _, l := range r.Host.Catalog.All() {
		known[l.ID] = l.Version
	}
	var out []plugin.Finding
	for _, l := range r.Manifest.Template.Layers {
		v, ok := known[l.ID]
		if !ok {
			out = append(out, warn(manifest.File, "Layer %s is not available here. Install its plugin or pass --template-repo", l.ID))
		} else if v != l.Version {
			out = append(out, warn(manifest.File, "Layer %s is at %s, and %s is available. Run asdlc-init sync", l.ID, l.Version, v))
		}
	}
	return out
}

func loadYAML[T interface{ Check(string) error }](r *Repo, path, kind string, out T) *plugin.Finding {
	data, err := r.read(path)
	if err == nil {
		err = yamlx.DecodeStrict(data, out)
	}
	if err == nil {
		err = out.Check(kind)
	}
	if err != nil {
		f := fail(path, "The file is not valid: %v", err)
		return &f
	}
	return nil
}

func modelRule(r *Repo) []plugin.Finding {
	slice, trace := &model.Slice{}, &model.Traceability{}
	if f := loadYAML(r, "model/component-slice.yaml", model.KindSlice, slice); f != nil {
		return []plugin.Finding{*f}
	}
	if f := loadYAML(r, "model/traceability.yaml", model.KindTraceability, trace); f != nil {
		return []plugin.Finding{*f}
	}
	const path = "model/traceability.yaml"
	var out []plugin.Finding
	for _, i := range slices.Concat(slice.Exposes, slice.Consumes) {
		if layer.SafePath(i.Contract) != nil || !r.exists("model/"+i.Contract) {
			out = append(out, fail("model/"+i.Contract, "Interface %s has no contract file", i.ID))
		}
	}
	mapped, planned := map[string]bool{}, 0
	for _, l := range trace.Links {
		mapped[l.RequirementID] = true
		if !slices.Contains(slice.ElementIDs, l.ModelElementID) {
			out = append(out, fail(path, "%s refers to unknown model element %q", l.RequirementID, l.ModelElementID))
		}
		file, _, _ := strings.Cut(l.TestCaseID, "::")
		for what, p := range map[string]string{"source path": l.SourcePath, "test file": file} {
			if layer.SafePath(p) != nil || !r.exists(p) {
				out = append(out, fail(path, "%s: the %s %q does not exist", l.RequirementID, what, p))
			}
		}
		if l.Status == model.StatusPlanned {
			planned++
		} else if l.Status != model.StatusVerified {
			out = append(out, fail(path, "%s has unknown status %q", l.RequirementID, l.Status))
		}
	}
	for _, req := range slice.Requirements {
		if !mapped[req.ID] {
			out = append(out, fail(path, "Requirement %s has no mapped test", req.ID))
		}
	}
	if planned > 0 {
		out = append(out, warn(path, "%d requirement(s) are planned and not verified yet", planned))
	}
	return out
}
