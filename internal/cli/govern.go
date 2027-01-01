package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/m-ujaffer/asdlc-tui/internal/audit"
	"github.com/m-ujaffer/asdlc-tui/internal/manifest"
	"github.com/m-ujaffer/asdlc-tui/internal/plugin"
	"github.com/m-ujaffer/asdlc-tui/internal/syncer"
	"github.com/m-ujaffer/asdlc-tui/internal/tower"
)

func (a *App) registerCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "register [path]",
		Short: "Register or update the repository in the Control Tower",
		Long: `Sends control-tower.yaml to the Control Tower. Repeating the command with the
same file changes nothing.

Environment: CONTROL_TOWER_URL, CONTROL_TOWER_TOKEN, CONTROL_TOWER_ACTOR.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := target(args)
			m, err := manifest.Load(dir)
			if err != nil {
				return err
			}
			agent, err := a.register(cmd.Context(), dir, m)
			if err != nil {
				return err
			}
			a.printf("%s is %s, lifecycle state %s\n", agent.Key, agent.RegistrationStatus, agent.LifecycleState)
			return nil
		},
	}
}

func (a *App) auditCmd() *cobra.Command {
	var format string
	var only []string
	var toTower, strict bool
	cmd := &cobra.Command{
		Use:   "audit [path]",
		Short: "Check a repository against its manifest, model and standards",
		Long: `Exit code 0 means pass or warn, 2 means the repository does not comply, and 1
means the audit could not run.

Rules: ` + strings.Join(audit.RuleNames(), ", ") + `, and rules from plugins.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if format != "text" && format != "json" {
				return fmt.Errorf("unknown format %q. Use text or json", format)
			}
			ctx, dir := cmd.Context(), target(args)
			e, done, err := a.engine(ctx)
			if err != nil {
				return err
			}
			defer done()
			r, m, err := audit.Run(ctx, dir, e.Host, only)
			if err != nil {
				return err
			}
			if toTower {
				if err := a.reportToTower(ctx, dir, m, r); err != nil {
					return err
				}
			}
			a.printReport(r, format)
			if r.Status == plugin.Fail || (strict && r.Status == plugin.Warn) {
				return ErrCompliance
			}
			return nil
		},
	}
	fl := cmd.Flags()
	fl.StringVar(&format, "format", "text", "text or json")
	fl.StringSliceVar(&only, "only", nil, "run only these built-in rules")
	fl.BoolVar(&strict, "strict", false, "treat warnings as failures")
	fl.BoolVar(&toTower, "report-to-tower", false, "add the Control Tower's own checks and send it the result")
	return cmd
}

// reportToTower adds the tower's pre-deploy checks to the report, then sends
// it. A tower without the report route is not a compliance problem.
func (a *App) reportToTower(ctx context.Context, dir string, m *manifest.Manifest, r *audit.Report) error {
	api, err := a.towerFor(m)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(filepath.Join(dir, manifest.TowerFile))
	if err != nil {
		return err
	}
	checks, err := api.Check(ctx, data)
	if err != nil {
		return err
	}
	for _, c := range checks {
		r.Findings = append(r.Findings, c.Finding())
	}
	r.Settle()
	err = api.Report(ctx, m.ComponentID, tower.Report{Status: r.Status, PolicyChecksum: m.Policy.Checksum, Findings: r.Findings})
	if errors.Is(err, tower.ErrUnsupported) {
		a.warnf("The Control Tower ran its checks, and it has no route to store this report. Update the Control Tower to keep reports\n")
		return nil
	}
	return err
}

func (a *App) printReport(r *audit.Report, format string) {
	if format == "json" {
		data, _ := json.MarshalIndent(r, "", "  ") // plain strings always encode
		a.printf("%s\n", data)
		return
	}
	count := map[string]int{}
	for _, f := range r.Findings {
		count[f.Status]++
		where := ""
		if f.Path != "" {
			where = f.Path + ": "
		}
		a.printf("%-5s %-28s %s%s\n", strings.ToUpper(f.Status), f.Rule, where, f.Message)
	}
	a.printf("\n%s: %s. %d passed, %d warnings, %d failed\n", r.ComponentID, strings.ToUpper(r.Status),
		count[plugin.Pass], count[plugin.Warn], count[plugin.Fail])
}

func (a *App) syncCmd() *cobra.Command {
	var fromTower, check, yes, force bool
	cmd := &cobra.Command{
		Use:   "sync [path]",
		Short: "Update governance files, and leave application code alone",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			r, err := a.planSync(cmd.Context(), target(args), fromTower)
			if err != nil {
				return err
			}
			if r.Clean() {
				a.printf("The governance files are up to date\n")
				return nil
			}
			for _, c := range r.Changes {
				a.printf("%s: %s\n%s\n", c.Kind, c.Path, c.Diff)
			}
			a.printf("%d governance file(s) change, and the manifest is updated\n", len(r.Changes))
			if check {
				return ErrCompliance
			}
			if !yes {
				if !a.IsTerminal() {
					return errors.New("not a terminal. Use --yes to apply, or --check to only compare")
				}
				a.printf("Apply these changes? [y/N] ")
				answer, _ := bufio.NewReader(a.In).ReadString('\n') // no answer means no
				if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
					return errors.New("nothing was changed")
				}
			}
			if err := r.Apply(force); err != nil {
				return err
			}
			a.printf("Updated\n")
			return nil
		},
	}
	fl := cmd.Flags()
	fl.BoolVar(&fromTower, "from-tower", false, "use the approved bundle from the Control Tower")
	fl.BoolVar(&check, "check", false, "only compare. Exit code 2 when something would change")
	fl.BoolVarP(&yes, "yes", "y", false, "apply without asking")
	fl.BoolVar(&force, "force", false, "also replace files that were edited locally")
	return cmd
}

func (a *App) planSync(ctx context.Context, dir string, fromTower bool) (*syncer.Result, error) {
	if fromTower {
		m, err := manifest.Load(dir)
		if err != nil {
			return nil, err
		}
		api, err := a.towerFor(m)
		if err != nil {
			return nil, err
		}
		return syncer.FromTower(ctx, api, dir)
	}
	e, done, err := a.engine(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	return syncer.FromTemplates(e, dir)
}

func (a *App) pluginCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "plugin", Short: "Manage template and WASM plugins"}
	withStore := func(run func(ctx context.Context, s *plugin.Store, args []string) error) func(*cobra.Command, []string) error {
		return func(cmd *cobra.Command, args []string) error {
			s, err := plugin.DefaultStore()
			if err != nil {
				return err
			}
			return run(cmd.Context(), s, args)
		}
	}
	cmd.AddCommand(
		&cobra.Command{
			Use: "list", Short: "List installed plugins", Args: cobra.NoArgs,
			RunE: withStore(func(_ context.Context, s *plugin.Store, _ []string) error {
				entries, err := s.List()
				if err != nil {
					return err
				}
				if len(entries) == 0 {
					a.printf("No plugins are installed\n")
				}
				for _, e := range entries {
					a.printf("%-24s %-10s %-12s %s\n", e.Name, e.Version, e.Type, e.Source)
				}
				return nil
			}),
		},
		&cobra.Command{
			Use: "install <directory | archive.tar.gz | git-url[#ref] | oci://reference>", Short: "Install or replace a plugin", Args: cobra.ExactArgs(1),
			RunE: withStore(func(ctx context.Context, s *plugin.Store, args []string) error {
				e, err := s.Install(ctx, args[0])
				if err != nil {
					return err
				}
				a.printf("Installed %s %s (%s)\n%s\n", e.Name, e.Version, e.Type, e.Digest)
				return nil
			}),
		},
		&cobra.Command{
			Use: "verify [name...]", Short: "Check plugins against their recorded digests",
			RunE: withStore(func(ctx context.Context, s *plugin.Store, args []string) error {
				ok, err := s.Verify(ctx, args...)
				for _, e := range ok {
					a.printf("OK %s %s\n", e.Name, e.Version)
				}
				return err
			}),
		},
		&cobra.Command{
			Use: "remove <name>", Short: "Remove a plugin", Args: cobra.ExactArgs(1),
			RunE: withStore(func(_ context.Context, s *plugin.Store, args []string) error {
				if err := s.Remove(args[0]); err != nil {
					return err
				}
				a.printf("Removed %s\n", args[0])
				return nil
			}),
		},
	)
	return cmd
}
