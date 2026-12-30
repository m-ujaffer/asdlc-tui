package manifest_test

import (
	"strings"
	"testing"

	"github.com/m-ujaffer/asdlc-tui/internal/manifest"
	"github.com/m-ujaffer/asdlc-tui/internal/testkit"
)

func TestRoundTrip(t *testing.T) {
	e := testkit.Engine(t)
	p, err := e.Plan(t.Context(), testkit.Spec(), nil)
	testkit.Must(t, p, err)
	dir := t.TempDir()
	testkit.Write(t, string(p.Manifest.Bytes()), dir, manifest.File)
	m, err := manifest.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if string(m.Bytes()) != string(p.Manifest.Bytes()) {
		t.Error("the manifest changes when it is read and written")
	}
	want := "architect-reviewer docs-adr-maintainer pr-readiness-agent security-auditor test-engineer"
	if got := strings.Join(m.RegisteredAgents, " "); got != want {
		t.Errorf("agents are %q", got)
	}
	if m.Policy.Checksum != manifest.Checksum(m.ManagedFiles) || m.Policy.Version == "" {
		t.Errorf("unexpected policy: %+v", m.Policy)
	}
}

func TestLoadErrors(t *testing.T) {
	head := "api_version: asdlc.dev/v1\nkind: RepositoryManifest\n"
	for want, text := range map[string]string{
		"field x":        head + "x: 1\n",
		"kind is":        "api_version: asdlc.dev/v1\nkind: X\n",
		"not inside the": head + "managed_files: [{path: ../../etc/passwd, sha256: x}]\n",
	} {
		dir := t.TempDir()
		testkit.Write(t, text, dir, manifest.File)
		if _, err := manifest.Load(dir); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	if _, err := manifest.Load(t.TempDir()); err == nil || !strings.Contains(err.Error(), "is not an asdlc repository") {
		t.Errorf("got %v", err)
	}
}
