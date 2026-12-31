package scaffold_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/m-ujaffer/asdlc-tui/internal/harness"
	"github.com/m-ujaffer/asdlc-tui/internal/testkit"
)

// payloads are the events that each coding agent sends, as seen in real runs.
// %s is the value under test: a command, or a path.
var payloads = map[string]struct{ shell, read, write string }{
	harness.ClaudeCode: {
		`{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"%s"}}`,
		`{"hook_event_name":"PreToolUse","tool_name":"Read","tool_input":{"file_path":"%s"}}`,
		`{"hook_event_name":"PreToolUse","tool_name":"Write","tool_input":{"file_path":"%s","content":""}}`,
	},
	harness.Codex: {
		`{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"%s"}}`, "",
		`{"hook_event_name":"PreToolUse","tool_name":"apply_patch","tool_input":{"command":"*** Begin Patch\n*** Add File: ok.py\n+rm -rf /\n*** Update File: %s\n+x\n*** End Patch"}}`,
	},
	harness.Copilot: {
		`{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":"{\"command\":\"%s\"}"}`,
		`{"hook_event_name":"PreToolUse","tool_name":"Read","tool_input":{"path":"%s"}}`,
		`{"hook_event_name":"PreToolUse","tool_name":"Write","tool_input":{"path":"%s","file_text":""}}`,
	},
	harness.Gemini: {
		`{"hook_event_name":"BeforeTool","tool_name":"run_shell_command","tool_input":{"command":"%s"}}`,
		`{"hook_event_name":"BeforeTool","tool_name":"read_many_files","tool_input":{"include":["README.md","%s"]}}`,
		`{"hook_event_name":"BeforeTool","tool_name":"replace","tool_input":{"file_path":"%s"}}`,
	},
	harness.GrokBuild: {
		`{"hookEventName":"PreToolUse","toolName":"run_terminal_command","toolInput":{"command":"%s"}}`,
		`{"hookEventName":"PreToolUse","toolName":"read_file","toolInput":{"target_file":"%s"}}`,
		`{"hookEventName":"PreToolUse","toolName":"search_replace","toolInput":{"file_path":"%s"}}`,
	},
	harness.OpenCode: {
		`{"hook_event_name":"PreToolUse","tool_name":"shell","tool_input":{"command":"%s"}}`,
		`{"hook_event_name":"PreToolUse","tool_name":"read","tool_input":{"path":"%s"}}`,
		`{"hook_event_name":"PreToolUse","tool_name":"patch","tool_input":{"patchText":"*** Begin Patch\n*** Delete File: %s\n*** End Patch"}}`,
	},
}

var hookCommand = regexp.MustCompile(`"(?:command|bash)": ("python3 .*?[^\\]")`)

// commands returns the hook commands in a settings file, by hook name.
func commands(t *testing.T, dir, config string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, m := range hookCommand.FindAllStringSubmatch(testkit.Read(t, dir, config), -1) {
		var command string
		if err := json.Unmarshal([]byte(m[1]), &command); err != nil {
			t.Fatal(err)
		}
		name := strings.TrimSuffix(filepath.Base(strings.Split(command, `.py"`)[0]), ".py")
		out[name] = command
	}
	return out
}

func everyHarness(t *testing.T) (string, []string) {
	t.Helper()
	s := testkit.Spec()
	s.Harnesses = harness.IDs()
	dir := testkit.Repo(t, testkit.Engine(t), s)
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	return dir, []string{"GEMINI_PROJECT_DIR=" + dir, "COPILOT_PROJECT_DIR=" + dir, "GROK_WORKSPACE_ROOT=" + dir}
}

// TestEveryHarnessBlocks runs the guard command of each generated settings
// file with the events of that coding agent.
func TestEveryHarnessBlocks(t *testing.T) {
	dir, env := everyHarness(t)
	for _, h := range harness.All {
		guard := commands(t, dir, h.Config)["guard"]
		if h.ID == harness.OpenCode { // its plugin starts the hook without a shell
			guard = "python3 .agents/hooks/guard.py opencode"
		}
		p := payloads[h.ID]
		for _, c := range []struct{ payload, value, blocked string }{
			{p.shell, "make test", ""}, {p.shell, "cat .env", "secrets"}, {p.shell, "git push origin main", "protected-branch"},
			{p.read, "README.md", ""}, {p.read, "config/.env.local", "secrets"},
			{p.write, "src/x.py", ""}, {p.write, ".agents/hooks/guard.py", "governed-file"}, {p.write, h.Config, "governed-file"},
			{p.write, dir + "/infra/prod/main.tf", "production"},
			{"{%s", "", "crash"}, {`["%s"]`, "", "crash"}, {`{"tool_name":"apply_patch","tool_input":{"command":"%s"}}`, "x", "crash"},
		} {
			if c.payload == "" {
				continue
			}
			code, out := script(t, dir, strings.Replace(c.payload, "%s", c.value, 1), env, "sh", "-c", guard)
			denied := code != 0 || strings.Contains(out, `"permissionDecision": "deny"`)
			named := c.blocked == "crash" || c.blocked == "" || strings.Contains(out, "Blocked by "+c.blocked)
			if denied != (c.blocked != "") || !named {
				t.Errorf("%s %s %q: exit %d, want %q blocked: %s", h.ID, c.payload, c.value, code, c.blocked, out)
			}
		}
	}
}

// TestEveryHarnessHearsProblems checks the answers after an edit and at the end
// of the work.
func TestEveryHarnessHearsProblems(t *testing.T) {
	dir, env := everyHarness(t)
	testkit.Write(t, "x = (\n", dir, "src/broken.py")
	testkit.Write(t, "verify-model:\n\t@echo drift; exit 1\n", dir, "Makefile")
	testkit.Write(t, "#!/bin/sh\necho cannot parse; exit 1\n", dir, "bin/uv")
	if err := os.Chmod(filepath.Join(dir, "bin/uv"), 0o755); err != nil {
		t.Fatal(err)
	}
	env = append(env, "PATH="+filepath.Join(dir, "bin")+":"+os.Getenv("PATH"))
	for _, h := range harness.All {
		if h.ID == harness.OpenCode {
			continue // OpenCode only shows the output of its own tools
		}
		run := commands(t, dir, h.Config)
		edit := strings.Replace(payloads[h.ID].write, "%s", "src/broken.py", 1)
		for _, c := range []struct{ hook, event, want, json string }{
			{"format_file", edit, "The formatter failed on src/broken.py", "dditional"},
			{"stop_check", `{"hook_event_name":"Stop"}`, "make verify-model fails", "e"},
			{"stop_check", `{"stop_hook_active":true}`, "", ""},
		} {
			code, out := script(t, dir, c.event, env, "sh", "-c", run[c.hook])
			switch {
			case c.want == "" && (code != 0 || out != ""), !strings.Contains(out, c.want):
				t.Errorf("%s %s: exit %d %s", h.ID, c.hook, code, out)
			case c.want != "" && (h.ID == harness.ClaudeCode || h.ID == harness.Codex):
				if code != 2 {
					t.Errorf("%s %s: exit %d, want 2: %s", h.ID, c.hook, code, out)
				}
			case c.want != "" && (code != 0 || !json.Valid([]byte(out)) || !strings.Contains(out, c.json)):
				t.Errorf("%s %s must answer in JSON: exit %d %s", h.ID, c.hook, code, out)
			}
		}
	}
	// Copilot and Grok Build also run the hooks of Claude Code. Only the guard may act twice.
	run := commands(t, dir, ".claude/settings.json")
	for _, hook := range []string{"format_file", "stop_check"} {
		if code, out := script(t, dir, strings.Replace(payloads[harness.ClaudeCode].write, "%s", "src/broken.py", 1), append(env, "COPILOT_CLI=1"), "sh", "-c", run[hook]); code != 0 || out != "" {
			t.Errorf("%s ran twice: exit %d %s", hook, code, out)
		}
	}
}

// TestOpenCodePlugin loads the plugin the way OpenCode does.
func TestOpenCodePlugin(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	dir, _ := everyHarness(t)
	const driver = `
const plugin = (await import(process.argv[2])).default
const hooks = {}
plugin.setup({ location: { directory: process.cwd() }, tool: { hook: (name, run) => { hooks[name] = run } } })
for (const [tool, input] of [["read", { path: ".env" }], ["read", { path: "README.md" }]]) {
  try { hooks["execute.before"]({ tool, input }); console.log("allowed") } catch (e) { console.log(e.message.trim()) }
}
hooks["execute.after"]({ tool: "read", input: { path: "README.md" }, status: "completed" })
`
	file := testkit.Write(t, driver, t.TempDir(), "driver.mjs")
	code, out := script(t, dir, "", nil, node, "--experimental-strip-types", "--no-warnings", file, filepath.Join(dir, ".opencode/plugins/guardrails/index.ts"))
	if want := "Blocked by secrets: .env is a secret or state file.\nallowed\n"; code != 0 || out != want {
		t.Errorf("exit %d, got %s", code, out)
	}
}
