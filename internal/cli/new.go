package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/spf13/cobra"

	"github.com/m-ujaffer/asdlc-tui/internal/layer"
	"github.com/m-ujaffer/asdlc-tui/internal/manifest"
	"github.com/m-ujaffer/asdlc-tui/internal/model"
	"github.com/m-ujaffer/asdlc-tui/internal/plugin"
	"github.com/m-ujaffer/asdlc-tui/internal/scaffold"
	"github.com/m-ujaffer/asdlc-tui/internal/spec"
	"github.com/m-ujaffer/asdlc-tui/internal/tower"
	"github.com/m-ujaffer/asdlc-tui/internal/tui"
)

type newFlags struct {
	config, model, component, output string
	nonInteractive, dryRun, noGit    bool
	register                         bool
}

func (a *App) newCmd() *cobra.Command {
	var f newFlags
	cmd := &cobra.Command{
		Use:   "new",
		Short: "Create a repository with the wizard, or from a spec file",
		Example: `  asdlc-init new
  asdlc-init new --from-model system-model.yaml --component fraud-agent
  asdlc-init new --config spec.yaml --non-interactive --output ./fraud-agent`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return a.runNew(cmd.Context(), f) },
	}
	fl := cmd.Flags()
	fl.StringVar(&f.config, "config", "", "scaffold spec file")
	fl.StringVar(&f.model, "from-model", "", "system model path or URL")
	fl.StringVar(&f.component, "component", "", "component id in the model")
	fl.StringVarP(&f.output, "output", "o", "", "target directory (default: the repository name)")
	fl.BoolVar(&f.nonInteractive, "non-interactive", false, "never prompt")
	fl.BoolVar(&f.dryRun, "dry-run", false, "print the file tree and write nothing")
	fl.BoolVar(&f.noGit, "no-git", false, "do not create a Git repository or install hooks")
	fl.BoolVar(&f.register, "register", false, "register with the Control Tower after writing")
	return cmd
}

// backend connects the wizard to the engine.
type backend struct {
	app    *App
	engine *scaffold.Engine
}

func (b backend) Catalog() *layer.Catalog { return b.engine.Host.Catalog }

func (b backend) Import(ctx context.Context, ref string) (*model.Imported, error) {
	return b.engine.Import(ctx, ref)
}

func (b backend) Plan(ctx context.Context, s spec.Spec, m *model.Binding) (*scaffold.Plan, error) {
	return b.engine.Plan(ctx, s, m)
}

func (b backend) CheckTarget(dir string) error { return scaffold.CheckTarget(dir) }

func (b backend) Probe(ctx context.Context, url string) (tower.Status, error) {
	api, err := b.app.Tower(url)
	if err != nil {
		return tower.Status{}, err
	}
	return api.Probe(ctx)
}

func (b backend) Create(ctx context.Context, p *scaffold.Plan, o tui.CreateOptions) ([]plugin.Diagnostic, error) {
	if err := p.Write(o.Dir); err != nil {
		return nil, err
	}
	out := slices.Concat(p.Diagnostics, b.engine.Post(ctx, p, o.Dir, scaffold.PostOptions{Git: o.Git, Run: b.app.Run}))
	if o.Register {
		d := plugin.Diagnostic{Level: plugin.LevelInfo}
		agent, err := b.app.register(ctx, o.Dir, p.Manifest)
		if err != nil {
			// The repository exists, so a tower problem must not fail the run.
			d.Level, d.Message = plugin.LevelWarn, "Not registered: "+err.Error()+". Run asdlc-init register later"
		} else {
			d.Message = fmt.Sprintf("Registered %s with the Control Tower (%s)", agent.Key, agent.RegistrationStatus)
		}
		out = append(out, d)
	}
	return out, nil
}

func (a *App) runNew(ctx context.Context, f newFlags) error {
	base := spec.Default()
	s := base
	if f.config != "" {
		var err error
		if s, err = spec.Load(f.config); err != nil {
			return err
		}
	}
	if f.component != "" && f.model == "" {
		return errors.New("--component needs --from-model")
	}
	headless := f.nonInteractive || f.dryRun
	if !headless && !a.IsTerminal() {
		return errors.New("this is not a terminal. Use --config spec.yaml --non-interactive")
	}
	if headless && f.config == "" && f.model == "" {
		return errors.New("--non-interactive and --dry-run need --config")
	}
	e, done, err := a.engine(ctx)
	if err != nil {
		return err
	}
	defer done()
	b := backend{a, e}
	if !headless {
		o, err := a.Wizard(ctx, b, tui.Options{Spec: s, ModelRef: f.model, Models: model.Discover("."), Component: f.component, Dir: f.output, Git: !f.noGit})
		if err != nil {
			return err
		}
		if !o.Created {
			a.printf("Nothing was written.\n")
			return nil
		}
		a.report(o.Dir, o.Plan, o.Diagnostics)
		return nil
	}

	var binding *model.Binding
	if f.model != "" {
		m, err := e.Import(ctx, f.model)
		if err != nil {
			return err
		}
		if binding, err = model.Bind(m.Model, m.Format, m.Raw, f.component); err != nil {
			return err
		}
		if err := binding.Locks().Conflicts(s, base); err != nil {
			return err
		}
	}
	plan, err := e.Plan(ctx, s, binding)
	if err != nil {
		return err
	}
	if f.dryRun {
		a.printf("%s%d files. Nothing was written.\n", tui.Tree(plan), len(plan.Files))
		return nil
	}
	dir := f.output
	if dir == "" {
		dir = plan.Spec.Repo.Name
	}
	diagnostics, err := b.Create(ctx, plan, tui.CreateOptions{Dir: dir, Git: !f.noGit, Register: f.register})
	if err != nil {
		return err
	}
	a.report(dir, plan, diagnostics)
	return nil
}

func (a *App) report(dir string, p *scaffold.Plan, diagnostics []plugin.Diagnostic) {
	a.printf("Created %s with %d files\n", dir, len(p.Files))
	for _, d := range diagnostics {
		a.printf("%s\n", tui.DescribeDiagnostic(d))
	}
	a.printf("\nNext:\n%s", tui.NextSteps(dir))
}

// register sends control-tower.yaml, which is written in the tower's own
// manifest format.
func (a *App) register(ctx context.Context, dir string, m *manifest.Manifest) (tower.Agent, error) {
	data, err := os.ReadFile(filepath.Join(dir, manifest.TowerFile))
	if err != nil {
		return tower.Agent{}, err
	}
	api, err := a.towerFor(m)
	if err != nil {
		return tower.Agent{}, err
	}
	return api.Register(ctx, data)
}
