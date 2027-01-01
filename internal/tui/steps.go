package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"charm.land/huh/v2"

	"github.com/m-ujaffer/asdlc-tui/internal/harness"
	"github.com/m-ujaffer/asdlc-tui/internal/layer"
	"github.com/m-ujaffer/asdlc-tui/internal/spec"
)

type step int

const (
	stepModel step = iota
	stepModelComponent
	stepIdentity
	stepComponent
	stepLanguage
	stepFramework
	stepRuntime
	stepKubernetes
	stepRegistry
	stepHarness
	stepQuality
	stepTower
	stepOutput
	stepPreview
	stepResult
)

// Badge marks a field that the system model governs.
const Badge = "[Model-Locked]"

var stepTitles = map[step]string{
	stepModel:          "System model",
	stepModelComponent: "Model component",
	stepIdentity:       "Identity",
	stepComponent:      "Component type",
	stepLanguage:       "Language",
	stepFramework:      "Framework",
	stepRuntime:        "Runtime",
	stepKubernetes:     "Kubernetes",
	stepRegistry:       "Container registry",
	stepHarness:        "Coding agents",
	stepQuality:        "Quality",
	stepTower:          "Control Tower",
	stepOutput:         "Output",
	stepPreview:        "Preview",
	stepResult:         "Result",
}

// Answers about the system model that are not a path.
const (
	noModel    = ""
	otherModel = "other"
)

// answers are the values bound to form fields. Text versions of non-text
// values live here until the step is left.
type answers struct {
	spec      spec.Spec
	source    string // one of the models, or noModel or otherModel
	models    []string
	modelRef  string
	component string
	owners    string
	hasImages bool // there is a registry to push to
	strict    int  // coverage for the enterprise tier
	relaxed   int  // coverage for the other tiers
	dir       string
	dirEdited bool
	git       bool
	register  bool
}

func newAnswers(o Options) *answers {
	a := &answers{
		spec: o.Spec, models: o.Models, modelRef: o.ModelRef, component: o.Component,
		owners: strings.Join(o.Spec.Repo.CodeOwners, ", "), hasImages: o.Spec.Registry != "",
		strict: o.Spec.Quality.Coverage, relaxed: o.Spec.Quality.Coverage,
		dir: o.Dir, dirEdited: o.Dir != "", git: o.Git,
	}
	if o.ModelRef != "" {
		a.source = otherModel
	}
	return a
}

// commit moves the values that are kept apart into the spec.
func (a *answers) commit() {
	a.spec.Repo.CodeOwners = spec.SplitOwners(a.owners)
	a.spec.Quality.Coverage = a.relaxed
	if a.spec.Quality.Tier == spec.EnterpriseTier {
		a.spec.Quality.Coverage = a.strict
	}
	if !a.hasImages {
		a.spec.Registry = ""
	}
}

// model is the chosen path or URL, or empty.
func (a *answers) model() string {
	if a.source == otherModel {
		return strings.TrimSpace(a.modelRef)
	}
	return a.source
}

func options(list []layer.Option) []huh.Option[string] {
	var out []huh.Option[string]
	for _, o := range list {
		label := o.Title
		if o.Description != "" {
			label += ": " + o.Description
		}
		if o.Origin != "builtin" {
			label += " (" + o.Origin + ")"
		}
		out = append(out, huh.NewOption(label, o.Value))
	}
	return out
}

func plain(values []string, labels map[string]string) []huh.Option[string] {
	var out []huh.Option[string]
	for _, v := range values {
		label := v
		if l := labels[v]; l != "" {
			label = v + ": " + l
		}
		out = append(out, huh.NewOption(label, v))
	}
	return out
}

func locked(title, value string) *huh.Note {
	return huh.NewNote().Title(title + " " + Badge).Description(value)
}

// text is an input, or a locked note when the model governs the field.
func (w *Wizard) text(path, title, description string, value *string, validate func(string) error) huh.Field {
	if w.locks.Has(path) {
		return locked(title, *value)
	}
	return huh.NewInput().Title(title).Description(description).Value(value).Validate(validate)
}

func (w *Wizard) axis(axis, title string, value *string) *huh.Select[string] {
	selection := w.a.spec.Selection()
	return choose(w, title, "", value, options(w.backend.Catalog().Compatible(axis, selection)))
}

// groups builds the form for a step.
func (w *Wizard) groups(s step) []*huh.Group {
	a := w.a
	switch s {
	case stepModel:
		opts := []huh.Option[string]{huh.NewOption("No, I will answer the questions myself", noModel)}
		for _, m := range a.models {
			opts = append(opts, huh.NewOption("Yes, use "+m, m))
		}
		opts = append(opts, huh.NewOption("Yes, I will enter a file or URL", otherModel))
		return []*huh.Group{
			huh.NewGroup(choose(w, "Do you have a system model?",
				"A model of your architecture fills in and locks the name, owner and component type. It is optional. Nothing is written until you confirm the preview at the end.", &a.source, opts)),
			huh.NewGroup(huh.NewInput().Title("System model file or URL").
				Description("SysML v2 .json, Structurizr .dsl or system-model .yaml. Tab completes a path.").
				Placeholder("models/system-model.yaml").SuggestionsFunc(func() []string { return modelPaths(a.modelRef) }, &a.modelRef).
				Value(&a.modelRef).Validate(huh.ValidateNotEmpty())).
				WithHideFunc(func() bool { return a.source != otherModel }),
		}
	case stepModelComponent:
		var opts []huh.Option[string]
		for _, c := range w.imported.Model.Components {
			label := c.ID
			if c.Description != "" {
				label += ": " + c.Description
			}
			opts = append(opts, huh.NewOption(label, c.ID))
		}
		return one(choose(w, "Which component is this repository for?",
			fmt.Sprintf("From %s, version %s", w.imported.Model.ID, w.imported.Model.Version), &a.component, opts))
	case stepIdentity:
		r := &a.spec.Repo
		return []*huh.Group{
			huh.NewGroup(
				w.text("repo.name", "Repository name", "Lowercase letters, digits and hyphens", &r.Name, spec.ValidateName),
				w.text("repo.description", "Description", "One sentence", &r.Description, spec.ValidateText),
				w.text("repo.domain", "Domain", "The bounded context, such as payments", &r.Domain, spec.ValidateName),
				w.text("repo.owner_squad", "Owning squad", "The team key in the Control Tower", &r.OwnerSquad, spec.ValidateName),
				huh.NewInput().Title("Project key").Description("Jira or Plane, such as RISK").Value(&r.ProjectKey).Validate(spec.ValidateProjectKey),
			),
			huh.NewGroup(
				w.text("repo.architect", "Solution Architect", "Approves governed paths: @user, @org/team or email", &r.Architect, spec.ValidateOwner),
				huh.NewInput().Title("Code owners").Description("Separate several with commas").Value(&a.owners).Validate(spec.ValidateOwners),
			),
			huh.NewGroup(
				choose(w, "License", "", &r.License, plain(spec.Licenses, nil)),
			),
		}
	case stepComponent:
		if w.locks.Has("component") {
			return one(locked("Component type", a.spec.Component).Next(true).NextLabel("Continue"))
		}
		// Later answers depend on this one, so they do not limit it.
		return one(choose(w, "What are you building?", "", &a.spec.Component, options(w.backend.Catalog().Options(spec.AxisComponent))))
	case stepLanguage:
		opts := w.backend.Catalog().Compatible(spec.AxisLanguage, map[string]string{spec.AxisComponent: a.spec.Component})
		for i := range opts {
			w.markStarter(&opts[i], opts[i].Value, w.backend.Catalog().DefaultFramework(a.spec.Component, opts[i].Value))
		}
		return one(choose(w, "Language and toolchain", "[starter] gives governance, tooling and a minimal app. The others give a complete app.", &a.spec.Language, options(opts)))
	case stepFramework:
		opts := w.frameworks()
		if a.spec.Framework == "" {
			a.spec.Framework = w.backend.Catalog().DefaultFramework(a.spec.Component, a.spec.Language)
		}
		for i := range opts {
			w.markStarter(&opts[i], a.spec.Language, opts[i].Value)
		}
		return one(choose(w, "Framework", "", &a.spec.Framework, options(opts)))
	case stepRuntime:
		// The Kubernetes answers depend on this one, so they do not limit it.
		selection := a.spec.Selection()
		selection[spec.AxisPlatform], selection[spec.AxisDelivery] = "", ""
		return one(choose(w, "Where will it run?", "", &a.spec.Runtime, options(w.backend.Catalog().Compatible(spec.AxisRuntime, selection))))
	case stepKubernetes:
		k := &a.spec.Kubernetes
		return []*huh.Group{
			huh.NewGroup(
				choose(w, "Which Kubernetes platform?", "The Helm chart is the same. The platform sets its values", &k.Platform, options(w.cluster(spec.AxisPlatform))),
			),
			huh.NewGroup(
				choose(w, "How is it deployed?", "", &k.Delivery, options(w.cluster(spec.AxisDelivery))),
			),
			huh.NewGroup(
				huh.NewInput().Title("Git address of this repository").Description("Argo CD reads the chart from it").
					Placeholder("https://git.example.com/team/app.git").Value(&k.RepoURL).Validate(spec.ValidateRepoURL),
			).WithHideFunc(func() bool { return k.Delivery != spec.DeliveryArgoCD }),
		}
	case stepRegistry:
		return []*huh.Group{
			huh.NewGroup(w.yesNo("Do you have a container registry?", "CI pushes the image there after a merge. Any registry works", &a.hasImages,
				"Yes, I will enter its address", "Not yet, build the image without pushing it")),
			huh.NewGroup(
				huh.NewInput().Title("Container registry").Description("Host and path. CI adds the image name "+a.spec.Repo.Name).
					Placeholder("registry.example.com/team").Value(&a.spec.Registry).Validate(validateAddress),
				huh.NewNote().Title("Examples").Description("Oracle: ocir.REGION.oci.oraclecloud.com/NAMESPACE\nGoogle: REGION-docker.pkg.dev/PROJECT/REPOSITORY\nGitHub: ghcr.io/ORGANIZATION\n\nThe login goes into the secrets of your CI system, never into the repository."),
			).WithHideFunc(func() bool { return !a.hasImages }),
		}
	case stepHarness:
		var opts []huh.Option[string]
		for _, h := range harness.All {
			opts = append(opts, huh.NewOption(h.Title+": "+h.Description, h.ID))
		}
		f := huh.NewMultiSelect[string]().Title("Which coding agents will work in this repository?").
			Description("Choose one or more. Each one gets the same rules, skills and guardrail hooks.").
			Options(numbered(opts)...).Height(len(opts) + 3).Value(&a.spec.Harnesses).Validate(spec.ValidateHarnesses)
		w.choices[f] = len(opts)
		return one(f)
	case stepQuality:
		q := &a.spec.Quality
		enterprise := func() bool { return q.Tier == spec.EnterpriseTier }
		coverage := func(value *int, atLeast int) *huh.Select[int] {
			return choose(w, "Minimum test coverage", "CI fails below it", value, percentages(*value, atLeast))
		}
		return []*huh.Group{
			huh.NewGroup(w.axis(spec.AxisTier, "Strictness", &q.Tier)),
			huh.NewGroup(coverage(&a.strict, spec.EnterpriseCoverage)).WithHideFunc(func() bool { return !enterprise() }),
			huh.NewGroup(coverage(&a.relaxed, 0)).WithHideFunc(enterprise),
			huh.NewGroup(w.axis(spec.AxisCI, "CI provider", &q.CI)),
			huh.NewGroup(w.yesNo("Add OpenTelemetry tracing, metrics and JSON logs?", "", &q.Observability, "Yes", "No")),
		}
	case stepTower:
		t := &a.spec.Tower
		connected := func() bool { return t.Mode != spec.TowerConnected }
		return []*huh.Group{
			huh.NewGroup(
				w.axis(spec.AxisTower, "How does this repository report to the Control Tower?", &t.Mode),
			),
			huh.NewGroup(
				huh.NewInput().Title("Control Tower URL").Placeholder("https://tower.example.com").Value(&t.URL).Validate(spec.ValidateTowerURL),
				huh.NewInput().Title("Accountable owner").Description("Email of the person who answers for this component").
					Value(&a.spec.Repo.OwnerEmail).Validate(func(v string) error { return spec.ValidateEmail(t.Mode, v) }),
			).WithHideFunc(connected),
			huh.NewGroup(
				choose(w, "Fleet environment", "", &t.Environment, plain(spec.Environments, nil)),
			),
			huh.NewGroup(
				choose(w, "Governance tier", "The risk tier the Control Tower applies", &t.RiskTier, plain(spec.RiskTiers, nil)),
			),
			huh.NewGroup(
				choose(w, "Policy profile", "", &t.PolicyProfile, plain(profiles(t.PolicyProfile), nil)),
			),
			huh.NewGroup(
				choose(w, "Autonomy level", "What agents may do without a person", &t.Autonomy, plain(spec.Autonomies, map[string]string{
					"supervised":         "a person approves each action",
					"bounded-autonomous": "runs alone inside its budget and scope",
					"read-only":          "never changes anything",
				})),
			),
		}
	default: // stepOutput. The preview and the result are not forms.
		if !a.dirEdited {
			a.dir = a.spec.Repo.Name
		}
		fields := []huh.Field{
			huh.NewInput().Title("Directory").Description("A new or empty directory").Value(&a.dir).Validate(func(v string) error {
				if err := spec.ValidateText(v); err != nil {
					return err
				}
				return w.backend.CheckTarget(v)
			}),
			w.yesNo("Create the Git repository and install the hooks?", "", &a.git, "Yes", "No"),
		}
		if a.spec.Tower.Mode == spec.TowerConnected {
			fields = append(fields, w.yesNo("Register it with the Control Tower now?",
				w.towerStatus(), &a.register, "Yes", "Later, with asdlc-init register"))
		}
		return one(fields...)
	}
}

// markStarter labels a choice that does not give a complete application.
func (w *Wizard) markStarter(o *layer.Option, language, framework string) {
	if w.backend.Catalog().Maturity(w.a.spec.Component, language, framework) == layer.Baseline {
		o.Description += " [starter]"
	}
}

func one(fields ...huh.Field) []*huh.Group { return []*huh.Group{huh.NewGroup(fields...)} }

// profiles offers the known profiles and keeps a custom one from --config.
func profiles(current string) []string {
	if current == "" || slices.Contains(spec.Policies, current) {
		return spec.Policies
	}
	return append([]string{current}, spec.Policies...)
}

// percentages offers the usual coverage gates, and keeps another one from
// --config when it is high enough.
func percentages(current, atLeast int) []huh.Option[int] {
	values := []int{50, 60, 70, 80, 90, 100}
	if !slices.Contains(values, current) {
		values = append(values, current)
		slices.Sort(values)
	}
	var out []huh.Option[int]
	for _, v := range values {
		if v >= atLeast {
			out = append(out, huh.NewOption(strconv.Itoa(v)+" percent", v))
		}
	}
	return out
}

func validateAddress(v string) error {
	if err := spec.ValidateText(v); err != nil {
		return err
	}
	return spec.ValidateRegistry(v)
}

func (w *Wizard) frameworks() []layer.Option {
	return w.backend.Catalog().Compatible(spec.AxisFramework, map[string]string{
		spec.AxisComponent: w.a.spec.Component, spec.AxisLanguage: w.a.spec.Language,
	})
}

// cluster offers the Kubernetes choices for the component and runtime.
func (w *Wizard) cluster(axis string) []layer.Option {
	return w.backend.Catalog().Compatible(axis, map[string]string{
		spec.AxisComponent: w.a.spec.Component, spec.AxisRuntime: w.a.spec.Runtime,
	})
}

func (w *Wizard) towerStatus() string {
	switch {
	case w.probeErr != nil:
		return "Not reachable now: " + w.probeErr.Error()
	case w.probe != nil:
		return fmt.Sprintf("Reachable, version %s, %d policies, %d enforced", w.probe.Version, w.probe.Policies, w.probe.Enforced)
	}
	return "Checking the connection"
}

// skipped reports steps that have nothing to ask.
func (w *Wizard) skipped(s step) bool {
	switch s {
	case stepModelComponent:
		return w.imported == nil
	case stepFramework:
		opts := w.frameworks()
		if len(opts) == 1 {
			w.a.spec.Framework = opts[0].Value
		}
		return len(opts) == 1
	case stepKubernetes:
		if o := w.cluster(spec.AxisPlatform); len(o) == 1 && o[0].Value == layer.None {
			w.a.spec.Kubernetes = spec.Kubernetes{Platform: layer.None, Delivery: layer.None}
			return true
		}
	case stepRegistry:
		if !w.backend.Catalog().HasContainer(w.a.spec.Selection()) {
			w.a.spec.Registry = ""
			return true
		}
	}
	return false
}
