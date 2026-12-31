package layer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"text/template"

	"github.com/bmatcuk/doublestar/v4"
	"go.yaml.in/yaml/v3"

	"github.com/m-ujaffer/asdlc-tui/internal/harness"
	"github.com/m-ujaffer/asdlc-tui/internal/model"
	"github.com/m-ujaffer/asdlc-tui/internal/spec"
	"github.com/m-ujaffer/asdlc-tui/internal/yamlx"
)

// Collections that for_each can iterate.
const (
	ForEachContract      = "contracts"
	ForEachHTTPInterface = "http_interfaces"
	// ForEachAgentHome is each directory that gets the rules and skills.
	ForEachAgentHome = "agent_homes"
	// ForEachHarness is each chosen coding agent. The file is a subagent in the
	// Claude Code format, and is converted to the format of the harness.
	ForEachHarness = "harnesses"
)

// Context is what templates see.
type Context struct {
	Spec        spec.Spec
	Slice       model.Slice
	Contracts   []model.Contract
	HTTP        []HTTPInterface
	Traces      []model.Link
	Name        string // repository name, kebab-case
	Pkg         string // repository name, snake_case
	ToolVersion string
	V           map[string]any // merged layer vars
	Item        any            // current for_each item
	AgentHomes  []string       // where the rules and skills go. The first is the one to link to
}

// HTTPInterface is an exposed OpenAPI interface that gets a plugin stub.
type HTTPInterface struct {
	model.SliceInterface
	Module string // snake_case name
	Class  string // PascalCase name
}

// Input is everything a render depends on.
type Input struct {
	Spec        spec.Spec
	Binding     *model.Binding
	ToolVersion string
}

// File is one rendered file.
type File struct {
	Path    string
	Content []byte
	Mode    fs.FileMode
	Layer   string
	Managed bool
}

// Snake converts kebab-case to snake_case.
func Snake(v string) string { return strings.ReplaceAll(v, "-", "_") }

// Pascal converts kebab-case to PascalCase.
func Pascal(v string) string {
	var b strings.Builder
	for _, w := range strings.FieldsFunc(v, func(r rune) bool { return r == '-' || r == '_' }) {
		b.WriteString(strings.ToUpper(w[:1]) + w[1:])
	}
	return b.String()
}

// pathTokens replaces placeholders in template file names.
func (c *Context) pathTokens(item string) *strings.Replacer {
	ext, _ := c.V["source_ext"].(string)
	return strings.NewReplacer("__pkg__", c.Pkg, "__item__", item, "__ext__", ext, "__name__", c.Name)
}

func newContext(in Input, vars map[string]any) *Context {
	c := &Context{
		Spec: in.Spec, Slice: model.NewSlice(in.Spec, in.Binding), Contracts: in.Binding.Contracts(),
		AgentHomes: harness.Homes(in.Spec.Harnesses),
		Name:       in.Spec.Repo.Name, Pkg: Snake(in.Spec.Repo.Name), ToolVersion: in.ToolVersion, V: vars,
	}
	for _, i := range c.Slice.Exposes {
		if i.Protocol == "openapi" && len(i.Operations) > 0 {
			c.HTTP = append(c.HTTP, HTTPInterface{SliceInterface: i, Module: Snake(i.Name), Class: Pascal(i.Name)})
		}
	}
	return c
}

var pathParamRe = regexp.MustCompile(`\{([^}]+)\}`)

var funcs = template.FuncMap{
	"json": toJSON,
	"jsonIndent": func(n int, v any) (string, error) {
		data, err := json.MarshalIndent(v, strings.Repeat(" ", n), "  ")
		return string(data), err
	},
	"yaml":     func(v any) string { return strings.TrimRight(string(yamlx.Marshal(v)), "\n") },
	"indent":   indent,
	"snake":    func(v string) string { return Snake(strings.ToLower(model.Slug(v))) },
	"pascal":   func(v string) string { return Pascal(model.Slug(v)) },
	"list":     func(v ...any) []any { return v },
	"lower":    strings.ToLower,
	"join":     join,
	"has":      func(list []any, v string) bool { return slices.Contains(list, any(v)) },
	"contains": strings.Contains,
	"pathParams": func(p string) []string {
		var out []string
		for _, m := range pathParamRe.FindAllStringSubmatch(p, -1) {
			out = append(out, m[1])
		}
		return out
	},
	"replace": func(from, to, v string) string { return strings.ReplaceAll(v, from, to) },
}

func toJSON(v any) (string, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	err := enc.Encode(v)
	return strings.TrimRight(b.String(), "\n"), err
}

func indent(n int, v string) string {
	pad := strings.Repeat(" ", n)
	lines := strings.Split(v, "\n")
	for i := range lines {
		if lines[i] != "" {
			lines[i] = pad + lines[i]
		}
	}
	return strings.Join(lines, "\n")
}

func join(sep string, v any) (string, error) {
	switch list := v.(type) {
	case []string:
		return strings.Join(list, sep), nil
	case []any:
		parts := make([]string, len(list))
		for i, e := range list {
			parts[i] = fmt.Sprint(e)
		}
		return strings.Join(parts, sep), nil
	}
	return "", fmt.Errorf("join needs a list, got %T", v)
}

func execute(name, text string, data any) (string, error) {
	t, err := template.New(name).Delims("<%", "%>").Option("missingkey=error").Funcs(funcs).Parse(text)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if err := t.Execute(&b, data); err != nil {
		return "", err
	}
	return b.String(), nil
}

// mergeVars merges maps, appends lists without duplicates, and lets the later
// scalar win. A list entry with a name that is already present updates that
// entry in place.
func mergeVars(dst, src map[string]any) (map[string]any, error) {
	out := map[string]any{}
	for k, v := range dst {
		out[k] = v
	}
	for k, v := range src {
		have, ok := out[k]
		if !ok {
			out[k] = v
			continue
		}
		switch next := v.(type) {
		case map[string]any:
			prev, ok := have.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("var %s changes type", k)
			}
			merged, err := mergeVars(prev, next)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", k, err)
			}
			out[k] = merged
		case []any:
			prev, ok := have.([]any)
			if !ok {
				return nil, fmt.Errorf("var %s changes type", k)
			}
			list := slices.Clone(prev)
			for _, e := range next {
				if at := namedEntry(list, e); at >= 0 {
					merged, err := mergeVars(list[at].(map[string]any), e.(map[string]any))
					if err != nil {
						return nil, fmt.Errorf("%s: %w", k, err)
					}
					list[at] = merged
					continue
				}
				if !slices.ContainsFunc(list, func(x any) bool { return fmt.Sprint(x) == fmt.Sprint(e) }) {
					list = append(list, e)
				}
			}
			out[k] = list
		default:
			out[k] = v
		}
	}
	return out, nil
}

// namedEntry finds the list entry that has the same name as e, or -1.
func namedEntry(list []any, e any) int {
	entry, _ := e.(map[string]any)
	name, ok := entry["name"]
	if !ok {
		return -1
	}
	return slices.IndexFunc(list, func(x any) bool {
		m, ok := x.(map[string]any)
		return ok && m["name"] == name
	})
}

// renderVars resolves templates inside var strings.
func renderVars(v any, ctx *Context) (any, error) {
	var err error
	switch t := v.(type) {
	case string:
		if !strings.Contains(t, "<%") {
			return t, nil
		}
		return execute("vars", t, ctx)
	case map[string]any:
		out := map[string]any{}
		for k, e := range t {
			if out[k], err = renderVars(e, ctx); err != nil {
				return nil, fmt.Errorf("%s: %w", k, err)
			}
		}
		return out, nil
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			if out[i], err = renderVars(e, ctx); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	return v, nil
}

// SafePath rejects paths that could leave the repository or touch .git.
func SafePath(p string) error {
	if !filepath.IsLocal(p) || strings.Contains(p, "\\") || p == "." {
		return fmt.Errorf("path %q is not inside the repository", p)
	}
	if first, _, _ := strings.Cut(filepath.ToSlash(filepath.Clean(p)), "/"); strings.EqualFold(first, ".git") {
		return fmt.Errorf("path %q is inside .git", p)
	}
	return nil
}

// Render merges layers into the final file set, sorted by path.
func Render(layers []*Layer, in Input) ([]File, error) {
	vars := map[string]any{}
	var err error
	for _, l := range layers {
		if vars, err = mergeVars(vars, l.Vars); err != nil {
			return nil, fmt.Errorf("layer %s: %w", l.ID, err)
		}
	}
	ctx := newContext(in, vars)
	rendered, err := renderVars(vars, ctx)
	if err != nil {
		return nil, fmt.Errorf("vars: %w", err)
	}
	ctx.V = rendered.(map[string]any)
	if ctx.Traces, err = traces(ctx); err != nil {
		return nil, err
	}

	var managed []string
	for _, l := range layers {
		managed = append(managed, l.Managed...)
	}
	out := map[string]*File{}
	for _, l := range layers {
		if err := renderLayer(l, ctx, out); err != nil {
			return nil, fmt.Errorf("layer %s: %w", l.ID, err)
		}
	}
	files := make([]File, 0, len(out))
	for _, f := range out {
		f.Managed = matchAny(managed, f.Path)
		files = append(files, *f)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}

// traces builds one planned link per requirement from the language's test id
// pattern, plus the links that layers declare for the platform interfaces.
func traces(ctx *Context) ([]model.Link, error) {
	var out []model.Link
	pattern, _ := ctx.V["requirement_test_id"].(string)
	source, _ := ctx.V["source_root"].(string)
	for _, r := range ctx.Slice.Requirements {
		out = append(out, model.Link{
			RequirementID: r.ID, ModelElementID: ctx.Slice.Component.ID, SourcePath: source,
			TestCaseID: strings.ReplaceAll(pattern, "{id}", Snake(model.Slug(r.ID))), Status: model.StatusPlanned,
		})
	}
	if len(out) > 0 && pattern == "" {
		return nil, errors.New("the model has requirements, and no layer sets requirement_test_id")
	}
	return out, nil
}

func matchAny(patterns []string, p string) bool {
	return slices.ContainsFunc(patterns, func(g string) bool { ok, _ := doublestar.Match(g, p); return ok })
}

func (l *Layer) rule(p string) FileRule {
	for _, r := range l.Files {
		if ok, _ := doublestar.Match(r.Path, p); ok {
			return r
		}
	}
	return FileRule{}
}

type item struct {
	name  string
	value any
}

func items(kind string, ctx *Context) []item {
	var out []item
	switch kind {
	case ForEachContract:
		for _, c := range ctx.Contracts {
			out = append(out, item{c.File, c})
		}
	case ForEachHTTPInterface:
		for _, h := range ctx.HTTP {
			out = append(out, item{h.Module, h})
		}
	case ForEachAgentHome:
		for _, h := range ctx.AgentHomes {
			out = append(out, item{h, h})
		}
	case ForEachHarness:
		for _, id := range ctx.Spec.Harnesses {
			h, _ := harness.Get(id) // the spec is valid
			out = append(out, item{h.Home, h})
		}
	default:
		out = []item{{}}
	}
	return out
}

func renderLayer(l *Layer, base *Context, out map[string]*File) error {
	return fs.WalkDir(l.fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && p == "." {
			return nil // a layer may contribute vars only
		}
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := fs.ReadFile(l.fsys, p)
		if err != nil {
			return err
		}
		name, isTemplate := strings.CutSuffix(p, ".tmpl")
		rule := l.rule(name)
		for _, it := range items(rule.ForEach, base) {
			ctx := *base
			ctx.Item = it.value
			if rule.If != "" {
				keep, err := execute(name, rule.If, &ctx)
				if err != nil {
					return fmt.Errorf("%s: if: %w", name, err)
				}
				if strings.TrimSpace(keep) != "true" {
					continue
				}
			}
			content := string(raw)
			if isTemplate {
				if content, err = execute(name, content, &ctx); err != nil {
					return err
				}
			}
			target := ctx.pathTokens(it.name).Replace(name)
			if h, ok := it.value.(harness.Harness); ok {
				if target, content, err = h.Agent(target, content); err != nil {
					return err
				}
			}
			if err := SafePath(target); err != nil {
				return err
			}
			f := &File{Path: target, Content: []byte(content), Mode: 0o644, Layer: l.ID}
			if rule.Mode == "0755" {
				f.Mode = 0o755
			}
			if have, ok := out[target]; ok {
				if err := combine(have, f, rule.Strategy); err != nil {
					return fmt.Errorf("%s: %w", target, err)
				}
				continue
			}
			out[target] = f
		}
		return nil
	})
}

func combine(have, next *File, strategy string) error {
	switch strategy {
	case StrategyReplace:
		*have = *next
	case StrategyAppend:
		have.Content = append(bytes.TrimRight(have.Content, "\n"), '\n')
		have.Content = append(have.Content, next.Content...)
	case StrategyMerge:
		merged, err := mergeDocuments(have.Path, have.Content, next.Content)
		if err != nil {
			return err
		}
		have.Content = merged
	default:
		return fmt.Errorf("already written by layer %s. Declare a strategy: merge, append or replace", have.Layer)
	}
	return nil
}

// mergeDocuments merges YAML or JSON and keeps key order and YAML comments.
func mergeDocuments(name string, a, b []byte) ([]byte, error) {
	var left, right yaml.Node
	if err := yaml.Unmarshal(a, &left); err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(b, &right); err != nil {
		return nil, err
	}
	if len(right.Content) == 0 {
		return a, nil
	}
	if len(left.Content) == 0 {
		return b, nil
	}
	mergeNodes(left.Content[0], right.Content[0])
	switch filepath.Ext(name) {
	case ".yaml", ".yml":
		return yamlx.Marshal(&left), nil
	case ".json":
		var compact, pretty bytes.Buffer
		if err := writeJSON(&compact, left.Content[0]); err != nil {
			return nil, err
		}
		if err := json.Indent(&pretty, compact.Bytes(), "", "  "); err != nil {
			return nil, err
		}
		pretty.WriteByte('\n')
		return pretty.Bytes(), nil
	}
	return nil, fmt.Errorf("only YAML and JSON can be merged")
}

func mergeNodes(dst, src *yaml.Node) {
	if dst.Kind == yaml.MappingNode && src.Kind == yaml.MappingNode {
		for i := 0; i < len(src.Content); i += 2 {
			key, value := src.Content[i], src.Content[i+1]
			at := -1
			for j := 0; j < len(dst.Content); j += 2 {
				if dst.Content[j].Value == key.Value {
					at = j + 1
				}
			}
			if at < 0 {
				dst.Content = append(dst.Content, key, value)
				continue
			}
			mergeNodes(dst.Content[at], value)
		}
		return
	}
	if dst.Kind == yaml.SequenceNode && src.Kind == yaml.SequenceNode {
		for _, n := range src.Content {
			if !slices.ContainsFunc(dst.Content, func(x *yaml.Node) bool { return sameNode(x, n) }) {
				dst.Content = append(dst.Content, n)
			}
		}
		return
	}
	*dst = *src
}

func sameNode(a, b *yaml.Node) bool {
	return bytes.Equal(yamlx.Marshal(a), yamlx.Marshal(b))
}

func writeJSON(b *bytes.Buffer, n *yaml.Node) error {
	switch n.Kind {
	case yaml.MappingNode:
		b.WriteByte('{')
		for i := 0; i < len(n.Content); i += 2 {
			if i > 0 {
				b.WriteByte(',')
			}
			key, _ := toJSON(n.Content[i].Value) // a string always encodes
			b.WriteString(key + ":")
			if err := writeJSON(b, n.Content[i+1]); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	case yaml.SequenceNode:
		b.WriteByte('[')
		for i, e := range n.Content {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := writeJSON(b, e); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	default:
		var v any
		if err := n.Decode(&v); err != nil {
			return err
		}
		s, err := toJSON(v)
		if err != nil {
			return err
		}
		b.WriteString(s)
	}
	return nil
}
