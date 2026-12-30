package plugin

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/m-ujaffer/asdlc-tui/internal/spec"
	"github.com/m-ujaffer/asdlc-tui/internal/yamlx"
)

const lockFile = "plugins.lock.yaml"

// Entry is one installed plugin in the lock file.
type Entry struct {
	Name    string `yaml:"name" json:"name"`
	Version string `yaml:"version" json:"version"`
	Type    string `yaml:"type" json:"type"`
	Source  string `yaml:"source" json:"source"`
	Digest  string `yaml:"digest" json:"digest"`
}

type lock struct {
	yamlx.Header `yaml:",inline"`
	Plugins      []Entry `yaml:"plugins"`
}

// Store is the directory of installed plugins.
type Store struct{ Dir string }

// DefaultStore uses $ASDLC_HOME, or the user configuration directory.
func DefaultStore() (*Store, error) {
	if home := os.Getenv("ASDLC_HOME"); home != "" {
		return &Store{Dir: filepath.Join(home, "plugins")}, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, fmt.Errorf("find the plugin directory: %w. Set ASDLC_HOME", err)
	}
	return &Store{Dir: filepath.Join(dir, "asdlc-init", "plugins")}, nil
}

func (s *Store) readLock() (lock, error) {
	l := lock{}
	data, err := os.ReadFile(filepath.Join(s.Dir, lockFile))
	if errors.Is(err, fs.ErrNotExist) {
		return lock{Header: yamlx.NewHeader("PluginLock")}, nil
	}
	if err != nil {
		return l, err
	}
	if err := yamlx.DecodeStrict(data, &l); err != nil {
		return l, fmt.Errorf("%s: %w", lockFile, err)
	}
	if err := l.Check("PluginLock"); err != nil {
		return l, fmt.Errorf("%s: %w", lockFile, err)
	}
	for _, e := range l.Plugins {
		if err := spec.ValidateName(e.Name); err != nil {
			return l, fmt.Errorf("%s: plugin name %q: %w", lockFile, e.Name, err)
		}
	}
	return l, nil
}

func (s *Store) writeLock(l lock) error {
	path := filepath.Join(s.Dir, lockFile)
	if err := writeFile(path+".tmp", yamlx.Marshal(l)); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// List returns installed plugins, sorted by name.
func (s *Store) List() ([]Entry, error) {
	l, err := s.readLock()
	return l.Plugins, err
}

// Install fetches, checks and records a plugin. A plugin with the same name
// is replaced.
func (s *Store) Install(ctx context.Context, ref string) (Entry, error) {
	l, err := s.readLock()
	if err != nil {
		return Entry{}, err
	}
	root, cleanup, err := FetchRoot(ctx, ref, ManifestFile)
	if err != nil {
		return Entry{}, err
	}
	defer cleanup()
	b, err := OpenBundle(root)
	if err != nil {
		return Entry{}, err
	}
	w, err := compile(ctx, b)
	if err != nil {
		return Entry{}, err
	}
	w.Close(ctx)

	target := filepath.Join(s.Dir, b.Manifest.Name)
	staged := target + ".new"
	if err := errors.Join(os.RemoveAll(staged), copyTree(root, staged), os.RemoveAll(target)); err != nil {
		return Entry{}, err
	}
	if err := os.Rename(staged, target); err != nil {
		return Entry{}, err
	}
	e := Entry{Name: b.Manifest.Name, Version: b.Manifest.Version, Type: b.Manifest.Type, Source: ref, Digest: b.Digest}
	l.Plugins = slices.DeleteFunc(l.Plugins, func(x Entry) bool { return x.Name == e.Name })
	l.Plugins = append(l.Plugins, e)
	slices.SortFunc(l.Plugins, func(a, b Entry) int { return cmpString(a.Name, b.Name) })
	return e, s.writeLock(l)
}

func cmpString(a, b string) int {
	if a < b {
		return -1
	}
	return 1
}

// Remove deletes a plugin.
func (s *Store) Remove(name string) error {
	l, err := s.readLock()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(l.Plugins, func(e Entry) bool { return e.Name == name })
	if i < 0 {
		return fmt.Errorf("plugin %q is not installed", name)
	}
	l.Plugins = slices.Delete(l.Plugins, i, i+1)
	return errors.Join(s.writeLock(l), os.RemoveAll(filepath.Join(s.Dir, name)))
}

// open checks one installed plugin against the lock.
func (s *Store) open(e Entry) (*Bundle, error) {
	b, err := OpenBundle(filepath.Join(s.Dir, e.Name))
	if err != nil {
		return nil, fmt.Errorf("plugin %s: %w", e.Name, err)
	}
	if b.Digest != e.Digest {
		return nil, fmt.Errorf("plugin %s changed after it was installed (digest %s, expected %s). Install it again", e.Name, b.Digest, e.Digest)
	}
	return b, nil
}

// Verify checks digests, manifests, layers and WASM modules. With no names it
// checks every plugin.
func (s *Store) Verify(ctx context.Context, names ...string) ([]Entry, error) {
	entries, err := s.List()
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		if !slices.ContainsFunc(entries, func(e Entry) bool { return e.Name == n }) {
			return nil, fmt.Errorf("plugin %q is not installed", n)
		}
	}
	var ok []Entry
	var errs []error
	for _, e := range entries {
		if len(names) > 0 && !slices.Contains(names, e.Name) {
			continue
		}
		b, err := s.open(e)
		if err == nil {
			var w *wasmPlugin
			if w, err = compile(ctx, b); err == nil {
				w.Close(ctx)
			}
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		ok = append(ok, e)
	}
	return ok, errors.Join(errs...)
}
