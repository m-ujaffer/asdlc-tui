package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/m-ujaffer/asdlc-tui/internal/manifest"
	"github.com/m-ujaffer/asdlc-tui/internal/spec"
	"github.com/m-ujaffer/asdlc-tui/internal/testkit"
	"github.com/m-ujaffer/asdlc-tui/internal/tui"
	"github.com/m-ujaffer/asdlc-tui/internal/yamlx"
)

// harness runs commands in an empty directory with an empty plugin store.
type harness struct {
	t        *testing.T
	app      *App
	out, err bytes.Buffer
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	t.Setenv("ASDLC_HOME", t.TempDir())
	t.Setenv("CONTROL_TOWER_URL", "")
	t.Chdir(t.TempDir())
	h := &harness{t: t, app: NewApp("1.0.0")}
	h.app.Out, h.app.Err, h.app.In = &h.out, &h.err, strings.NewReader("")
	h.app.IsTerminal = func() bool { return false }
	h.app.Run = func(context.Context, string, string, ...string) error { return nil }
	return h
}

// run checks the exit code and that the output has the expected text.
func (h *harness) run(code int, want string, args ...string) {
	h.t.Helper()
	h.out.Reset()
	h.err.Reset()
	h.app.templateRepo = ""
	got := h.app.Main(h.t.Context(), args)
	if text := h.out.String() + h.err.String(); got != code || !strings.Contains(text, want) {
		h.t.Fatalf("%v: exit %d, want %d and %q:\n%s", args, got, code, want, text)
	}
}

// config writes a spec file and returns its path.
func (h *harness) config(change func(*spec.Spec)) string {
	h.t.Helper()
	s := testkit.Spec()
	if change != nil {
		change(&s)
	}
	return testkit.Write(h.t, string(yamlx.Marshal(s)), h.t.TempDir(), "spec.yaml")
}

func (h *harness) create(change func(*spec.Spec)) string {
	h.t.Helper()
	h.run(ExitOK, "Created demo-agent", "new", "--config", h.config(change), "--non-interactive")
	return "demo-agent"
}

var modelFile = filepath.Join(testkit.Root(), "examples", "models", "payments-system.yaml")

func TestNewHeadless(t *testing.T) {
	h := newHarness(t)
	file := h.config(nil)
	h.run(ExitOK, "Nothing was written", "new", "--config", file, "--dry-run")
	if entries, _ := os.ReadDir("."); len(entries) != 0 {
		t.Fatalf("--dry-run wrote %v", entries)
	}
	h.run(ExitOK, "Installed the Git hooks", "new", "--config", file, "--non-interactive")
	h.run(ExitError, "is not empty", "new", "--config", file, "--non-interactive")
	h.run(ExitOK, "cd other", "new", "--config", file, "--non-interactive", "-o", "other", "--no-git")
	if strings.Contains(h.out.String(), "Git") {
		t.Error("--no-git still ran Git")
	}
	h.run(ExitOK, "PASS", "audit", "other")
}

func TestNewFromModel(t *testing.T) {
	h := newHarness(t)
	free := func(s *spec.Spec) {
		r := s.Repo
		s.Repo = spec.Repo{ProjectKey: r.ProjectKey, License: r.License, CodeOwners: r.CodeOwners}
	}
	bound := []string{"new", "--from-model", modelFile, "--component", "FraudAgent", "--non-interactive", "--config"}
	h.run(ExitOK, "Created fraud-agent", append(bound, h.config(free))...)
	h.run(ExitError, "the model sets", append(bound, h.config(nil))...)
	h.run(ExitError, "is not in the model", "new", "--from-model", modelFile, "--component", "X", "--non-interactive", "--config", h.config(free))
	h.run(ExitError, "read model", "new", "--from-model", "none.yaml", "--component", "X", "--non-interactive")
}

func TestNewErrors(t *testing.T) {
	h := newHarness(t)
	h.run(ExitError, "no such file", "new", "--config", "none.yaml", "--non-interactive")
	h.run(ExitError, "--component needs --from-model", "new", "--component", "x")
	h.run(ExitError, "this is not a terminal", "new")
	h.run(ExitError, "need --config", "new", "--non-interactive")
	h.run(ExitError, "repo.name", "new", "--non-interactive", "--config", h.config(func(s *spec.Spec) { s.Repo.Name = "X" }))
	h.run(ExitError, "unknown flag", "new", "--nope")
	h.run(ExitError, "--template-repo", "new", "--config", h.config(nil), "--dry-run", "--template-repo", "none")
}

func TestNewInteractive(t *testing.T) {
	h := newHarness(t)
	h.app.IsTerminal = func() bool { return true }
	var got tui.Options
	h.app.Wizard = func(ctx context.Context, b tui.Backend, o tui.Options) (tui.Outcome, error) {
		got = o
		m, err := b.Import(ctx, o.ModelRef)
		if err != nil || b.CheckTarget(o.Dir) != nil || len(b.Catalog().All()) == 0 {
			return tui.Outcome{}, errors.New("the backend does not work")
		}
		p, err := b.Plan(ctx, testkit.Spec(), nil)
		if err != nil {
			return tui.Outcome{}, err
		}
		d, err := b.Create(ctx, p, tui.CreateOptions{Dir: o.Dir, Git: o.Git})
		return tui.Outcome{Created: m.Model.ID != "", Dir: o.Dir, Plan: p, Diagnostics: d}, err
	}
	h.run(ExitOK, "Created repo with", "new", "--from-model", modelFile, "--component", "FraudAgent", "-o", "repo")
	if got.Component != "FraudAgent" || !got.Git || got.Spec.Language != "python" {
		t.Errorf("got %+v", got)
	}
	h.app.Wizard = func(context.Context, tui.Backend, tui.Options) (tui.Outcome, error) { return tui.Outcome{}, nil }
	h.run(ExitOK, "Nothing was written", "new")
	h.app.Wizard = func(context.Context, tui.Backend, tui.Options) (tui.Outcome, error) {
		return tui.Outcome{}, errors.New("screen broke")
	}
	h.run(ExitError, "screen broke", "new")
	// The real wizard ends at once when the run is canceled.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := NewApp("1").Wizard(ctx, backend{}, tui.Options{}); err == nil {
		t.Error("a canceled wizard succeeded")
	}
	file, err := os.Open(modelFile)
	if testkit.Must(t, file, err); isTerminal(file) {
		t.Error("a regular file is not a terminal")
	}
	_ = NewApp("1").IsTerminal()
}

// fakeTower serves the routes that the real tower has, and optionally the
// proposed ones.
type fakeTower struct {
	*httptest.Server
	checks   string
	proposed bool
	bundle   []byte
	status   int
	report   map[string]any
	manifest string
}

func newTower(t *testing.T) *fakeTower {
	t.Helper()
	f := &fakeTower{checks: `[]`, status: http.StatusCreated}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"version":"0.9.0"}`) })
	mux.HandleFunc("GET /api/v1/policies", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `[]`) })
	mux.HandleFunc("POST /api/v1/checks", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, f.checks) })
	mux.HandleFunc("POST /api/v1/manifests", func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		f.manifest = string(data)
		w.WriteHeader(f.status)
		_, _ = io.WriteString(w, `{"key":"demo-agent","registration_status":"registered","lifecycle_state":"draft"}`)
	})
	mux.HandleFunc("/api/v1/agents/demo-agent/compliance-reports", func(w http.ResponseWriter, r *http.Request) {
		if !f.proposed {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&f.report)
	})
	mux.HandleFunc("/api/v1/governance/bundles/standard", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Policy-Version", "9.0.0")
		w.Header().Set("X-Content-SHA256", manifest.Sum(f.bundle))
		_, _ = w.Write(f.bundle)
	})
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	return f
}

func TestRegister(t *testing.T) {
	h, tw := newHarness(t), newTower(t)
	dir := h.create(nil)
	h.run(ExitError, "no Control Tower URL", "register", dir)
	h.run(ExitError, "is not an asdlc repository", "register")
	t.Setenv("CONTROL_TOWER_URL", tw.URL)
	h.run(ExitOK, "demo-agent is registered, lifecycle state draft", "register", dir)
	if !strings.Contains(tw.manifest, "kind: Agent") {
		t.Errorf("sent %q", tw.manifest)
	}
	tw.status = http.StatusInternalServerError
	h.run(ExitError, "HTTP 500", "register", dir)
	if err := os.Remove(filepath.Join(dir, "control-tower.yaml")); err != nil {
		t.Fatal(err)
	}
	h.run(ExitError, "control-tower.yaml", "register", dir)
}

func TestNewAndRegister(t *testing.T) {
	h, tw := newHarness(t), newTower(t)
	file := h.config(func(s *spec.Spec) {
		s.Tower.Mode, s.Tower.URL, s.Repo.OwnerEmail = spec.TowerConnected, tw.URL, "owner@example.com"
	})
	h.run(ExitOK, "Registered demo-agent with the Control Tower (registered)", "new", "--config", file, "--non-interactive", "--register")
	tw.status = http.StatusUnauthorized
	h.run(ExitOK, "Warn: Not registered: ", "new", "--config", file, "--non-interactive", "--register", "-o", "second")

	b := backend{app: h.app}
	if s, err := b.Probe(t.Context(), tw.URL); err != nil || s.Version != "0.9.0" {
		t.Errorf("got %+v, %v", s, err)
	}
	if _, err := b.Probe(t.Context(), "nonsense"); err == nil {
		t.Error("a bad URL was accepted")
	}
}

func TestAudit(t *testing.T) {
	h, tw := newHarness(t), newTower(t)
	dir := h.create(nil)
	h.run(ExitOK, `"status": "pass"`, "audit", dir, "--format", "json")
	h.run(ExitError, "unknown format", "audit", dir, "--format", "xml")
	h.run(ExitError, "unknown rule", "audit", dir, "--only", "x")
	h.run(ExitError, "no Control Tower URL", "audit", dir, "--report-to-tower")

	t.Setenv("CONTROL_TOWER_URL", tw.URL)
	h.run(ExitOK, "no route to store this report yet", "audit", dir, "--report-to-tower")
	tw.proposed, tw.checks = true, `[{"outcome":"warn","message":"no budget","policy_key":"budget"}]`
	h.run(ExitOK, "WARN  control-tower/budget", "audit", dir, "--report-to-tower")
	if tw.report["status"] != "warn" || tw.report["policy_checksum"] == "" {
		t.Errorf("reported %v", tw.report)
	}
	h.run(ExitCompliance, "0 failed", "audit", dir, "--report-to-tower", "--strict")
	tw.checks = "nope"
	h.run(ExitError, "invalid JSON", "audit", dir, "--report-to-tower")

	if err := os.Remove(filepath.Join(dir, "control-tower.yaml")); err != nil {
		t.Fatal(err)
	}
	h.run(ExitError, "no such file", "audit", dir, "--report-to-tower")
	h.run(ExitCompliance, "FAIL  required-files               control-tower.yaml: ", "audit", dir)
}

func TestSync(t *testing.T) {
	h, tw := newHarness(t), newTower(t)
	dir := h.create(nil)
	h.run(ExitOK, "up to date", "sync", dir)
	if err := os.Remove(filepath.Join(dir, "SECURITY.md")); err != nil {
		t.Fatal(err)
	}
	h.run(ExitCompliance, "added: SECURITY.md", "sync", dir, "--check")
	h.run(ExitError, "not a terminal", "sync", dir)
	h.app.IsTerminal = func() bool { return true }
	h.app.In = strings.NewReader("n\n")
	h.run(ExitError, "nothing was changed", "sync", dir)
	h.app.In = strings.NewReader("Yes\n")
	h.run(ExitOK, "Updated", "sync", dir)
	testkit.Write(t, "edited", dir, "SECURITY.md")
	h.run(ExitError, "use --force", "sync", dir, "--yes")
	h.run(ExitOK, "Updated", "sync", dir, "--yes", "--force")

	h.run(ExitError, "no Control Tower URL", "sync", dir, "--from-tower")
	h.run(ExitError, "is not an asdlc repository", "sync", "--from-tower")
	t.Setenv("CONTROL_TOWER_URL", tw.URL)
	tw.bundle = testkit.TarGz(t, map[string]string{"SECURITY.md": "approved\n"})
	h.run(ExitOK, "+approved", "sync", dir, "--from-tower", "-y")
	h.run(ExitError, "--template-repo", "sync", dir, "--template-repo", "none")
}

func TestPluginsEndToEnd(t *testing.T) {
	h := newHarness(t)
	h.run(ExitOK, "No plugins are installed", "plugin", "list")

	guard := t.TempDir()
	source := filepath.Join(testkit.Root(), "examples", "plugins")
	testkit.Write(t, testkit.Read(t, source, "budget-guard", "plugin-manifest.yaml"), guard, "plugin-manifest.yaml")
	testkit.Write(t, string(testkit.Module(t, "examples/plugins/budget-guard")), guard, "plugin.wasm")
	h.run(ExitOK, "Installed budget-guard 1.0.0 (executable)", "plugin", "install", guard)
	h.run(ExitOK, "Installed acme-standards 1.0.0 (declarative)", "plugin", "install", filepath.Join(source, "acme-standards"))
	h.run(ExitError, "is not a directory, archive", "plugin", "install", "none")
	h.run(ExitOK, "acme-standards", "plugin", "list")
	h.run(ExitOK, "OK budget-guard 1.0.0", "plugin", "verify")
	h.run(ExitOK, "plugin acme-standards", "list-templates")

	file := h.config(func(s *spec.Spec) { s.Tower.RiskTier, s.Tower.Environment = "high", "prod" })
	h.run(ExitOK, "Warn: budget-guard: High risk agents", "new", "--config", file, "--non-interactive")
	if !strings.Contains(testkit.Read(t, "demo-agent/docs/PCI.md"), "@acme-architect approved") || !strings.Contains(testkit.Read(t, "demo-agent/docs/BUDGET.md"), "demo-agent") {
		t.Error("the plugins did not add their files")
	}
	h.run(ExitOK, "PASS  budget-guard/supervision", "audit", "demo-agent")

	h.run(ExitOK, "Removed budget-guard", "plugin", "remove", "budget-guard")
	h.run(ExitError, "not installed", "plugin", "remove", "budget-guard")
	h.run(ExitError, "not installed", "plugin", "verify", "budget-guard")

	home := os.Getenv("ASDLC_HOME")
	testkit.Write(t, "[", home, "plugins", "plugins.lock.yaml")
	for _, args := range [][]string{{"plugin", "list"}, {"list-templates"}, {"audit", "demo-agent"}, {"sync", "demo-agent"}} {
		h.run(ExitError, "plugins.lock.yaml", args...)
	}
	t.Setenv("ASDLC_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	h.run(ExitError, "Set ASDLC_HOME", "plugin", "list")
}

func TestTemplateRepo(t *testing.T) {
	h := newHarness(t)
	repo := t.TempDir()
	testkit.Write(t, "api_version: asdlc.dev/v1\nkind: Layer\nid: overlay/house\nversion: 1.0.0\ntitle: House rules\naxis: overlay\nwhen: {tier: [enterprise-prod]}\n",
		repo, "layers", "house", "layer.yaml")
	testkit.Write(t, "ours\n", repo, "layers", "house", "files", "HOUSE.md")
	h.run(ExitOK, "HOUSE.md", "new", "--config", h.config(nil), "--dry-run", "--template-repo", repo)
	testkit.Write(t, "kind: x", repo, "layers", "house", "layer.yaml")
	h.run(ExitError, "--template-repo: ", "list-templates", "--template-repo", repo)
}

func TestCheckFiles(t *testing.T) {
	h := newHarness(t)
	testkit.Write(t, "a: 1\n---\nb: 2\n", "good.yaml")
	testkit.Write(t, `{"a": 1}`, "good.json")
	testkit.Write(t, "a: [", "bad.yml")
	testkit.Write(t, "[", "notes.txt")
	h.run(ExitOK, "", "check-files", "good.yaml", "good.json", "notes.txt")
	h.run(ExitError, "bad.yml: yaml", "check-files", "good.yaml", "bad.yml")
	h.run(ExitError, "no such file", "check-files", "gone.yaml")
}

func TestVersion(t *testing.T) {
	newHarness(t).run(ExitOK, "1.0.0", "--version")
}
