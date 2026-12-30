package scaffold_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"path"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/m-ujaffer/asdlc-tui/internal/layer"
	"github.com/m-ujaffer/asdlc-tui/internal/spec"
	"github.com/m-ujaffer/asdlc-tui/internal/testkit"
)

// TestEveryCombination renders every component, language and framework that
// fit together. The other answers rotate, so that each is used with each stack.
func TestEveryCombination(t *testing.T) {
	c := testkit.Engine(t).Host.Catalog
	stacks := 0
	for _, component := range c.Options(spec.AxisComponent) {
		for _, language := range c.Compatible(spec.AxisLanguage, map[string]string{spec.AxisComponent: component.Value}) {
			pair := map[string]string{spec.AxisComponent: component.Value, spec.AxisLanguage: language.Value}
			frameworks := c.Compatible(spec.AxisFramework, pair)
			if len(frameworks) == 0 {
				t.Errorf("%s in %s has no framework choice", component.Value, language.Value)
			}
			for _, framework := range frameworks {
				stacks++
				t.Run(path.Join(component.Value, language.Value, framework.Value), func(t *testing.T) {
					t.Parallel()
					for i := range 12 {
						s := testkit.Spec()
						s.Component, s.Language, s.Framework = component.Value, language.Value, framework.Value
						s.Runtime = pick(c, spec.AxisRuntime, i)
						s.Quality.Tier = pick(c, spec.AxisTier, i/4)
						s.Quality.CI = pick(c, spec.AxisCI, i)
						s.Tower.Mode = pick(c, spec.AxisTower, i/4)
						s.Tower.URL, s.Repo.OwnerEmail = "https://tower.example.com", "owner@example.com"
						s.Quality.Observability = i%2 == 0
						s.Repo.License = spec.Licenses[i%3]
						checkRender(t, s)
					}
				})
			}
		}
	}
	if stacks < 60 {
		t.Errorf("only %d stacks were found", stacks)
	}
}

func TestCompleteStacks(t *testing.T) {
	c := testkit.Engine(t).Host.Catalog
	var got []string
	for _, component := range c.Values(spec.AxisComponent) {
		for _, language := range c.Compatible(spec.AxisLanguage, map[string]string{spec.AxisComponent: component}) {
			for _, f := range c.Compatible(spec.AxisFramework, map[string]string{spec.AxisComponent: component, spec.AxisLanguage: language.Value}) {
				if c.Maturity(component, language.Value, f.Value) == layer.Stable {
					got = append(got, component+" "+language.Value+" "+f.Value)
				}
			}
		}
	}
	slices.Sort(got)
	want := []string{
		"agent-service python langgraph", "api-service python fastapi", "mcp-server python mcp-sdk",
		"orchestrator python fastapi", "orchestrator python langgraph", "web-ui typescript react",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}

func pick(c *layer.Catalog, axis string, i int) string {
	v := c.Values(axis)
	return v[i%len(v)]
}

func checkRender(t *testing.T, s spec.Spec) {
	t.Helper()
	p, err := testkit.Engine(t).Plan(t.Context(), s, nil)
	if err != nil {
		t.Fatalf("%+v: %v", s.Selection(), err)
	}
	have := map[string]bool{}
	for _, f := range p.Files {
		have[f.Path] = true
		text := string(f.Content)
		if strings.Contains(text, "<no value>") || strings.Contains(f.Path, "__pkg__") || strings.Contains(f.Path, "__ext__") {
			t.Errorf("%v: %s has an unresolved value", s.Selection(), f.Path)
		}
		if err := parses(f.Path, f.Content); err != nil {
			t.Errorf("%v: %s: %v", s.Selection(), f.Path, err)
		}
	}
	for _, want := range []string{
		"CLAUDE.md", "AGENTS.md", "Makefile", "control-tower.yaml", ".claude/settings.json", ".claude/agents/security-auditor.md",
		".claude/skills/create-adr/SKILL.md", ".mcp.json", "lefthook.yml", "SECURITY.md", ".env.example", ".devcontainer/devcontainer.json",
		"docs/adr/0001-initial-architecture.md", "model/component-slice.yaml", "model/traceability.yaml",
	} {
		if !have[want] {
			t.Errorf("%v: %s is missing", s.Selection(), want)
		}
	}
}

func parses(name string, content []byte) error {
	switch path.Ext(name) {
	case ".json":
		if strings.HasPrefix(path.Base(name), "tsconfig") || strings.HasPrefix(name, ".devcontainer/") {
			return nil // these allow comments
		}
		var v any
		return json.Unmarshal(content, &v)
	case ".yaml", ".yml":
		if strings.Contains(name, "/templates/") {
			return nil // Helm templates are not YAML yet
		}
		dec := yaml.NewDecoder(bytes.NewReader(content))
		for {
			var v any
			if err := dec.Decode(&v); errors.Is(err, io.EOF) {
				return nil
			} else if err != nil {
				return err
			}
		}
	}
	return nil
}
