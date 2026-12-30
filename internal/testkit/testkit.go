// Package testkit builds the hosts, specs, repositories and plugins that
// several test packages need. Only tests import it.
package testkit

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/m-ujaffer/asdlc-tui/internal/layer"
	"github.com/m-ujaffer/asdlc-tui/internal/plugin"
	"github.com/m-ujaffer/asdlc-tui/internal/scaffold"
	"github.com/m-ujaffer/asdlc-tui/internal/spec"
	"github.com/m-ujaffer/asdlc-tui/templates"
)

// Must fails the test on an error and passes the value through.
func Must[T any](t testing.TB, v T, err error) T {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// Root is the root of this source tree.
func Root() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..")
}

// Engine has the built-in layers and no plugins.
func Engine(t testing.TB) *scaffold.Engine {
	t.Helper()
	layers, err := layer.LoadFS(templates.FS, "builtin")
	catalog, err2 := layer.NewCatalog(Must(t, layers, err))
	return &scaffold.Engine{Host: plugin.NewHost(Must(t, catalog, err2)), ToolVersion: "1.0.0", Source: "builtin"}
}

// Spec is a complete, valid spec.
func Spec() spec.Spec {
	s := spec.Default()
	s.Repo.Name, s.Repo.Description, s.Repo.Domain, s.Repo.OwnerSquad = "demo-agent", "Answers questions", "support", "platform"
	s.Repo.Architect, s.Repo.ProjectKey, s.Repo.CodeOwners = "@acme-architect", "DEMO", []string{"@acme/platform"}
	return s
}

// Repo writes a repository for a spec and returns its directory.
func Repo(t testing.TB, e *scaffold.Engine, s spec.Spec) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), s.Repo.Name)
	p, err := e.Plan(t.Context(), s, nil)
	if err := Must(t, p, err).Write(dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

// Write creates a file and its directories.
func Write(t testing.TB, content string, parts ...string) string {
	t.Helper()
	path := filepath.Join(parts...)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// Read returns a file's text.
func Read(t testing.TB, parts ...string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(parts...))
	return string(Must(t, data, err))
}

// TarGz packs files, given as name and content.
func TarGz(t testing.TB, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	w := tar.NewWriter(gz)
	for name, content := range files {
		if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(content)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

var modules sync.Map // package directory to compiled bytes

// Module compiles a Go package of this source tree to WASM.
func Module(t testing.TB, pkg string) []byte {
	t.Helper()
	if code, ok := modules.Load(pkg); ok {
		return code.([]byte)
	}
	out := filepath.Join(t.TempDir(), "plugin.wasm")
	cmd := exec.Command("go", "build", "-o", out, "./"+pkg)
	cmd.Dir = Root()
	cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm")
	if text, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build %s: %v\n%s", pkg, err, text)
	}
	code := []byte(Read(t, out))
	modules.Store(pkg, code)
	return code
}

// PluginManifest is the manifest of the test plugin, with every hook.
const PluginManifest = `api_version: asdlc.dev/v1
kind: Plugin
name: test-plugin
version: 1.0.0
description: Exercises every hook
contract_version: 1
type: executable
wasm:
  module: plugin.wasm
  hooks: [ImportModel, PreScaffold, Render, PostScaffold, Audit]
  model_extensions: [.thing]
`

// Plugin writes the test plugin's bundle and returns its directory.
func Plugin(t testing.TB) string {
	t.Helper()
	dir := t.TempDir()
	Write(t, PluginManifest, dir, plugin.ManifestFile)
	Write(t, string(Module(t, "internal/testkit/testdata/plugin")), dir, "plugin.wasm")
	return dir
}
