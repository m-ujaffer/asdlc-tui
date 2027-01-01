package tui

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"

	"github.com/m-ujaffer/asdlc-tui/internal/model"
	"github.com/m-ujaffer/asdlc-tui/internal/plugin"
	"github.com/m-ujaffer/asdlc-tui/internal/scaffold"
	"github.com/m-ujaffer/asdlc-tui/internal/spec"
	"github.com/m-ujaffer/asdlc-tui/internal/tower"
)

// Messages from background work.
type (
	importedMsg struct {
		model *model.Imported
		err   error
	}
	plannedMsg struct {
		plan *scaffold.Plan
		err  error
	}
	createdMsg struct {
		diagnostics []plugin.Diagnostic
		err         error
	}
	probedMsg struct {
		url    string
		status tower.Status
		err    error
	}
)

const (
	sidebarMinWidth = 90
	sidebarWidth    = 22
	chromeHeight    = 6 // header, error line and footer
)

// Wizard is the Bubble Tea model.
type Wizard struct {
	ctx     context.Context
	backend Backend
	a       *answers

	step    step
	form    *huh.Form
	preview *preview
	busy    string
	err     error
	quit    *huh.Form // asks before leaving
	sure    bool
	choices map[huh.Field]int // number of options of each list on screen
	typed   int               // the choice number typed so far

	imported *model.Imported
	loaded   string // the reference behind imported
	binding  *model.Binding
	locks    spec.Locks
	probe    *tower.Status
	probeErr error

	plan        *scaffold.Plan
	diagnostics []plugin.Diagnostic
	created     bool

	styles        styles
	width, height int
}

// New builds the wizard.
func New(ctx context.Context, b Backend, o Options) *Wizard {
	return &Wizard{
		ctx: ctx, backend: b, a: newAnswers(o), locks: spec.Locks{}, choices: map[huh.Field]int{},
		styles: newStyles(true), width: 80, height: 24,
	}
}

// Run shows the wizard and blocks until it ends.
func Run(ctx context.Context, b Backend, o Options, opts ...tea.ProgramOption) (Outcome, error) {
	m, err := tea.NewProgram(New(ctx, b, o), append(opts, tea.WithContext(ctx))...).Run()
	if err != nil {
		return Outcome{}, err
	}
	w := m.(*Wizard)
	return Outcome{Created: w.created, Dir: w.a.dir, Plan: w.plan, Diagnostics: w.diagnostics}, nil
}

// Init implements tea.Model. A model given on the command line loads at once.
func (w *Wizard) Init() tea.Cmd {
	cmds := []tea.Cmd{tea.RequestBackgroundColor, w.enter(stepModel)}
	if w.a.modelRef != "" {
		cmds = append(cmds, w.leave())
	}
	return tea.Batch(cmds...)
}

func (w *Wizard) contentWidth() int {
	if w.width >= sidebarMinWidth {
		return w.width - sidebarWidth - 2
	}
	return max(20, w.width)
}

func (w *Wizard) contentHeight() int { return max(4, w.height-chromeHeight) }

func (w *Wizard) newForm(groups ...*huh.Group) *huh.Form {
	keys := huh.NewDefaultKeyMap()
	keys.Select.Filter.SetEnabled(false)
	keys.MultiSelect.Filter.SetEnabled(false)
	if w.step == stepModel {
		keys.Input.Next.SetKeys("enter")
		keys.Input.AcceptSuggestion.SetKeys("tab")
	}
	return huh.NewForm(groups...).WithKeyMap(keys).WithTheme(formTheme(w.styles)).
		WithShowHelp(false).WithWidth(min(100, w.contentWidth())).WithHeight(w.contentHeight())
}

// enter shows a form step.
func (w *Wizard) enter(s step) tea.Cmd {
	w.step, w.err, w.typed = s, nil, 0
	clear(w.choices)
	w.form = w.newForm(w.groups(s)...)
	return w.form.Init()
}

// forward goes to the next step that has something to ask.
func (w *Wizard) forward() tea.Cmd {
	next := w.step + 1
	for w.skipped(next) {
		next++
	}
	if next == stepPreview {
		return w.startPlan()
	}
	return w.enter(next)
}

// back goes to the previous question or step, or asks before leaving the
// first one.
func (w *Wizard) back() tea.Cmd {
	before := w.form.GetFocusedField()
	w.form.Update(tea.KeyPressMsg{Code: tea.KeyEscape}) // clears an error, which would hold the form
	if cmd := w.form.PrevGroup(); w.form.GetFocusedField() != before {
		return cmd
	}
	if w.step == stepModel {
		w.sure = false
		w.quit = w.newForm(huh.NewGroup(w.yesNo("Leave the wizard?",
			"Nothing has been written.", &w.sure, "Yes, leave", "No, stay")))
		return w.quit.Init()
	}
	prev := w.step - 1
	for w.skipped(prev) {
		prev--
	}
	return w.enter(prev)
}

// leave handles a completed form.
func (w *Wizard) leave() tea.Cmd {
	w.a.commit()
	switch w.step {
	case stepModel:
		return w.startImport()
	case stepModelComponent:
		// The component comes from this model's own list.
		w.binding, _ = model.Bind(w.imported.Model, w.imported.Format, w.imported.Raw, w.a.component)
		w.locks = w.binding.Locks()
		w.locks.Apply(&w.a.spec)
	case stepLanguage:
		if !hasOption(w, w.a.spec.Framework) {
			w.a.spec.Framework = ""
		}
	case stepKubernetes:
		if w.a.spec.Kubernetes.Delivery != spec.DeliveryArgoCD {
			w.a.spec.Kubernetes.RepoURL = ""
		}
	case stepTower:
		return tea.Batch(w.startProbe(), w.forward())
	case stepOutput:
		w.a.dirEdited = w.a.dir != w.a.spec.Repo.Name
	}
	return w.forward()
}

func hasOption(w *Wizard, framework string) bool {
	for _, o := range w.frameworks() {
		if o.Value == framework {
			return true
		}
	}
	return false
}

func (w *Wizard) startImport() tea.Cmd {
	ref := w.a.model()
	if ref == "" {
		w.imported, w.loaded, w.binding, w.locks = nil, "", nil, spec.Locks{}
		return w.forward()
	}
	if ref == w.loaded {
		return w.forward()
	}
	w.busy = "Reading the model"
	return func() tea.Msg {
		m, err := w.backend.Import(w.ctx, ref)
		return importedMsg{m, err}
	}
}

func (w *Wizard) startProbe() tea.Cmd {
	w.probe, w.probeErr = nil, nil
	if w.a.spec.Tower.Mode != spec.TowerConnected {
		w.a.spec.Tower.URL, w.a.register = "", false
		return nil
	}
	url := w.a.spec.Tower.URL
	return func() tea.Msg {
		s, err := w.backend.Probe(w.ctx, url)
		return probedMsg{url, s, err}
	}
}

func (w *Wizard) startPlan() tea.Cmd {
	w.busy, w.err = "Preparing the preview", nil
	s, b := w.a.spec, w.binding
	return func() tea.Msg {
		p, err := w.backend.Plan(w.ctx, s, b)
		return plannedMsg{p, err}
	}
}

func (w *Wizard) startCreate() tea.Cmd {
	w.busy, w.err = "Writing the repository", nil
	o := CreateOptions{Dir: w.a.dir, Git: w.a.git, Register: w.a.register}
	return func() tea.Msg {
		d, err := w.backend.Create(w.ctx, w.plan, o)
		return createdMsg{d, err}
	}
}

// Update implements tea.Model.
func (w *Wizard) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		w.width, w.height = msg.Width, msg.Height
		for _, f := range []*huh.Form{w.form, w.quit} {
			if f != nil {
				f.WithWidth(min(100, w.contentWidth())).WithHeight(w.contentHeight())
			}
		}
		return w, nil
	case tea.BackgroundColorMsg:
		w.styles = newStyles(msg.IsDark())
		w.form.WithTheme(formTheme(w.styles))
	case importedMsg:
		return w, w.onImported(msg)
	case plannedMsg:
		w.busy, w.err = "", msg.err
		if msg.err == nil {
			w.plan, w.step, w.preview = msg.plan, stepPreview, newPreview(msg.plan)
			return w, nil
		}
		// The output form is complete, so it needs a fresh copy to continue.
		cmd := w.enter(stepOutput)
		w.err = msg.err
		return w, cmd
	case createdMsg:
		w.busy, w.err = "", msg.err
		if msg.err == nil {
			w.created, w.diagnostics, w.step = true, msg.diagnostics, stepResult
		}
		return w, nil
	case probedMsg:
		return w, w.onProbed(msg)
	case tea.KeyPressMsg:
		if msg.String() == "ctrl+c" {
			return w, tea.Quit
		}
		if w.busy != "" {
			return w, nil // the running step decides what comes next
		}
		if w.step < stepPreview && w.pick(msg) {
			return w, nil
		}
		if w.quit != nil {
			break
		}
		switch w.step {
		case stepResult:
			return w, tea.Quit
		case stepPreview:
			return w, w.previewKey(msg)
		}
		if msg.String() == "esc" {
			return w, w.back()
		}
	}
	return w, w.updateForm(msg)
}

func (w *Wizard) onImported(msg importedMsg) tea.Cmd {
	w.busy = ""
	if msg.err != nil {
		cmd := w.enter(stepModel)
		w.err = msg.err
		if w.a.source == otherModel {
			return tea.Sequence(cmd, huh.NextField) // straight to the path to correct
		}
		return cmd
	}
	w.imported, w.loaded = msg.model, w.a.model()
	if _, err := w.imported.Model.Find(w.a.component); err == nil {
		// --component already answers the next question.
		w.step = stepModelComponent
		return w.leave()
	}
	return w.enter(stepModelComponent)
}

func (w *Wizard) onProbed(msg probedMsg) tea.Cmd {
	if msg.url != w.a.spec.Tower.URL {
		return nil // the answer is for an older URL
	}
	if msg.err != nil {
		w.probeErr = msg.err
	} else {
		w.probe = &msg.status
	}
	if w.step == stepOutput && w.busy == "" {
		return w.enter(stepOutput) // show the result in the open form
	}
	return nil
}

func (w *Wizard) updateForm(msg tea.Msg) tea.Cmd {
	if w.quit != nil {
		m, cmd := w.quit.Update(msg)
		w.quit = m.(*huh.Form)
		if w.quit.State != huh.StateCompleted {
			return cmd
		}
		w.quit = nil
		if w.sure {
			return tea.Quit
		}
		return nil
	}
	if w.busy != "" || w.step >= stepPreview {
		return nil
	}
	m, cmd := w.form.Update(msg)
	w.form = m.(*huh.Form)
	if w.form.State == huh.StateCompleted {
		return w.leave()
	}
	return cmd
}

func (w *Wizard) previewKey(msg tea.KeyPressMsg) tea.Cmd {
	p := w.preview
	if p.open {
		switch msg.String() {
		case "esc", "space", "left":
			p.toggle()
		default:
			var cmd tea.Cmd
			p.view, cmd = p.view.Update(msg)
			return cmd
		}
		return nil
	}
	switch msg.String() {
	case "up", "k":
		p.move(-1)
	case "down", "j":
		p.move(1)
	case "pgup":
		p.move(-w.contentHeight())
	case "pgdown":
		p.move(w.contentHeight())
	case "home":
		p.move(-len(p.rows))
	case "end":
		p.move(len(p.rows))
	case "space", "right":
		p.toggle()
	case "esc":
		w.plan = nil
		return w.enter(stepOutput)
	case "enter":
		return w.startCreate()
	}
	return nil
}

// View implements tea.Model.
func (w *Wizard) View() tea.View {
	body := w.body()
	if w.width >= sidebarMinWidth {
		side := lipgloss.NewStyle().Width(sidebarWidth).MarginRight(2).Render(w.sidebar())
		body = lipgloss.JoinHorizontal(lipgloss.Top, side, body)
	}
	problem := ""
	if w.err != nil {
		problem = w.styles.fail.Width(w.width).Render("Problem: "+w.err.Error()) + "\n"
	}
	v := tea.NewView(w.header() + "\n\n" + body + "\n\n" + problem + w.styles.faint.Render(w.footer()))
	v.AltScreen = true
	v.WindowTitle = "asdlc-init"
	return v
}

func (w *Wizard) header() string {
	// The optional model component step shares the number of the model step.
	n := int(w.step)
	if n == 0 {
		n = 1
	}
	head := w.styles.title.Render("asdlc-init") + "  "
	return head + fmt.Sprintf("Step %d of %d: %s", n, int(stepResult), stepTitles[w.step])
}

func (w *Wizard) sidebar() string {
	var b strings.Builder
	for s := stepModel; s <= stepResult; s++ {
		switch {
		case s == stepModelComponent && w.imported == nil:
			continue
		case s == w.step:
			b.WriteString(w.styles.current.Render("> " + stepTitles[s]))
		case s < w.step:
			b.WriteString(w.styles.done.Render("✓ " + stepTitles[s]))
		default:
			b.WriteString(w.styles.step.Render("  " + stepTitles[s]))
		}
		b.WriteString("\n")
	}
	if n := len(w.locks); n > 0 {
		b.WriteString("\n" + w.styles.badge.Render(fmt.Sprintf("%d fields locked\nby the model", n)))
	}
	return b.String()
}

func (w *Wizard) body() string {
	switch {
	case w.quit != nil:
		return w.quit.View()
	case w.busy != "":
		return w.busy + " ..."
	case w.step == stepPreview:
		return w.preview.render(w.styles, w.contentWidth(), w.contentHeight())
	case w.step == stepResult:
		return w.result()
	}
	return w.form.View()
}

func (w *Wizard) result() string {
	var b strings.Builder
	b.WriteString(w.styles.ok.Render("✓ Created "+w.a.dir) + fmt.Sprintf(" with %d files\n\n", len(w.plan.Files)))
	for _, d := range w.diagnostics {
		b.WriteString(DescribeDiagnostic(d) + "\n")
	}
	b.WriteString("\n" + w.styles.title.Render("Next") + "\n" + NextSteps(w.a.dir))
	return w.styles.box.Render(strings.TrimRight(b.String(), "\n"))
}

// DescribeDiagnostic formats a diagnostic with its level in words.
func DescribeDiagnostic(d plugin.Diagnostic) string {
	source := ""
	if d.Plugin != "" {
		source = d.Plugin + ": "
	}
	if d.Level == plugin.LevelInfo {
		return source + d.Message
	}
	return strings.ToUpper(d.Level[:1]) + d.Level[1:] + ": " + source + d.Message
}

// NextSteps lists the first commands to run in a new repository.
func NextSteps(dir string) string {
	return "cd " + dir + "\nmake setup\nmake verify-all\n"
}

func (w *Wizard) footer() string {
	switch {
	case w.busy != "":
		return "ctrl+c quit"
	case w.step == stepResult:
		return "Press any key to close"
	case w.step == stepPreview && w.preview.open:
		return "↑/↓ scroll   esc back to the tree   ctrl+c quit"
	case w.step == stepPreview:
		return "↑/↓ move   space open file   enter create   esc back   ctrl+c quit"
	}
	help := "enter next   esc back   ctrl+c quit"
	if w.quit != nil {
		help = "enter confirm"
	}
	f, count := w.focused()
	if count == 0 {
		return help
	}
	if _, ok := f.(*huh.MultiSelect[string]); ok {
		return fmt.Sprintf("1-%d or space select   ↑/↓ move   ", count) + help
	}
	return fmt.Sprintf("1-%d or ↑/↓ choose   ", count) + help
}
