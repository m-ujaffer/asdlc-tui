// Package tower is the client for the Agent Control Tower. docs/CONTROL_TOWER.md
// lists the routes it uses.
package tower

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/m-ujaffer/asdlc-tui/internal/manifest"
	"github.com/m-ujaffer/asdlc-tui/internal/plugin"
	"github.com/m-ujaffer/asdlc-tui/internal/spec"
)

// ErrUnsupported means the tower does not have the route. A tower from before
// January 2027 has no reports and bundles, so callers explain this case.
var ErrUnsupported = errors.New("this Control Tower does not offer that route. Update the Control Tower")

const maxResponse = 64 << 20

// API is what the commands need from a tower.
type API interface {
	Probe(ctx context.Context) (Status, error)
	Register(ctx context.Context, manifest []byte) (Agent, error)
	Check(ctx context.Context, manifest []byte) ([]CheckResult, error)
	Report(ctx context.Context, key string, r Report) error
	Bundle(ctx context.Context, profile string) (Bundle, error)
}

// Client implements API over HTTP.
type Client struct {
	base  string
	token string
	actor string
	http  *http.Client
}

// New checks the URL and reads credentials from CONTROL_TOWER_TOKEN and
// CONTROL_TOWER_ACTOR.
func New(rawURL string) (*Client, error) {
	if err := spec.ValidateTowerURL(rawURL); err != nil {
		return nil, err
	}
	actor := os.Getenv("CONTROL_TOWER_ACTOR")
	if actor == "" {
		actor = "api:asdlc-init"
	}
	return &Client{
		base: strings.TrimRight(rawURL, "/"), token: os.Getenv("CONTROL_TOWER_TOKEN"), actor: actor,
		http: &http.Client{
			Timeout: 30 * time.Second,
			// A redirect to a login page or another host must not carry the token.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// Status describes a reachable tower.
type Status struct {
	Version  string
	Policies int
	Enforced int
}

// Agent is the part of a registry entry the CLI prints.
type Agent struct {
	Key                string `json:"key"`
	RegistrationStatus string `json:"registration_status"`
	LifecycleState     string `json:"lifecycle_state"`
}

// CheckResult is one pre-deploy check.
type CheckResult struct {
	Outcome   string `json:"outcome"`
	Message   string `json:"message"`
	PolicyKey string `json:"policy_key"`
	Check     string `json:"check"`
}

// Finding converts a check to an audit finding.
func (c CheckResult) Finding() plugin.Finding {
	name := c.Check
	if c.PolicyKey != "" {
		name = c.PolicyKey
	}
	return plugin.Finding{Rule: "control-tower/" + name, Status: c.Outcome, Message: c.Message}
}

// ChecksFailedError is a registration blocked by an enforced policy.
type ChecksFailedError struct{ Checks []CheckResult }

func (e *ChecksFailedError) Error() string {
	var b strings.Builder
	b.WriteString("the Control Tower blocked the registration:")
	for _, c := range e.Checks {
		if c.Outcome == plugin.Fail {
			fmt.Fprintf(&b, "\n  - %s", c.Message)
		}
	}
	return b.String()
}

// Report is the compliance posture of one repository.
type Report struct {
	Status         string           `json:"status"`
	PolicyChecksum string           `json:"policy_checksum"`
	Findings       []plugin.Finding `json:"findings"`
}

// Bundle is a set of governance files.
type Bundle struct {
	Version string
	Archive []byte
}

type response struct {
	status int
	header http.Header
	body   []byte
}

func (c *Client) do(ctx context.Context, method, path, contentType string, body []byte) (*response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("x-ct-actor", c.actor)
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("reach the Control Tower: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return nil, fmt.Errorf("read the Control Tower response: %w", err)
	}
	if len(data) > maxResponse {
		return nil, fmt.Errorf("the Control Tower response is larger than %d bytes", maxResponse)
	}
	return &response{resp.StatusCode, resp.Header, data}, nil
}

// fail turns an error status into a message. The tower answers with
// {"error": {...}} for its own errors and {"detail": ...} for framework errors.
func (r *response) fail() error {
	if r.status >= 200 && r.status < 300 {
		return nil
	}
	var body struct {
		Error  struct{ Message string }
		Detail any
	}
	_ = json.Unmarshal(r.body, &body) // a body that is not JSON gives the plain status
	switch {
	case r.status == http.StatusUnauthorized || r.status == http.StatusForbidden || r.status/100 == 3:
		reason := body.Error.Message
		if reason == "" && body.Detail != nil {
			reason = fmt.Sprint(body.Detail)
		}
		if reason != "" {
			reason = ": " + reason
		}
		return fmt.Errorf("the Control Tower refused the credentials (HTTP %d)%s. Set CONTROL_TOWER_TOKEN to a token from its /admin/tokens page. docs/CONTROL_TOWER.md lists the scopes", r.status, reason)
	case r.status == http.StatusMethodNotAllowed || (r.status == http.StatusNotFound && body.Detail == "Not Found"):
		return ErrUnsupported
	case body.Error.Message != "":
		return fmt.Errorf("the Control Tower answered HTTP %d: %s", r.status, body.Error.Message)
	case body.Detail != nil:
		return fmt.Errorf("the Control Tower answered HTTP %d: %v", r.status, body.Detail)
	}
	return fmt.Errorf("the Control Tower answered HTTP %d", r.status)
}

func (c *Client) json(ctx context.Context, method, path, contentType string, body []byte, out any) error {
	r, err := c.do(ctx, method, path, contentType, body)
	if err != nil {
		return err
	}
	if err := r.fail(); err != nil {
		return err
	}
	if err := json.Unmarshal(r.body, out); err != nil {
		return fmt.Errorf("the Control Tower sent invalid JSON for %s: %w", path, err)
	}
	return nil
}

// Probe checks that the tower is up and counts its policies.
func (c *Client) Probe(ctx context.Context) (Status, error) {
	var health struct{ Version string }
	if err := c.json(ctx, http.MethodGet, "/healthz", "", nil, &health); err != nil {
		return Status{}, err
	}
	var policies []struct {
		Mode    string
		Enabled bool
	}
	if err := c.json(ctx, http.MethodGet, "/api/v1/policies", "", nil, &policies); err != nil {
		return Status{Version: health.Version}, err
	}
	s := Status{Version: health.Version}
	for _, p := range policies {
		if p.Enabled {
			s.Policies++
			if p.Mode == "enforce" {
				s.Enforced++
			}
		}
	}
	return s, nil
}

// Register upserts the agent manifest. The tower compares it with what it
// holds, so repeating it changes nothing.
func (c *Client) Register(ctx context.Context, manifest []byte) (Agent, error) {
	r, err := c.do(ctx, http.MethodPost, "/api/v1/manifests", "text/yaml", manifest)
	if err != nil {
		return Agent{}, err
	}
	if r.status == http.StatusConflict {
		var body struct{ Checks []CheckResult }
		if json.Unmarshal(r.body, &body) == nil && len(body.Checks) > 0 {
			return Agent{}, &ChecksFailedError{body.Checks}
		}
	}
	if err := r.fail(); err != nil {
		if r.status == http.StatusNotFound && strings.Contains(err.Error(), "team not found") {
			err = fmt.Errorf("%w. Create the team in the Control Tower first", err)
		}
		return Agent{}, err
	}
	var a Agent
	if err := json.Unmarshal(r.body, &a); err != nil {
		return a, fmt.Errorf("the Control Tower sent an invalid agent: %w", err)
	}
	return a, nil
}

// Check runs the tower's pre-deploy checks. It writes nothing.
func (c *Client) Check(ctx context.Context, manifest []byte) ([]CheckResult, error) {
	var out []CheckResult
	return out, c.json(ctx, http.MethodPost, "/api/v1/checks", "text/yaml", manifest, &out)
}

// Report stores the compliance posture.
func (c *Client) Report(ctx context.Context, key string, rep Report) error {
	body, _ := json.Marshal(rep) // plain strings always encode
	r, err := c.do(ctx, http.MethodPost, "/api/v1/agents/"+url.PathEscape(key)+"/compliance-reports", "application/json", body)
	if err != nil {
		return err
	}
	return r.fail()
}

// Bundle downloads approved governance files.
func (c *Client) Bundle(ctx context.Context, profile string) (Bundle, error) {
	r, err := c.do(ctx, http.MethodGet, "/api/v1/governance/bundles/"+url.PathEscape(profile), "", nil)
	if err != nil {
		return Bundle{}, err
	}
	if err := r.fail(); err != nil {
		return Bundle{}, err
	}
	want, got := strings.ToLower(r.header.Get("X-Content-SHA256")), manifest.Sum(r.body)
	if want != got {
		return Bundle{}, fmt.Errorf("the governance bundle digest is %s, and the Control Tower announced %q", got, want)
	}
	version := r.header.Get("X-Policy-Version")
	if version == "" {
		return Bundle{}, fmt.Errorf("the governance bundle has no X-Policy-Version header")
	}
	return Bundle{Version: version, Archive: r.body}, nil
}
