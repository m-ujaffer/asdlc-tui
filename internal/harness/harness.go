// Package harness describes the coding agents that a repository can be set up
// for. docs/HARNESSES.md says what each one enforces.
package harness

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/m-ujaffer/asdlc-tui/internal/yamlx"
)

// The supported harnesses.
const (
	ClaudeCode = "claude-code"
	Codex      = "codex"
	Copilot    = "copilot"
	Gemini     = "gemini-cli"
	GrokBuild  = "grok-build"
	OpenCode   = "opencode"
)

// SharedHome holds the hooks, and the rules and skills for every harness that
// does not have its own format for them.
const SharedHome = ".agents"

const claudeHome = ".claude"

// Harness is one coding agent.
type Harness struct {
	ID, Title, Description string
	// Home is the directory that holds its subagents, in agents/.
	Home string
	// Config is the file that turns the guardrail hooks on.
	Config string
}

// All lists the harnesses in the order the wizard shows them.
var All = []Harness{
	{ClaudeCode, "Claude Code", "Anthropic", claudeHome, ".claude/settings.json"},
	{OpenCode, "OpenCode", "open source, works with most models, local ones included", ".opencode", ".opencode/opencode.json"},
	{Codex, "Codex", "OpenAI, open source CLI", ".codex", ".codex/hooks.json"},
	{Copilot, "GitHub Copilot", "CLI and cloud agent", ".github", ".github/hooks/asdlc.json"},
	{Gemini, "Gemini CLI", "Google, open source, needs an API key or an enterprise license", ".gemini", ".gemini/settings.json"},
	{GrokBuild, "Grok Build", "formerly Cursor", ".grok", ".grok/hooks/asdlc.json"},
}

// Get returns a harness by id.
func Get(id string) (Harness, bool) {
	i := slices.IndexFunc(All, func(h Harness) bool { return h.ID == id })
	if i < 0 {
		return Harness{}, false
	}
	return All[i], true
}

// IDs lists every harness id.
func IDs() []string {
	out := make([]string, len(All))
	for i, h := range All {
		out[i] = h.ID
	}
	return out
}

// Homes returns where the rules and skills go for a choice of harnesses.
// Claude Code reads only its own directory. The others share one.
func Homes(ids []string) []string {
	var out []string
	if slices.ContainsFunc(ids, func(id string) bool { return id != ClaudeCode }) {
		out = append(out, SharedHome)
	}
	if slices.Contains(ids, ClaudeCode) {
		out = append(out, claudeHome)
	}
	return out
}

// AgentName returns the subagent that a file defines.
func AgentName(path string) (string, bool) {
	for _, h := range All {
		name, ok := strings.CutPrefix(path, h.Home+"/agents/")
		if !ok {
			continue
		}
		for _, ext := range []string{".md", ".toml"} {
			if base, ok := strings.CutSuffix(name, ext); ok {
				return base, true
			}
		}
	}
	return "", false
}

type header struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	Tools       string `yaml:"tools"`
}

// Agent converts a subagent from the Claude Code format to the format of the
// harness. It returns the new path and content.
func (h Harness) Agent(path, content string) (string, string, error) {
	if h.ID == ClaudeCode {
		return path, content, nil
	}
	parts := strings.SplitN(content, "---\n", 3)
	if len(parts) != 3 || parts[0] != "" {
		return "", "", fmt.Errorf("%s: a subagent starts with a header between --- lines", path)
	}
	var in header
	if err := yamlx.DecodeStrict([]byte(parts[1]), &in); err != nil {
		return "", "", fmt.Errorf("%s: %w", path, err)
	}
	body := strings.TrimSpace(parts[2]) + "\n"
	writes := strings.Contains(in.Tools, "Edit")
	if h.ID == Codex {
		if strings.Contains(body, "'''") {
			return "", "", fmt.Errorf("%s: a subagent cannot contain '''", path)
		}
		text := fmt.Sprintf("name = %s\ndescription = %s\ndeveloper_instructions = '''\n%s'''\n", quote(in.Name), quote(in.Description), body)
		return strings.TrimSuffix(path, ".md") + ".toml", text, nil
	}
	lines := []string{"name: " + in.Name, "description: " + quote(in.Description)}
	switch h.ID {
	case OpenCode:
		lines = append(lines, "mode: subagent")
		if !writes {
			lines = append(lines, "permissions:", `  - {action: edit, resource: "*", effect: deny}`)
		}
	case GrokBuild:
		// These agents run make, so readonly would stop their work.
	case Gemini:
		lines = append(lines, "kind: local", "tools:", "  - read_file", "  - grep_search", "  - glob", "  - run_shell_command")
		if writes {
			lines = append(lines, "  - replace", "  - write_file")
		}
	case Copilot:
		tools := "[read, search, execute]"
		if writes {
			tools = "[read, search, edit, execute]"
		}
		lines = append(lines, "tools: "+tools)
	}
	return path, "---\n" + strings.Join(lines, "\n") + "\n---\n\n" + body, nil
}

// quote writes a string that is valid in YAML and in TOML.
func quote(v string) string {
	data, _ := json.Marshal(v) // a string always encodes
	return string(data)
}
