package tui

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/m-ujaffer/asdlc-tui/internal/layer"
	"github.com/m-ujaffer/asdlc-tui/internal/model"
	"github.com/m-ujaffer/asdlc-tui/internal/plugin"
	"github.com/m-ujaffer/asdlc-tui/internal/scaffold"
	"github.com/m-ujaffer/asdlc-tui/internal/spec"
	"github.com/m-ujaffer/asdlc-tui/internal/tower"
	"github.com/m-ujaffer/asdlc-tui/templates"
)

const examplePath = "../../examples/models/payments-system.yaml"

// fakeBackend uses the real templates and records what the wizard asks for.
type fakeBackend struct {
	engine    *scaffold.Engine
	importErr error
	planErr   error
	createErr error
	targetErr error
	probeErr  error
	notes     []plugin.Diagnostic

	imports int
	probed  []string
	created []CreateOptions
}

func newBackend(t *testing.T) *fakeBackend {
	t.Helper()
	layers, err := layer.LoadFS(templates.FS, "builtin")
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := layer.NewCatalog(layers)
	if err != nil {
		t.Fatal(err)
	}
	return &fakeBackend{engine: &scaffold.Engine{Host: plugin.NewHost(catalog), ToolVersion: "1.0.0", Source: "builtin"}}
}

func (f *fakeBackend) Catalog() *layer.Catalog { return f.engine.Host.Catalog }

func (f *fakeBackend) Import(ctx context.Context, ref string) (*model.Imported, error) {
	f.imports++
	if f.importErr != nil {
		return nil, f.importErr
	}
	return f.engine.Import(ctx, ref)
}

func (f *fakeBackend) Plan(ctx context.Context, s spec.Spec, b *model.Binding) (*scaffold.Plan, error) {
	if f.planErr != nil {
		return nil, f.planErr
	}
	return f.engine.Plan(ctx, s, b)
}

func (f *fakeBackend) CheckTarget(string) error { return f.targetErr }

func (f *fakeBackend) Create(_ context.Context, _ *scaffold.Plan, o CreateOptions) ([]plugin.Diagnostic, error) {
	f.created = append(f.created, o)
	return f.notes, f.createErr
}

func (f *fakeBackend) Probe(_ context.Context, url string) (tower.Status, error) {
	f.probed = append(f.probed, url)
	return tower.Status{Version: "0.9.0", Policies: 7, Enforced: 2}, f.probeErr
}

// driver feeds keys to the wizard and runs the commands it returns, the way
// the Bubble Tea runtime does.
type driver struct {
	t       *testing.T
	w       *Wizard
	backend *fakeBackend
	quit    bool
	held    []tea.Msg // results kept back while hold is set
	hold    bool
}

// drive runs a test with a fake clock, so that timers fire at once.
func drive(t *testing.T, b *fakeBackend, o Options, test func(d *driver)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		d := &driver{t: t, backend: b, w: New(t.Context(), b, o)}
		d.run(d.w.Init())
		d.send(tea.WindowSizeMsg{Width: 120, Height: 40})
		test(d)
	})
}

func (d *driver) run(cmd tea.Cmd) {
	if cmd != nil {
		d.send(cmd())
	}
}

func (d *driver) send(msg tea.Msg) {
	switch msg.(type) {
	case nil:
		return
	case tea.QuitMsg:
		d.quit = true
		return
	case importedMsg, plannedMsg, createdMsg, probedMsg:
		if d.hold {
			d.held = append(d.held, msg)
			return
		}
	}
	// Batches and sequences are both slices of commands.
	if v := reflect.ValueOf(msg); v.Kind() == reflect.Slice && v.Type().Elem() == reflect.TypeFor[tea.Cmd]() {
		for i := range v.Len() {
			d.run(v.Index(i).Interface().(tea.Cmd))
		}
		return
	}
	if strings.Contains(reflect.TypeOf(msg).String(), "cursor.") {
		return // blinking never ends
	}
	m, cmd := d.w.Update(msg)
	d.w = m.(*Wizard)
	d.run(cmd)
}

// release delivers the results that were kept back.
func (d *driver) release() {
	d.hold = false
	held := d.held
	d.held = nil
	for _, m := range held {
		d.send(m)
	}
}

var keys = map[string]rune{
	"enter": tea.KeyEnter, "esc": tea.KeyEscape, "up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
	"pgup": tea.KeyPgUp, "pgdown": tea.KeyPgDown, "home": tea.KeyHome, "end": tea.KeyEnd, "space": tea.KeySpace, "tab": tea.KeyTab,
}

func (d *driver) key(names ...string) {
	for _, n := range names {
		switch code, ok := keys[n]; {
		case ok:
			d.send(tea.KeyPressMsg{Code: code})
		case strings.HasPrefix(n, "ctrl+"):
			d.send(tea.KeyPressMsg{Code: rune(n[5]), Mod: tea.ModCtrl})
		default:
			for _, r := range n {
				d.send(tea.KeyPressMsg{Code: r, Text: string(r)})
			}
		}
	}
}

// fill replaces the text of each input and goes to the next field.
func (d *driver) fill(values ...string) {
	for _, v := range values {
		d.key("ctrl+u", v, "enter")
	}
}

func (d *driver) screen() string { return ansi.Strip(d.w.View().Content) }

func (d *driver) sees(want ...string) {
	d.t.Helper()
	for _, s := range want {
		if !strings.Contains(d.screen(), s) {
			d.t.Fatalf("the screen does not show %q:\n%s", s, d.screen())
		}
	}
}

func (d *driver) at(s step) {
	d.t.Helper()
	if d.w.step != s {
		d.t.Fatalf("at step %q, want %q:\n%s", stepTitles[d.w.step], stepTitles[s], d.screen())
	}
}

func (d *driver) identity() {
	d.t.Helper()
	d.at(stepIdentity)
	d.fill("demo-agent", "Answers questions", "support", "platform", "DEMO")
	d.fill("@acme-architect", "@acme/platform, @bob")
	d.key("enter") // license
	d.at(stepComponent)
}

// toOutput answers every step up to the output step with the defaults.
func (d *driver) toOutput() {
	d.t.Helper()
	d.key("enter")
	d.identity()
	for d.w.step < stepOutput {
		d.key("enter")
	}
	d.at(stepOutput)
}

func (d *driver) toPreview() {
	d.t.Helper()
	d.toOutput()
	d.key("enter", "enter")
	d.at(stepPreview)
}

// useModel answers the first step with a path or URL.
func (d *driver) useModel(ref string) {
	d.t.Helper()
	d.at(stepModel)
	for !strings.Contains(d.screen(), "> "+strconv.Itoa(len(d.w.a.models)+2)+". Yes, I will enter") {
		d.key("down")
	}
	d.key("enter")
	d.fill(ref)
}

func start() Options { return Options{Spec: spec.Default(), Git: true} }

func TestWizardCreatesRepository(t *testing.T) {
	b := newBackend(t)
	b.notes = []plugin.Diagnostic{
		{Level: plugin.LevelInfo, Message: "Installed the Git hooks"},
		{Level: plugin.LevelWarn, Plugin: "acme", Message: "No budget is set"},
	}
	o := start()
	o.Spec.Component = "api-service"
	drive(t, b, o, func(d *driver) {
		d.sees("Step 1 of 14: System model", "1. No, I will answer", "2. Yes, I will enter", "1-2 or ↑/↓ choose")
		d.key("enter")
		d.identity()
		d.sees("What are you building?")
		d.key("enter")
		d.at(stepLanguage)
		d.sees("[starter]")
		d.key("enter")
		d.at(stepFramework)
		d.sees("FastAPI", "Django", "Flask")
		d.key("enter")
		d.at(stepRuntime)
		d.key("enter")
		d.at(stepKubernetes)
		d.sees("Any Kubernetes", "Red Hat OpenShift", "Google GKE", "Amazon EKS", "Azure AKS")
		d.key("enter")
		d.sees("Argo CD")
		d.key("enter")
		d.at(stepRegistry)
		d.sees("Any registry works", "1. Yes", "> 2. Not yet")
		d.key("1", "enter")
		d.fill("")
		d.sees("a value is required")
		d.fill("https://registry.example.com")
		d.sees("without https://")
		d.fill("ocir.me-jeddah-1.oci.oraclecloud.com/acme/team")
		d.at(stepHarness)
		d.sees("1. Claude Code", "2. OpenCode: open source", "3. Codex", "1-6 or space select", "GitHub Copilot", "Gemini CLI", "Grok Build: formerly Cursor")
		d.key("space", "enter")
		d.sees("choose at least one coding agent")
		d.key("2", "3", "enter")
		d.at(stepQuality)
		d.key("enter")
		d.sees("1. 80 percent", "2. 90 percent", "3. 100 percent", "1-3 or")
		if strings.Contains(d.screen(), "70 percent") {
			t.Error("a gate below the enterprise minimum is offered")
		}
		d.key("2", "enter", "enter", "enter")
		d.at(stepTower)
		d.key("enter")                            // mode
		d.key("enter", "enter", "enter", "enter") // environment, tier, profile, autonomy
		d.at(stepOutput)
		d.key("enter", "2", "enter")
		d.at(stepPreview)
		d.sees("Nothing is written yet", "enter create")
		if len(b.created) != 0 {
			t.Fatal("the preview wrote files")
		}
		d.key("enter")
		d.at(stepResult)
		d.sees("Created demo-agent", "Installed the Git hooks", "Warn: acme: No budget is set", "make verify-all", "Press any key")
		s := d.w.plan.Spec
		if strings.Join(s.Harnesses, " ") != "opencode codex" {
			t.Errorf("harnesses are %v", s.Harnesses)
		}
		if s.Registry != "ocir.me-jeddah-1.oci.oraclecloud.com/acme/team" || s.Framework != "fastapi" || s.Quality.Coverage != 90 || strings.Join(s.Repo.CodeOwners, " ") != "@acme/platform @bob" {
			t.Errorf("unexpected spec: %+v", s)
		}
		if want := (CreateOptions{Dir: "demo-agent", Git: false}); len(b.created) != 1 || b.created[0] != want {
			t.Errorf("create options are %+v, want %+v", b.created, want)
		}
		d.key("x")
		if !d.quit {
			t.Error("a key on the result step must close the wizard")
		}
	})
}

func TestModelLocksFields(t *testing.T) {
	drive(t, newBackend(t), start(), func(d *driver) {
		d.useModel(examplePath)
		d.at(stepModelComponent)
		d.sees("payments-platform, version 2.3.0", "FraudAgent: Scores card payments", "Model component")
		d.key("enter")
		d.at(stepIdentity)
		d.sees("Repository name "+Badge, "fraud-agent", "6 fields locked")
		d.key("enter")
		for d.w.step == stepIdentity {
			if strings.Contains(d.screen(), "Project key") && d.w.a.spec.Repo.ProjectKey == "" {
				d.key("RISK")
			}
			if strings.Contains(d.screen(), "Code owners") && d.w.a.owners == "" {
				d.key("@acme/payments")
			}
			d.key("enter")
		}
		d.at(stepComponent)
		d.sees("Component type "+Badge, "agent-service")
		d.key("enter")
		d.at(stepLanguage)

		// The model stays loaded on the way back, and leaving it out unlocks.
		d.key("esc", "esc", "esc")
		d.at(stepModelComponent)
		d.key("esc")
		d.at(stepModel)
		d.key("enter", "enter")
		d.at(stepModelComponent)
		if d.backend.imports != 1 {
			t.Errorf("the model was read %d times", d.backend.imports)
		}
		d.key("esc")
		d.key("1", "enter")
		d.at(stepIdentity)
		if len(d.w.locks) != 0 {
			t.Errorf("fields stay locked without a model: %v", d.w.locks)
		}
	})
}

func TestModelFromCommandLine(t *testing.T) {
	o := start()
	o.ModelRef, o.Component = examplePath, "AnalystConsole"
	drive(t, newBackend(t), o, func(d *driver) {
		d.at(stepIdentity)
		d.sees("analyst-console", Badge)
	})
}

func TestModelErrorReturnsToTheField(t *testing.T) {
	b := newBackend(t)
	b.importErr = errors.New("no such model")
	drive(t, b, start(), func(d *driver) {
		d.useModel("missing.yaml")
		d.at(stepModel)
		d.sees("Problem: no such model")
		b.importErr = nil
		d.fill(examplePath)
		d.at(stepModelComponent)
	})
}

func TestBusyStateIgnoresKeys(t *testing.T) {
	drive(t, newBackend(t), start(), func(d *driver) {
		d.hold = true
		d.useModel(examplePath)
		d.sees("Reading the model ...", "ctrl+c quit")
		d.key("x", "esc")
		d.send(struct{}{})
		d.at(stepModel)
		d.release()
		d.at(stepModelComponent)
	})
}

func TestLeaving(t *testing.T) {
	drive(t, newBackend(t), start(), func(d *driver) {
		d.key("esc")
		d.sees("Leave the wizard?", "enter confirm")
		d.send(tea.WindowSizeMsg{Width: 60, Height: 20})
		d.key("enter") // Stay is the default
		if d.quit {
			t.Fatal("Stay left the wizard")
		}
		d.sees("Do you have a system model?")
		d.key("esc", "1", "enter")
		if !d.quit {
			t.Fatal("Leave did not leave the wizard")
		}
	})
	drive(t, newBackend(t), start(), func(d *driver) {
		d.key("ctrl+c")
		if !d.quit {
			t.Fatal("ctrl+c did not quit")
		}
	})
}

func TestSingleFrameworkIsSkipped(t *testing.T) {
	o := start()
	o.Spec.Component, o.Spec.Language = "shared-lib", "go"
	o.Spec.Framework, o.Spec.Registry = "langgraph", "registry.example.com"
	drive(t, newBackend(t), o, func(d *driver) {
		d.key("enter")
		d.identity()
		d.key("enter", "enter")
		d.at(stepRuntime)
		if d.w.a.spec.Framework != layer.None {
			t.Errorf("framework is %q", d.w.a.spec.Framework)
		}
		d.key("enter")
		d.at(stepHarness) // a library has no cluster and no image
		if d.w.a.spec.Registry != "" {
			t.Errorf("registry is %q", d.w.a.spec.Registry)
		}
		d.key("esc", "esc")
		d.at(stepLanguage)
	})
}

func TestKubernetesChoices(t *testing.T) {
	drive(t, newBackend(t), start(), func(d *driver) {
		toRuntime := func() {
			t.Helper()
			for d.w.step < stepRuntime {
				d.key("enter")
			}
		}
		kubernetes := func(want spec.Kubernetes) {
			t.Helper()
			if got := d.w.a.spec.Kubernetes; got != want {
				t.Errorf("got %+v, want %+v", got, want)
			}
		}
		d.key("enter")
		d.identity()
		toRuntime()
		d.key("enter")
		d.at(stepKubernetes)
		for d.w.a.spec.Kubernetes.Platform != "openshift" {
			d.key("down")
		}
		d.key("enter")
		for d.w.a.spec.Kubernetes.Delivery != spec.DeliveryArgoCD {
			d.key("down")
		}
		d.key("enter")
		d.sees("Git address of this repository")
		d.fill("https://token@git.example.com/team/app.git")
		d.sees("must not hold credentials")
		d.fill("https://git.example.com/team/app.git")
		d.at(stepRegistry)
		kubernetes(spec.Kubernetes{Platform: "openshift", Delivery: "argocd", RepoURL: "https://git.example.com/team/app.git"})

		// An air-gapped site has no managed clusters, and OpenShift stays.
		d.key("esc", "esc")
		d.at(stepRuntime)
		for d.w.a.spec.Runtime != "self-hosted-airgapped" {
			d.key("down")
		}
		d.key("enter")
		if strings.Contains(d.screen(), "GKE") {
			t.Error("a managed cluster is offered for an air-gapped site")
		}
		d.key("enter", "up", "enter")
		d.at(stepRegistry)
		kubernetes(spec.Kubernetes{Platform: "openshift", Delivery: "helm"})

		// Without Kubernetes there is nothing to ask, and every runtime is offered.
		d.key("esc", "esc")
		for d.w.a.spec.Runtime != "cloud-managed" {
			d.key("down")
		}
		d.key("enter")
		d.at(stepRegistry)
		kubernetes(spec.Kubernetes{Platform: "none", Delivery: "none"})
		d.key("esc")
		d.at(stepRuntime)
		for d.w.a.spec.Runtime != "containerized-k8s" {
			d.key("up")
		}
		d.key("enter")
		d.at(stepKubernetes)
		kubernetes(spec.Kubernetes{Platform: "generic", Delivery: "helm"})
	})
}

func TestFrameworkStaysWhenItStillFits(t *testing.T) {
	o := start()
	o.Spec.Component, o.Spec.Framework = "api-service", "flask"
	drive(t, newBackend(t), o, func(d *driver) {
		d.key("enter")
		d.identity()
		d.key("enter", "enter")
		d.at(stepFramework)
		d.key("enter")
		if d.w.a.spec.Framework != "flask" {
			t.Errorf("framework is %q", d.w.a.spec.Framework)
		}
	})
}

func connected(b *fakeBackend) (*fakeBackend, Options) {
	o := start()
	o.Spec.Tower.Mode, o.Spec.Tower.URL = spec.TowerConnected, "https://tower.example.com"
	o.Spec.Repo.OwnerEmail = "owner@example.com"
	o.Spec.Tower.PolicyProfile = "acme-custom"
	return b, o
}

func TestConnectedTower(t *testing.T) {
	b, o := connected(newBackend(t))
	drive(t, b, o, func(d *driver) {
		d.key("enter")
		d.identity()
		for d.w.step < stepTower {
			d.key("enter")
		}
		d.key("enter")
		d.sees("Control Tower URL", "Accountable owner")
		d.fill("http://tower.example.com")
		d.sees("must use https")
		d.fill("https://tower.example.com", "nobody")
		d.sees("needs an accountable owner")
		d.fill("owner@example.com")
		d.key("enter", "enter")
		d.sees("> 1. acme-custom")
		d.hold = true
		d.key("enter", "enter")
		d.at(stepOutput)
		d.sees("Register it with the Control Tower now?", "Checking the connection")
		d.release()
		d.sees("Reachable, version 0.9.0, 7 policies, 2 enforced")
		d.send(probedMsg{url: "https://old.example.com", err: errors.New("stale")})
		if d.w.probeErr != nil {
			t.Error("the answer for an older URL was used")
		}
		d.key("enter", "enter", "1", "enter")
		d.at(stepPreview)
		d.send(probedMsg{url: "https://tower.example.com", err: errors.New("late")})
		d.at(stepPreview)
		d.key("enter")
		if len(b.created) != 1 || !b.created[0].Register {
			t.Errorf("register was not requested: %+v", b.created)
		}
	})
}

func TestUnreachableTower(t *testing.T) {
	b, o := connected(newBackend(t))
	b.probeErr = errors.New("connection refused")
	drive(t, b, o, func(d *driver) {
		d.toOutput()
		d.sees("Not reachable now: connection refused")
	})
}

func TestTargetIsChecked(t *testing.T) {
	b := newBackend(t)
	b.targetErr = errors.New("the directory is not empty")
	drive(t, b, start(), func(d *driver) {
		d.toOutput()
		d.fill("")
		d.sees("a value is required")
		d.key("somewhere", "enter")
		d.sees("the directory is not empty")
		b.targetErr = nil
		d.key("enter", "enter")
		d.at(stepPreview)
		d.key("esc")
		d.at(stepOutput)
		if d.w.a.dir != "somewhere" {
			t.Errorf("the chosen directory became %q", d.w.a.dir)
		}
	})
}

func TestPlanAndCreateErrors(t *testing.T) {
	b := newBackend(t)
	b.planErr, b.createErr = errors.New("a plugin stopped it"), errors.New("disk full")
	drive(t, b, start(), func(d *driver) {
		d.toOutput()
		d.key("enter", "enter")
		d.at(stepOutput)
		d.sees("Problem: a plugin stopped it")
		b.planErr = nil
		d.key("enter", "enter")
		d.at(stepPreview)
		d.key("enter")
		d.at(stepPreview)
		d.sees("Problem: disk full")
	})
}

func TestPreviewNavigation(t *testing.T) {
	drive(t, newBackend(t), start(), func(d *driver) {
		d.toPreview()
		p := d.w.preview
		selected := func(want int) {
			t.Helper()
			if p.cursor != want {
				t.Fatalf("row %d is selected, want %d", p.cursor, want)
			}
		}
		last, page := len(p.rows)-1, d.w.contentHeight()
		d.key("up")
		selected(0)
		d.key("down", "j", "k")
		selected(1)
		d.key("pgdown")
		selected(1 + page)
		d.key("end")
		selected(last)
		d.sees("> " + p.rows[last].label)
		d.key("pgup")
		selected(last - page)
		d.key("home", "x")
		selected(0)
		d.sees("(governed)")

		for p.rows[p.cursor].file != nil {
			d.key("down")
		}
		d.key("space") // a directory does not open
		if p.open {
			t.Fatal("a directory opened")
		}
		for p.rows[p.cursor].label != "Makefile" {
			d.key("down")
		}
		d.key("right")
		d.sees("Makefile  from base", "verify-model", "esc back to the tree")
		d.key("down")
		if p.view.YOffset() != 1 {
			t.Error("the file did not scroll")
		}
		d.key("esc")
		d.sees("Nothing is written yet")

		d.send(tea.WindowSizeMsg{Width: 24, Height: 5})
		d.key("home", "down", "down")
		for _, line := range strings.Split(p.render(d.w.styles, 24, 4), "\n")[1:] {
			if lipgloss.Width(line) > 24 {
				t.Errorf("the line is wider than the screen: %q", line)
			}
		}
	})
}

func TestLightBackground(t *testing.T) {
	drive(t, newBackend(t), start(), func(d *driver) {
		dark := d.w.styles.title.GetForeground()
		d.send(tea.BackgroundColorMsg{Color: lipgloss.Color("#FFFFFF")})
		if d.w.styles.title.GetForeground() == dark {
			t.Error("the colors did not change for a light background")
		}
	})
}

// Every screen must stay inside the terminal, also in a small one.
func TestScreensFitTheTerminal(t *testing.T) {
	drive(t, newBackend(t), start(), func(d *driver) {
		check := func() {
			t.Helper()
			for _, size := range [][2]int{{80, 24}, {120, 40}, {200, 50}} {
				d.send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				v := d.w.View().Content
				if w, h := lipgloss.Width(v), lipgloss.Height(v); w > size[0] || h > size[1] {
					t.Errorf("%s is %dx%d on a %dx%d terminal", stepTitles[d.w.step], w, h, size[0], size[1])
				}
			}
		}
		check()
		d.key("enter")
		check()
		d.identity()
		for d.w.step < stepOutput {
			check()
			d.key("enter")
		}
		check()
		d.key("enter", "enter")
		check()
		d.key("enter")
		check()
	})
}

func TestRun(t *testing.T) {
	var out bytes.Buffer
	o, err := Run(t.Context(), newBackend(t), Options{Spec: spec.Default(), Dir: "x"},
		tea.WithInput(strings.NewReader("\x03")), tea.WithOutput(&out), tea.WithWindowSize(100, 30))
	if err != nil || o.Created || o.Dir != "x" {
		t.Fatalf("got %+v, %v", o, err)
	}
	if !strings.Contains(out.String(), "asdlc-init") {
		t.Error("nothing was drawn")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Run(ctx, newBackend(t), start(), tea.WithInput(nil), tea.WithOutput(&out)); err == nil {
		t.Error("a canceled run must return an error")
	}
}

func TestTree(t *testing.T) {
	p := &scaffold.Plan{Files: []layer.File{
		{Path: "a/b/one.txt"}, {Path: "a/b/two.txt", Managed: true}, {Path: "a/c.txt"}, {Path: "z.txt"},
	}}
	want := "a/\n  b/\n    one.txt\n    two.txt  (governed)\n  c.txt\nz.txt\n"
	if got := Tree(p); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestPluginOriginIsShown(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "layer.yaml"), []byte(`api_version: asdlc.dev/v1
kind: Layer
id: runtime/acme
version: 1.0.0
title: Acme cloud
axis: runtime
value: acme
`), 0o600); err != nil {
		t.Fatal(err)
	}
	extra, err := layer.LoadFS(os.DirFS(dir), "plugin acme")
	if err != nil {
		t.Fatal(err)
	}
	b := newBackend(t)
	if err := b.Catalog().Add(extra); err != nil {
		t.Fatal(err)
	}
	drive(t, b, start(), func(d *driver) {
		d.key("enter")
		d.identity()
		for d.w.step < stepRuntime {
			d.key("enter")
		}
		d.sees("Acme cloud (plugin acme)")
	})
}

func TestModelsOnDiskAreOffered(t *testing.T) {
	o := start()
	o.Models = []string{"missing.yaml", examplePath}
	drive(t, newBackend(t), o, func(d *driver) {
		d.sees("2. Yes, use missing.yaml", "3. Yes, use "+examplePath, "4. Yes, I will enter a file or URL")
		d.key("2", "enter")
		d.at(stepModel)
		d.sees("Problem: read model", "> 2. Yes, use missing.yaml")
		d.key("3", "enter")
		d.at(stepModelComponent)
		d.sees("2. AnalystConsole")
	})
}

func TestModelPathIsCompleted(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, f := range []string{"models/.hidden.yaml", "models/notes.txt", "models/payments.yaml"} {
		if err := os.MkdirAll(filepath.Dir(f), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	drive(t, newBackend(t), start(), func(d *driver) {
		d.key("2", "enter", "mo", "tab")
		if d.w.a.modelRef != "models/" {
			t.Fatalf("completed to %q", d.w.a.modelRef)
		}
		d.key("p", "tab")
		if d.w.a.modelRef != "models/payments.yaml" {
			t.Errorf("completed to %q", d.w.a.modelRef)
		}
		d.sees("esc back")
		if strings.Contains(d.screen(), "choose   ") {
			t.Error("a text field shows the keys of a list")
		}
	})
}

func TestEscapeGoesToThePreviousQuestion(t *testing.T) {
	drive(t, newBackend(t), start(), func(d *driver) {
		d.key("2", "enter", "enter")
		d.sees("System model file or URL")
		d.key("esc")
		d.sees("Do you have a system model?")
		d.key("esc")
		d.sees("Leave the wizard?")
	})
}

// Every list must show a number for each choice, and the number must pick it.
func TestNumbersPickChoices(t *testing.T) {
	w := New(t.Context(), newBackend(t), start())
	value := 0
	var opts []huh.Option[int]
	for i := range 12 {
		opts = append(opts, huh.NewOption("choice", i+1))
	}
	w.form = w.newForm(huh.NewGroup(choose(w, "Pick", "", &value, opts)))
	w.form.Init()
	for _, c := range []struct {
		keys string
		want int
	}{{"3", 3}, {"12", 12}, {"13", 3}, {"0", 3}, {"10", 10}, {"x2", 2}} {
		w.pick(tea.KeyPressMsg{Code: 'x', Text: "x"}) // ends the number before
		for _, r := range c.keys {
			w.pick(tea.KeyPressMsg{Code: r, Text: string(r)})
		}
		if value != c.want {
			t.Errorf("%s picked %d, want %d", c.keys, value, c.want)
		}
	}
}

func TestCoverageFollowsTheTier(t *testing.T) {
	o := start()
	o.Spec.Quality.Coverage = 85
	drive(t, newBackend(t), o, func(d *driver) {
		d.key("enter")
		d.identity()
		for d.w.step < stepQuality {
			d.key("enter")
		}
		d.key("enter")
		d.sees("1. 80 percent", "> 2. 85 percent")
		d.key("esc")
		for d.w.step < stepQuality {
			d.key("enter")
		}
		d.key("2", "enter")
		if d.w.a.spec.Quality.Tier == spec.EnterpriseTier {
			t.Fatal("the tier did not change")
		}
		d.sees("1. 50 percent", "> 5. 85 percent")
		d.key("1", "enter", "enter", "enter")
		d.at(stepTower)
		if got := d.w.a.spec.Quality.Coverage; got != 50 {
			t.Errorf("coverage is %d", got)
		}
	})
}
