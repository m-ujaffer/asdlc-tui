package model

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/m-ujaffer/asdlc-tui/internal/yamlx"
)

// Importer converts one model format to the canonical form.
type Importer interface {
	Format() string
	Detect(name string, data []byte) bool
	Import(ctx context.Context, name string, data []byte) (SystemModel, error)
}

// Builtin returns the importers compiled into the binary.
func Builtin() []Importer { return []Importer{yamlImporter{}, sysmlImporter{}, structurizrImporter{}} }

type yamlImporter struct{}

func (yamlImporter) Format() string { return "system-model" }

func (yamlImporter) Detect(name string, _ []byte) bool { return hasExt(name, ".yaml", ".yml") }

func (yamlImporter) Import(_ context.Context, _ string, data []byte) (SystemModel, error) {
	var m SystemModel
	return m, yamlx.DecodeStrict(data, &m)
}

func hasExt(name string, exts ...string) bool {
	for _, e := range exts {
		if strings.HasSuffix(strings.ToLower(name), e) {
			return true
		}
	}
	return false
}

// MaxModelBytes bounds a model or contract download.
const MaxModelBytes = 64 << 20

// Imported is a validated model with its raw bytes and format.
type Imported struct {
	Model  SystemModel
	Format string
	Raw    []byte
}

// Load reads a model from a path, file:// or http(s):// reference and runs the
// first importer that recognizes it. Plugin importers go first, so they can
// take over a format.
func Load(ctx context.Context, ref string, importers []Importer) (*Imported, error) {
	data, err := read(ctx, ref)
	if err != nil {
		return nil, fmt.Errorf("read model: %w", err)
	}
	for _, imp := range importers {
		if !imp.Detect(ref, data) {
			continue
		}
		m, err := imp.Import(ctx, ref, data)
		if err != nil {
			return nil, fmt.Errorf("import %s as %s: %w", ref, imp.Format(), err)
		}
		if err := m.Validate(); err != nil {
			return nil, fmt.Errorf("model %s: %w", ref, err)
		}
		if err := loadContracts(ctx, ref, &m); err != nil {
			return nil, err
		}
		return &Imported{Model: m, Format: imp.Format(), Raw: data}, nil
	}
	return nil, fmt.Errorf("no importer recognizes %s. Use SysML v2 .json, Structurizr .dsl, a system-model .yaml, or install an importer plugin", ref)
}

func loadContracts(ctx context.Context, ref string, m *SystemModel) error {
	for ci := range m.Components {
		c := &m.Components[ci]
		for _, list := range [][]Interface{c.Exposes, c.Consumes} {
			for i := range list {
				if list[i].ContractRef == "" {
					continue
				}
				target, err := sibling(ref, list[i].ContractRef)
				if err != nil {
					return fmt.Errorf("interface %s: %w", list[i].ID, err)
				}
				data, err := read(ctx, target)
				if err != nil {
					return fmt.Errorf("interface %s contract: %w", list[i].ID, err)
				}
				list[i].Contract = string(data)
			}
		}
	}
	return nil
}

// sibling resolves a contract reference next to the model. References cannot
// leave the model's directory, because a model may come from someone else.
func sibling(base, ref string) (string, error) {
	if !filepath.IsLocal(ref) || strings.Contains(ref, "\\") {
		return "", fmt.Errorf("contract_ref %q must stay inside the model directory", ref)
	}
	if isHTTP(base) {
		u, err := url.Parse(base)
		if err != nil {
			return "", err
		}
		// Escaping keeps an encoded "%2e%2e" from turning into "..".
		parts := []string{".."}
		for _, p := range strings.Split(ref, "/") {
			parts = append(parts, url.PathEscape(p))
		}
		return u.JoinPath(parts...).String(), nil //nolint:gosec // every segment is escaped above
	}
	return filepath.Join(filepath.Dir(localPath(base)), ref), nil
}

func isHTTP(ref string) bool {
	return strings.HasPrefix(ref, "https://") || strings.HasPrefix(ref, "http://")
}

func localPath(ref string) string { return strings.TrimPrefix(ref, "file://") }

func read(ctx context.Context, ref string) ([]byte, error) {
	if !isHTTP(ref) {
		return os.ReadFile(localPath(ref))
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ref, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", ref, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxModelBytes+1))
	if err == nil && len(data) > MaxModelBytes {
		err = fmt.Errorf("GET %s: larger than %d bytes", ref, MaxModelBytes)
	}
	return data, err
}

// parseOperation reads "assess POST /v1/assessments".
func parseOperation(v string) (Operation, error) {
	f := strings.Fields(v)
	if len(f) != 3 {
		return Operation{}, fmt.Errorf("operation %q must read: id METHOD /path", v)
	}
	return Operation{ID: f[0], Method: strings.ToUpper(f[1]), Path: f[2]}, nil
}

// sysmlImporter reads the element list that the SysML v2 API returns, either
// as an array or under "elements". docs/MODELS.md lists the supported subset.
type sysmlImporter struct{}

type sysmlRef struct {
	ID string `json:"@id"`
}

type sysmlElement struct {
	ID          string     `json:"@id"`
	Type        string     `json:"@type"`
	Name        string     `json:"declaredName"`
	ShortName   string     `json:"declaredShortName"`
	Owner       sysmlRef   `json:"owner"`
	Body        string     `json:"body"`
	Text        []string   `json:"text"`
	Direction   string     `json:"direction"`
	Value       any        `json:"value"`
	Clients     []sysmlRef `json:"client"`
	Suppliers   []sysmlRef `json:"supplier"`
	Satisfied   sysmlRef   `json:"satisfiedRequirement"`
	SatisfiedBy sysmlRef   `json:"satisfyingFeature"`
}

func (e sysmlElement) label() string {
	if e.ShortName != "" {
		return e.ShortName
	}
	return e.Name
}

func (sysmlImporter) Format() string { return "sysml-v2" }

func (sysmlImporter) Detect(name string, data []byte) bool {
	return hasExt(name, ".json") && strings.Contains(string(data), `"@type"`)
}

func (sysmlImporter) Import(_ context.Context, _ string, data []byte) (SystemModel, error) {
	doc := struct {
		Elements []sysmlElement `json:"elements"`
	}{}
	if strings.HasPrefix(strings.TrimSpace(string(data)), "[") {
		if err := json.Unmarshal(data, &doc.Elements); err != nil {
			return SystemModel{}, err
		}
	} else if err := json.Unmarshal(data, &doc); err != nil {
		return SystemModel{}, err
	}

	byID := map[string]sysmlElement{}
	owned := map[string][]sysmlElement{}
	for _, e := range doc.Elements {
		byID[e.ID] = e
		owned[e.Owner.ID] = append(owned[e.Owner.ID], e)
	}
	attrs := func(id string) map[string]string {
		out := map[string]string{}
		for _, a := range owned[id] {
			if a.Type != "AttributeUsage" {
				continue
			}
			v := a.Value
			for _, lit := range owned[a.ID] {
				if strings.HasPrefix(lit.Type, "Literal") {
					v = lit.Value
				}
			}
			if v != nil {
				out[a.Name] = fmt.Sprint(v)
			}
		}
		return out
	}

	m := SystemModel{Header: yamlx.NewHeader(KindSystemModel), ID: "sysml-model", Version: "0.0.0"}
	for _, e := range doc.Elements {
		switch e.Type {
		case "Package":
			if e.Owner.ID == "" && e.Name != "" {
				m.ID = Slug(e.Name)
				if v := attrs(e.ID)["version"]; v != "" {
					m.Version = v
				}
			}
		case "RequirementUsage", "RequirementDefinition":
			text := strings.Join(e.Text, " ")
			if text == "" {
				text = e.Name
			}
			m.Requirements = append(m.Requirements, Requirement{ID: e.label(), Text: text})
		}
	}
	index := map[string]int{}
	for _, e := range doc.Elements {
		if (e.Type != "PartUsage" && e.Type != "PartDefinition") || attrs(e.ID)["component_type"] == "" {
			continue
		}
		a := attrs(e.ID)
		c := Component{
			ID: Slug(e.label()), Name: Slug(e.Name), Type: a["component_type"], BoundedContext: a["bounded_context"],
			OwnerSquad: a["owner_squad"], Architect: a["architect"],
		}
		if c.BoundedContext == "" {
			c.BoundedContext = Slug(byID[e.Owner.ID].Name)
		}
		for _, o := range owned[e.ID] {
			switch o.Type {
			case "Documentation":
				c.Description = strings.TrimSpace(o.Body)
			case "PortUsage":
				i, err := sysmlPort(o, attrs(o.ID), owned[o.ID], attrs)
				if err != nil {
					return SystemModel{}, err
				}
				if o.Direction == "in" {
					c.Consumes = append(c.Consumes, i)
				} else {
					c.Exposes = append(c.Exposes, i)
				}
			case "ConstraintUsage":
				na := attrs(o.ID)
				c.NFRs = append(c.NFRs, NFR{ID: o.label(), Category: na["category"], Target: na["target"]})
			}
		}
		index[e.ID] = len(m.Components)
		m.Components = append(m.Components, c)
	}
	for _, e := range doc.Elements {
		switch e.Type {
		case "SatisfyRequirementUsage":
			if i, ok := index[e.SatisfiedBy.ID]; ok {
				m.Components[i].Requirements = append(m.Components[i].Requirements, byID[e.Satisfied.ID].label())
			}
		case "Dependency":
			for _, client := range e.Clients {
				i, ok := index[client.ID]
				if !ok {
					continue
				}
				for _, s := range e.Suppliers {
					m.Components[i].DependsOn = append(m.Components[i].DependsOn, Slug(byID[s.ID].label()))
				}
			}
		}
	}
	if len(m.Components) == 0 {
		return SystemModel{}, fmt.Errorf("no part has a component_type attribute")
	}
	return m, nil
}

func sysmlPort(p sysmlElement, a map[string]string, children []sysmlElement, attrs func(string) map[string]string) (Interface, error) {
	i := Interface{
		ID: p.label(), Name: Slug(p.Name), Protocol: a["protocol"], Version: a["version"],
		Provider: a["provider"], ContractRef: a["contract_ref"],
	}
	if i.Protocol == "" {
		i.Protocol = "openapi"
	}
	for _, child := range children {
		if child.Type != "ActionUsage" {
			continue
		}
		ca := attrs(child.ID)
		op, err := parseOperation(child.Name + " " + ca["method"] + " " + ca["path"])
		if err != nil {
			return i, fmt.Errorf("port %s: %w", p.Name, err)
		}
		i.Operations = append(i.Operations, op)
	}
	return i, nil
}
