package plugin

import (
	"context"

	"github.com/m-ujaffer/asdlc-tui/internal/layer"
	"github.com/m-ujaffer/asdlc-tui/internal/model"
)

// Host holds every registered extension. The kernel only sees this type.
type Host struct {
	Catalog         *layer.Catalog
	Importers       []model.Importer
	PreScaffolders  []PreScaffolder
	Renderers       []Renderer
	PostScaffolders []PostScaffolder
	Auditors        []Auditor
	Plugins         []Entry

	closers []*wasmPlugin
}

// NewHost starts with the built-in layers and importers.
func NewHost(catalog *layer.Catalog) *Host {
	return &Host{Catalog: catalog, Importers: model.Builtin()}
}

// LoadStore registers every installed plugin. A plugin that fails its digest
// check stops the load, so a tampered bundle never runs.
func (h *Host) LoadStore(ctx context.Context, s *Store) error {
	entries, err := s.List()
	if err != nil {
		return err
	}
	for _, e := range entries {
		b, err := s.open(e)
		if err != nil {
			return err
		}
		if err := h.Catalog.Add(b.Layers); err != nil {
			return err
		}
		p, err := compile(ctx, b)
		if err != nil {
			return err
		}
		h.closers = append(h.closers, p)
		h.register(p)
		h.Plugins = append(h.Plugins, e)
	}
	return nil
}

func (h *Host) register(p *wasmPlugin) {
	if p.handles(HookImportModel) {
		// Plugin importers go first, so they can take over a format.
		h.Importers = append([]model.Importer{p}, h.Importers...)
	}
	if p.handles(HookPreScaffold) {
		h.PreScaffolders = append(h.PreScaffolders, p)
	}
	if p.handles(HookRender) {
		h.Renderers = append(h.Renderers, p)
	}
	if p.handles(HookPostScaffold) {
		h.PostScaffolders = append(h.PostScaffolders, p)
	}
	if p.handles(HookAudit) {
		h.Auditors = append(h.Auditors, p)
	}
}

// Close releases WASM runtimes.
func (h *Host) Close(ctx context.Context) {
	for _, p := range h.closers {
		p.Close(ctx)
	}
}
