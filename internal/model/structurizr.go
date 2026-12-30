package model

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/m-ujaffer/asdlc-tui/internal/yamlx"
)

// structurizrImporter reads the Structurizr DSL. Containers become components.
// Governance data comes from properties whose key starts with "asdlc.".
type structurizrImporter struct{}

func (structurizrImporter) Format() string { return "structurizr" }

func (structurizrImporter) Detect(name string, _ []byte) bool { return hasExt(name, ".dsl") }

type dslBlock struct {
	kind  string // workspace, model, softwaresystem, container, properties, group, other
	name  string
	props map[string]string
	comp  int // index into components, or -1
}

func (structurizrImporter) Import(_ context.Context, _ string, data []byte) (SystemModel, error) {
	m := SystemModel{Header: yamlx.NewHeader(KindSystemModel), ID: "structurizr-model", Version: "0.0.0"}
	workspace := map[string]string{}
	props := []map[string]string{} // per component
	idents := map[string]int{}     // DSL identifier to component index
	type relation struct{ from, to string }
	var relations []relation
	var stack []dslBlock

	top := func(kinds ...string) *dslBlock {
		for i := len(stack) - 1; i >= 0; i-- {
			if slices.Contains(kinds, stack[i].kind) {
				return &stack[i]
			}
		}
		return nil
	}

	lines, err := dslLines(string(data))
	if err != nil {
		return m, err
	}
	for _, l := range lines {
		tok := l.tokens
		if tok[0] == "}" {
			if len(stack) == 0 {
				return m, fmt.Errorf("line %d: unexpected }", l.number)
			}
			stack = stack[:len(stack)-1]
			continue
		}
		opens := tok[len(tok)-1] == "{"
		if opens {
			tok = tok[:len(tok)-1]
		}
		if len(tok) == 0 {
			return m, fmt.Errorf("line %d: a block needs a keyword", l.number)
		}
		ident := ""
		if len(tok) >= 3 && tok[1] == "=" {
			ident, tok = tok[0], tok[2:]
		}
		if i := slices.Index(tok, "->"); i >= 0 {
			if i+1 < len(tok) {
				from := ""
				if i > 0 {
					from = tok[i-1]
				} else if c := top("container"); c != nil {
					from = fmt.Sprintf("#%d", c.comp)
				}
				relations = append(relations, relation{from, tok[i+1]})
			}
			if opens {
				stack = append(stack, dslBlock{kind: "other"})
			}
			continue
		}
		if len(stack) > 0 && stack[len(stack)-1].kind == "properties" {
			if len(tok) != 2 {
				return m, fmt.Errorf("line %d: a property needs a name and a value", l.number)
			}
			stack[len(stack)-1].props[tok[0]] = tok[1]
			continue
		}
		block := dslBlock{kind: strings.ToLower(tok[0]), comp: -1}
		if len(tok) > 1 {
			block.name = tok[1]
		}
		switch block.kind {
		case "workspace":
			block.props = workspace
			if block.name != "" {
				m.ID = Slug(block.name)
			}
		case "container":
			c := Component{ID: Slug(block.name), Name: Slug(block.name)}
			if ident != "" {
				c.ID = ident
			}
			if len(tok) > 2 {
				c.Description = tok[2]
			}
			if owner := top("group", "softwaresystem"); owner != nil {
				c.BoundedContext = Slug(owner.name)
			}
			block.comp = len(m.Components)
			block.props = map[string]string{}
			idents[c.ID] = block.comp
			props = append(props, block.props)
			m.Components = append(m.Components, c)
		case "description":
			if c := top("container"); c != nil && stack[len(stack)-1].kind == "container" {
				m.Components[c.comp].Description = block.name
			}
		case "properties":
			block.props = map[string]string{}
			if len(stack) > 0 && stack[len(stack)-1].props != nil {
				block.props = stack[len(stack)-1].props
			}
		case "softwaresystem", "group", "model":
		default:
			block.kind = "other"
		}
		if opens {
			stack = append(stack, block)
		}
	}
	if len(stack) != 0 {
		return m, fmt.Errorf("a %s block is not closed", stack[len(stack)-1].kind)
	}

	if v := workspace["asdlc.version"]; v != "" {
		m.Version = v
	}
	for _, key := range sortedKeys(workspace) {
		if id, ok := strings.CutPrefix(key, "asdlc.requirement."); ok {
			m.Requirements = append(m.Requirements, Requirement{ID: id, Text: workspace[key]})
		}
	}
	for i := range m.Components {
		if err := applyProperties(&m.Components[i], props[i]); err != nil {
			return m, err
		}
	}
	for _, r := range relations {
		from, ok := idents[r.from]
		if !ok {
			if _, err := fmt.Sscanf(r.from, "#%d", &from); err != nil {
				continue // the source is a person or a whole system
			}
		}
		dep := r.to
		if to, ok := idents[r.to]; ok {
			dep = m.Components[to].ID
		}
		if !slices.Contains(m.Components[from].DependsOn, dep) {
			m.Components[from].DependsOn = append(m.Components[from].DependsOn, dep)
		}
	}
	if len(m.Components) == 0 {
		return m, fmt.Errorf("the workspace has no containers")
	}
	return m, nil
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func splitList(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func applyProperties(c *Component, p map[string]string) error {
	for _, key := range sortedKeys(p) {
		v := p[key]
		name, ok := strings.CutPrefix(key, "asdlc.")
		if !ok {
			continue
		}
		head, rest, _ := strings.Cut(name, ".")
		switch head {
		case "type":
			c.Type = v
		case "bounded_context":
			c.BoundedContext = v
		case "owner_squad":
			c.OwnerSquad = v
		case "architect":
			c.Architect = v
		case "requirements":
			c.Requirements = splitList(v)
		case "nfr":
			category, target, _ := strings.Cut(v, ":")
			c.NFRs = append(c.NFRs, NFR{ID: rest, Category: strings.TrimSpace(category), Target: strings.TrimSpace(target)})
		case "exposes", "consumes":
			protocol, version, _ := strings.Cut(v, ":")
			i := Interface{ID: "IF-" + strings.ToUpper(rest), Name: rest, Protocol: protocol, Version: version}
			for _, spec := range splitList(p["asdlc.operations."+rest]) {
				op, err := parseOperation(spec)
				if err != nil {
					return fmt.Errorf("container %s: %w", c.ID, err)
				}
				i.Operations = append(i.Operations, op)
			}
			if head == "exposes" {
				c.Exposes = append(c.Exposes, i)
			} else {
				c.Consumes = append(c.Consumes, i)
			}
		case "operations": // read together with its interface
		default:
			return fmt.Errorf("container %s: unknown property %q", c.ID, key)
		}
	}
	return nil
}

type dslLine struct {
	number int
	tokens []string
}

// dslLines splits the DSL into tokenized lines, without comments.
func dslLines(src string) ([]dslLine, error) {
	var out []dslLine
	inComment := false
	for n, line := range strings.Split(src, "\n") {
		line = strings.TrimSpace(line)
		if inComment {
			_, after, found := strings.Cut(line, "*/")
			if !found {
				continue
			}
			line, inComment = strings.TrimSpace(after), false
		}
		if strings.HasPrefix(line, "/*") {
			_, after, found := strings.Cut(line, "*/")
			if !found {
				inComment = true
				continue
			}
			line = strings.TrimSpace(after)
		}
		if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
			continue
		}
		var tokens []string
		for line = strings.TrimSpace(line); line != ""; line = strings.TrimSpace(line) {
			if line[0] == '"' {
				end := strings.Index(line[1:], `"`)
				if end < 0 {
					return nil, fmt.Errorf("line %d: a quote is not closed", n+1)
				}
				tokens = append(tokens, line[1:end+1])
				line = line[end+2:]
				continue
			}
			end := strings.IndexAny(line, " \t")
			if end < 0 {
				end = len(line)
			}
			tokens = append(tokens, line[:end])
			line = line[end:]
		}
		out = append(out, dslLine{number: n + 1, tokens: tokens})
	}
	return out, nil
}
