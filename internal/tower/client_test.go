package tower

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/m-ujaffer/asdlc-tui/internal/manifest"
	"github.com/m-ujaffer/asdlc-tui/internal/plugin"
)

type request struct {
	method, path, actor, auth, contentType, body string
}

// client answers every request with one fixed response and records requests.
func client(t *testing.T, status int, body string, header map[string]string) (*Client, *[]request) {
	t.Helper()
	var seen []request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		seen = append(seen, request{r.Method, r.URL.EscapedPath(), r.Header.Get("x-ct-actor"), r.Header.Get("Authorization"), r.Header.Get("Content-Type"), string(data)})
		for k, v := range header {
			w.Header().Set(k, v)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	c, err := New(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	return c, &seen
}

func TestNewChecksURL(t *testing.T) {
	if _, err := New("http://tower.example.com"); err == nil {
		t.Error("plain HTTP was accepted for a remote tower")
	}
}

func TestRegister(t *testing.T) {
	t.Setenv("CONTROL_TOWER_TOKEN", "secret")
	t.Setenv("CONTROL_TOWER_ACTOR", "ci:demo")
	c, seen := client(t, 201, `{"key":"demo","registration_status":"registered","lifecycle_state":"draft"}`, nil)
	a, err := c.Register(t.Context(), []byte("kind: Agent"))
	if err != nil || a != (Agent{"demo", "registered", "draft"}) {
		t.Fatalf("got %+v, %v", a, err)
	}
	if want := (request{"POST", "/api/v1/manifests", "ci:demo", "Bearer secret", "text/yaml", "kind: Agent"}); (*seen)[0] != want {
		t.Errorf("got  %+v\nwant %+v", (*seen)[0], want)
	}
}

func TestRegisterErrors(t *testing.T) {
	for want, r := range map[string]struct {
		status int
		body   string
	}{
		"blocked the registration:\n  - no budget": {409, `{"checks":[{"outcome":"fail","message":"no budget"},{"outcome":"pass","message":"fine"}]}`},
		"HTTP 409: exists":                         {409, `{"error":{"message":"exists"}}`},
		"Create the team":                          {404, `{"error":{"message":"team not found: x"}}`},
		"refused the credentials (HTTP 401). Set CONTROL_TOWER_TOKEN": {401, ``},
		"(HTTP 403): token lacks scope checks:run. Set":               {403, `{"detail":"token lacks scope checks:run"}`},
		"refused the credentials ":                                    {302, ``},
		"HTTP 422: [map[msg:bad]]":                                    {422, `{"detail":[{"msg":"bad"}]}`},
		"HTTP 500":                                                    {500, `<html>`},
		"invalid agent":                                               {200, `[]`},
	} {
		c, _ := client(t, r.status, r.body, nil)
		_, err := c.Register(t.Context(), nil)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
}

func TestProbe(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"version":"0.9.0"}`)) })
	policies := `[{"mode":"enforce","enabled":true},{"mode":"warn","enabled":true},{"mode":"enforce","enabled":false}]`
	mux.HandleFunc("/api/v1/policies", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(policies)) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c, err := New(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if s, err := c.Probe(t.Context()); err != nil || s != (Status{"0.9.0", 2, 1}) {
		t.Errorf("got %+v, %v", s, err)
	}
	policies = "nope"
	if s, err := c.Probe(t.Context()); err == nil || s.Version != "0.9.0" || !strings.Contains(err.Error(), "invalid JSON") {
		t.Errorf("got %+v, %v", s, err)
	}
	srv.Close()
	if _, err := c.Probe(t.Context()); err == nil || !strings.Contains(err.Error(), "reach the Control Tower") {
		t.Errorf("got %v", err)
	}
}

func TestCheck(t *testing.T) {
	c, seen := client(t, 200, `[{"outcome":"warn","message":"m","policy_key":"p","check":"c"},{"outcome":"pass","check":"c"}]`, nil)
	got, err := c.Check(t.Context(), nil)
	if err != nil || len(got) != 2 || (*seen)[0].path != "/api/v1/checks" || (*seen)[0].actor != "api:asdlc-init" {
		t.Fatalf("got %+v, %v, %+v", got, err, *seen)
	}
	if got[0].Finding() != (plugin.Finding{Rule: "control-tower/p", Status: "warn", Message: "m"}) || got[1].Finding().Rule != "control-tower/c" {
		t.Errorf("unexpected findings: %+v", got)
	}
}

func TestReport(t *testing.T) {
	c, seen := client(t, 202, "", nil)
	if err := c.Report(t.Context(), "a/b", Report{Status: "pass"}); err != nil || (*seen)[0].path != "/api/v1/agents/a%2Fb/compliance-reports" {
		t.Errorf("got %v, %+v", err, *seen)
	}
	for _, status := range []int{404, 405} {
		c, _ = client(t, status, `{"detail":"Not Found"}`, nil)
		if err := c.Report(t.Context(), "a", Report{}); !errors.Is(err, ErrUnsupported) {
			t.Errorf("HTTP %d gave %v", status, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := c.Report(ctx, "a", Report{}); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
	if _, err := c.do(nil, "GET", "/", "", nil); err == nil { //nolint:staticcheck // the case under test
		t.Error("a request without a context was accepted")
	}
}

func TestBundle(t *testing.T) {
	sum := manifest.Sum([]byte("data"))
	good := map[string]string{"X-Content-SHA256": sum, "X-Policy-Version": "2.0.0"}
	c, _ := client(t, 200, "data", good)
	if b, err := c.Bundle(t.Context(), "standard"); err != nil || b.Version != "2.0.0" || string(b.Archive) != "data" {
		t.Errorf("got %+v, %v", b, err)
	}
	for want, r := range map[string]struct {
		status int
		header map[string]string
	}{
		"digest is":           {200, map[string]string{"X-Content-SHA256": "00"}},
		"no X-Policy-Version": {200, map[string]string{"X-Content-SHA256": sum}},
		"HTTP 503":            {503, nil},
	} {
		c, _ := client(t, r.status, "data", r.header)
		if _, err := c.Bundle(t.Context(), "standard"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.Bundle(ctx, "x"); err == nil {
		t.Error("a canceled download succeeded")
	}
	if _, err := c.Register(ctx, nil); err == nil {
		t.Error("a canceled registration succeeded")
	}
}

func TestResponseLimits(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "short") {
			w.Header().Set("Content-Length", "100")
			_, _ = w.Write([]byte("x"))
			return
		}
		block := make([]byte, 1<<20)
		for range 65 {
			_, _ = w.Write(block)
		}
	}))
	defer srv.Close()
	c, err := New(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{"long": "larger than", "short": "read the Control Tower response"} {
		if _, err := c.Bundle(t.Context(), path); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
}
