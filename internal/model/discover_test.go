package model

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestDiscover(t *testing.T) {
	root := t.TempDir()
	for name, text := range map[string]string{
		"system-model.yaml":              "kind: SystemModel\n",
		"compose.yaml":                   "services: {}\n",
		"package.json":                   "{}\n",
		"README.md":                      "kind: SystemModel\n",
		"models/workspace.dsl":           "workspace {}\n",
		"docs/architecture/model.json":   `[{"@type": "Package"}]`,
		"docs/folder.yaml/file":          "",
		"vendor/models/system-model.yml": "kind: SystemModel\n",
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"system-model.yaml", "models/workspace.dsl", "docs/architecture/model.json"}
	if got := Discover(root); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
