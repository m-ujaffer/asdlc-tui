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

	"github.com/m-ujaffer/asdlc-tui/internal/harness"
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
						cluster := map[string]string{spec.AxisComponent: s.Component, spec.AxisRuntime: s.Runtime}
						s.Kubernetes.Platform = pickFrom(c.Compatible(spec.AxisPlatform, cluster), i)
						s.Kubernetes.Delivery = pickFrom(c.Compatible(spec.AxisDelivery, cluster), i/2)
						if s.Kubernetes.Delivery == spec.DeliveryArgoCD {
							s.Kubernetes.RepoURL = "https://git.example.com/team/app.git"
						}
						s.Quality.Tier = pick(c, spec.AxisTier, i/4)
						s.Quality.CI = pick(c, spec.AxisCI, i)
						s.Tower.Mode = pick(c, spec.AxisTower, i/4)
						if i%3 == 0 {
							s.Registry = "registry.example.com/team"
						}
						s.Tower.URL, s.Repo.OwnerEmail = "https://tower.example.com", "owner@example.com"
						s.Quality.Observability = i%2 == 0
						s.Repo.License = spec.Licenses[i%3]
						s.Harnesses = harness.IDs()[i%6:]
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

func pickFrom(options []layer.Option, i int) string { return options[i%len(options)].Value }

// TestEveryPlatform renders each Kubernetes platform with each delivery and CI.
func TestEveryPlatform(t *testing.T) {
	e := testkit.Engine(t)
	c := e.Host.Catalog
	service := map[string]string{spec.AxisComponent: "api-service", spec.AxisRuntime: "containerized-k8s"}
	platforms := c.Compatible(spec.AxisPlatform, service)
	if len(platforms) != 5 {
		t.Errorf("got platforms %v", platforms)
	}
	for _, platform := range platforms {
		for _, delivery := range c.Compatible(spec.AxisDelivery, service) {
			for _, ci := range c.Values(spec.AxisCI) {
				s := testkit.Spec()
				s.Component, s.Quality.CI = "api-service", ci
				s.Registry = "registry.example.com/team"
				s.Kubernetes = spec.Kubernetes{Platform: platform.Value, Delivery: delivery.Value, RepoURL: "https://git.example.com/team/app.git"}
				checkRender(t, s)
			}
		}
	}
}

func TestPlatformFiles(t *testing.T) {
	s := testkit.Spec()
	s.Kubernetes = spec.Kubernetes{Platform: "openshift", Delivery: "argocd", RepoURL: "https://git.example.com/team/app.git"}
	s.Quality.CI = "jenkins"
	for _, c := range []struct {
		ci, path, want string
	}{
		{"jenkins", "Jenkinsfile", "kubernetes {"},
		{"jenkins", "docs/pull_request_template.md", "Rollback Plan"},
		{"jenkins", "CODEOWNERS", "/infra/ @acme-architect"},
		{"tekton", ".tekton/ci.yaml", "SETFCAP"},
		{"tekton", "infra/helm/values-openshift.yaml", "runAsUser: null"},
		{"tekton", "infra/argocd/project.yaml", "route.openshift.io"},
		{"tekton", "infra/argocd/dev/application.yaml", "automated:"},
		{"tekton", "infra/argocd/prod/application.yaml", "env/prod/values.yaml"},
	} {
		s.Quality.CI = c.ci
		if got := planned(t, s)[c.path]; !strings.Contains(got, c.want) {
			t.Errorf("%s does not contain %q:\n%s", c.path, c.want, got)
		}
	}
	files := planned(t, s)
	if strings.Contains(files["infra/argocd/prod/application.yaml"], "automated:") {
		t.Error("production must wait for a person")
	}
	if _, ok := files["infra/helm/values-gke.yaml"]; ok {
		t.Error("the values of another platform were written")
	}

	// A spec from before these choices existed gets the defaults.
	s.Kubernetes = spec.Kubernetes{}
	if _, ok := planned(t, s)["infra/helm/values-generic.yaml"]; !ok {
		t.Error("a spec without a platform must use any Kubernetes")
	}
	s.Runtime = "cloud-managed"
	for path := range planned(t, s) {
		if strings.HasPrefix(path, "infra/helm") || strings.HasPrefix(path, "infra/argocd") {
			t.Errorf("%s is not for a managed cloud service", path)
		}
	}
	s.Kubernetes.Platform = "gke"
	if _, err := testkit.Engine(t).Plan(t.Context(), s, nil); err == nil || !strings.Contains(err.Error(), "does not support runtime") {
		t.Errorf("got %v", err)
	}
}

func TestRegistry(t *testing.T) {
	files := map[string]string{
		"github-actions": ".github/workflows/ci.yml", "gitlab-ci": ".gitlab-ci.yml", "azure-devops": "azure-pipelines.yml",
		"jenkins": "Jenkinsfile", "tekton": ".tekton/ci.yaml",
	}
	const script = "scripts/ci/push_image.sh"
	for ci, path := range files {
		for _, tier := range []string{"poc", "enterprise-prod"} {
			s := testkit.Spec()
			s.Quality.CI, s.Quality.Tier = ci, tier
			if got := planned(t, s); strings.Contains(got[path], script) || got[script] != "" {
				t.Errorf("%s %s pushes without a registry", ci, tier)
			}
			s.Registry = "registry.example.com:5000/team"
			got := planned(t, s)
			if !strings.Contains(got[path], script) || !strings.Contains(got[path], "build --") ||
				!strings.Contains(got[script], "target=registry.example.com:5000/team/demo-agent") ||
				!strings.Contains(got["infra/helm/values.yaml"], "repository: registry.example.com:5000/team/demo-agent") {
				t.Errorf("%s %s does not build and push:\n%s", ci, tier, got[path])
			}
			if strings.Contains(got[path], "trivy") != (tier == "enterprise-prod") {
				t.Errorf("%s %s: unexpected scan", ci, tier)
			}
			s.Component, s.Framework = "shared-lib", ""
			if got := planned(t, s); strings.Contains(got[path], script) || got[script] != "" {
				t.Errorf("%s: a library has no image to push", ci)
			}
		}
	}
}

func planned(t *testing.T, s spec.Spec) map[string]string {
	t.Helper()
	p, err := testkit.Engine(t).Plan(t.Context(), s, nil)
	testkit.Must(t, p, err)
	out := map[string]string{}
	for _, f := range p.Files {
		out[f.Path] = string(f.Content)
	}
	return out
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
	want := []string{
		"AGENTS.md", "Makefile", "control-tower.yaml", ".agents/hooks/guard.py", "lefthook.yml", "SECURITY.md", ".env.example",
		".devcontainer/devcontainer.json", "docs/adr/0001-initial-architecture.md", "model/component-slice.yaml", "model/traceability.yaml",
	}
	for _, home := range harness.Homes(s.Harnesses) {
		want = append(want, home+"/rules/testing.md", home+"/skills/create-adr/SKILL.md")
	}
	for _, id := range s.Harnesses {
		h, _ := harness.Get(id)
		want = append(want, h.Config)
	}
	for _, want := range want {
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
