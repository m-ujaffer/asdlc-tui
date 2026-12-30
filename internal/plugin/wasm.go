package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
	"github.com/tetratelabs/wazero/sys"

	"github.com/m-ujaffer/asdlc-tui/internal/model"
)

const (
	wasmMemoryPages = 4096 // 256 MiB
	maxPluginOutput = 64 << 20
)

// callTimeout bounds one hook call. Tests shorten it.
var callTimeout = 30 * time.Second

// Envelope is what a module reads from stdin.
type Envelope struct {
	ContractVersion int  `json:"contract_version"`
	Hook            Hook `json:"hook"`
	Payload         any  `json:"payload"`
}

// wasmPlugin adapts a WASI module to the extension points.
type wasmPlugin struct {
	name     string
	hooks    []Hook
	exts     []string
	runtime  wazero.Runtime
	compiled wazero.CompiledModule
}

// compile prepares a bundle's module. A declarative bundle gives an adapter
// without hooks.
func compile(ctx context.Context, b *Bundle) (*wasmPlugin, error) {
	p := &wasmPlugin{name: b.Manifest.Name}
	if b.Manifest.WASM == nil {
		return p, nil
	}
	p.hooks, p.exts = b.Manifest.WASM.Hooks, b.Manifest.WASM.ModelExtensions
	code, err := os.ReadFile(filepath.Join(b.Dir, b.Manifest.WASM.Module))
	if err != nil {
		return nil, fmt.Errorf("plugin %s: %w", p.name, err)
	}
	p.runtime = wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().
		WithMemoryLimitPages(wasmMemoryPages).WithCloseOnContextDone(true))
	wasi_snapshot_preview1.MustInstantiate(ctx, p.runtime)
	if p.compiled, err = p.runtime.CompileModule(ctx, code); err != nil {
		p.Close(ctx)
		return nil, fmt.Errorf("plugin %s: compile module: %w", p.name, err)
	}
	return p, nil
}

func (p *wasmPlugin) Close(ctx context.Context) {
	if p.runtime != nil {
		_ = p.runtime.Close(ctx)
	}
}

func (p *wasmPlugin) handles(h Hook) bool { return slices.Contains(p.hooks, h) }

// limited fails a write past the cap, so a plugin cannot exhaust host memory.
type limited struct{ bytes.Buffer }

func (l *limited) Write(b []byte) (int, error) {
	if l.Len()+len(b) > maxPluginOutput {
		return 0, fmt.Errorf("plugin output is larger than %d bytes", maxPluginOutput)
	}
	return l.Buffer.Write(b)
}

func (p *wasmPlugin) call(ctx context.Context, hook Hook, req, resp any) error {
	// Requests are plain structs, so encoding cannot fail.
	in, _ := json.Marshal(Envelope{ContractVersion, hook, req})
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var out, stderr limited
	// No file system, environment or network is configured, so none is reachable.
	cfg := wazero.NewModuleConfig().WithName("").WithArgs(p.name, string(hook)).
		WithStdin(bytes.NewReader(in)).WithStdout(&out).WithStderr(&stderr)
	mod, err := p.runtime.InstantiateModule(ctx, p.compiled, cfg)
	if mod != nil {
		_ = mod.Close(ctx)
	}
	if err != nil {
		if exit, ok := err.(*sys.ExitError); !ok || exit.ExitCode() != 0 { //nolint:errorlint // wazero returns it unwrapped
			return fmt.Errorf("plugin %s: %s failed: %w: %s", p.name, hook, err, strings.TrimSpace(stderr.String()))
		}
	}
	if err := json.Unmarshal(out.Bytes(), resp); err != nil {
		return fmt.Errorf("plugin %s: %s returned invalid JSON: %w", p.name, hook, err)
	}
	return nil
}

// Format implements model.Importer.
func (p *wasmPlugin) Format() string { return "plugin:" + p.name }

// Detect implements model.Importer.
func (p *wasmPlugin) Detect(name string, _ []byte) bool {
	return slices.ContainsFunc(p.exts, func(e string) bool { return strings.HasSuffix(strings.ToLower(name), e) })
}

// Import implements model.Importer.
func (p *wasmPlugin) Import(ctx context.Context, name string, data []byte) (model.SystemModel, error) {
	var resp ImportResponse
	err := p.call(ctx, HookImportModel, ImportRequest{Name: filepath.Base(name), Content: string(data)}, &resp)
	return resp.Model, err
}

func (p *wasmPlugin) diagnostics(ctx context.Context, h Hook, req ScaffoldRequest) ([]Diagnostic, error) {
	var resp DiagnosticsResponse
	err := p.call(ctx, h, req, &resp)
	for i := range resp.Diagnostics {
		resp.Diagnostics[i].Plugin = p.name
	}
	return resp.Diagnostics, err
}

// PreScaffold implements PreScaffolder.
func (p *wasmPlugin) PreScaffold(ctx context.Context, req ScaffoldRequest) ([]Diagnostic, error) {
	return p.diagnostics(ctx, HookPreScaffold, req)
}

// PostScaffold implements PostScaffolder.
func (p *wasmPlugin) PostScaffold(ctx context.Context, req ScaffoldRequest) ([]Diagnostic, error) {
	return p.diagnostics(ctx, HookPostScaffold, req)
}

// Render implements Renderer.
func (p *wasmPlugin) Render(ctx context.Context, req ScaffoldRequest) ([]TextFile, error) {
	var resp RenderResponse
	err := p.call(ctx, HookRender, req, &resp)
	return resp.Files, err
}

// Audit implements Auditor. Rule names carry the plugin name.
func (p *wasmPlugin) Audit(ctx context.Context, req AuditRequest) ([]Finding, error) {
	var resp AuditResponse
	if err := p.call(ctx, HookAudit, req, &resp); err != nil {
		return nil, err
	}
	for i, f := range resp.Findings {
		if !slices.Contains([]string{Pass, Warn, Fail}, f.Status) {
			return nil, fmt.Errorf("plugin %s: finding %q has unknown status %q", p.name, f.Rule, f.Status)
		}
		resp.Findings[i].Rule = p.name + "/" + f.Rule
	}
	return resp.Findings, nil
}
