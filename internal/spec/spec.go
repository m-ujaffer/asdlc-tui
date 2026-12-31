// Package spec defines the scaffold request: every answer the wizard collects,
// and the same document that --config reads.
package spec

import (
	"fmt"
	"net/url"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/m-ujaffer/asdlc-tui/internal/harness"
	"github.com/m-ujaffer/asdlc-tui/internal/yamlx"
)

// Kind is the document kind of a scaffold spec.
const Kind = "ScaffoldSpec"

// Axis names. A layer is selected by a value on one of these.
const (
	AxisLanguage  = "language"
	AxisComponent = "component"
	AxisFramework = "framework"
	AxisRuntime   = "runtime"
	AxisPlatform  = "platform"
	AxisDelivery  = "delivery"
	AxisTier      = "tier"
	AxisCI        = "ci"
	AxisTower     = "tower"
)

// Axes lists every selectable axis in wizard order.
var Axes = []string{AxisComponent, AxisLanguage, AxisFramework, AxisRuntime, AxisPlatform, AxisDelivery, AxisTier, AxisCI, AxisTower}

// Closed sets. Unlike axes, plugins cannot extend these.
var (
	Licenses     = []string{"internal-proprietary", "apache-2.0", "mit"}
	Environments = []string{"dev", "staging", "prod"}
	Autonomies   = []string{"supervised", "bounded-autonomous", "read-only"}
	Policies     = []string{"standard", "regulated", "experimental"}
	RiskTiers    = []string{"low", "medium", "high"}
)

// DeliveryArgoCD is the only delivery that needs a repository URL.
const DeliveryArgoCD = "argocd"

// TowerConnected is the only tower mode that needs a URL.
const TowerConnected = "connected"

// EnterpriseTier requires at least EnterpriseCoverage percent coverage.
const (
	EnterpriseTier     = "enterprise-prod"
	EnterpriseCoverage = 80
)

// Spec is a complete scaffold request.
type Spec struct {
	yamlx.Header `yaml:",inline"`
	Repo         Repo       `yaml:"repo" json:"repo"`
	Component    string     `yaml:"component" json:"component"`
	Language     string     `yaml:"language" json:"language"`
	Framework    string     `yaml:"framework" json:"framework"`
	Runtime      string     `yaml:"runtime" json:"runtime"`
	Kubernetes   Kubernetes `yaml:"kubernetes" json:"kubernetes"`
	Registry     string     `yaml:"registry" json:"registry"`   // host and path, without the image name
	Harnesses    []string   `yaml:"harnesses" json:"harnesses"` // coding agents the repository is set up for
	Quality      Quality    `yaml:"quality" json:"quality"`
	Tower        Tower      `yaml:"tower" json:"tower"`
}

// Kubernetes is the cluster section. Both choices are "none" for a component
// that does not run on Kubernetes.
type Kubernetes struct {
	Platform string `yaml:"platform" json:"platform"`
	Delivery string `yaml:"delivery" json:"delivery"`
	RepoURL  string `yaml:"repo_url" json:"repo_url"`
}

// Repo is the identity and ownership section.
type Repo struct {
	Name        string   `yaml:"name" json:"name"`
	Description string   `yaml:"description" json:"description"`
	Domain      string   `yaml:"domain" json:"domain"`
	OwnerSquad  string   `yaml:"owner_squad" json:"owner_squad"`
	OwnerEmail  string   `yaml:"owner_email" json:"owner_email"`
	Architect   string   `yaml:"architect" json:"architect"`
	ProjectKey  string   `yaml:"project_key" json:"project_key"`
	License     string   `yaml:"license" json:"license"`
	CodeOwners  []string `yaml:"code_owners" json:"code_owners"`
}

// Quality is the security, quality and observability profile.
type Quality struct {
	Tier          string `yaml:"tier" json:"tier"`
	CI            string `yaml:"ci" json:"ci"`
	Coverage      int    `yaml:"coverage" json:"coverage"`
	Observability bool   `yaml:"observability" json:"observability"`
}

// Tower is the Control Tower integration section.
type Tower struct {
	Mode          string `yaml:"mode" json:"mode"`
	URL           string `yaml:"url" json:"url"`
	Environment   string `yaml:"environment" json:"environment"`
	RiskTier      string `yaml:"risk_tier" json:"risk_tier"`
	PolicyProfile string `yaml:"policy_profile" json:"policy_profile"`
	Autonomy      string `yaml:"autonomy" json:"autonomy"`
}

// Default returns the starting point for the wizard and for --config files
// that leave fields out.
func Default() Spec {
	return Spec{
		Header:    yamlx.NewHeader(Kind),
		Repo:      Repo{License: "internal-proprietary"},
		Component: "agent-service",
		Language:  "python",
		Runtime:   "containerized-k8s",
		Harnesses: []string{harness.ClaudeCode},
		Quality:   Quality{Tier: EnterpriseTier, CI: "github-actions", Coverage: EnterpriseCoverage, Observability: true},
		Tower:     Tower{Mode: "gitops-only", Environment: "dev", RiskTier: "medium", PolicyProfile: "standard", Autonomy: "supervised"},
	}
}

// Parse decodes a spec over the defaults.
func Parse(data []byte) (Spec, error) {
	s := Default()
	s.Header = yamlx.Header{}
	if err := yamlx.DecodeStrict(data, &s); err != nil {
		return Spec{}, err
	}
	return s, s.Check(Kind)
}

// Load reads a spec file.
func Load(path string) (Spec, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Spec{}, err
	}
	s, err := Parse(data)
	if err != nil {
		return Spec{}, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

// Selection returns the chosen value on every axis.
func (s Spec) Selection() map[string]string {
	return map[string]string{
		AxisLanguage:  s.Language,
		AxisComponent: s.Component,
		AxisFramework: s.Framework,
		AxisRuntime:   s.Runtime,
		AxisPlatform:  s.Kubernetes.Platform,
		AxisDelivery:  s.Kubernetes.Delivery,
		AxisTier:      s.Quality.Tier,
		AxisCI:        s.Quality.CI,
		AxisTower:     s.Tower.Mode,
	}
}

// Catalog answers which axis values exist. The layer catalog implements it.
type Catalog interface {
	Values(axis string) []string
	Supports(selection map[string]string) error
}

var (
	nameRe    = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
	projectRe = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,9}$`)
	emailRe   = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
	gitSSHRe  = regexp.MustCompile(`^[A-Za-z0-9._-]+@[A-Za-z0-9.-]+:[A-Za-z0-9._~/-]+$`)
	// A first part without a dot or port would mean Docker Hub.
	registryRe = regexp.MustCompile(`^([a-z0-9-]+(\.[a-z0-9-]+)+(:[0-9]+)?|[a-z0-9-]+:[0-9]+)(/[a-z0-9]+([._-]+[a-z0-9]+)*)*$`)
	ownerRe    = regexp.MustCompile(`^(@[A-Za-z0-9][A-Za-z0-9-]*(/[A-Za-z0-9._-]+)?|[^@\s]+@[^@\s]+\.[^@\s]+)$`)
)

// ValidateName checks a repository or component name.
func ValidateName(v string) error {
	if len(v) < 3 || len(v) > 63 || !nameRe.MatchString(v) {
		return fmt.Errorf("use 3 to 63 lowercase letters, digits and single hyphens, starting with a letter")
	}
	return nil
}

// ValidateText checks a required single-line value.
func ValidateText(v string) error {
	if strings.TrimSpace(v) == "" {
		return fmt.Errorf("a value is required")
	}
	if len(v) > 200 {
		return fmt.Errorf("use at most 200 characters")
	}
	for _, r := range v {
		if r < ' ' || r == 0x7f {
			return fmt.Errorf("use a single line without control characters")
		}
	}
	return nil
}

// ValidateProjectKey checks a Jira or Plane project key.
func ValidateProjectKey(v string) error {
	if !projectRe.MatchString(v) {
		return fmt.Errorf("use 2 to 10 capital letters or digits, such as RISK")
	}
	return nil
}

// ValidateOwner checks one CODEOWNERS entry.
func ValidateOwner(v string) error {
	if !ownerRe.MatchString(v) {
		return fmt.Errorf("%q is not a CODEOWNERS entry: use @user, @org/team or an email address", v)
	}
	return nil
}

// ValidateEmail checks the accountable owner's address. The Control Tower
// needs one, so it is required in connected mode.
func ValidateEmail(mode, v string) error {
	if v == "" && mode != TowerConnected {
		return nil
	}
	if !emailRe.MatchString(v) {
		return fmt.Errorf("use an email address. The Control Tower needs an accountable owner")
	}
	return nil
}

// SplitOwners turns "a, b c" into a clean list.
func SplitOwners(v string) []string {
	return strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' })
}

// ValidateOwners checks a list of CODEOWNERS entries typed on one line.
func ValidateOwners(v string) error {
	owners := SplitOwners(v)
	if len(owners) == 0 {
		return fmt.Errorf("at least one owner is required")
	}
	for _, o := range owners {
		if err := ValidateOwner(o); err != nil {
			return err
		}
	}
	return nil
}

// ValidateTowerURL accepts HTTPS, and plain HTTP only for this machine.
func ValidateTowerURL(v string) error {
	u, err := url.Parse(v)
	if err != nil || u.Host == "" || u.User != nil {
		return fmt.Errorf("use a full URL without credentials, such as https://tower.example.com")
	}
	local := slices.Contains([]string{"localhost", "127.0.0.1", "::1"}, u.Hostname())
	if u.Scheme == "https" || (u.Scheme == "http" && local) {
		return nil
	}
	return fmt.Errorf("the Control Tower URL must use https")
}

// ValidateRepoURL checks the address that Argo CD reads the repository from.
// It ends up in a manifest, so it must not hold credentials.
func ValidateRepoURL(v string) error {
	if gitSSHRe.MatchString(v) {
		return nil
	}
	u, err := url.Parse(v)
	if err != nil || u.Host == "" || strings.Trim(u.Path, "/") == "" || !slices.Contains([]string{"https", "ssh"}, u.Scheme) {
		return fmt.Errorf("use the clone URL, such as https://git.example.com/team/app.git or git@git.example.com:team/app.git")
	}
	if _, secret := u.User.Password(); secret || (u.Scheme == "https" && u.User != nil) {
		return fmt.Errorf("the repository URL must not hold credentials")
	}
	return nil
}

// ValidateRegistry checks where CI pushes the container image. Empty means that
// CI only builds it.
func ValidateRegistry(v string) error {
	if v != "" && !registryRe.MatchString(v) {
		return fmt.Errorf("use the host and path in lowercase, without https:// or a tag, such as registry.example.com/team")
	}
	return nil
}

// ValidateCoverage checks the coverage gate for a tier.
func ValidateCoverage(tier string, v int) error {
	if v < 0 || v > 100 {
		return fmt.Errorf("use a percentage from 0 to 100")
	}
	if tier == EnterpriseTier && v < EnterpriseCoverage {
		return fmt.Errorf("%s needs at least %d", EnterpriseTier, EnterpriseCoverage)
	}
	return nil
}

// ValidateHarnesses checks the choice of coding agents.
func ValidateHarnesses(ids []string) error {
	if len(ids) == 0 {
		return fmt.Errorf("choose at least one coding agent")
	}
	for i, id := range ids {
		if err := oneOf(id, harness.IDs()); err != nil {
			return err
		}
		if slices.Contains(ids[:i], id) {
			return fmt.Errorf("%q is listed twice", id)
		}
	}
	return nil
}

// HasHarness reports whether the repository is set up for a coding agent.
func (s Spec) HasHarness(id string) bool { return slices.Contains(s.Harnesses, id) }

func oneOf(v string, allowed []string) error {
	if slices.Contains(allowed, v) {
		return nil
	}
	return fmt.Errorf("%q is not one of: %s", v, strings.Join(allowed, ", "))
}

// ValidationError lists every problem, so that a headless caller can fix them
// in one pass.
type ValidationError struct{ Problems []string }

func (e *ValidationError) Error() string {
	return "the spec is not valid:\n  - " + strings.Join(e.Problems, "\n  - ")
}

// Validate checks the whole spec against the closed sets and the catalog.
func (s Spec) Validate(c Catalog) error {
	var problems []string
	check := func(field string, err error) {
		if err != nil {
			problems = append(problems, field+": "+err.Error())
		}
	}
	check("repo.name", ValidateName(s.Repo.Name))
	check("repo.description", ValidateText(s.Repo.Description))
	check("repo.domain", ValidateName(s.Repo.Domain))
	check("repo.owner_squad", ValidateName(s.Repo.OwnerSquad))
	check("repo.architect", ValidateOwner(s.Repo.Architect))
	check("repo.project_key", ValidateProjectKey(s.Repo.ProjectKey))
	check("repo.license", oneOf(s.Repo.License, Licenses))
	check("repo.code_owners", ValidateOwners(strings.Join(s.Repo.CodeOwners, ",")))

	selection, known := s.Selection(), true
	for _, axis := range Axes {
		if err := oneOf(selection[axis], c.Values(axis)); err != nil {
			known = false
			check(axis, err)
		}
	}
	if known {
		check("combination", c.Supports(selection))
	}
	if s.Kubernetes.Delivery == DeliveryArgoCD || s.Kubernetes.RepoURL != "" {
		check("kubernetes.repo_url", ValidateRepoURL(s.Kubernetes.RepoURL))
	}
	check("harnesses", ValidateHarnesses(s.Harnesses))
	check("registry", ValidateRegistry(s.Registry))
	check("quality.coverage", ValidateCoverage(s.Quality.Tier, s.Quality.Coverage))
	if s.Tower.Mode == TowerConnected || s.Tower.URL != "" {
		check("tower.url", ValidateTowerURL(s.Tower.URL))
	}
	check("repo.owner_email", ValidateEmail(s.Tower.Mode, s.Repo.OwnerEmail))
	check("tower.risk_tier", oneOf(s.Tower.RiskTier, RiskTiers))
	check("tower.environment", oneOf(s.Tower.Environment, Environments))
	check("tower.policy_profile", ValidateName(s.Tower.PolicyProfile))
	check("tower.autonomy", oneOf(s.Tower.Autonomy, Autonomies))
	if len(problems) == 0 {
		return nil
	}
	return &ValidationError{Problems: problems}
}

// Locks records the fields a system model governs, by spec path.
type Locks map[string]string

// Has reports whether a field is governed by the model.
func (l Locks) Has(field string) bool { _, ok := l[field]; return ok }

// Fields returns the locked field paths in a stable order.
func (l Locks) Fields() []string {
	out := make([]string, 0, len(l))
	for f := range l {
		out = append(out, f)
	}
	sort.Strings(out)
	return out
}

// target returns the field behind a lockable path.
func (s *Spec) target(field string) *string {
	return map[string]*string{
		"repo.name":        &s.Repo.Name,
		"repo.description": &s.Repo.Description,
		"repo.domain":      &s.Repo.Domain,
		"repo.owner_squad": &s.Repo.OwnerSquad,
		"repo.architect":   &s.Repo.Architect,
		"component":        &s.Component,
	}[field]
}

// Apply writes locked values into the spec.
func (l Locks) Apply(s *Spec) {
	for field, value := range l {
		if t := s.target(field); t != nil {
			*t = value
		}
	}
}

// Conflicts reports explicit answers that contradict the model. The base spec
// tells explicit answers apart from defaults.
func (l Locks) Conflicts(s, base Spec) error {
	var problems []string
	for _, field := range l.Fields() {
		got := s.target(field)
		if got != nil && *got != l[field] && *got != "" && *got != *base.target(field) {
			problems = append(problems, fmt.Sprintf("%s: the model sets %q, and the spec says %q", field, l[field], *got))
		}
	}
	if len(problems) == 0 {
		return nil
	}
	return &ValidationError{Problems: problems}
}
