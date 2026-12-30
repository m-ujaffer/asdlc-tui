// Package model defines the canonical system model, the importers that produce
// it, and the component slice written into generated repositories.
package model

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/m-ujaffer/asdlc-tui/internal/spec"
	"github.com/m-ujaffer/asdlc-tui/internal/yamlx"
)

// Document kinds.
const (
	KindSystemModel  = "SystemModel"
	KindSlice        = "ComponentSlice"
	KindTraceability = "Traceability"
)

// Protocols an interface may use, with the extension of their contract file.
var Protocols = map[string]string{
	"openapi":    ".openapi.yaml",
	"asyncapi":   ".asyncapi.yaml",
	"jsonschema": ".schema.json",
	"protobuf":   ".proto",
}

// SystemModel is the canonical form every importer converts to.
type SystemModel struct {
	yamlx.Header `yaml:",inline"`
	ID           string        `yaml:"id" json:"id"`
	Version      string        `yaml:"version" json:"version"`
	Requirements []Requirement `yaml:"requirements,omitempty" json:"requirements,omitempty"`
	Components   []Component   `yaml:"components" json:"components"`
}

// Requirement is one system requirement.
type Requirement struct {
	ID   string `yaml:"id" json:"id"`
	Text string `yaml:"text" json:"text"`
}

// Component is one deployable element of the system.
type Component struct {
	ID               string       `yaml:"id" json:"id"`
	Name             string       `yaml:"name,omitempty" json:"name,omitempty"`
	Description      string       `yaml:"description,omitempty" json:"description,omitempty"`
	Type             string       `yaml:"type,omitempty" json:"type,omitempty"`
	BoundedContext   string       `yaml:"bounded_context,omitempty" json:"bounded_context,omitempty"`
	OwnerSquad       string       `yaml:"owner_squad,omitempty" json:"owner_squad,omitempty"`
	Architect        string       `yaml:"architect,omitempty" json:"architect,omitempty"`
	Requirements     []string     `yaml:"requirements,omitempty" json:"requirements,omitempty"`
	DependsOn        []string     `yaml:"depends_on,omitempty" json:"depends_on,omitempty"`
	NFRs             []NFR        `yaml:"nfrs,omitempty" json:"nfrs,omitempty"`
	StateTransitions []Transition `yaml:"state_transitions,omitempty" json:"state_transitions,omitempty"`
	Exposes          []Interface  `yaml:"exposes,omitempty" json:"exposes,omitempty"`
	Consumes         []Interface  `yaml:"consumes,omitempty" json:"consumes,omitempty"`
}

// NFR is a non-functional requirement.
type NFR struct {
	ID       string `yaml:"id" json:"id"`
	Category string `yaml:"category" json:"category"`
	Target   string `yaml:"target" json:"target"`
}

// Transition is an allowed state change.
type Transition struct {
	From    string `yaml:"from" json:"from"`
	To      string `yaml:"to" json:"to"`
	Trigger string `yaml:"trigger" json:"trigger"`
}

// Interface is a port the component exposes or consumes.
type Interface struct {
	ID          string      `yaml:"id" json:"id"`
	Name        string      `yaml:"name" json:"name"`
	Protocol    string      `yaml:"protocol" json:"protocol"`
	Version     string      `yaml:"version,omitempty" json:"version,omitempty"`
	Provider    string      `yaml:"provider,omitempty" json:"provider,omitempty"`
	Operations  []Operation `yaml:"operations,omitempty" json:"operations,omitempty"`
	ContractRef string      `yaml:"contract_ref,omitempty" json:"contract_ref,omitempty"`
	// Contract is the contract file content, loaded from ContractRef.
	Contract string `yaml:"contract,omitempty" json:"contract,omitempty"`
}

// Operation is one HTTP operation of an interface.
type Operation struct {
	ID     string `yaml:"id" json:"id"`
	Method string `yaml:"method" json:"method"`
	Path   string `yaml:"path" json:"path"`
}

// ContractFile is the file name under model/contracts.
func (i Interface) ContractFile() string { return i.Name + Protocols[i.Protocol] }

var (
	idRe     = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]*$`)
	pathRe   = regexp.MustCompile(`^(/([A-Za-z0-9_.~-]+|\{[A-Za-z_][A-Za-z0-9_]*\}))+$`)
	methods  = []string{"GET", "POST", "PUT", "PATCH", "DELETE"}
	identRe  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)
	camelRe  = regexp.MustCompile(`([a-z0-9])([A-Z])`)
)

// Slug turns a free-form model name into a repository-safe name.
func Slug(v string) string {
	v = camelRe.ReplaceAllString(v, "$1-$2")
	return strings.Trim(nonAlnum.ReplaceAllString(strings.ToLower(v), "-"), "-")
}

// Validate checks identifiers and references. Model values end up in file
// names and source code, so the accepted characters are narrow.
func (m *SystemModel) Validate() error {
	if err := m.Check(KindSystemModel); err != nil {
		return err
	}
	if !idRe.MatchString(m.ID) || m.Version == "" {
		return fmt.Errorf("the model needs an id and a version")
	}
	reqs := map[string]bool{}
	for _, r := range m.Requirements {
		if !idRe.MatchString(r.ID) || reqs[r.ID] {
			return fmt.Errorf("requirement id %q is missing, repeated or not an identifier", r.ID)
		}
		reqs[r.ID] = true
	}
	seen := map[string]bool{}
	for _, c := range m.Components {
		if !idRe.MatchString(c.ID) || seen[c.ID] {
			return fmt.Errorf("component id %q is missing, repeated or not an identifier", c.ID)
		}
		seen[c.ID] = true
		for _, r := range c.Requirements {
			if !reqs[r] {
				return fmt.Errorf("component %s refers to unknown requirement %q", c.ID, r)
			}
		}
		names := map[string]bool{}
		for _, i := range slices.Concat(c.Exposes, c.Consumes) {
			if err := i.validate(); err != nil {
				return fmt.Errorf("component %s: %w", c.ID, err)
			}
			if names[i.Name] {
				return fmt.Errorf("component %s: interface name %q is repeated", c.ID, i.Name)
			}
			names[i.Name] = true
		}
	}
	return nil
}

func (i Interface) validate() error {
	if !idRe.MatchString(i.ID) {
		return fmt.Errorf("interface id %q is not an identifier", i.ID)
	}
	if err := spec.ValidateName(i.Name); err != nil {
		return fmt.Errorf("interface %s name: %w", i.ID, err)
	}
	if _, ok := Protocols[i.Protocol]; !ok {
		return fmt.Errorf("interface %s has unknown protocol %q", i.ID, i.Protocol)
	}
	for _, op := range i.Operations {
		if !identRe.MatchString(op.ID) || !slices.Contains(methods, op.Method) || !pathRe.MatchString(op.Path) {
			return fmt.Errorf("interface %s has an invalid operation %q (%s %s)", i.ID, op.ID, op.Method, op.Path)
		}
	}
	return nil
}

// Find returns a component by id.
func (m *SystemModel) Find(id string) (Component, error) {
	var ids []string
	for _, c := range m.Components {
		if c.ID == id {
			return c, nil
		}
		ids = append(ids, c.ID)
	}
	return Component{}, fmt.Errorf("component %q is not in the model. It has: %s", id, strings.Join(ids, ", "))
}

// Binding ties a scaffold to one component of an imported model.
type Binding struct {
	Model     SystemModel
	Component Component
	Format    string
	SHA256    string
}

// Bind selects a component.
func Bind(m SystemModel, format string, raw []byte, componentID string) (*Binding, error) {
	c, err := m.Find(componentID)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	return &Binding{Model: m, Component: c, Format: format, SHA256: hex.EncodeToString(sum[:])}, nil
}

// Locks returns the spec fields that the model governs.
func (b *Binding) Locks() spec.Locks {
	locks := spec.Locks{}
	if b == nil {
		return locks
	}
	c := b.Component
	name := c.Name
	if name == "" {
		name = c.ID
	}
	for field, value := range map[string]string{
		"repo.name":        Slug(name),
		"repo.description": strings.Join(strings.Fields(c.Description), " "),
		"repo.domain":      Slug(c.BoundedContext),
		"repo.owner_squad": Slug(c.OwnerSquad),
		"repo.architect":   c.Architect,
		"component":        c.Type,
	} {
		if value != "" {
			locks[field] = value
		}
	}
	return locks
}

// Slice is the frozen reference written to model/component-slice.yaml.
type Slice struct {
	yamlx.Header     `yaml:",inline"`
	Source           Source           `yaml:"source" json:"source"`
	Component        SliceComponent   `yaml:"component" json:"component"`
	ElementIDs       []string         `yaml:"element_ids" json:"element_ids"`
	Requirements     []Requirement    `yaml:"requirements" json:"requirements"`
	NFRs             []NFR            `yaml:"nfrs" json:"nfrs"`
	Exposes          []SliceInterface `yaml:"exposes" json:"exposes"`
	Consumes         []SliceInterface `yaml:"consumes" json:"consumes"`
	DependsOn        []string         `yaml:"depends_on" json:"depends_on"`
	StateTransitions []Transition     `yaml:"state_transitions" json:"state_transitions"`
}

// Source identifies the upstream model.
type Source struct {
	ModelID string `yaml:"model_id" json:"model_id"`
	Version string `yaml:"version" json:"version"`
	Format  string `yaml:"format" json:"format"`
	SHA256  string `yaml:"sha256" json:"sha256"`
}

// SliceComponent is the component identity inside a slice.
type SliceComponent struct {
	ID             string `yaml:"id" json:"id"`
	Name           string `yaml:"name" json:"name"`
	BoundedContext string `yaml:"bounded_context" json:"bounded_context"`
	Type           string `yaml:"type" json:"type"`
}

// SliceInterface is an interface that points at its contract file.
type SliceInterface struct {
	ID         string      `yaml:"id" json:"id"`
	Name       string      `yaml:"name" json:"name"`
	Protocol   string      `yaml:"protocol" json:"protocol"`
	Version    string      `yaml:"version" json:"version"`
	Provider   string      `yaml:"provider,omitempty" json:"provider,omitempty"`
	Contract   string      `yaml:"contract" json:"contract"`
	Operations []Operation `yaml:"operations,omitempty" json:"operations,omitempty"`
}

// Contract is one file under model/contracts that came from the model.
type Contract struct {
	File    string
	Content string
}

// NewSlice freezes the model for a repository. A nil binding gives a local
// slice, with the platform requirement every repository starts from.
func NewSlice(s spec.Spec, b *Binding) Slice {
	out := Slice{
		Header: yamlx.NewHeader(KindSlice),
		Source: Source{ModelID: "local", Version: "0.1.0", Format: "local"},
		Component: SliceComponent{
			ID: s.Repo.Name, Name: s.Repo.Name, BoundedContext: s.Repo.Domain, Type: s.Component,
		},
		ElementIDs: []string{s.Repo.Name}, Requirements: []Requirement{}, NFRs: []NFR{},
		Exposes: []SliceInterface{}, Consumes: []SliceInterface{}, DependsOn: []string{}, StateTransitions: []Transition{},
	}
	if b == nil {
		return out
	}
	c := b.Component
	out.Source = Source{ModelID: b.Model.ID, Version: b.Model.Version, Format: b.Format, SHA256: b.SHA256}
	out.Component.ID = c.ID
	out.ElementIDs = []string{c.ID}
	for _, r := range b.Model.Requirements {
		if slices.Contains(c.Requirements, r.ID) {
			out.Requirements = append(out.Requirements, r)
		}
	}
	out.NFRs = append(out.NFRs, c.NFRs...)
	out.DependsOn = append(out.DependsOn, c.DependsOn...)
	out.StateTransitions = append(out.StateTransitions, c.StateTransitions...)
	convert := func(in []Interface) []SliceInterface {
		list := []SliceInterface{}
		for _, i := range in {
			out.ElementIDs = append(out.ElementIDs, i.ID)
			list = append(list, SliceInterface{
				ID: i.ID, Name: i.Name, Protocol: i.Protocol, Version: i.Version, Provider: i.Provider,
				Contract: path.Join("contracts", i.ContractFile()), Operations: i.Operations,
			})
		}
		return list
	}
	out.Exposes = convert(c.Exposes)
	out.Consumes = convert(c.Consumes)
	for _, n := range c.NFRs {
		out.ElementIDs = append(out.ElementIDs, n.ID)
	}
	return out
}

// Traceability maps requirements to elements, code and tests.
type Traceability struct {
	yamlx.Header `yaml:",inline"`
	Links        []Link `yaml:"links" json:"links"`
}

// Link statuses.
const (
	StatusPlanned  = "planned"
	StatusVerified = "verified"
)

// Link is one traceability row.
type Link struct {
	RequirementID  string `yaml:"requirement_id" json:"requirement_id"`
	ModelElementID string `yaml:"model_element_id" json:"model_element_id"`
	SourcePath     string `yaml:"source_path" json:"source_path"`
	TestCaseID     string `yaml:"test_case_id" json:"test_case_id"`
	Status         string `yaml:"status" json:"status"`
}

// Contracts returns the contract files for the bound component. An interface
// without a contract gets a skeleton built from its operations.
func (b *Binding) Contracts() []Contract {
	if b == nil {
		return nil
	}
	var out []Contract
	for _, i := range slices.Concat(b.Component.Exposes, b.Component.Consumes) {
		content := i.Contract
		if content == "" {
			content = i.skeleton()
		}
		out = append(out, Contract{File: i.ContractFile(), Content: content})
	}
	return out
}

func (i Interface) skeleton() string {
	version := i.Version
	if version == "" {
		version = "0.1.0"
	}
	switch i.Protocol {
	case "openapi":
		paths := map[string]map[string]any{}
		for _, op := range i.Operations {
			if paths[op.Path] == nil {
				paths[op.Path] = map[string]any{}
			}
			body := map[string]any{
				"operationId": op.ID,
				"responses":   map[string]any{"200": map[string]any{"description": "Success"}},
			}
			var params []any
			for _, seg := range strings.Split(op.Path, "/") {
				if strings.HasPrefix(seg, "{") {
					params = append(params, map[string]any{
						"name": strings.Trim(seg, "{}"), "in": "path", "required": true,
						"schema": map[string]any{"type": "string"},
					})
				}
			}
			if params != nil {
				body["parameters"] = params
			}
			paths[op.Path][strings.ToLower(op.Method)] = body
		}
		return string(yamlx.Marshal(map[string]any{
			"openapi": "3.1.0", "info": map[string]any{"title": i.Name, "version": version}, "paths": paths,
		}))
	case "asyncapi":
		return string(yamlx.Marshal(map[string]any{
			"asyncapi": "3.0.0", "info": map[string]any{"title": i.Name, "version": version}, "channels": map[string]any{},
		}))
	case "jsonschema":
		return fmt.Sprintf("{\n  \"$schema\": \"https://json-schema.org/draft/2020-12/schema\",\n  \"title\": %q,\n  \"type\": \"object\"\n}\n", i.Name)
	default:
		return fmt.Sprintf("syntax = \"proto3\";\n\npackage %s.v1;\n", strings.ReplaceAll(i.Name, "-", "_"))
	}
}
