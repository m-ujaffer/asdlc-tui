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

// answers are the values bound to form fields. Text versions of non-text
// values live here until the step is left.
type answers struct {
	spec      spec.Spec
	modelRef  string
	component string
	owners    string
	coverage  string
	dir       string
	dirEdited bool
	git       bool
	register  bool
}

func newAnswers(o Options) *answers {
	return &answers{
		spec: o.Spec, modelRef: o.ModelRef, component: o.Component,
		owners: strings.Join(o.Spec.Repo.CodeOwners, ", "), coverage: strconv.Itoa(o.Spec.Quality.Coverage),
		dir: o.Dir, dirEdited: o.Dir != "", git: o.Git,
	}
}

// commit moves the text values into the spec.
func (a *answers) commit() {
	a.spec.Repo.CodeOwners = spec.SplitOwners(a.owners)
	a.spec.Quality.Coverage, _ = strconv.Atoi(a.coverage) // the field validated it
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

func choose(title, description string, value *string, opts []huh.Option[string]) *huh.Select[string] {
	// Keep the current answer only while it is still offered.
	if !slices.ContainsFunc(opts, func(o huh.Option[string]) bool { return o.Value == *value }) && len(opts) > 0 {
		*value = opts[0].Value
	}
	return huh.NewSelect[string]().Title(title).Description(description).Options(opts...).Value(value)
}

func (w *Wizard) axis(axis, title string, value *string) *huh.Select[string] {
	selection := w.a.spec.Selection()
	return choose(title, "", value, options(w.backend.Catalog().Compatible(axis, selection)))
}

// groups builds the form for a step.
func (w *Wizard) groups(s step) []*huh.Group {
	a := w.a
	switch s {
	case stepModel:
		return one(huh.NewInput().Title("System model file or URL").
			Description("SysML v2 .json, Structurizr .dsl or system-model .yaml. Leave empty to continue without a model.").
			Placeholder("models/system-model.yaml").Value(&a.modelRef))
	case stepModelComponent:
		var opts []huh.Option[string]
		for _, c := range w.imported.Model.Components {
			label := c.ID
			if c.Description != "" {
				label += ": " + c.Description
			}
			opts = append(opts, huh.NewOption(label, c.ID))
		}
		return one(choose("Which component is this repository for?",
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
				choose("License", "", &r.License, plain(spec.Licenses, nil)),
			),
		}
	case stepComponent:
		if w.locks.Has("component") {
			return one(locked("Component type", a.spec.Component).Next(true).NextLabel("Continue"))
		}
		// Later answers depend on this one, so they do not limit it.
		return one(choose("What are you building?", "", &a.spec.Component, options(w.backend.Catalog().Options(spec.AxisComponent))))
	case stepLanguage:
		opts := w.backend.Catalog().Compatible(spec.AxisLanguage, map[string]string{spec.AxisComponent: a.spec.Component})
		for i := range opts {
			w.markStarter(&opts[i], opts[i].Value, w.backend.Catalog().DefaultFramework(a.spec.Component, opts[i].Value))
		}
		return one(choose("Language and toolchain", "[starter] gives governance, tooling and a minimal app. The others give a complete app.", &a.spec.Language, options(opts)))
	case stepFramework:
		opts := w.frameworks()
		if a.spec.Framework == "" {
			a.spec.Framework = w.backend.Catalog().DefaultFramework(a.spec.Component, a.spec.Language)
		}
		for i := range opts {
			w.markStarter(&opts[i], a.spec.Language, opts[i].Value)
		}
		return one(choose("Framework", "", &a.spec.Framework, options(opts)))
	case stepRuntime:
		// The Kubernetes answers depend on this one, so they do not limit it.
		selection := a.spec.Selection()
		selection[spec.AxisPlatform], selection[spec.AxisDelivery] = "", ""
		return one(choose("Where will it run?", "", &a.spec.Runtime, options(w.backend.Catalog().Compatible(spec.AxisRuntime, selection))))
	case stepKubernetes:
		k := &a.spec.Kubernetes
		return []*huh.Group{
			huh.NewGroup(
				choose("Which Kubernetes platform?", "The Helm chart is the same. The platform sets its values", &k.Platform, options(w.cluster(spec.AxisPlatform))),
				choose("How is it deployed?", "", &k.Delivery, options(w.cluster(spec.AxisDelivery))),
			),
			huh.NewGroup(
				huh.NewInput().Title("Git address of this repository").Description("Argo CD reads the chart from it").
					Placeholder("https://git.example.com/team/app.git").Value(&k.RepoURL).Validate(spec.ValidateRepoURL),
			).WithHideFunc(func() bool { return k.Delivery != spec.DeliveryArgoCD }),
		}
	case stepRegistry:
		return one(
			huh.NewInput().Title("Container registry").Description("Host and path. CI adds the image name "+a.spec.Repo.Name+". Leave empty to build without pushing.").
				Placeholder("registry.example.com/team").Value(&a.spec.Registry).Validate(spec.ValidateRegistry),
			huh.NewNote().Title("Any registry works").Description("Oracle: ocir.REGION.oci.oraclecloud.com/NAMESPACE\nGoogle: REGION-docker.pkg.dev/PROJECT/REPOSITORY\nGitHub: ghcr.io/ORGANIZATION\n\nThe login goes into the secrets of your CI system, never into the repository."),
		)
	case stepHarness:
		var opts []huh.Option[string]
		for _, h := range harness.All {
			opts = append(opts, huh.NewOption(h.Title+": "+h.Description, h.ID))
		}
		return one(huh.NewMultiSelect[string]().Title("Which coding agents will work in this repository?").
			Description("Space selects. Each one gets the same rules, skills and guardrail hooks.").
			Options(opts...).Height(len(opts) + 3).Value(&a.spec.Harnesses).Validate(spec.ValidateHarnesses))
	case stepQuality:
		q := &a.spec.Quality
		return one(
			w.axis(spec.AxisTier, "Strictness", &q.Tier),
			huh.NewInput().Title("Minimum test coverage").Description("Percent. enterprise-prod needs at least 80").
				Value(&a.coverage).Validate(func(v string) error { return validateCoverage(q.Tier, v) }),
			w.axis(spec.AxisCI, "CI provider", &q.CI),
			huh.NewConfirm().Title("Add OpenTelemetry tracing, metrics and JSON logs?").Affirmative("Yes").Negative("No").Value(&q.Observability),
		)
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
				choose("Fleet environment", "", &t.Environment, plain(spec.Environments, nil)),
				choose("Governance tier", "The risk tier the Control Tower applies", &t.RiskTier, plain(spec.RiskTiers, nil)),
				choose("Policy profile", "", &t.PolicyProfile, plain(profiles(t.PolicyProfile), nil)),
				choose("Autonomy level", "What agents may do without a person", &t.Autonomy, plain(spec.Autonomies, map[string]string{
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
			huh.NewConfirm().Title("Create the Git repository and install the hooks?").Affirmative("Yes").Negative("No").Value(&a.git),
		}
		if a.spec.Tower.Mode == spec.TowerConnected {
			fields = append(fields, huh.NewConfirm().Title("Register it with the Control Tower now?").
				Description(w.towerStatus()).Affirmative("Yes").Negative("Later").Value(&a.register))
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

func validateCoverage(tier, v string) error {
	n, err := strconv.Atoi(v)
	if err != nil {
		return fmt.Errorf("use a whole number")
	}
	return spec.ValidateCoverage(tier, n)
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
