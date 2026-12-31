// Package syncer updates governance files in an existing repository.
package syncer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pmezard/go-difflib/difflib"
	"go.yaml.in/yaml/v3"

	"github.com/m-ujaffer/asdlc-tui/internal/layer"
	"github.com/m-ujaffer/asdlc-tui/internal/manifest"
	"github.com/m-ujaffer/asdlc-tui/internal/model"
	"github.com/m-ujaffer/asdlc-tui/internal/plugin"
	"github.com/m-ujaffer/asdlc-tui/internal/scaffold"
	"github.com/m-ujaffer/asdlc-tui/internal/tower"
	"github.com/m-ujaffer/asdlc-tui/internal/yamlx"
)

// Change kinds.
const (
	Added    = "added"
	Updated  = "updated"
	Removed  = "removed"
	Conflict = "conflict" // edited locally since the last sync
)

// Change is one governance file that differs.
type Change struct {
	Path string
	Kind string
	Diff string

	content []byte
	mode    os.FileMode
}

// Result is a sync plan.
type Result struct {
	Changes  []Change
	dir      string
	next     *manifest.Manifest
	managed  map[string][]byte
	outdated bool // the manifest itself changes
}

// Conflicts lists files that were edited locally.
func (r *Result) Conflicts() []string {
	var out []string
	for _, c := range r.Changes {
		if c.Kind == Conflict {
			out = append(out, c.Path)
		}
	}
	return out
}

// Clean reports that nothing would change.
func (r *Result) Clean() bool { return len(r.Changes) == 0 && !r.outdated }

// wanted is the governance state to move to.
type wanted struct {
	files   map[string]layer.File
	version string
	layers  []manifest.LayerRef
}

// FromTemplates plans a sync from the layers known to the engine.
func FromTemplates(e *scaffold.Engine, dir string) (*Result, error) {
	m, err := manifest.Load(dir)
	if err != nil {
		return nil, err
	}
	if err := m.Spec.Validate(e.Host.Catalog); err != nil {
		return nil, fmt.Errorf("the recorded spec no longer fits the templates: %w", err)
	}
	layers := e.Host.Catalog.Resolve(m.Spec.Selection())
	for _, old := range m.Template.Layers {
		if !slices.ContainsFunc(layers, func(l *layer.Layer) bool { return l.ID == old.ID }) {
			return nil, fmt.Errorf("layer %s made this repository and is not available. Install its plugin or pass --template-repo", old.ID)
		}
	}
	binding, err := localBinding(dir)
	if err != nil {
		return nil, err
	}
	files, err := layer.Render(layers, layer.Input{Spec: m.Spec, Binding: binding, ToolVersion: e.ToolVersion})
	if err != nil {
		return nil, err
	}
	w := wanted{files: map[string]layer.File{}, version: layers[0].Version}
	for _, f := range files {
		if f.Managed {
			w.files[f.Path] = f
		}
	}
	for _, l := range layers {
		w.layers = append(w.layers, manifest.LayerRef{ID: l.ID, Version: l.Version})
	}
	r, err := diff(dir, m, w)
	if err != nil {
		return nil, err
	}
	r.next.Template.ToolVersion, r.next.Template.Source = e.ToolVersion, e.Source
	r.next.Plugins = append([]plugin.Entry{}, e.Host.Plugins...)
	return r, nil
}

// localBinding rebuilds a model binding from the repository's own slice, so
// that model-aware governance files render the same way as on day one.
func localBinding(dir string) (*model.Binding, error) {
	data, err := os.ReadFile(filepath.Join(dir, "model", "component-slice.yaml"))
	if err != nil {
		return nil, err
	}
	var s model.Slice
	if err := yaml.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("model/component-slice.yaml: %w", err)
	}
	if s.Source.Format == "local" {
		return nil, nil
	}
	b := &model.Binding{Format: s.Source.Format, SHA256: s.Source.SHA256}
	b.Model = model.SystemModel{Header: yamlx.NewHeader(model.KindSystemModel), ID: s.Source.ModelID, Version: s.Source.Version, Requirements: s.Requirements}
	b.Component = model.Component{ID: s.Component.ID, Name: s.Component.Name, NFRs: s.NFRs, DependsOn: s.DependsOn, StateTransitions: s.StateTransitions}
	for _, r := range s.Requirements {
		b.Component.Requirements = append(b.Component.Requirements, r.ID)
	}
	convert := func(in []model.SliceInterface) []model.Interface {
		var out []model.Interface
		for _, i := range in {
			out = append(out, model.Interface{ID: i.ID, Name: i.Name, Protocol: i.Protocol, Version: i.Version, Provider: i.Provider, Operations: i.Operations})
		}
		return out
	}
	b.Component.Exposes, b.Component.Consumes = convert(s.Exposes), convert(s.Consumes)
	return b, nil
}

// governable are the only places a Control Tower bundle may write to.
var governable = []string{".agents/", ".claude/", ".codex/", ".cursor/", ".gemini/", ".grok/", ".opencode/", ".github/", ".gitlab/", ".tekton/", "scripts/hooks/", "scripts/ci/"}

var governableFiles = []string{"SECURITY.md", "lefthook.yml", ".editorconfig", ".gitleaks.toml", "CODEOWNERS", "Jenkinsfile"}

func canGovern(p string) bool {
	return slices.Contains(governableFiles, p) || slices.ContainsFunc(governable, func(g string) bool { return strings.HasPrefix(p, g) })
}

// FromTower plans a sync from an approved Control Tower bundle. The bundle
// adds and updates files. It does not remove files it leaves out.
func FromTower(ctx context.Context, api tower.API, dir string) (*Result, error) {
	m, err := manifest.Load(dir)
	if err != nil {
		return nil, err
	}
	bundle, err := api.Bundle(ctx, m.Policy.Profile)
	if errors.Is(err, tower.ErrUnsupported) {
		return nil, fmt.Errorf("%w. docs/CONTROL_TOWER.md describes the bundle route it needs. Run sync without --from-tower to use the templates", err)
	}
	if err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp("", "asdlc-bundle-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	if err := plugin.ExtractTarGz(bytes.NewReader(bundle.Archive), tmp); err != nil {
		return nil, fmt.Errorf("governance bundle: %w", err)
	}
	w := wanted{files: map[string]layer.File{}, version: bundle.Version, layers: m.Template.Layers}
	for _, f := range m.ManagedFiles { // keep what the bundle does not mention
		data, err := os.ReadFile(filepath.Join(dir, f.Path))
		if err != nil {
			return nil, fmt.Errorf("%w. Run asdlc-init sync without --from-tower first", err)
		}
		if manifest.Sum(data) == f.SHA256 {
			w.files[f.Path] = layer.File{Path: f.Path, Content: data, Mode: fileMode(dir, f.Path)}
		}
	}
	err = filepath.WalkDir(tmp, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(tmp, p) // p is always below tmp
		rel = filepath.ToSlash(rel)
		if !canGovern(rel) {
			return fmt.Errorf("the governance bundle contains %s, which is not a governance file", rel)
		}
		data, err := os.ReadFile(p) //nolint:gosec // a private temporary directory without links
		w.files[rel] = layer.File{Path: rel, Content: data, Mode: fileMode(dir, rel)}
		return err
	})
	if err != nil {
		return nil, err
	}
	for _, f := range m.ManagedFiles {
		if _, ok := w.files[f.Path]; !ok { // edited locally and not in the bundle
			return nil, fmt.Errorf("%s was edited locally. Run asdlc-init sync without --from-tower first", f.Path)
		}
	}
	return diff(dir, m, w)
}

func fileMode(dir, p string) os.FileMode {
	if info, err := os.Stat(filepath.Join(dir, p)); err == nil {
		return info.Mode().Perm()
	}
	return 0o644
}

func diff(dir string, m *manifest.Manifest, w wanted) (*Result, error) {
	recorded := map[string]string{}
	names := map[string]bool{}
	for _, f := range m.ManagedFiles {
		recorded[f.Path] = f.SHA256
		names[f.Path] = true
	}
	for p := range w.files {
		names[p] = true
	}
	sorted := make([]string, 0, len(names))
	for n := range names {
		sorted = append(sorted, n)
	}
	slices.Sort(sorted)

	next := *m
	r := &Result{dir: dir, next: &next, managed: map[string][]byte{}}
	for _, p := range sorted {
		have, err := os.ReadFile(filepath.Join(dir, p))
		missing := errors.Is(err, fs.ErrNotExist)
		if err != nil && !missing {
			return nil, err
		}
		f, want := w.files[p]
		if want {
			r.managed[p] = f.Content
		}
		if (want && !missing && bytes.Equal(have, f.Content)) || (!want && missing) {
			continue
		}
		c := Change{Path: p, Kind: Updated, content: f.Content, mode: f.Mode, Diff: unified(p, have, f.Content)}
		old, managed := recorded[p]
		switch {
		case missing:
			c.Kind = Added
		case !managed || manifest.Sum(have) != old:
			c.Kind = Conflict
		case !want:
			c.Kind = Removed
		}
		r.Changes = append(r.Changes, c)
	}
	next.Policy.Version = w.version
	next.Template.Layers = w.layers
	next.SetManaged(r.managed)
	r.outdated = next.Policy != m.Policy || !slices.Equal(next.Template.Layers, m.Template.Layers)
	return r, nil
}

func unified(name string, a, b []byte) string {
	// Writing to a string cannot fail.
	out, _ := difflib.GetUnifiedDiffString(difflib.UnifiedDiff{
		A: difflib.SplitLines(string(a)), B: difflib.SplitLines(string(b)),
		FromFile: "a/" + name, ToFile: "b/" + name, Context: 3,
	})
	return out
}

// Apply writes the changes and the new manifest. Local edits stop it unless
// force is set.
func (r *Result) Apply(force bool) error {
	if c := r.Conflicts(); len(c) > 0 && !force {
		return fmt.Errorf("these files were edited locally: %s. Review the diff, then use --force to replace them", strings.Join(c, ", "))
	}
	for _, c := range r.Changes {
		if _, keep := r.managed[c.Path]; !keep {
			if err := os.Remove(filepath.Join(r.dir, c.Path)); err != nil {
				return err
			}
			continue
		}
		if err := scaffold.WriteFile(r.dir, c.Path, c.content, c.mode); err != nil {
			return err
		}
	}
	return scaffold.WriteFile(r.dir, manifest.File, r.next.Bytes(), 0o644)
}
