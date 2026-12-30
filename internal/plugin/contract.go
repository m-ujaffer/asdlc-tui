// Package plugin holds the plugin contract, the installed plugin store, the
// bundle sources and the WASM runtime.
package plugin

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/m-ujaffer/asdlc-tui/internal/layer"
	"github.com/m-ujaffer/asdlc-tui/internal/model"
	"github.com/m-ujaffer/asdlc-tui/internal/spec"
	"github.com/m-ujaffer/asdlc-tui/internal/yamlx"
)

// ContractVersion is the hook protocol version this binary speaks.
const ContractVersion = 1

// Hook names a lifecycle step.
type Hook string

// Lifecycle hooks.
const (
	HookImportModel  Hook = "ImportModel"
	HookPreScaffold  Hook = "PreScaffold"
	HookRender       Hook = "Render"
	HookPostScaffold Hook = "PostScaffold"
	HookAudit        Hook = "Audit"
)

var allHooks = []Hook{HookImportModel, HookPreScaffold, HookRender, HookPostScaffold, HookAudit}

// Diagnostic levels.
const (
	LevelInfo  = "info"
	LevelWarn  = "warn"
	LevelError = "error"
)

// Diagnostic is a message from a plugin.
type Diagnostic struct {
	Level   string `json:"level"`
	Message string `json:"message"`
	Plugin  string `json:"plugin,omitempty"`
}

// Finding statuses.
const (
	Pass = "pass"
	Warn = "warn"
	Fail = "fail"
)

// Finding is one audit result.
type Finding struct {
	Rule    string `json:"rule"`
	Status  string `json:"status"`
	Message string `json:"message"`
	Path    string `json:"path,omitempty"`
}

// TextFile is a file crossing the plugin boundary.
type TextFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// ImportRequest carries raw model bytes.
type ImportRequest struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

// ImportResponse carries the canonical model.
type ImportResponse struct {
	Model model.SystemModel `json:"model"`
}

// ScaffoldRequest is sent to PreScaffold, Render and PostScaffold.
type ScaffoldRequest struct {
	Spec  spec.Spec `json:"spec"`
	Paths []string  `json:"paths,omitempty"`
}

// DiagnosticsResponse answers PreScaffold and PostScaffold.
type DiagnosticsResponse struct {
	Diagnostics []Diagnostic `json:"diagnostics"`
}

// RenderResponse adds files.
type RenderResponse struct {
	Files []TextFile `json:"files"`
}

// AuditRequest carries the governance snapshot. Application code is not sent.
type AuditRequest struct {
	Spec  spec.Spec  `json:"spec"`
	Files []TextFile `json:"files"`
}

// AuditResponse carries findings.
type AuditResponse struct {
	Findings []Finding `json:"findings"`
}

// The extension points. Built-ins and WASM plugins implement the same
// interfaces. Import uses model.Importer.
type (
	// PreScaffolder runs before layers resolve.
	PreScaffolder interface {
		PreScaffold(context.Context, ScaffoldRequest) ([]Diagnostic, error)
	}
	// Renderer adds files after layers render.
	Renderer interface {
		Render(context.Context, ScaffoldRequest) ([]TextFile, error)
	}
	// PostScaffolder runs after files are written.
	PostScaffolder interface {
		PostScaffold(context.Context, ScaffoldRequest) ([]Diagnostic, error)
	}
	// Auditor checks a repository.
	Auditor interface {
		Audit(context.Context, AuditRequest) ([]Finding, error)
	}
)

// Plugin types.
const (
	Declarative = "declarative"
	Executable  = "executable"
)

// ManifestFile is the file name every bundle carries.
const ManifestFile = "plugin-manifest.yaml"

// Manifest is plugin-manifest.yaml.
type Manifest struct {
	yamlx.Header    `yaml:",inline"`
	Name            string `yaml:"name"`
	Version         string `yaml:"version"`
	Description     string `yaml:"description"`
	ContractVersion int    `yaml:"contract_version"`
	Type            string `yaml:"type"`
	Layers          string `yaml:"layers"`
	WASM            *WASM  `yaml:"wasm"`
}

// WASM describes an executable plugin's module.
type WASM struct {
	Module          string   `yaml:"module"`
	Hooks           []Hook   `yaml:"hooks"`
	ModelExtensions []string `yaml:"model_extensions"`
}

var extRe = regexp.MustCompile(`^\.[a-z0-9.]+$`)

func (m Manifest) validate() error {
	if err := m.Check("Plugin"); err != nil {
		return err
	}
	if err := spec.ValidateName(m.Name); err != nil {
		return fmt.Errorf("name: %w", err)
	}
	if !layer.ValidVersion(m.Version) {
		return fmt.Errorf("version %q is not a semantic version", m.Version)
	}
	if m.ContractVersion != ContractVersion {
		return fmt.Errorf("the plugin uses contract version %d, and this tool speaks %d", m.ContractVersion, ContractVersion)
	}
	if m.Layers != "" && !filepath.IsLocal(m.Layers) {
		return fmt.Errorf("layers must be a directory inside the plugin")
	}
	switch m.Type {
	case Declarative:
		if m.WASM != nil {
			return fmt.Errorf("a declarative plugin cannot have a wasm section")
		}
		if m.Layers == "" {
			return fmt.Errorf("a declarative plugin needs a layers directory")
		}
	case Executable:
		if m.WASM == nil || !filepath.IsLocal(m.WASM.Module) || len(m.WASM.Hooks) == 0 {
			return fmt.Errorf("an executable plugin needs wasm.module and wasm.hooks")
		}
		for _, h := range m.WASM.Hooks {
			if !slices.Contains(allHooks, h) {
				return fmt.Errorf("unknown hook %q", h)
			}
		}
		if slices.Contains(m.WASM.Hooks, HookImportModel) != (len(m.WASM.ModelExtensions) > 0) {
			return fmt.Errorf("the ImportModel hook and wasm.model_extensions go together")
		}
		for _, e := range m.WASM.ModelExtensions {
			if !extRe.MatchString(e) {
				return fmt.Errorf("model extension %q must look like .reqif", e)
			}
		}
	default:
		return fmt.Errorf("type must be %s or %s", Declarative, Executable)
	}
	return nil
}

// Bundle is a parsed plugin directory.
type Bundle struct {
	Manifest Manifest
	Layers   []*layer.Layer
	Digest   string
	Dir      string
}

// OpenBundle parses and checks a plugin directory without running it.
func OpenBundle(dir string) (*Bundle, error) {
	data, err := os.ReadFile(filepath.Join(dir, ManifestFile))
	if err != nil {
		return nil, fmt.Errorf("not a plugin bundle: %w", err)
	}
	b := &Bundle{Dir: dir}
	if err := yamlx.DecodeStrict(data, &b.Manifest); err != nil {
		return nil, fmt.Errorf("%s: %w", ManifestFile, err)
	}
	if err := b.Manifest.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", ManifestFile, err)
	}
	if b.Manifest.Layers != "" {
		b.Layers, err = layer.LoadFS(os.DirFS(filepath.Join(dir, b.Manifest.Layers)), "plugin "+b.Manifest.Name)
		if err != nil {
			return nil, err
		}
		if len(b.Layers) == 0 {
			return nil, fmt.Errorf("the layers directory %s has no layer.yaml", b.Manifest.Layers)
		}
	}
	b.Digest, err = Digest(dir)
	return b, err
}
