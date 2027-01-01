// Package tui is the interactive wizard behind `asdlc-init new`. It collects
// a scaffold spec, shows the result before anything is written, and leaves all
// real work to a Backend.
package tui

import (
	"context"

	"github.com/m-ujaffer/asdlc-tui/internal/layer"
	"github.com/m-ujaffer/asdlc-tui/internal/model"
	"github.com/m-ujaffer/asdlc-tui/internal/plugin"
	"github.com/m-ujaffer/asdlc-tui/internal/scaffold"
	"github.com/m-ujaffer/asdlc-tui/internal/spec"
	"github.com/m-ujaffer/asdlc-tui/internal/tower"
)

// Backend does the work the wizard asks for.
type Backend interface {
	Catalog() *layer.Catalog
	Import(ctx context.Context, ref string) (*model.Imported, error)
	Plan(ctx context.Context, s spec.Spec, b *model.Binding) (*scaffold.Plan, error)
	CheckTarget(dir string) error
	Create(ctx context.Context, p *scaffold.Plan, o CreateOptions) ([]plugin.Diagnostic, error)
	Probe(ctx context.Context, url string) (tower.Status, error)
}

// CreateOptions are the choices on the output step.
type CreateOptions struct {
	Dir      string
	Git      bool
	Register bool
}

// Options are the starting values.
type Options struct {
	Spec      spec.Spec
	ModelRef  string
	Models    []string // models found on disk, offered as choices
	Component string
	Dir       string
	Git       bool
}

// Outcome tells the caller how the wizard ended.
type Outcome struct {
	Created     bool
	Dir         string
	Plan        *scaffold.Plan
	Diagnostics []plugin.Diagnostic
}
