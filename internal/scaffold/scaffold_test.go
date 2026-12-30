package scaffold_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/m-ujaffer/asdlc-tui/internal/layer"
	"github.com/m-ujaffer/asdlc-tui/internal/model"
	"github.com/m-ujaffer/asdlc-tui/internal/plugin"
	"github.com/m-ujaffer/asdlc-tui/internal/scaffold"
	"github.com/m-ujaffer/asdlc-tui/internal/testkit"
)

func wantError(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want an error with %q, got %v", want, err)
	}
}

func TestPlanFromModel(t *testing.T) {
	e := testkit.Engine(t)
	m, err := e.Import(t.Context(), filepath.Join(testkit.Root(), "examples/models/payments-system.yaml"))
	testkit.Must(t, m, err)
	b, err := model.Bind(m.Model, m.Format, m.Raw, "FraudAgent")
	testkit.Must(t, b, err)
	s := testkit.Spec()
	p, err := e.Plan(t.Context(), s, b)
	testkit.Must(t, p, err)
	if p.Spec.Repo.Name != "fraud-agent" || p.Spec.Framework != "langgraph" {
		t.Errorf("unexpected spec: %+v", p.Spec)
	}
	files := map[string]layer.File{}
	for _, f := range p.Files {
		files[f.Path] = f
	}
	for path, want := range map[string]string{
		"model/contracts/payment-scoring.openapi.yaml": "scorePayment",
		"model/traceability.yaml":                      "SR-101",
		"src/plugins/payment_scoring/__init__.py":      "score",
		"control-tower.yaml":                           "controltower/v1",
		".asdlc-manifest.yaml":                         "component_id: fraud-agent",
	} {
		if !strings.Contains(string(files[path].Content), want) {
			t.Errorf("%s does not contain %q:\n%s", path, want, files[path].Content)
		}
	}
}

func TestPlanErrors(t *testing.T) {
	s := testkit.Spec()
	s.Repo.Name = "Bad Name"
	_, err := testkit.Engine(t).Plan(t.Context(), s, nil)
	wantError(t, err, "repo.name")

	// Layers without a base cannot make a repository.
	full := testkit.Engine(t)
	var rest []*layer.Layer
	for _, l := range full.Host.Catalog.All() {
		if l.Axis != "base" {
			rest = append(rest, l)
		}
	}
	c, err := layer.NewCatalog(rest)
	full.Host.Catalog = testkit.Must(t, c, err)
	_, err = full.Plan(t.Context(), testkit.Spec(), nil)
	wantError(t, err, "no base layer")
}

func TestPlanWithPlugin(t *testing.T) {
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

	s := testkit.Spec()
	p, err := e.Plan(t.Context(), s, nil)
	testkit.Must(t, p, err)
	found := false
	for _, f := range p.Files {
		found = found || f.Path == "docs/from-plugin.md" && f.Layer == "plugin"
	}
	if !found || len(p.Diagnostics) != 1 || len(p.Manifest.Plugins) != 1 {
		t.Errorf("the plugin left no trace: %v, %+v, %+v", found, p.Diagnostics, p.Manifest.Plugins)
	}
	if d := e.Post(t.Context(), p, t.TempDir(), scaffold.PostOptions{}); len(d) != 1 || d[0].Message != "PostScaffold ran" {
		t.Errorf("got %+v", d)
	}
	p.Spec.Repo.Description = "PostScaffold-crash"
	if d := e.Post(t.Context(), p, t.TempDir(), scaffold.PostOptions{}); len(d) != 1 || d[0].Level != plugin.LevelWarn {
		t.Errorf("got %+v", d)
	}
	for mode, want := range map[string]string{
		"deny": "stopped the scaffold: PreScaffold ran", "PreScaffold-crash": "it broke", "Render-crash": "it broke",
		"escape": "is not inside the repository", "takeover": "a plugin cannot replace it",
	} {
		s.Repo.Description = mode
		_, err := e.Plan(t.Context(), s, nil)
		wantError(t, err, want)
	}
}

func plan(files ...string) *scaffold.Plan {
	p := &scaffold.Plan{Spec: testkit.Spec()}
	for _, f := range files {
		p.Files = append(p.Files, layer.File{Path: f, Content: []byte(f), Mode: 0o755})
	}
	return p
}

func TestWrite(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new", "repo")
	if err := plan("a/b", "c").Write(dir); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "a", "b"))
	if testkit.Must(t, info, err).Mode().Perm() != 0o755 || testkit.Read(t, dir, "c") != "c" {
		t.Error("unexpected file")
	}
	wantError(t, plan("a").Write(dir), "is not empty")
	left, err := os.ReadDir(filepath.Dir(dir))
	if len(testkit.Must(t, left, err)) != 1 {
		t.Errorf("staging files stay behind: %v", left)
	}

	// An existing directory with only .git is fine.
	empty := t.TempDir()
	if err := os.Mkdir(filepath.Join(empty, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := plan("a").Write(empty); err != nil {
		t.Error(err)
	}
	file := testkit.Write(t, "", t.TempDir(), "file")
	wantError(t, plan("a").Write(file), "not a directory")
	wantError(t, plan("a").Write(filepath.Join(file, "x")), "not a directory")
	wantError(t, plan("a", "a/b").Write(filepath.Join(t.TempDir(), "x")), "file exists")
	wantError(t, plan("a", "../b").Write(filepath.Join(t.TempDir(), "x")), "escapes")
}

func TestFailedMoveIsRolledBack(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	// .git exists and is not empty, so this move must fail.
	wantError(t, plan(".a", ".git/config").Write(dir), "write the repository")
	entries, err := os.ReadDir(dir)
	if len(testkit.Must(t, entries, err)) != 1 {
		t.Errorf("a half written repository stays: %v", entries)
	}
}

func TestWriteFile(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	wantError(t, scaffold.WriteFile(dir, "link/x", nil, 0o644), "escapes")
	wantError(t, scaffold.WriteFile(filepath.Join(dir, "none"), "x", nil, 0o644), "no such file")
}

func TestPostGit(t *testing.T) {
	e, p, dir := testkit.Engine(t), plan(), t.TempDir()
	for _, c := range []struct {
		fail map[string]error
		want string
	}{
		{nil, "Created a Git repository on branch main|Installed the Git hooks"},
		{map[string]error{"git": errors.New("no disk"), "lefthook": exec.ErrNotFound}, "Could not create the Git repository: no disk|lefthook is not installed"},
		{map[string]error{"lefthook": errors.New("bad config")}, "Created|Could not install the Git hooks: bad config"},
	} {
		run := func(_ context.Context, _, program string, _ ...string) error { return c.fail[program] }
		got := e.Post(t.Context(), p, dir, scaffold.PostOptions{Git: true, Run: run})
		for i, want := range strings.Split(c.want, "|") {
			if !strings.HasPrefix(got[i].Message, want) {
				t.Errorf("got %q, want %q", got[i].Message, want)
			}
		}
	}
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(context.Context, string, string, ...string) error { return nil }
	if got := e.Post(t.Context(), p, dir, scaffold.PostOptions{Git: true, Run: run}); got[0].Message != "Kept the existing Git repository" {
		t.Errorf("got %+v", got)
	}
}

func TestExec(t *testing.T) {
	if err := scaffold.Exec(t.Context(), t.TempDir(), "git", "version"); err != nil {
		t.Error(err)
	}
	wantError(t, scaffold.Exec(t.Context(), t.TempDir(), "git", "no-such-command"), "not a git command")
	if err := scaffold.Exec(t.Context(), "", "no-such-program"); !errors.Is(err, exec.ErrNotFound) {
		t.Errorf("got %v", err)
	}
}
