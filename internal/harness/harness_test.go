package harness_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/m-ujaffer/asdlc-tui/internal/harness"
)

const reviewer = "---\nname: reviewer\ndescription: Checks a change, \"quoted\"\ntools: Read, Bash\n---\n\nRead the change.\n"

func TestAgentFormats(t *testing.T) {
	writer := strings.Replace(reviewer, "Read, Bash", "Read, Edit", 1)
	for id, want := range map[string][3]string{ // extension, text for a reviewer, extra text for a writer
		harness.ClaudeCode: {".md", "tools: Read, Bash", "tools: Read, Edit"},
		harness.Codex:      {".toml", "description = \"Checks a change, \\\"quoted\\\"\"\ndeveloper_instructions = '''\nRead the change.\n'''\n", "name = \"reviewer\""},
		harness.Copilot:    {".md", "tools: [read, search, execute]", "tools: [read, search, edit, execute]"},
		harness.Gemini:     {".md", "  - run_shell_command\n---", "  - write_file"},
		harness.GrokBuild:  {".md", "name: reviewer\n", "name: reviewer\n"},
		harness.OpenCode:   {".md", `{action: edit, resource: "*", effect: deny}`, "mode: subagent\n---"},
	} {
		h, ok := harness.Get(id)
		if !ok {
			t.Fatalf("%s is unknown", id)
		}
		path, text, err := h.Agent(h.Home+"/agents/reviewer.md", reviewer)
		if err != nil || path != h.Home+"/agents/reviewer"+want[0] || !strings.Contains(text, want[1]) || !strings.Contains(text, "Read the change.\n") {
			t.Errorf("%s: %s %v\n%s", id, path, err, text)
		}
		if name, ok := harness.AgentName(path); !ok || name != "reviewer" {
			t.Errorf("%s: %s names the agent %q", id, path, name)
		}
		if _, text, _ := h.Agent(path, writer); !strings.Contains(text, want[2]) {
			t.Errorf("%s: the writer lacks %q:\n%s", id, want[2], text)
		}
	}
}

func TestAgentProblems(t *testing.T) {
	codex, _ := harness.Get(harness.Codex)
	for want, text := range map[string]string{
		"starts with a header": "Read the change.\n",
		"field color":          strings.Replace(reviewer, "tools:", "color:", 1),
		"cannot contain":       reviewer + "'''\n",
	} {
		if _, _, err := codex.Agent("a.md", text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	if _, ok := harness.Get("vim"); ok {
		t.Error("vim is not a harness")
	}
	for _, path := range []string{"docs/a.md", ".claude/agents/a.txt"} {
		if name, ok := harness.AgentName(path); ok {
			t.Errorf("%s is not agent %s", path, name)
		}
	}
}

func TestHomes(t *testing.T) {
	for _, c := range []struct{ ids, want []string }{
		{[]string{harness.ClaudeCode}, []string{".claude"}},
		{[]string{harness.OpenCode, harness.Codex}, []string{".agents"}},
		{harness.IDs(), []string{".agents", ".claude"}},
	} {
		if got := harness.Homes(c.ids); !slices.Equal(got, c.want) {
			t.Errorf("%v: got %v", c.ids, got)
		}
	}
}
