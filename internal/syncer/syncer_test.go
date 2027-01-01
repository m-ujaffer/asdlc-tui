package syncer_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/m-ujaffer/asdlc-tui/internal/layer"
	"github.com/m-ujaffer/asdlc-tui/internal/manifest"
	"github.com/m-ujaffer/asdlc-tui/internal/model"
	"github.com/m-ujaffer/asdlc-tui/internal/scaffold"
	"github.com/m-ujaffer/asdlc-tui/internal/syncer"
	"github.com/m-ujaffer/asdlc-tui/internal/testkit"
	"github.com/m-ujaffer/asdlc-tui/internal/tower"
)

func wantError(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want an error with %q, got %v", want, err)
	}
}

func kinds(r *syncer.Result) string {
	var out []string
	for _, c := range r.Changes {
		out = append(out, c.Kind+" "+c.Path)
	}
	return strings.Join(out, ", ")
}

func overlay(t *testing.T, e *scaffold.Engine, version, content string) {
	t.Helper()
	dir := t.TempDir()
	testkit.Write(t, "api_version: asdlc.dev/v1\nkind: Layer\nid: overlay/acme\nversion: "+version+
		"\ntitle: T\naxis: overlay\nwhen: {tier: [enterprise-prod]}\nmanaged: [docs/ACME*.md]\n", dir, "layer.yaml")
	if content != "" {
		testkit.Write(t, content, dir, "files", "docs", "ACME.md")
	}
	layers, err := layer.LoadFS(os.DirFS(dir), "test")
	e.Host.Catalog.Override(testkit.Must(t, layers, err))
}

func TestFreshRepositoryIsClean(t *testing.T) {
	e := testkit.Engine(t)
	dir := testkit.Repo(t, e, testkit.Spec())
	r, err := syncer.FromTemplates(e, dir)
	if testkit.Must(t, r, err); !r.Clean() || len(r.Changes) != 0 {
		t.Errorf("a new repository has changes: %s", kinds(r))
	}
}

// A repository made from a model must also be clean right away, because the
// sync rebuilds the model binding from the files in the repository.
func TestModelBoundRepositoryIsClean(t *testing.T) {
	e := testkit.Engine(t)
	m, err := e.Import(t.Context(), filepath.Join(testkit.Root(), "examples/models/payments-system.yaml"))
	testkit.Must(t, m, err)
	for _, component := range []string{"FraudAgent", "AnalystConsole", "LedgerService"} {
		b, err := model.Bind(m.Model, m.Format, m.Raw, component)
		testkit.Must(t, b, err)
		s := testkit.Spec()
		if component == "AnalystConsole" {
			s.Language = "typescript"
		}
		p, err := e.Plan(t.Context(), s, b)
		dir := filepath.Join(t.TempDir(), "x")
		if err := testkit.Must(t, p, err).Write(dir); err != nil {
			t.Fatal(err)
		}
		r, err := syncer.FromTemplates(e, dir)
		if testkit.Must(t, r, err); !r.Clean() {
			t.Errorf("%s has changes: %s", component, kinds(r))
		}
	}
}

func TestTemplateUpdate(t *testing.T) {
	e := testkit.Engine(t)
	overlay(t, e, "1.0.0", "old\n")
	dir := testkit.Repo(t, e, testkit.Spec())
	overlay(t, e, "1.1.0", "new\n")
	testkit.Write(t, "my app\n", dir, "README.md")

	r, err := syncer.FromTemplates(e, dir)
	testkit.Must(t, r, err)
	if kinds(r) != "updated docs/ACME.md" || !strings.Contains(r.Changes[0].Diff, "-old\n+new") {
		t.Fatalf("got %s\n%s", kinds(r), r.Changes[0].Diff)
	}
	if err := r.Apply(false); err != nil {
		t.Fatal(err)
	}
	if testkit.Read(t, dir, "docs/ACME.md") != "new\n" || testkit.Read(t, dir, "README.md") != "my app\n" {
		t.Error("the sync wrote the wrong files")
	}
	if r, err = syncer.FromTemplates(e, dir); err != nil || !r.Clean() {
		t.Errorf("a second sync still has changes: %v", err)
	}

	// The template drops the file.
	overlay(t, e, "1.2.0", "")
	r, err = syncer.FromTemplates(e, dir)
	if testkit.Must(t, r, err); kinds(r) != "removed docs/ACME.md" {
		t.Fatalf("got %s", kinds(r))
	}
	if err := r.Apply(false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "docs/ACME.md")); !os.IsNotExist(err) {
		t.Error("the dropped file stays")
	}
	wantError(t, r.Apply(false), "no such file") // it is already gone

	// A new layer version without file changes still updates the manifest.
	overlay(t, e, "1.3.0", "")
	r, err = syncer.FromTemplates(e, dir)
	if testkit.Must(t, r, err); r.Clean() || len(r.Changes) != 0 {
		t.Error("the new layer version was not noticed")
	}
	if err := r.Apply(false); err != nil {
		t.Fatal(err)
	}
}

func TestLocalEdits(t *testing.T) {
	e := testkit.Engine(t)
	dir := testkit.Repo(t, e, testkit.Spec())
	original := testkit.Read(t, dir, "SECURITY.md")
	testkit.Write(t, "edited\n", dir, "SECURITY.md")
	if err := os.Remove(filepath.Join(dir, "scripts/hooks/commit_msg.sh")); err != nil {
		t.Fatal(err)
	}
	r, err := syncer.FromTemplates(e, dir)
	if testkit.Must(t, r, err); kinds(r) != "conflict SECURITY.md, added scripts/hooks/commit_msg.sh" {
		t.Fatalf("got %s", kinds(r))
	}
	wantError(t, r.Apply(false), "edited locally: SECURITY.md")
	if testkit.Read(t, dir, "SECURITY.md") != "edited\n" {
		t.Error("a refused sync changed a file")
	}
	if err := r.Apply(true); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "scripts/hooks/commit_msg.sh"))
	if testkit.Read(t, dir, "SECURITY.md") != original || testkit.Must(t, info, err).Mode().Perm() != 0o755 {
		t.Error("the files were not restored")
	}
}

func TestFromTemplatesErrors(t *testing.T) {
	e := testkit.Engine(t)
	_, err := syncer.FromTemplates(e, t.TempDir())
	wantError(t, err, "is not an asdlc repository")

	with := testkit.Engine(t)
	overlay(t, with, "1.0.0", "x")
	_, err = syncer.FromTemplates(e, testkit.Repo(t, with, testkit.Spec()))
	wantError(t, err, "layer overlay/acme made this repository")

	dir := testkit.Repo(t, e, testkit.Spec())
	text := testkit.Read(t, dir, manifest.File)
	testkit.Write(t, strings.Replace(text, "language: python", "language: cobol", 1), dir, manifest.File)
	_, err = syncer.FromTemplates(e, dir)
	wantError(t, err, "no longer fits the templates")
	testkit.Write(t, text, dir, manifest.File)

	testkit.Write(t, "[", dir, "model/component-slice.yaml")
	_, err = syncer.FromTemplates(e, dir)
	wantError(t, err, "model/component-slice.yaml")
	if err := os.Remove(filepath.Join(dir, "model/component-slice.yaml")); err != nil {
		t.Fatal(err)
	}
	_, err = syncer.FromTemplates(e, dir)
	wantError(t, err, "no such file")

	dir = testkit.Repo(t, e, testkit.Spec())
	if err := errors.Join(os.Remove(filepath.Join(dir, "SECURITY.md")), os.Mkdir(filepath.Join(dir, "SECURITY.md"), 0o755)); err != nil {
		t.Fatal(err)
	}
	_, err = syncer.FromTemplates(e, dir)
	wantError(t, err, "is a directory")
}

type api struct {
	tower.API
	bundle tower.Bundle
	err    error
}

func (a api) Bundle(context.Context, string) (tower.Bundle, error) { return a.bundle, a.err }

func bundle(t *testing.T, files map[string]string) api {
	t.Helper()
	return api{bundle: tower.Bundle{Version: "9.0.0", Archive: testkit.TarGz(t, files)}}
}

func TestFromTower(t *testing.T) {
	e := testkit.Engine(t)
	dir := testkit.Repo(t, e, testkit.Spec())
	a := bundle(t, map[string]string{"SECURITY.md": "from the tower\n", ".claude/rules/new.md": "rule\n"})
	r, err := syncer.FromTower(t.Context(), a, dir)
	if testkit.Must(t, r, err); kinds(r) != "added .claude/rules/new.md, updated SECURITY.md" {
		t.Fatalf("got %s", kinds(r))
	}
	if err := r.Apply(false); err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Load(dir)
	if testkit.Must(t, m, err); m.Policy.Version != "9.0.0" || testkit.Read(t, dir, "SECURITY.md") != "from the tower\n" {
		t.Errorf("unexpected policy: %+v", m.Policy)
	}
	if r, err = syncer.FromTower(t.Context(), a, dir); err != nil || !r.Clean() {
		t.Errorf("a second sync still has changes: %v", err)
	}
}

func TestFromTowerErrors(t *testing.T) {
	e := testkit.Engine(t)
	dir := testkit.Repo(t, e, testkit.Spec())
	good := map[string]string{"SECURITY.md": "x"}
	for want, a := range map[string]api{
		"Update the Control Tower": {err: tower.ErrUnsupported},
		"offline":                  {err: errors.New("offline")},
		"governance bundle: gzip":  {bundle: tower.Bundle{Archive: []byte("plain text, not gzip")}},
		"not a governance file":    bundle(t, map[string]string{"src/core/app.py": "x"}),
	} {
		_, err := syncer.FromTower(t.Context(), a, dir)
		wantError(t, err, want)
	}
	_, err := syncer.FromTower(t.Context(), api{}, t.TempDir())
	wantError(t, err, "is not an asdlc repository")
	testkit.Write(t, "edited", dir, "lefthook.yml")
	_, err = syncer.FromTower(t.Context(), bundle(t, good), dir)
	wantError(t, err, "lefthook.yml was edited locally")
	if err := os.Remove(filepath.Join(dir, "lefthook.yml")); err != nil {
		t.Fatal(err)
	}
	_, err = syncer.FromTower(t.Context(), bundle(t, good), dir)
	wantError(t, err, "without --from-tower first")
}
