// Package scaffold is the kernel. It runs the lifecycle hooks in order and
// writes the result to disk in one step.
package scaffold

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/m-ujaffer/asdlc-tui/internal/layer"
	"github.com/m-ujaffer/asdlc-tui/internal/manifest"
	"github.com/m-ujaffer/asdlc-tui/internal/model"
	"github.com/m-ujaffer/asdlc-tui/internal/plugin"
	"github.com/m-ujaffer/asdlc-tui/internal/spec"
)

// Engine runs scaffolds against a host.
type Engine struct {
	Host        *plugin.Host
	ToolVersion string
	// Source is recorded in the manifest: "builtin" or the --template-repo value.
	Source string
}

// Plan is a complete repository in memory.
type Plan struct {
	Spec        spec.Spec
	Files       []layer.File
	Manifest    *manifest.Manifest
	Diagnostics []plugin.Diagnostic
}

// Import loads a model with the host's importers.
func (e *Engine) Import(ctx context.Context, ref string) (*model.Imported, error) {
	return model.Load(ctx, ref, e.Host.Importers)
}

// Plan validates the spec, runs PreScaffold, renders the layers and runs
// Render. It does not touch the disk.
func (e *Engine) Plan(ctx context.Context, s spec.Spec, b *model.Binding) (*Plan, error) {
	b.Locks().Apply(&s)
	if s.Framework == "" {
		s.Framework = e.Host.Catalog.DefaultFramework(s.Component, s.Language)
	}
	if err := s.Validate(e.Host.Catalog); err != nil {
		return nil, err
	}
	p := &Plan{Spec: s}
	for _, h := range e.Host.PreScaffolders {
		d, err := h.PreScaffold(ctx, plugin.ScaffoldRequest{Spec: s})
		if err != nil {
			return nil, err
		}
		p.Diagnostics = append(p.Diagnostics, d...)
	}
	for _, d := range p.Diagnostics {
		if d.Level == plugin.LevelError {
			return nil, fmt.Errorf("plugin %s stopped the scaffold: %s", d.Plugin, d.Message)
		}
	}
	layers := e.Host.Catalog.Resolve(s.Selection())
	if len(layers) == 0 || layers[0].Axis != "base" {
		return nil, errors.New("the template source has no base layer")
	}
	files, err := layer.Render(layers, layer.Input{Spec: s, Binding: b, ToolVersion: e.ToolVersion})
	if err != nil {
		return nil, err
	}
	if files, err = e.renderHooks(ctx, s, files); err != nil {
		return nil, err
	}
	componentID := s.Repo.Name
	p.Manifest = manifest.New(s, componentID, e.ToolVersion, e.Source, layers, files, e.Host.Plugins)
	files = append(files, layer.File{Path: manifest.File, Content: p.Manifest.Bytes(), Mode: 0o644, Layer: "kernel"})
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	p.Files = files
	return p, nil
}

func (e *Engine) renderHooks(ctx context.Context, s spec.Spec, files []layer.File) ([]layer.File, error) {
	taken := map[string]bool{manifest.File: true}
	for _, f := range files {
		taken[f.Path] = true
	}
	for _, h := range e.Host.Renderers {
		extra, err := h.Render(ctx, plugin.ScaffoldRequest{Spec: s, Paths: paths(files)})
		if err != nil {
			return nil, err
		}
		for _, f := range extra {
			if err := layer.SafePath(f.Path); err != nil {
				return nil, fmt.Errorf("render hook: %w", err)
			}
			name := filepath.ToSlash(filepath.Clean(f.Path))
			if taken[name] {
				return nil, fmt.Errorf("render hook: %s already exists, and a plugin cannot replace it", name)
			}
			taken[name] = true
			files = append(files, layer.File{Path: name, Content: []byte(f.Content), Mode: 0o644, Layer: "plugin"})
		}
	}
	return files, nil
}

func paths(files []layer.File) []string {
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = f.Path
	}
	return out
}

// CheckTarget reports whether a directory can receive a new repository.
func CheckTarget(dir string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Name() != ".git" {
			return fmt.Errorf("%s is not empty (found %s). Choose a new directory", dir, e.Name())
		}
	}
	return nil
}

// Write puts the plan on disk. Files are staged beside the target and moved
// in, and a failed move is rolled back.
func (p *Plan) Write(dir string) (err error) {
	dir, err = filepath.Abs(dir)
	if err != nil {
		return err
	}
	if err := CheckTarget(dir); err != nil {
		return err
	}
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".asdlc-stage-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(stage) }()
	for _, f := range p.Files {
		if err := WriteFile(stage, f.Path, f.Content, f.Mode); err != nil {
			return err
		}
	}
	return moveAll(stage, dir)
}

func moveAll(stage, dir string) error {
	entries, err := os.ReadDir(stage)
	if err != nil {
		return err
	}
	_, statErr := os.Stat(dir)
	created := errors.Is(statErr, os.ErrNotExist)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var moved []string
	for _, e := range entries {
		target := filepath.Join(dir, e.Name())
		if err := os.Rename(filepath.Join(stage, e.Name()), target); err != nil {
			for _, m := range moved {
				_ = os.RemoveAll(m)
			}
			if created {
				_ = os.Remove(dir)
			}
			return fmt.Errorf("write the repository: %w", err)
		}
		moved = append(moved, target)
	}
	return nil
}

// WriteFile writes one repository file below root. It refuses to follow a
// link out of the repository.
func WriteFile(root, name string, content []byte, mode os.FileMode) error {
	r, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	name = filepath.FromSlash(name)
	if err := r.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	if err := r.WriteFile(name, content, mode); err != nil {
		return err
	}
	return r.Chmod(name, mode)
}

// Runner starts an external program in a directory. Tests replace it.
type Runner func(ctx context.Context, dir, program string, args ...string) error

// Exec is the Runner that starts real programs.
func Exec(ctx context.Context, dir, program string, args ...string) error {
	path, err := exec.LookPath(program)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, path, args...) //nolint:gosec // callers pass constant commands
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s %s: %w: %s", program, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// PostOptions selects the steps after writing.
type PostOptions struct {
	Git bool
	Run Runner
}

// Post runs git init, lefthook install and the PostScaffold hooks. The
// repository is already complete, so problems become warnings.
func (e *Engine) Post(ctx context.Context, p *Plan, dir string, o PostOptions) []plugin.Diagnostic {
	var out []plugin.Diagnostic
	note := func(level, msg string) { out = append(out, plugin.Diagnostic{Level: level, Message: msg}) }
	if o.Git {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			note(plugin.LevelInfo, "Kept the existing Git repository")
		} else if err := o.Run(ctx, dir, "git", "init", "-q", "-b", "main"); err != nil {
			note(plugin.LevelWarn, "Could not create the Git repository: "+err.Error())
		} else {
			note(plugin.LevelInfo, "Created a Git repository on branch main")
		}
		switch err := o.Run(ctx, dir, "lefthook", "install"); {
		case errors.Is(err, exec.ErrNotFound):
			note(plugin.LevelWarn, "lefthook is not installed, so Git hooks are not active yet. Run make setup")
		case err != nil:
			note(plugin.LevelWarn, "Could not install the Git hooks: "+err.Error())
		default:
			note(plugin.LevelInfo, "Installed the Git hooks")
		}
	}
	for _, h := range e.Host.PostScaffolders {
		d, err := h.PostScaffold(ctx, plugin.ScaffoldRequest{Spec: p.Spec, Paths: paths(p.Files)})
		if err != nil {
			note(plugin.LevelWarn, err.Error())
		}
		out = append(out, d...)
	}
	return out
}
