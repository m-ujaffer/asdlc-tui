package plugin_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"log"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/registry"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/tarball"

	"github.com/m-ujaffer/asdlc-tui/internal/plugin"
	"github.com/m-ujaffer/asdlc-tui/internal/testkit"
)

const layerYAML = `api_version: asdlc.dev/v1
kind: Layer
id: overlay/acme
version: 1.0.0
title: Acme
axis: overlay
when: {tier: [enterprise-prod]}
`

const declarative = `api_version: asdlc.dev/v1
kind: Plugin
name: acme
version: 1.0.0
contract_version: 1
type: declarative
layers: layers
`

var acme = map[string]string{
	"plugin-manifest.yaml":       declarative,
	"layers/acme/layer.yaml":     layerYAML,
	"layers/acme/files/ACME.md":  "acme\n",
	"layers/acme/files/more.txt": "more\n",
}

func bundle(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for n, c := range files {
		testkit.Write(t, c, dir, n)
	}
	return dir
}

func with(name, content string) map[string]string {
	out := map[string]string{}
	for k, v := range acme {
		out[k] = v
	}
	out[name] = content
	return out
}

func store(t *testing.T) *plugin.Store {
	t.Helper()
	t.Setenv("ASDLC_HOME", t.TempDir())
	s, err := plugin.DefaultStore()
	return testkit.Must(t, s, err)
}

func wantError(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want an error with %q, got %v", want, err)
	}
}

func TestManifestValidation(t *testing.T) {
	exe := func(wasm string) string {
		return strings.Replace(strings.Replace(declarative, "declarative", "executable", 1), "layers: layers\n", wasm, 1)
	}
	for want, text := range map[string]string{
		"kind is":            strings.Replace(declarative, "Plugin", "Other", 1),
		"name:":              strings.Replace(declarative, "acme", "../acme", 1),
		"semantic version":   strings.Replace(declarative, "1.0.0", "one", 1),
		"contract version 2": strings.Replace(declarative, "contract_version: 1", "contract_version: 2", 1),
		"inside the plugin":  strings.Replace(declarative, "layers: layers", "layers: ../x", 1),
		"cannot have a wasm": declarative + "wasm: {module: a}\n",
		"needs a layers":     strings.Replace(declarative, "layers: layers\n", "", 1),
		"needs wasm.module":  exe(""),
		"unknown hook":       exe("wasm: {module: a, hooks: [Guess]}\n"),
		"go together":        exe("wasm: {module: a, hooks: [ImportModel]}\n"),
		"must look like":     exe("wasm: {module: a, hooks: [ImportModel], model_extensions: [reqif]}\n"),
		"type must be":       strings.Replace(declarative, "type: declarative", "type: magic", 1),
		"field colour":       declarative + "colour: blue\n",
		"has no layer.yaml":  strings.Replace(declarative, "layers: layers", "layers: other", 1),
	} {
		_, err := plugin.OpenBundle(bundle(t, with("plugin-manifest.yaml", text)))
		if want == "has no layer.yaml" {
			_, err = plugin.OpenBundle(bundle(t, map[string]string{"plugin-manifest.yaml": text, "other/x": ""}))
		}
		wantError(t, err, want)
	}
	_, err := plugin.OpenBundle(t.TempDir())
	wantError(t, err, "not a plugin bundle")
	_, err = plugin.OpenBundle(bundle(t, with("layers/acme/layer.yaml", "kind: x")))
	wantError(t, err, "api_version")
}

func TestInstallListVerifyRemove(t *testing.T) {
	s := store(t)
	e, err := s.Install(t.Context(), bundle(t, acme))
	if err != nil || e.Name != "acme" || !strings.HasPrefix(e.Digest, "sha256:") {
		t.Fatalf("got %+v, %v", e, err)
	}
	if _, err := s.Install(t.Context(), testkit.Plugin(t)); err != nil {
		t.Fatal(err)
	}
	// Installing again replaces the entry.
	if _, err := s.Install(t.Context(), bundle(t, with("plugin-manifest.yaml", strings.Replace(declarative, "1.0.0", "1.1.0", 1)))); err != nil {
		t.Fatal(err)
	}
	list, err := s.List()
	if err != nil || len(list) != 2 || list[0].Version != "1.1.0" || list[1].Name != "test-plugin" {
		t.Fatalf("got %+v, %v", list, err)
	}
	if ok, err := s.Verify(t.Context()); err != nil || len(ok) != 2 {
		t.Errorf("got %v, %v", ok, err)
	}
	if ok, err := s.Verify(t.Context(), "acme"); err != nil || len(ok) != 1 {
		t.Errorf("got %v, %v", ok, err)
	}
	_, err = s.Verify(t.Context(), "nobody")
	wantError(t, err, "not installed")

	h := testkit.Engine(t).Host
	if err := h.LoadStore(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	h.Close(t.Context())
	if len(h.Plugins) != 2 || len(h.Auditors) != 1 || len(h.Renderers) != 1 {
		t.Errorf("unexpected host: %+v", h.Plugins)
	}
	// The same layers cannot be registered twice.
	wantError(t, h.LoadStore(t.Context(), s), "already exists")

	// A changed file is found, and the plugin does not run.
	testkit.Write(t, "changed", s.Dir, "acme", "layers", "acme", "files", "ACME.md")
	ok, err := s.Verify(t.Context())
	wantError(t, err, "changed after it was installed")
	if len(ok) != 1 {
		t.Errorf("the other plugin is still fine: %v", ok)
	}
	wantError(t, testkit.Engine(t).Host.LoadStore(t.Context(), s), "changed after it was installed")

	if err := s.Remove("acme"); err != nil {
		t.Fatal(err)
	}
	wantError(t, s.Remove("acme"), "not installed")
	if _, err := os.Stat(filepath.Join(s.Dir, "acme")); !os.IsNotExist(err) {
		t.Errorf("the files are still there: %v", err)
	}
	testkit.Write(t, "x", s.Dir, "test-plugin", "plugin-manifest.yaml")
	_, err = s.Verify(t.Context())
	wantError(t, err, "plugin test-plugin")
}

func TestInstallRefusesBadBundles(t *testing.T) {
	s := store(t)
	exe := strings.Replace(testkit.PluginManifest, "plugin.wasm", "bad.wasm", 1)
	for want, files := range map[string]map[string]string{
		"has no plugin-manifest.yaml": {"x": ""},
		"type must be":                with("plugin-manifest.yaml", strings.Replace(declarative, "type: declarative", "type: x", 1)),
		"no such file":                {"plugin-manifest.yaml": exe},
		"compile module":              {"plugin-manifest.yaml": exe, "bad.wasm": "not wasm"},
	} {
		_, err := s.Install(t.Context(), bundle(t, files))
		wantError(t, err, want)
	}
	if list, _ := s.List(); len(list) != 0 {
		t.Errorf("a refused plugin was recorded: %v", list)
	}
}

func TestBrokenStore(t *testing.T) {
	s := store(t)
	for want, text := range map[string]string{
		"plugins.lock.yaml: yaml": "[",
		"kind is":                 "api_version: asdlc.dev/v1\nkind: X\n",
		"plugin name":             "api_version: asdlc.dev/v1\nkind: PluginLock\nplugins: [{name: ../../etc}]\n",
	} {
		testkit.Write(t, text, s.Dir, "plugins.lock.yaml")
		_, err := s.Install(t.Context(), bundle(t, acme))
		wantError(t, err, want)
		_, err = s.Verify(t.Context())
		wantError(t, err, want)
		wantError(t, s.Remove("acme"), want)
		wantError(t, testkit.Engine(t).Host.LoadStore(t.Context(), s), want)
	}
	blocked := &plugin.Store{Dir: testkit.Write(t, "", t.TempDir(), "file")}
	_, err := blocked.Install(t.Context(), bundle(t, acme))
	wantError(t, err, "not a directory")
	// The bundle directory cannot be created below a file.
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "plugins.lock.yaml.tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err = (&plugin.Store{Dir: dir}).Install(t.Context(), bundle(t, acme))
	wantError(t, err, "is a directory")
}

func TestDefaultStore(t *testing.T) {
	t.Setenv("ASDLC_HOME", "")
	if runtime.GOOS != "linux" {
		return // other systems have their own configuration directory
	}
	t.Setenv("XDG_CONFIG_HOME", "/cfg")
	if s, err := plugin.DefaultStore(); err != nil || s.Dir != "/cfg/asdlc-init/plugins" {
		t.Errorf("got %+v, %v", s, err)
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	_, err := plugin.DefaultStore()
	wantError(t, err, "Set ASDLC_HOME")
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestSources(t *testing.T) {
	s := store(t)
	install := func(ref string) {
		t.Helper()
		if e, err := s.Install(t.Context(), ref); err != nil || e.Source != ref {
			t.Errorf("%s: %+v, %v", ref, e, err)
		}
	}
	// An archive, with its content in one folder.
	wrapped := map[string]string{}
	for n, c := range acme {
		wrapped["acme-1.0.0/"+n] = c
	}
	install(testkit.Write(t, string(testkit.TarGz(t, wrapped)), t.TempDir(), "acme.tar.gz"))

	repo := bundle(t, acme)
	git(t, repo, "init", "-q")
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-qm", "x")
	git(t, repo, "tag", "v1")
	install("git+file://" + repo)
	install("git+file://" + repo + "#v1")
	_, err := s.Install(t.Context(), "git+file://"+repo+"#v9")
	wantError(t, err, "git v9")
	for _, ref := range []string{"git+--upload-pack=x", "git+file:///x#--force"} {
		_, err = s.Install(t.Context(), ref)
		wantError(t, err, "invalid Git reference")
	}

	srv := httptest.NewServer(registry.New(registry.Logger(log.New(io.Discard, "", 0))))
	defer srv.Close()
	host := hostOf(t, srv.URL)
	ref, err := name.ParseReference(host + "/acme/standards:1.0.0")
	testkit.Must(t, ref, err)
	push(t, ref)
	install("oci://" + ref.String())
	_, err = s.Install(t.Context(), "oci://"+host+"/acme/none:1")
	wantError(t, err, "NAME_UNKNOWN")
	_, err = s.Install(t.Context(), "oci://BAD REF")
	wantError(t, err, "could not parse reference")
	_, err = s.Install(t.Context(), "https://example.com/plugin.zip")
	wantError(t, err, "is not a directory, archive")
}

func push(t *testing.T, ref name.Reference) {
	t.Helper()
	gz := testkit.TarGz(t, acme)
	l, err := tarball.LayerFromOpener(func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(gz)), nil })
	img, err2 := mutate.AppendLayers(empty.Image, testkit.Must(t, l, err))
	if err := remote.Write(ref, testkit.Must(t, img, err2)); err != nil {
		t.Fatal(err)
	}
}

func archive(t *testing.T, headers ...tar.Header) string {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	w := tar.NewWriter(gz)
	for _, h := range headers {
		if err := w.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
	}
	_, _ = w.Close(), gz.Close()
	return testkit.Write(t, b.String(), t.TempDir(), "x.tar.gz")
}

func TestUnsafeArchives(t *testing.T) {
	for want, ref := range map[string]string{
		"leaves the target": archive(t, tar.Header{Name: "../../x", Typeflag: tar.TypeReg}),
		"link or device":    archive(t, tar.Header{Name: "x", Linkname: "/etc/passwd", Typeflag: tar.TypeSymlink}),
		"read archive":      testkit.Write(t, string(testkit.TarGz(t, acme)[:200]), t.TempDir(), "x.tar.gz"),
		"gzip":              testkit.Write(t, "plain text, not compressed", t.TempDir(), "x.tar.gz"),
		"not a directory":   archive(t, tar.Header{Name: "x", Typeflag: tar.TypeReg}, tar.Header{Name: "x/y", Typeflag: tar.TypeReg}),
		"more than 20000":   many(t),
	} {
		wantError(t, plugin.Fetch(t.Context(), ref, t.TempDir()), want)
	}
	if err := plugin.Fetch(t.Context(), archive(t, tar.Header{Name: "d/", Typeflag: tar.TypeDir}), t.TempDir()); err != nil {
		t.Errorf("a directory entry was refused: %v", err)
	}
	dir := t.TempDir()
	if err := os.Symlink("/etc/passwd", filepath.Join(dir, "x")); err != nil {
		t.Fatal(err)
	}
	wantError(t, plugin.Fetch(t.Context(), dir, t.TempDir()), "not a regular file")
}

func many(t *testing.T) string {
	t.Helper()
	list := make([]tar.Header, 20001)
	for i := range list {
		list[i] = tar.Header{Name: fmt.Sprintf("d%d/", i), Typeflag: tar.TypeDir}
	}
	return archive(t, list...)
}

func TestFetchRoot(t *testing.T) {
	root, cleanup, err := plugin.FetchRoot(t.Context(), bundle(t, acme), "layers")
	if err != nil {
		t.Fatal(err)
	}
	if testkit.Read(t, root, "layers/acme/files/ACME.md") != "acme\n" {
		t.Error("unexpected content")
	}
	cleanup()
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Error("the temporary directory stays")
	}
	_, _, err = plugin.FetchRoot(t.Context(), "missing", "layers")
	wantError(t, err, "missing is not")
	t.Setenv("TMPDIR", "/does/not/exist")
	_, _, err = plugin.FetchRoot(t.Context(), ".", "layers")
	wantError(t, err, "no such file")
}

func hostOf(t *testing.T, raw string) string {
	t.Helper()
	u, err := url.Parse(raw)
	return testkit.Must(t, u, err).Host
}

func TestHooks(t *testing.T) {
	s := store(t)
	if _, err := s.Install(t.Context(), testkit.Plugin(t)); err != nil {
		t.Fatal(err)
	}
	h := testkit.Engine(t).Host
	if err := h.LoadStore(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	defer h.Close(t.Context())
	defer plugin.SetCallTimeout(2 * time.Second)()
	req := plugin.ScaffoldRequest{Spec: testkit.Spec(), Paths: []string{"a"}}
	mode := func(m string) plugin.ScaffoldRequest { r := req; r.Spec.Repo.Description = m; return r }
	ctx := t.Context()

	imp := h.Importers[0]
	if imp.Format() != "plugin:test-plugin" || !imp.Detect("A.THING", nil) || imp.Detect("a.json", nil) {
		t.Error("the importer does not recognize its format")
	}
	if m, err := imp.Import(ctx, "/x/a.thing", []byte("x")); err != nil || m.ID != "from-plugin" {
		t.Errorf("got %+v, %v", m, err)
	}
	want := plugin.Diagnostic{Level: "info", Message: "PreScaffold ran", Plugin: "test-plugin"}
	if d, err := h.PreScaffolders[0].PreScaffold(ctx, req); err != nil || len(d) != 1 || d[0] != want {
		t.Errorf("got %+v, %v", d, err)
	}
	if d, err := h.PostScaffolders[0].PostScaffold(ctx, req); err != nil || d[0].Message != "PostScaffold ran" {
		t.Errorf("got %+v, %v", d, err)
	}
	if f, err := h.Renderers[0].Render(ctx, req); err != nil || len(f) != 1 || f[0].Content != "true\n" {
		t.Errorf("got %+v, %v", f, err)
	}
	audit := plugin.AuditRequest{Spec: req.Spec, Files: []plugin.TextFile{{Path: "a"}}}
	if f, err := h.Auditors[0].Audit(ctx, audit); err != nil || f[0] != (plugin.Finding{Rule: "test-plugin/seen", Status: "pass", Message: "1 files"}) {
		t.Errorf("got %+v, %v", f, err)
	}

	for m, text := range map[string]string{
		"PreScaffold-crash": "exit_code(3): it broke", "PreScaffold-garbage": "invalid JSON", "PreScaffold-loop": "deadline exceeded",
		"PreScaffold-flood": "write refused",
	} {
		_, err := h.PreScaffolders[0].PreScaffold(ctx, mode(m))
		wantError(t, err, text)
	}
	audit.Spec.Repo.Description = "odd-status"
	_, err := h.Auditors[0].Audit(ctx, audit)
	wantError(t, err, `unknown status "maybe"`)
	audit.Spec.Repo.Description = "Audit-crash"
	_, err = h.Auditors[0].Audit(ctx, audit)
	wantError(t, err, "it broke")
}
