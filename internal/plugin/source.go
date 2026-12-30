package plugin

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"
)

// Limits for unpacked bundles.
const (
	maxBundleBytes = 256 << 20
	maxBundleFiles = 20000
)

// Fetch copies a bundle into dst. A ref is a directory, a .tar.gz file,
// oci://registry/repository:tag, or a Git URL with an optional #ref.
func Fetch(ctx context.Context, ref, dst string) error {
	switch {
	case strings.HasPrefix(ref, "oci://"):
		return fetchOCI(ctx, strings.TrimPrefix(ref, "oci://"), dst)
	case isGit(ref):
		return fetchGit(ctx, strings.TrimPrefix(ref, "git+"), dst)
	}
	info, err := os.Stat(ref)
	if err != nil {
		return fmt.Errorf("%s is not a directory, archive, oci:// or Git reference: %w", ref, err)
	}
	if info.IsDir() {
		return copyTree(ref, dst)
	}
	f, err := os.Open(ref)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	return ExtractTarGz(f, dst)
}

func isGit(ref string) bool {
	base, _, _ := strings.Cut(ref, "#")
	return strings.HasPrefix(ref, "git+") || strings.HasPrefix(ref, "ssh://") || strings.HasPrefix(ref, "git@") ||
		(strings.HasPrefix(ref, "https://") && strings.HasSuffix(base, ".git"))
}

func fetchGit(ctx context.Context, ref, dst string) error {
	url, rev, _ := strings.Cut(ref, "#")
	if strings.HasPrefix(url, "-") || strings.HasPrefix(rev, "-") {
		return fmt.Errorf("invalid Git reference %q", ref)
	}
	if rev == "" {
		rev = "HEAD"
	}
	// Fetching one commit works for branches, tags and full commit ids.
	for _, args := range [][]string{
		{"init", "-q", dst},
		{"-C", dst, "fetch", "-q", "--depth=1", "--", url, rev},
		{"-C", dst, "checkout", "-q", "--detach", "FETCH_HEAD"},
	} {
		cmd := exec.CommandContext(ctx, "git", args...) //nolint:gosec // the program is fixed and options are rejected above
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=https:ssh:file")
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("git %s: %w: %s", args[len(args)-1], err, strings.TrimSpace(string(out)))
		}
	}
	return os.RemoveAll(filepath.Join(dst, ".git"))
}

func fetchOCI(ctx context.Context, ref, dst string) error {
	r, err := name.ParseReference(ref)
	if err != nil {
		return err
	}
	img, err := remote.Image(r, remote.WithContext(ctx), remote.WithAuthFromKeychain(authn.DefaultKeychain))
	if err != nil {
		return err
	}
	rc := mutate.Extract(img)
	defer func() { _ = rc.Close() }()
	return extractTar(rc, dst)
}

// ExtractTarGz unpacks a gzipped archive.
func ExtractTarGz(r io.Reader, dst string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	return extractTar(gz, dst)
}

// extractTar accepts only regular files and directories inside dst.
func extractTar(r io.Reader, dst string) error {
	tr := tar.NewReader(io.LimitReader(r, maxBundleBytes))
	for files := 0; ; files++ {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read archive: %w", err)
		}
		if files >= maxBundleFiles {
			return fmt.Errorf("the archive has more than %d entries", maxBundleFiles)
		}
		clean := filepath.Clean(filepath.FromSlash(h.Name))
		if !filepath.IsLocal(clean) {
			return fmt.Errorf("the archive entry %q leaves the target directory", h.Name)
		}
		switch h.Typeflag {
		case tar.TypeDir, tar.TypeXGlobalHeader:
			continue
		case tar.TypeReg:
		default:
			return fmt.Errorf("the archive entry %q is a link or device", h.Name)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			return fmt.Errorf("read archive: %w", err)
		}
		if err := writeFile(filepath.Join(dst, clean), data); err != nil {
			return err
		}
	}
}

func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// walkFiles visits regular files in a stable order, without .git. Links are
// refused, because they could point outside the bundle.
func walkFiles(dir string, visit func(rel string, data []byte) error) error {
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(dir, p) // p is always below dir
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is not a regular file", rel)
		}
		data, err := os.ReadFile(p) //nolint:gosec // links are refused above, and dir is the caller's own directory
		if err != nil {
			return err
		}
		return visit(rel, data)
	})
}

func copyTree(src, dst string) error {
	return walkFiles(src, func(rel string, data []byte) error {
		return writeFile(filepath.Join(dst, rel), data)
	})
}

// Digest hashes the names and contents of every file in a directory.
func Digest(dir string) (string, error) {
	h := sha256.New()
	err := walkFiles(dir, func(rel string, data []byte) error {
		sum := sha256.Sum256(data)
		_, err := fmt.Fprintf(h, "%s\x00%x\n", filepath.ToSlash(rel), sum)
		return err
	})
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), err
}

// FetchRoot fetches a bundle into a temporary directory and returns the
// directory that holds marker. Archives often wrap content in one folder.
func FetchRoot(ctx context.Context, ref, marker string) (root string, cleanup func(), err error) {
	tmp, err := os.MkdirTemp("", "asdlc-fetch-")
	if err != nil {
		return "", nil, err
	}
	cleanup = func() { _ = os.RemoveAll(tmp) }
	if err := Fetch(ctx, ref, tmp); err != nil {
		cleanup()
		return "", nil, err
	}
	matches, _ := filepath.Glob(filepath.Join(tmp, "*", marker)) // the pattern is constant
	candidates := append([]string{filepath.Join(tmp, marker)}, matches...)
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return filepath.Dir(c), cleanup, nil
		}
	}
	cleanup()
	return "", nil, fmt.Errorf("%s has no %s", ref, marker)
}
