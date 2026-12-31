// Package layer is the composable template engine. A repository is the ordered
// merge of small layers, each selected by one answer or by a combination of
// answers. docs/ARCHITECTURE.md explains the rules.
package layer

import (
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/bmatcuk/doublestar/v4"

	"github.com/m-ujaffer/asdlc-tui/internal/spec"
	"github.com/m-ujaffer/asdlc-tui/internal/yamlx"
)

// Kind is the document kind of layer.yaml.
const Kind = "Layer"

// Maturity levels. Baseline layers give the governance baseline and toolchain,
// without a finished application skeleton.
const (
	Stable   = "stable"
	Baseline = "baseline"
)

// Collision strategies.
const (
	StrategyMerge   = "merge"
	StrategyAppend  = "append"
	StrategyReplace = "replace"
)

const (
	axisBase    = "base"
	axisOverlay = "overlay"
	axisModel   = "model"
)

var axisOrder = map[string]int{
	axisBase: 0, spec.AxisLanguage: 100, spec.AxisComponent: 200, spec.AxisFramework: 250, axisOverlay: 300, spec.AxisRuntime: 400,
	spec.AxisPlatform: 420, spec.AxisDelivery: 440,
	spec.AxisTier: 500, spec.AxisCI: 600, spec.AxisTower: 700, axisModel: 800,
}

// Condition maps an axis to accepted values. Every axis must match.
type Condition map[string][]string

func (c Condition) matches(selection map[string]string) bool {
	for axis, values := range c {
		if !slices.Contains(values, selection[axis]) {
			return false
		}
	}
	return true
}

// Layer is one parsed layer.yaml with its files.
type Layer struct {
	yamlx.Header `yaml:",inline"`
	ID           string         `yaml:"id"`
	Version      string         `yaml:"version"`
	Title        string         `yaml:"title"`
	Description  string         `yaml:"description"`
	Axis         string         `yaml:"axis"`
	Value        string         `yaml:"value"`
	Maturity     string         `yaml:"maturity"`
	Recommended  bool           `yaml:"recommended"`
	Order        int            `yaml:"order"`
	Supports     Condition      `yaml:"supports"`
	Excludes     []Condition    `yaml:"excludes"`
	When         Condition      `yaml:"when"`
	Managed      []string       `yaml:"managed"`
	Vars         map[string]any `yaml:"vars"`
	Files        []FileRule     `yaml:"files"`

	// Origin says where the layer came from: "builtin", a repository or a plugin.
	Origin string `yaml:"-"`
	fsys   fs.FS
}

// FileRule changes how matching template files are rendered.
type FileRule struct {
	Path     string `yaml:"path"`
	Strategy string `yaml:"strategy"`
	If       string `yaml:"if"`
	ForEach  string `yaml:"for_each"`
	Mode     string `yaml:"mode"`
}

var (
	idRe      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*(/[a-z0-9][a-z0-9-]*)*$`)
	versionRe = regexp.MustCompile(`^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$`)
)

// ValidVersion reports whether v is a semantic version.
func ValidVersion(v string) bool { return versionRe.MatchString(v) }

func (l *Layer) validate() error {
	if err := l.Check(Kind); err != nil {
		return err
	}
	if !idRe.MatchString(l.ID) {
		return fmt.Errorf("id %q must be lowercase words separated by / or -", l.ID)
	}
	if !ValidVersion(l.Version) {
		return fmt.Errorf("version %q is not a semantic version", l.Version)
	}
	if _, ok := axisOrder[l.Axis]; !ok {
		return fmt.Errorf("unknown axis %q", l.Axis)
	}
	if selectable := slices.Contains(spec.Axes, l.Axis); selectable != (l.Value != "") {
		return fmt.Errorf("a value is required for a choice axis, and not allowed for %s, %s and %s", axisBase, axisOverlay, axisModel)
	}
	if l.Maturity != Stable && l.Maturity != Baseline {
		return fmt.Errorf("maturity must be %s or %s", Stable, Baseline)
	}
	for _, conditions := range append([]Condition{l.When, l.Supports}, l.Excludes...) {
		for axis := range conditions {
			if !slices.Contains(spec.Axes, axis) {
				return fmt.Errorf("unknown axis %q in a condition", axis)
			}
		}
	}
	if l.Axis == axisOverlay && len(l.When) == 0 {
		return fmt.Errorf("an overlay needs a when condition")
	}
	for _, r := range l.Files {
		if !doublestar.ValidatePattern(r.Path) || r.Path == "" {
			return fmt.Errorf("invalid file pattern %q", r.Path)
		}
		if !slices.Contains([]string{"", StrategyMerge, StrategyAppend, StrategyReplace}, r.Strategy) {
			return fmt.Errorf("%s: unknown strategy %q", r.Path, r.Strategy)
		}
		if !slices.Contains([]string{"", ForEachContract, ForEachHTTPInterface, ForEachAgentHome, ForEachHarness}, r.ForEach) {
			return fmt.Errorf("%s: unknown for_each %q", r.Path, r.ForEach)
		}
		if !slices.Contains([]string{"", "0644", "0755"}, r.Mode) {
			return fmt.Errorf("%s: mode must be 0644 or 0755", r.Path)
		}
	}
	return nil
}

func (l *Layer) order() int {
	if l.Order != 0 {
		return l.Order
	}
	return axisOrder[l.Axis]
}

func (l *Layer) matches(selection map[string]string) bool {
	if l.Value != "" && selection[l.Axis] != l.Value {
		return false
	}
	if l.Axis == axisOverlay && l.excluded(selection) {
		return false
	}
	return l.When.matches(selection)
}

// excluded reports whether an excludes entry matches. For an overlay it means
// that the layer does not apply. For a choice it means that the choice is not
// available.
func (l *Layer) excluded(selection map[string]string) bool {
	return slices.ContainsFunc(l.Excludes, func(c Condition) bool { return c.matches(selection) })
}

// LoadFS reads every layer below a file system.
func LoadFS(fsys fs.FS, origin string) ([]*Layer, error) {
	var out []*Layer
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || d.Name() != "layer.yaml" {
			return nil
		}
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		l := &Layer{Origin: origin, Maturity: Baseline}
		if err := yamlx.DecodeStrict(data, l); err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		if err := l.validate(); err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		// Sub cannot fail: p came from a walk of fsys.
		l.fsys, _ = fs.Sub(fsys, path.Join(path.Dir(p), "files"))
		out = append(out, l)
		return fs.SkipDir
	})
	return out, err
}

// Catalog is the set of known layers.
type Catalog struct{ layers map[string]*Layer }

// NewCatalog builds a catalog. Repeated ids are an error.
func NewCatalog(layers []*Layer) (*Catalog, error) {
	c := &Catalog{layers: map[string]*Layer{}}
	return c, c.Add(layers)
}

// Add registers new layers and refuses to replace existing ones.
func (c *Catalog) Add(layers []*Layer) error {
	for _, l := range layers {
		if have, ok := c.layers[l.ID]; ok {
			return fmt.Errorf("layer %s from %s already exists in %s", l.ID, l.Origin, have.Origin)
		}
		c.layers[l.ID] = l
	}
	return nil
}

// Override registers layers and replaces those with the same id.
func (c *Catalog) Override(layers []*Layer) {
	for _, l := range layers {
		c.layers[l.ID] = l
	}
}

// All returns every layer in merge order.
func (c *Catalog) All() []*Layer {
	out := make([]*Layer, 0, len(c.layers))
	for _, l := range c.layers {
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].order() != out[j].order() {
			return out[i].order() < out[j].order()
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Option is one selectable value on an axis.
type Option struct {
	Value, Title, Description, Maturity, Origin string
	Recommended                                 bool
}

// Options returns the choices on an axis: recommended ones first, then by title.
func (c *Catalog) Options(axis string) []Option {
	seen := map[string]bool{}
	var out []Option
	for _, l := range c.All() {
		if l.Axis == axis && !seen[l.Value] {
			seen[l.Value] = true
			out = append(out, Option{l.Value, l.Title, l.Description, l.Maturity, l.Origin, l.Recommended})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Recommended != out[j].Recommended {
			return out[i].Recommended
		}
		return out[i].Title < out[j].Title
	})
	return out
}

// Values implements spec.Catalog.
func (c *Catalog) Values(axis string) []string {
	var out []string
	for _, o := range c.Options(axis) {
		out = append(out, o.Value)
	}
	return out
}

// Supports implements spec.Catalog: every selected layer must accept the rest
// of the selection.
func (c *Catalog) Supports(selection map[string]string) error {
	for _, l := range c.All() {
		if l.Value == "" || !l.matches(selection) {
			continue
		}
		for _, axis := range spec.Axes {
			allowed, limited := l.Supports[axis]
			if limited && !slices.Contains(allowed, selection[axis]) {
				return fmt.Errorf("%s %s does not support %s %q. It supports: %s",
					l.Axis, l.Value, axis, selection[axis], strings.Join(allowed, ", "))
			}
		}
		if l.excluded(selection) {
			return fmt.Errorf("%s %s is not available for this component and language", l.Axis, l.Value)
		}
	}
	return nil
}

// None is the value for "not used" on the framework, platform and delivery axes.
const None = "none"

// Compatible returns the options on an axis that fit the rest of a selection.
// Axes that are still empty in the selection are not checked.
func (c *Catalog) Compatible(axis string, selection map[string]string) []Option {
	var out []Option
	for _, o := range c.Options(axis) {
		trial := map[string]string{}
		for k, v := range selection {
			trial[k] = v
		}
		trial[axis] = o.Value
		if c.compatible(trial) {
			out = append(out, o)
		}
	}
	return out
}

func (c *Catalog) compatible(selection map[string]string) bool {
	for _, l := range c.All() {
		if l.Value == "" || !l.matches(selection) {
			continue
		}
		for axis, allowed := range l.Supports {
			if selection[axis] != "" && !slices.Contains(allowed, selection[axis]) {
				return false
			}
		}
		if l.excluded(selection) {
			return false
		}
	}
	return true
}

// Default picks a value on an axis for the rest of a selection: a recommended
// one if it fits, then any other, then none.
func (c *Catalog) Default(axis string, selection map[string]string) string {
	for _, o := range c.Compatible(axis, selection) {
		if o.Value != None {
			return o.Value
		}
	}
	return None
}

// DefaultFramework picks a framework for a component and language.
func (c *Catalog) DefaultFramework(component, language string) string {
	return c.Default(spec.AxisFramework, map[string]string{spec.AxisComponent: component, spec.AxisLanguage: language})
}

// Complete fills the choices that a spec may leave out.
func (c *Catalog) Complete(s *spec.Spec) {
	if len(s.Harnesses) == 0 {
		s.Harnesses = spec.Default().Harnesses
	}
	if s.Framework == "" {
		s.Framework = c.DefaultFramework(s.Component, s.Language)
	}
	if s.Kubernetes.Platform == "" {
		s.Kubernetes.Platform = c.Default(spec.AxisPlatform, s.Selection())
	}
	if s.Kubernetes.Delivery == "" {
		s.Kubernetes.Delivery = c.Default(spec.AxisDelivery, s.Selection())
	}
}

// Maturity says whether a stack is a complete application. It is stable when
// its framework layer and every overlay that applies are stable.
func (c *Catalog) Maturity(component, language, framework string) string {
	selection := map[string]string{spec.AxisComponent: component, spec.AxisLanguage: language, spec.AxisFramework: framework}
	for _, l := range c.Resolve(selection) {
		if (l.Axis == spec.AxisFramework || l.Axis == axisOverlay) && l.Maturity != Stable {
			return Baseline
		}
	}
	return Stable
}

// HasContainer reports whether a selection builds a container image.
func (c *Catalog) HasContainer(selection map[string]string) bool {
	container := false
	for _, l := range c.Resolve(selection) {
		if v, ok := l.Vars["container"].(bool); ok {
			container = v
		}
	}
	return container
}

// Resolve returns the layers for a selection, in merge order.
func (c *Catalog) Resolve(selection map[string]string) []*Layer {
	var out []*Layer
	for _, l := range c.All() {
		if l.matches(selection) {
			out = append(out, l)
		}
	}
	return out
}
