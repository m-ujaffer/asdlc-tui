package layer

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/m-ujaffer/asdlc-tui/internal/model"
	"github.com/m-ujaffer/asdlc-tui/internal/spec"
)

const header = "api_version: asdlc.dev/v1\nkind: Layer\nversion: 1.0.0\ntitle: T\n"

// tree builds a template source: layer directory to layer.yaml text, plus
// extra files given as "directory/files/name".
func tree(t *testing.T, layers map[string]string, files map[string]string) []*Layer {
	t.Helper()
	out, err := parse(layers, files)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func parse(layers map[string]string, files map[string]string) ([]*Layer, error) {
	fsys := fstest.MapFS{}
	for dir, text := range layers {
		fsys[dir+"/layer.yaml"] = &fstest.MapFile{Data: []byte(header + text)}
	}
	for name, text := range files {
		fsys[name] = &fstest.MapFile{Data: []byte(text)}
	}
	return LoadFS(fsys, "test")
}

func render(t *testing.T, layers map[string]string, files map[string]string, b *model.Binding) (map[string]File, error) {
	t.Helper()
	c, err := NewCatalog(tree(t, layers, files))
	if err != nil {
		t.Fatal(err)
	}
	s := spec.Default()
	s.Repo.Name = "demo-app"
	list, err := Render(c.All(), Input{Spec: s, Binding: b, ToolVersion: "1.0.0"})
	out := map[string]File{}
	for _, f := range list {
		out[f.Path] = f
	}
	return out, err
}

func TestLayerValidation(t *testing.T) {
	for want, text := range map[string]string{
		"id ":                  "id: Bad\naxis: base",
		"unknown axis \"x\"":   "id: a\naxis: x",
		"a value is required":  "id: a\naxis: language",
		"not allowed for":      "id: a\naxis: base\nvalue: x",
		"maturity":             "id: a\naxis: base\nmaturity: great",
		"in a condition":       "id: a\naxis: base\nwhen: {color: [red]}",
		"needs a when":         "id: a\naxis: overlay",
		"invalid file pattern": "id: a\naxis: base\nfiles: [{path: '['}]",
		"unknown strategy":     "id: a\naxis: base\nfiles: [{path: a, strategy: guess}]",
		"unknown for_each":     "id: a\naxis: base\nfiles: [{path: a, for_each: cats}]",
		"mode must be":         "id: a\naxis: base\nfiles: [{path: a, mode: '0777'}]",
		"field nope not found": "id: a\naxis: base\nnope: 1",
	} {
		if _, err := parse(map[string]string{"l": text}, nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	for want, text := range map[string]string{"kind is": "api_version: asdlc.dev/v1\nkind: X", "not a semantic version": "api_version: asdlc.dev/v1\nkind: Layer\nid: a\nversion: one"} {
		if _, err := LoadFS(fstest.MapFS{"layer.yaml": {Data: []byte(text)}}, "x"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	if _, err := LoadFS(fstest.MapFS{"layer.yaml/sub": {}}, "x"); err != nil {
		t.Errorf("a directory called layer.yaml: %v", err)
	}
}

func testCatalog(t *testing.T) *Catalog {
	t.Helper()
	c, err := NewCatalog(tree(t, map[string]string{
		"py":    "id: language/python\naxis: language\nvalue: python",
		"go":    "id: language/go\naxis: language\nvalue: go\nrecommended: true",
		"api":   "id: component/api\naxis: component\nvalue: api",
		"lib":   "id: component/lib\naxis: component\nvalue: lib\nsupports: {language: [go]}",
		"fast":  "id: framework/fast\naxis: framework\nvalue: fast\nsupports: {language: [python]}\nexcludes: [{component: [lib]}]",
		"none":  "id: framework/none\naxis: framework\nvalue: none",
		"over":  "id: overlay/x\naxis: overlay\nmaturity: stable\nwhen: {component: [api], language: [python]}\nexcludes: [{framework: [none]}]",
		"early": "id: overlay/early\naxis: overlay\norder: 1\nwhen: {language: [go]}",
	}, nil))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCatalog(t *testing.T) {
	c := testCatalog(t)
	if got := strings.Join(c.Values("language"), " "); got != "go python" {
		t.Errorf("the recommended value is not first: %s", got)
	}
	if c.All()[0].ID != "overlay/early" {
		t.Errorf("a custom order was ignored: %s", c.All()[0].ID)
	}
	pick := func(component, language, framework string) map[string]string {
		return map[string]string{"component": component, "language": language, "framework": framework}
	}
	if err := c.Supports(pick("api", "python", "fast")); err != nil {
		t.Error(err)
	}
	for want, s := range map[string]map[string]string{
		"component lib does not support language": pick("lib", "python", "none"),
		"framework fast does not support":         pick("api", "go", "fast"),
		"framework fast is not available":         pick("lib", "python", "fast"),
	} {
		if want == "framework fast is not available" {
			c = excludeOnly(t)
		}
		if err := c.Supports(s); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
		c = testCatalog(t)
	}
	if got := c.DefaultFramework("api", "python"); got != "fast" {
		t.Errorf("got %s", got)
	}
	if got := c.DefaultFramework("api", "go"); got != NoFramework {
		t.Errorf("got %s", got)
	}
	if got := excludeOnly(t).DefaultFramework("lib", "python"); got != NoFramework {
		t.Errorf("got %s", got)
	}
	if got := c.Maturity("api", "python", "fast"); got != Baseline {
		t.Errorf("a baseline framework gave %s", got)
	}
	for _, l := range c.All() {
		if l.ID == "framework/fast" {
			l.Maturity = Stable
		}
	}
	if got := c.Maturity("api", "python", "fast"); got != Stable {
		t.Errorf("stable layers gave %s", got)
	}
	ids := func(s map[string]string) string {
		var out []string
		for _, l := range c.Resolve(s) {
			out = append(out, l.ID)
		}
		return strings.Join(out, " ")
	}
	if got := ids(pick("api", "python", "fast")); got != "language/python component/api framework/fast overlay/x" {
		t.Errorf("got %s", got)
	}
	if got := ids(pick("api", "python", "none")); strings.Contains(got, "overlay/x") {
		t.Errorf("an excluded overlay applied: %s", got)
	}
}

func excludeOnly(t *testing.T) *Catalog {
	t.Helper()
	c, err := NewCatalog(tree(t, map[string]string{
		"lib":  "id: component/lib\naxis: component\nvalue: lib",
		"fast": "id: framework/fast\naxis: framework\nvalue: fast\nexcludes: [{component: [lib]}]",
	}, nil))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAddAndOverride(t *testing.T) {
	c := testCatalog(t)
	again := tree(t, map[string]string{"go": "id: language/go\naxis: language\nvalue: go\ndescription: new"}, nil)
	if err := c.Add(again); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("got %v", err)
	}
	c.Override(again)
	if got := c.Options("language"); got[len(got)-1].Description != "new" && got[0].Description != "new" {
		t.Error("the layer was not replaced")
	}
}

const base = "id: base\naxis: base\n"

func TestRenderStrategies(t *testing.T) {
	files, err := render(t, map[string]string{
		"a": base + "vars: {name: x, list: [1, 2], nested: {a: 1, b: '<% .Name %>'}, source_ext: py}\nmanaged: ['*.yaml']",
		"b": `id: language/python
axis: language
value: python
vars: {name: y, list: [2, 3], nested: {c: 3}}
files:
  - {path: '*.yaml', strategy: merge}
  - {path: m.json, strategy: merge}
  - {path: a.txt, strategy: append}
  - {path: r.sh, strategy: replace, mode: '0755'}
  - {path: skipped, if: '<% eq .V.name "x" %>'}
  - {path: kept, if: '<% eq .V.name "y" %>'}
`,
		"empty": "id: component/x\naxis: component\nvalue: x",
	}, map[string]string{
		"a/files/a.txt":              "one\n\n",
		"b/files/a.txt.tmpl":         "<% .V.name %> <% join \"+\" .V.list %> <% .V.nested.b %>\n",
		"a/files/m.yaml":             "# kept\na: 1\nl: [x]\n",
		"b/files/m.yaml":             "a: 2\nl: [x, y]\nb: {c: 1}\n",
		"a/files/m.json":             `{"z": [1], "a": {"b": "<&>"}, "n": null}`,
		"b/files/m.json":             `{"z": [1, 2.5], "a": {"c": true}}`,
		"a/files/empty.yaml":         "",
		"b/files/empty.yaml":         "a: 1\n",
		"a/files/same.yaml":          "a: 1\n",
		"b/files/same.yaml":          "",
		"a/files/r.sh":               "old",
		"b/files/r.sh":               "new",
		"b/files/skipped":            "",
		"b/files/kept":               "",
		"a/files/__pkg__/x.__ext__":  "raw <% stays %>",
		"a/files/.github/__name__.y": "",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"a.txt":              "one\ny 1+2+3 demo-app\n",
		"m.yaml":             "# kept\na: 2\nl: [x, y]\nb: {c: 1}\n",
		"m.json":             "{\n  \"z\": [\n    1,\n    2.5\n  ],\n  \"a\": {\n    \"b\": \"<&>\",\n    \"c\": true\n  },\n  \"n\": null\n}\n",
		"empty.yaml":         "a: 1\n",
		"same.yaml":          "a: 1\n",
		"r.sh":               "new",
		"demo_app/x.py":      "raw <% stays %>",
		".github/demo-app.y": "",
		"kept":               "",
	} {
		f, ok := files[name]
		if !ok || string(f.Content) != want {
			t.Errorf("%s: present %v, content %q, want %q", name, ok, f.Content, want)
		}
	}
	if _, ok := files["skipped"]; ok {
		t.Error("a false condition kept its file")
	}
	if !files["m.yaml"].Managed || files["a.txt"].Managed || files["r.sh"].Mode != 0o755 || files["a.txt"].Mode != 0o644 {
		t.Error("wrong mode or managed flag")
	}
}

func TestNamedEntriesAreUpdated(t *testing.T) {
	files, err := render(t, map[string]string{
		"a": base + "vars: {env: [{name: A, value: 1, note: n}, {name: B, value: 2}, plain]}",
		"b": "id: language/python\naxis: language\nvalue: python\nvars: {env: [{name: A, value: 3}, {name: C, value: 4}]}",
	}, map[string]string{"a/files/x.tmpl": "<% json .V.env %>"}, nil)
	want := `[{"name":"A","note":"n","value":3},{"name":"B","value":2},"plain",{"name":"C","value":4}]`
	if err != nil || string(files["x"].Content) != want {
		t.Errorf("got %s, %v", files["x"].Content, err)
	}
}

func binding(requirement bool) *model.Binding {
	b := &model.Binding{Model: model.SystemModel{ID: "m", Version: "1.0.0"}}
	b.Component = model.Component{ID: "Demo", Exposes: []model.Interface{
		{ID: "I", Name: "pay-api", Protocol: "openapi", Operations: []model.Operation{{ID: "get", Method: "GET", Path: "/p/{id}/{sub}"}}},
		{ID: "E", Name: "events", Protocol: "asyncapi"},
	}}
	if requirement {
		b.Model.Requirements = []model.Requirement{{ID: "SR-1", Text: "Fast"}}
		b.Component.Requirements = []string{"SR-1"}
	}
	return b
}

func TestRenderFromModel(t *testing.T) {
	files, err := render(t, map[string]string{"a": base + `vars: {requirement_test_id: 'tests/t.py::test_{id}', source_root: src}
files:
  - {path: contracts/__item__, for_each: contracts}
  - {path: src/__item__.py, for_each: http_interfaces}
`}, map[string]string{
		"a/files/contracts/__item__.tmpl": "<% .Item.Content %>",
		"a/files/src/__item__.py.tmpl":    "<% .Item.Class %> <% range .Item.Operations %><% range pathParams .Path %>[<% . %>]<% end %><% end %>",
		"a/files/trace.tmpl":              "<% range .Traces %><% .TestCaseID %> <% .SourcePath %><% end %>",
		"a/files/funcs.tmpl": `<% json "a<b" %> <% jsonIndent 2 (.V.source_root) %> <% indent 2 "a\n\nb" %> <% snake "FraudAgent" %> <% pascal "fraud-agent" %>` +
			`<% if contains "abc" "b" %>!<% end %> <% replace "a" "b" "aa" %> <% yaml .Spec.Quality.Coverage %> <% join "," .Spec.Repo.CodeOwners %>`,
	}, binding(true))
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"src/pay_api.py": "PayApi [id][sub]",
		"trace":          "tests/t.py::test_sr_1 src",
		"funcs":          "\"a<b\" \"src\"   a\n\n  b fraud_agent FraudAgent! bb 80 ",
	} {
		if got := string(files[name].Content); got != want {
			t.Errorf("%s is %q, want %q", name, got, want)
		}
	}
	if files["contracts/pay-api.openapi.yaml"].Path == "" || files["contracts/events.asyncapi.yaml"].Path == "" || files["src/events.py"].Path != "" {
		t.Errorf("unexpected files: %v", files)
	}
}

func TestRenderErrors(t *testing.T) {
	two := func(a, b string) map[string]string {
		return map[string]string{"a": base + a, "b": "id: language/python\naxis: language\nvalue: python\n" + b}
	}
	merge := "files: [{path: '*', strategy: merge}]"
	for want, c := range map[string]struct{ layers, files map[string]string }{
		"already written by layer base":              {two("", ""), map[string]string{"a/files/x": "", "b/files/x": ""}},
		"only YAML and JSON":                         {two("", merge), map[string]string{"a/files/x.txt": "a", "b/files/x.txt": "b"}},
		"did not find expected":                      {two("", merge), map[string]string{"a/files/x.yaml": "[", "b/files/x.yaml": "b"}},
		"line 1: did not find expected node content": {two("", merge), map[string]string{"a/files/x.yaml": "a", "b/files/x.yaml": "b: ["}},
		"var v changes type":                         {two("vars: {v: 1}", "vars: {v: {a: 1}}"), nil},
		"n: var v changes type":                      {two("vars: {n: {v: 1}}", "vars: {n: {v: [1]}}"), nil},
		"env: var v changes type":                    {two("vars: {env: [{name: A, v: 1}]}", "vars: {env: [{name: A, v: [1]}]}"), nil},
		"vars: v: ":                                  {two("vars: {v: ['<% .Nope %>']}", ""), nil},
		"map has no entry":                           {two("", ""), map[string]string{"a/files/x.tmpl": "<% .V.none %>"}},
		"unclosed action":                            {two("", ""), map[string]string{"a/files/x.tmpl": "<% if"}},
		"x: if: ":                                    {two("files: [{path: x, if: '<% .Nope %>'}]", ""), map[string]string{"a/files/x": ""}},
		"is inside .git":                             {two("", ""), map[string]string{"a/files/.git/config": ""}},
		"join needs a list":                          {two("", ""), map[string]string{"a/files/x.tmpl": `<% join "," 1 %>`}},
		"cannot decode":                              {two("", merge), map[string]string{"a/files/x.json": `{"a": 1}`, "b/files/x.json": `{"b": !!int "x"}`}},
		"in list":                                    {two("", merge), map[string]string{"a/files/x.json": `{"a": [1]}`, "b/files/x.json": `{"a": [!!int "in list"]}`}},
	} {
		if _, err := render(t, c.layers, c.files, nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	if _, err := render(t, map[string]string{"a": base}, nil, binding(true)); err == nil || !strings.Contains(err.Error(), "requirement_test_id") {
		t.Errorf("got %v", err)
	}
}

func TestSafePath(t *testing.T) {
	for p, ok := range map[string]bool{"a/b": true, ".github/x": true, "": false, ".": false, "../a": false, "/a": false, `a\b`: false, ".GIT/x": false, "./.git": false} {
		if got := SafePath(p) == nil; got != ok {
			t.Errorf("%q: accepted is %v", p, got)
		}
	}
}
