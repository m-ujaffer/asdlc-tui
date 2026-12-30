package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func call(t *testing.T, s Settings, body string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/mcp", strings.NewReader(body))
	request.Header.Set("Accept", "application/json, text/event-stream")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("MCP-Protocol-Version", "2025-06-18")
	recorder := httptest.NewRecorder()
	New(s).ServeHTTP(recorder, request)
	return recorder
}

func TestEchoTool(t *testing.T) {
	r := call(t, Settings{}, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"echo","arguments":{"text":"ping"}}}`)
	if r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"text":"ping"`) {
		t.Errorf("got %d %s", r.Code, r.Body)
	}
}

func TestKillSwitchRefusesCalls(t *testing.T) {
	if r := call(t, Settings{KillSwitch: true}, `{}`); r.Code != http.StatusServiceUnavailable {
		t.Errorf("got %d", r.Code)
	}
}
