// Package cli is the command line. Every command also works without a
// terminal, for CI and for agents.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/m-ujaffer/asdlc-tui/internal/layer"
	"github.com/m-ujaffer/asdlc-tui/internal/manifest"
	"github.com/m-ujaffer/asdlc-tui/internal/plugin"
	"github.com/m-ujaffer/asdlc-tui/internal/scaffold"
	"github.com/m-ujaffer/asdlc-tui/internal/tower"
	"github.com/m-ujaffer/asdlc-tui/internal/tui"
	"github.com/m-ujaffer/asdlc-tui/templates"
)

// Exit codes.
const (
	ExitOK         = 0
	ExitError      = 1 // the command could not do its work
	ExitCompliance = 2 // it worked, and the repository does not comply
)

// ErrCompliance marks a failed audit or a pending sync.
var ErrCompliance = errors.New("the repository does not comply")

// App holds what the commands need from outside. Tests replace the fields.
type App struct {
	Version    string
	In         io.Reader
	Out, Err   io.Writer
	IsTerminal func() bool
	Run        scaffold.Runner
	Wizard     func(ctx context.Context, b tui.Backend, o tui.Options) (tui.Outcome, error)
	Tower      func(url string) (tower.API, error)

	templateRepo string
}

// NewApp returns the real application.
func NewApp(version string) *App {
	return &App{
		Version: version, In: os.Stdin, Out: os.Stdout, Err: os.Stderr,
		IsTerminal: func() bool { return isTerminal(os.Stdin) && isTerminal(os.Stdout) },
		Run:        scaffold.Exec,
		Wizard: func(ctx context.Context, b tui.Backend, o tui.Options) (tui.Outcome, error) {
			return tui.Run(ctx, b, o)
		},
		Tower: func(url string) (tower.API, error) { return tower.New(url) },
	}
}

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// Main runs the command line and returns the exit code.
func (a *App) Main(ctx context.Context, args []string) int {
	root := a.root()
	root.SetArgs(args)
	root.SetIn(a.In)
	root.SetOut(a.Out)
	root.SetErr(a.Err)
	err := root.ExecuteContext(ctx)
	switch {
	case err == nil:
		return ExitOK
	case errors.Is(err, ErrCompliance):
		return ExitCompliance
	}
	a.warnf("Error: %v\n", err)
	return ExitError
}

func (a *App) printf(format string, args ...any) { _, _ = fmt.Fprintf(a.Out, format, args...) }
func (a *App) warnf(format string, args ...any)  { _, _ = fmt.Fprintf(a.Err, format, args...) }

func (a *App) root() *cobra.Command {
	root := &cobra.Command{
		Use:           "asdlc-init",
		Short:         "Create and govern Agentic SDLC repositories",
		Version:       a.Version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.PersistentFlags().StringVar(&a.templateRepo, "template-repo", "", "directory, archive, Git URL or oci:// reference with extra or replacement layers")
	root.AddCommand(a.newCmd(), a.registerCmd(), a.auditCmd(), a.syncCmd(), a.pluginCmd(), a.listCmd(), a.checkFilesCmd())
	return root
}

// engine builds the host: built-in layers, then --template-repo, then
// installed plugins.
func (a *App) engine(ctx context.Context) (*scaffold.Engine, func(), error) {
	builtin, err := layer.LoadFS(templates.FS, "builtin")
	if err != nil {
		return nil, nil, err
	}
	catalog, err := layer.NewCatalog(builtin)
	if err != nil {
		return nil, nil, err
	}
	source := "builtin"
	cleanup := func() {}
	if a.templateRepo != "" {
		root, done, err := plugin.FetchRoot(ctx, a.templateRepo, "layers")
		if err != nil {
			return nil, nil, fmt.Errorf("--template-repo: %w", err)
		}
		cleanup, source = done, a.templateRepo
		extra, err := layer.LoadFS(os.DirFS(root), "template repository")
		if err != nil {
			cleanup()
			return nil, nil, fmt.Errorf("--template-repo: %w", err)
		}
		catalog.Override(extra)
	}
	host := plugin.NewHost(catalog)
	store, err := plugin.DefaultStore()
	if err == nil {
		err = host.LoadStore(ctx, store)
	}
	closeAll := func() { host.Close(context.WithoutCancel(ctx)); cleanup() }
	if err != nil {
		closeAll()
		return nil, nil, err
	}
	return &scaffold.Engine{Host: host, ToolVersion: a.Version, Source: source}, closeAll, nil
}

func target(args []string) string {
	if len(args) == 0 {
		return "."
	}
	return args[0]
}

// towerFor finds the tower URL: CONTROL_TOWER_URL wins, so a pipeline can
// point the same repository at another environment.
func (a *App) towerFor(m *manifest.Manifest) (tower.API, error) {
	url := os.Getenv("CONTROL_TOWER_URL")
	if url == "" {
		url = m.Spec.Tower.URL
	}
	if url == "" {
		return nil, errors.New("no Control Tower URL. Set CONTROL_TOWER_URL, or create the repository in connected mode")
	}
	return a.Tower(url)
}

func (a *App) listCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list-templates",
		Short: "List built-in and plugin layers",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			e, done, err := a.engine(cmd.Context())
			if err != nil {
				return err
			}
			defer done()
			a.printf("%-34s %-10s %-9s %-20s %s\n", "LAYER", "VERSION", "MATURITY", "ORIGIN", "DESCRIPTION")
			for _, l := range e.Host.Catalog.All() {
				a.printf("%-34s %-10s %-9s %-20s %s\n", l.ID, l.Version, l.Maturity, l.Origin, strings.TrimSpace(l.Title+". "+l.Description))
			}
			return nil
		},
	}
}
