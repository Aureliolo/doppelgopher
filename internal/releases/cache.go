package releases

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

const (
	gnoRootFile = "gnoroot"
	tempPrefix  = "tmp-"
	digestChars = 16
)

var noSuchRef = regexp.MustCompile(`unknown revision|invalid version`)

var (
	errNoCommit   = errors.New("go list gave no commit for the ref")
	errUnreadable = errors.New("store build: entry unreadable after rename")
)

var unsafeKeyChars = regexp.MustCompile("[^A-Za-z0-9._-]")

// cacheKey names a cache entry. The commit selects the Gno release, and the digest of this repository's own source
// keeps a binary built from older code from being reused.
func cacheKey(commit, srcDigest string) string {
	return unsafeKeyChars.ReplaceAllString(commit, "_") + "-" + srcDigest[:digestChars] +
		"-" + runtime.GOOS + "-" + runtime.GOARCH
}

// srcDigest hashes the files the per-ref binary is built from: the module files, cmd and internal.
func srcDigest(src string) (string, error) {
	h := sha256.New()

	for _, name := range []string{"go.mod", "go.sum", "cmd", "internal"} {
		err := filepath.WalkDir(
			filepath.Join(src, name),
			func(p string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}

				data, err := os.ReadFile(p) //nolint:gosec // this repository's own files
				if err != nil {
					return err //nolint:wrapcheck // wrapped below
				}

				rel, _ := filepath.Rel(src, p)
				_, _ = fmt.Fprintf(h, "%s\x00%d\x00", filepath.ToSlash(rel), len(data))
				_, _ = h.Write(data)

				return nil
			},
		)
		if err != nil {
			return "", fmt.Errorf("hash source: %w", err)
		}
	}

	return hex.EncodeToString(h.Sum(nil)), nil
}

func entryTools(dir string) tools {
	return tools{doppelgopher: filepath.Join(dir, "dg"+exe()), gno: filepath.Join(dir, "gno"+exe())}
}

// lookup returns the cached tools for key. An entry missing any file is not used.
func lookup(cacheDir, key string) (tools, bool) {
	dir := filepath.Join(cacheDir, key)
	t := entryTools(dir)

	rootFile := filepath.Join(dir, gnoRootFile)

	root, err := os.ReadFile(rootFile) //nolint:gosec // inside the cache directory
	if err != nil {
		return tools{}, false
	}

	t.gnoRoot = string(root)

	for _, path := range []string{t.doppelgopher, t.gno, filepath.Join(t.gnoRoot, "examples")} {
		_, err = os.Stat(path) //nolint:gosec // paths inside the cache directory
		if err != nil {
			return tools{}, false
		}
	}

	return t, true
}

// newEntryDir makes the temporary directory a build is written to. It is renamed to its key only when complete.
func newEntryDir(cacheDir string) (string, error) {
	err := os.MkdirAll(cacheDir, dirMode)
	if err != nil {
		return "", fmt.Errorf("make cache directory: %w", err)
	}

	dir, err := os.MkdirTemp(cacheDir, tempPrefix)
	if err != nil {
		return "", fmt.Errorf("make cache entry: %w", err)
	}

	return dir, nil
}

// publish moves the finished entry in tmp to its key. When another run published the key first, that entry is used.
func publish(cacheDir, key, tmp, gnoRoot string) (tools, error) {
	err := os.WriteFile(filepath.Join(tmp, gnoRootFile), []byte(gnoRoot), fileMode)
	if err == nil {
		err = os.Rename(tmp, filepath.Join(cacheDir, key))
	}

	if err != nil {
		t, ok := lookup(cacheDir, key)
		if ok {
			err = nil
		} else {
			err = fmt.Errorf("store build: %w", err)
		}

		_ = os.RemoveAll(tmp)

		return t, err
	}

	t, ok := lookup(cacheDir, key)
	if !ok {
		return tools{}, errUnreadable
	}

	return t, nil
}

// commitOf is the commit the ref resolves to, or the resolved version when the module proxy gives no commit.
func (b *Builder) commitOf(ref Ref, modfile string) (string, error) {
	out, err := b.goCmd(
		"list", modfile, "-m", "-f",
		"{{if .Origin}}{{.Origin.Hash}}{{else}}{{.Version}}{{end}}",
		gnoModule+"@"+ref.Version,
	)
	if err != nil {
		if noSuchRef.MatchString(err.Error()) {
			return "", fmt.Errorf("%w: %s", ErrNoRef, ref.Name)
		}

		return "", err
	}

	words := strings.Fields(out)
	if len(words) == 0 {
		return "", fmt.Errorf("%w: %s", errNoCommit, ref.Name)
	}

	return words[len(words)-1], nil
}
