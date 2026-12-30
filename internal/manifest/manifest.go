// Package manifest reads and writes .asdlc-manifest.yaml, the record that
// audit, sync and register work from.
package manifest

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/m-ujaffer/asdlc-tui/internal/layer"
	"github.com/m-ujaffer/asdlc-tui/internal/plugin"
	"github.com/m-ujaffer/asdlc-tui/internal/spec"
	"github.com/m-ujaffer/asdlc-tui/internal/yamlx"
)

// File names.
const (
	File      = ".asdlc-manifest.yaml"
	TowerFile = "control-tower.yaml"
	Kind      = "RepositoryManifest"
	agentsDir = ".claude/agents/"
)

// Manifest is the repository's governance record.
type Manifest struct {
	yamlx.Header     `yaml:",inline"`
	ComponentID      string         `yaml:"component_id"`
	Domain           string         `yaml:"domain"`
	OwnerSquad       string         `yaml:"owner_squad"`
	AutonomyLevel    string         `yaml:"autonomy_level"`
	RegisteredAgents []string       `yaml:"registered_agents"`
	Policy           Policy         `yaml:"policy"`
	Template         Template       `yaml:"template"`
	Plugins          []plugin.Entry `yaml:"plugins"`
	ManagedFiles     []ManagedFile  `yaml:"managed_files"`
	Spec             spec.Spec      `yaml:"spec"`
}

// Policy identifies the governance files in force.
type Policy struct {
	Profile  string `yaml:"profile"`
	Version  string `yaml:"version"`
	Checksum string `yaml:"checksum"`
}

// Template records what rendered the repository.
type Template struct {
	ToolVersion string     `yaml:"tool_version"`
	Source      string     `yaml:"source"`
	Layers      []LayerRef `yaml:"layers"`
}

// LayerRef is one layer version.
type LayerRef struct {
	ID      string `yaml:"id"`
	Version string `yaml:"version"`
}

// ManagedFile is a governance file under drift detection.
type ManagedFile struct {
	Path   string `yaml:"path"`
	SHA256 string `yaml:"sha256"`
}

// Sum returns the hex SHA-256 of a file's content.
func Sum(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// Checksum is one digest over all managed files.
func Checksum(files []ManagedFile) string {
	var b strings.Builder
	for _, f := range files {
		b.WriteString(f.SHA256 + "  " + f.Path + "\n")
	}
	return "sha256:" + Sum([]byte(b.String()))
}

// New builds the manifest for a rendered repository.
func New(s spec.Spec, componentID, toolVersion, source string, layers []*layer.Layer, files []layer.File, plugins []plugin.Entry) *Manifest {
	m := &Manifest{
		Header: yamlx.NewHeader(Kind), ComponentID: componentID, Domain: s.Repo.Domain, OwnerSquad: s.Repo.OwnerSquad,
		AutonomyLevel: s.Tower.Autonomy, Template: Template{ToolVersion: toolVersion, Source: source},
		Plugins: append([]plugin.Entry{}, plugins...), Spec: s,
	}
	for _, l := range layers {
		m.Template.Layers = append(m.Template.Layers, LayerRef{l.ID, l.Version})
	}
	m.Policy = Policy{Profile: s.Tower.PolicyProfile, Version: layers[0].Version}
	contents := map[string][]byte{}
	for _, f := range files {
		if f.Managed {
			contents[f.Path] = f.Content
		}
	}
	m.SetManaged(contents)
	return m
}

// SetManaged records managed files, and derives the policy checksum and the
// agent list from them.
func (m *Manifest) SetManaged(contents map[string][]byte) {
	m.ManagedFiles, m.RegisteredAgents = []ManagedFile{}, []string{}
	for p, c := range contents {
		m.ManagedFiles = append(m.ManagedFiles, ManagedFile{p, Sum(c)})
		if name, ok := strings.CutPrefix(p, agentsDir); ok && strings.HasSuffix(name, ".md") {
			m.RegisteredAgents = append(m.RegisteredAgents, strings.TrimSuffix(name, ".md"))
		}
	}
	sort.Slice(m.ManagedFiles, func(i, j int) bool { return m.ManagedFiles[i].Path < m.ManagedFiles[j].Path })
	slices.Sort(m.RegisteredAgents)
	m.Policy.Checksum = Checksum(m.ManagedFiles)
}

// Bytes encodes the manifest.
func (m *Manifest) Bytes() []byte {
	return append([]byte("# Written by asdlc-init. Change it with `asdlc-init sync`, not by hand.\n"), yamlx.Marshal(m)...)
}

// Load reads and checks the manifest of a repository.
func Load(dir string) (*Manifest, error) {
	data, err := os.ReadFile(filepath.Join(dir, File))
	if err != nil {
		return nil, fmt.Errorf("%s is not an asdlc repository: %w", dir, err)
	}
	m := &Manifest{}
	if err := yamlx.DecodeStrict(data, m); err != nil {
		return nil, fmt.Errorf("%s: %w", File, err)
	}
	if err := m.Check(Kind); err != nil {
		return nil, fmt.Errorf("%s: %w", File, err)
	}
	for _, f := range m.ManagedFiles {
		if err := layer.SafePath(f.Path); err != nil {
			return nil, fmt.Errorf("%s: %w", File, err)
		}
	}
	return m, nil
}
