package model

import (
	"bytes"
	"os"
	"path/filepath"
)

// maxDiscoverBytes keeps the search for models fast.
const maxDiscoverBytes = 4 << 20

// modelDirs are the usual places for a system model, relative to the start.
var modelDirs = []string{".", "models", "architecture", "docs", "docs/architecture"}

// Discover lists the system models in the usual places below root. It reads
// only those directories, because root may be a home directory.
func Discover(root string) []string {
	var out []string
	for _, dir := range modelDirs {
		entries, _ := os.ReadDir(filepath.Join(root, dir)) // a missing directory has no models
		for _, e := range entries {
			if !hasExt(e.Name(), ".yaml", ".yml", ".json", ".dsl") {
				continue
			}
			info, err := os.Stat(filepath.Join(root, dir, e.Name()))
			if err != nil || !info.Mode().IsRegular() || info.Size() > maxDiscoverBytes {
				continue
			}
			data, err := os.ReadFile(filepath.Join(root, dir, e.Name()))
			if err == nil && isModel(e.Name(), data) {
				out = append(out, filepath.Join(dir, e.Name()))
			}
		}
	}
	return out
}

func isModel(name string, data []byte) bool {
	if hasExt(name, ".yaml", ".yml") {
		return bytes.Contains(data, []byte("kind: SystemModel"))
	}
	return sysmlImporter{}.Detect(name, data) || structurizrImporter{}.Detect(name, data)
}
