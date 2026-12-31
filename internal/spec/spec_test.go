package spec

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type catalog struct{ err error }

func (catalog) Values(axis string) []string { return []string{Default().Selection()[axis], "other"} }
func (c catalog) Supports(map[string]string) error {
	return c.err
}

func valid() Spec {
	s := Default()
	s.Framework = "other"
	s.Repo = Repo{
		Name: "demo-agent", Description: "Answers questions", Domain: "support", OwnerSquad: "platform", Architect: "@acme-architect",
		ProjectKey: "DEMO", License: "mit", CodeOwners: []string{"@acme/platform", "a@example.com"},
	}
	return s
}

func TestParseAndLoad(t *testing.T) {
	good := "api_version: asdlc.dev/v1\nkind: ScaffoldSpec\nlanguage: go\n"
	path := filepath.Join(t.TempDir(), "spec.yaml")
	if err := os.WriteFile(path, []byte(good), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil || s.Language != "go" || s.Quality.Coverage != EnterpriseCoverage {
		t.Fatalf("got %+v, %v", s, err)
	}
	if _, err := Load(path + "x"); err == nil {
		t.Error("a missing file was accepted")
	}
	for _, bad := range []string{"language: go\n", good + "unknown: 1\n"} {
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil || !strings.Contains(err.Error(), path) {
			t.Errorf("%q gave %v", bad, err)
		}
	}
}

func TestFieldValidators(t *testing.T) {
	email := func(mode string) func(string) error { return func(v string) error { return ValidateEmail(mode, v) } }
	for name, c := range map[string]struct {
		check     func(string) error
		good, bad []string
	}{
		"name":    {ValidateName, []string{"abc", "a1-b2"}, []string{"", "ab", "A-b", "a--b", "a-", "1ab", strings.Repeat("a", 64), "a/b"}},
		"text":    {ValidateText, []string{"One sentence."}, []string{"", "  ", "a\nb", "a\x7f", strings.Repeat("a", 201)}},
		"project": {ValidateProjectKey, []string{"RISK", "A1"}, []string{"", "A", "risk", "TOOLONGKEY1"}},
		"owners":  {ValidateOwners, []string{"@a, @b/c d@example.com"}, []string{"", " , ", "@a, nobody"}},
		"url": {ValidateTowerURL, []string{"https://t.example.com", "http://localhost:8000", "http://127.0.0.1"},
			[]string{"", "t.example.com", "http://t.example.com", "https://u:p@t.example.com", "ftp://localhost", "http://[::1"}},
		"email":         {email("gitops-only"), []string{"", "a@b.co"}, []string{"a"}},
		"tower's email": {email(TowerConnected), []string{"a@b.co"}, []string{"", "a@b"}},
	} {
		for _, v := range c.good {
			if err := c.check(v); err != nil {
				t.Errorf("%s: %q was refused: %v", name, v, err)
			}
		}
		for _, v := range c.bad {
			if c.check(v) == nil {
				t.Errorf("%s: %q was accepted", name, v)
			}
		}
	}
}

func TestValidateRepoURL(t *testing.T) {
	for _, v := range []string{"https://git.example.com/team/app.git", "ssh://git@git.example.com/team/app.git", "git@git.example.com:team/app.git"} {
		if err := ValidateRepoURL(v); err != nil {
			t.Errorf("%s: %v", v, err)
		}
	}
	for _, v := range []string{"", "app", "http://git.example.com/team/app.git", "https://git.example.com/", "https://token@git.example.com/a/b", "ssh://u:p@git.example.com/a/b", "https://[bad"} {
		if ValidateRepoURL(v) == nil {
			t.Errorf("%q was accepted", v)
		}
	}
	s := valid()
	s.Kubernetes.Delivery = DeliveryArgoCD
	if err := s.Validate(catalog{}); err == nil || !strings.Contains(err.Error(), "kubernetes.repo_url") {
		t.Errorf("got %v", err)
	}
}

func TestValidateRegistry(t *testing.T) {
	for _, v := range []string{"", "ghcr.io/acme", "localhost:5000", "registry.example.com:8443/a/b_c-d", "me-central1-docker.pkg.dev/my-project/images", "ocir.me-jeddah-1.oci.oraclecloud.com/ns"} {
		if err := ValidateRegistry(v); err != nil {
			t.Errorf("%s: %v", v, err)
		}
	}
	for _, v := range []string{"acme", "https://ghcr.io/acme", "ghcr.io/Acme", "ghcr.io/acme:1", "ghcr.io/acme/", "ghcr.io/a$(x)", "ghcr.io/a b"} {
		if ValidateRegistry(v) == nil {
			t.Errorf("%q was accepted", v)
		}
	}
}

func TestValidateCoverage(t *testing.T) {
	for _, c := range []struct {
		tier  string
		value int
		ok    bool
	}{{EnterpriseTier, 80, true}, {EnterpriseTier, 79, false}, {"poc", 0, true}, {"poc", -1, false}, {"poc", 101, false}} {
		if got := ValidateCoverage(c.tier, c.value) == nil; got != c.ok {
			t.Errorf("%s at %d: accepted is %v", c.tier, c.value, got)
		}
	}
}

func TestValidate(t *testing.T) {
	if err := valid().Validate(catalog{}); err != nil {
		t.Fatal(err)
	}
	if err := valid().Validate(catalog{errors.New("does not fit")}); err == nil || !strings.Contains(err.Error(), "combination: does not fit") {
		t.Errorf("got %v", err)
	}
	s := valid()
	s.Language, s.Tower.Mode, s.Tower.RiskTier = "cobol", TowerConnected, "extreme"
	err := s.Validate(catalog{errors.New("must not be asked")})
	for _, want := range []string{"language: ", "tower.url: ", "repo.owner_email: ", "tower.risk_tier: "} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q is missing in %v", want, err)
		}
	}
	if strings.Contains(err.Error(), "must not be asked") {
		t.Error("the combination was checked although a value is unknown")
	}
}

func TestLocks(t *testing.T) {
	l := Locks{"repo.name": "from-model", "component": "web-ui", "not.a.field": "x"}
	if !l.Has("component") || l.Has("language") || !slices.IsSorted(l.Fields()) {
		t.Error("unexpected lock fields")
	}
	s := valid()
	s.Component = "mcp-server"
	err := l.Conflicts(s, Default())
	if err == nil || !strings.Contains(err.Error(), "repo.name") || !strings.Contains(err.Error(), "component") {
		t.Errorf("got %v", err)
	}
	l.Apply(&s)
	if s.Repo.Name != "from-model" || s.Component != "web-ui" {
		t.Errorf("locks were not applied: %+v", s)
	}
	if err := l.Conflicts(s, Default()); err != nil {
		t.Error(err)
	}
	if err := l.Conflicts(Default(), Default()); err != nil {
		t.Errorf("a default value is not a conflict: %v", err)
	}
}

func TestValidateHarnesses(t *testing.T) {
	for want, ids := range map[string][]string{
		"": {"claude-code", "opencode"}, "at least one": {}, "is not one of": {"vim"}, "listed twice": {"codex", "codex"},
	} {
		if err := ValidateHarnesses(ids); (want == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%v: got %v, want %q", ids, err, want)
		}
	}
	if s := Default(); !s.HasHarness("claude-code") || s.HasHarness("codex") {
		t.Errorf("unexpected default %v", s.Harnesses)
	}
}
