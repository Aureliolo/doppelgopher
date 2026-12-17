package forecast

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/Aureliolo/doppelgopher/internal/releases"
	"github.com/gnolang/gno/gnovm/pkg/gnomod"
)

// ErrFetch marks a package that could not be taken from the chain.
var ErrFetch = errors.New("fetch from chain")

const (
	dirMode  = 0o700
	fileMode = 0o600
	// gnoLand is the prefix of every import that is not the standard library.
	gnoLand  = "gno.land/"
	modFile  = "gnomod.toml"
	pathJoin = "__"
)

// Fetcher copies packages from the chain into a directory, once each, and finds what they import.
type Fetcher struct {
	Client *Client
	// Dir holds the copies. A package already there is not fetched again.
	Dir string

	sem  chan struct{}
	mu   sync.Mutex
	done map[string]*fetched
}

type fetched struct {
	once sync.Once
	dir  string
	err  error
}

// NewFetcher is a fetcher that makes at most workers queries at once.
func NewFetcher(c *Client, dir string, workers int) *Fetcher {
	return &Fetcher{
		Client: c, Dir: dir, sem: make(chan struct{}, max(workers, 1)),
		mu: sync.Mutex{}, done: map[string]*fetched{},
	}
}

// Package returns the directory holding the package at path, fetching it first when it is not there.
// Every failure wraps ErrFetch.
func (f *Fetcher) Package(ctx context.Context, path string) (string, error) {
	f.mu.Lock()

	entry, ok := f.done[path]
	if !ok {
		entry = &fetched{once: sync.Once{}, dir: "", err: nil}
		f.done[path] = entry
	}

	f.mu.Unlock()

	defer f.forgetFailure(path, entry)

	entry.once.Do(func() {
		entry.dir = filepath.Join(f.Dir, strings.ReplaceAll(path, "/", pathJoin))

		_, err := os.Stat(entry.dir)
		if err == nil {
			return
		}

		select {
		case f.sem <- struct{}{}:
			defer func() { <-f.sem }()
		case <-ctx.Done():
			entry.err = fmt.Errorf("%w: %s: %w", ErrFetch, path, ctx.Err())

			return
		}

		err = f.download(ctx, path, entry.dir)
		if err != nil {
			entry.err = fmt.Errorf("%w: %s: %w", ErrFetch, path, err)
		}
	})

	return entry.dir, entry.err
}

// isTestFile reports whether a .gno file is a test or a filetest.
func isTestFile(name string) bool {
	return strings.HasSuffix(name, "_test.gno") || strings.HasSuffix(name, "_filetest.gno")
}

// Imports are the gno.land packages that the non-test .gno files in dir import, sorted.
// A file that does not parse adds nothing: the deploy reports it.
func Imports(dir string) ([]string, error) {
	return importsOf(dir, func(name string) bool { return !isTestFile(name) })
}

// TestImports are the gno.land packages that only the tests and filetests in dir import, sorted.
func TestImports(dir string) ([]string, error) { return importsOf(dir, isTestFile) }

func importsOf(dir string, keep func(name string) bool) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.gno"))
	if err != nil {
		return nil, fmt.Errorf("find files: %w", err)
	}

	set := map[string]bool{}

	for _, name := range files {
		if !keep(name) {
			continue
		}

		for _, imp := range releases.ImportsOf(name) {
			if strings.HasPrefix(imp, gnoLand) {
				set[imp] = true
			}
		}
	}

	return slices.Sorted(func(yield func(string) bool) {
		for imp := range set {
			if !yield(imp) {
				return
			}
		}
	}), nil
}

// resolver walks the imports of one package. seen holds every path already handled.
type resolver struct {
	f        *Fetcher
	ctx      context.Context //nolint:containedctx // lives for one Resolve call
	examples string
	seen     map[string]bool
}

// visit appends to order the packages of imports that the examples lack, each after the ones it imports.
func (r *resolver) visit(imports []string, order *[]string) error {
	for _, imp := range imports {
		if r.seen[imp] {
			continue
		}

		r.seen[imp] = true

		_, err := os.Stat(filepath.Join(r.examples, filepath.FromSlash(imp)))
		if err == nil {
			continue
		}

		depDir, err := r.f.Package(r.ctx, imp)
		if err != nil {
			return err
		}

		deeper, err := Imports(depDir)
		if err == nil {
			err = r.visit(deeper, order)
		}

		if err != nil {
			return err
		}

		*order = append(*order, depDir)
	}

	return nil
}

// Resolve lists the package directories that pkg needs and the ref's examples lack, each after the ones it imports.
// Deploy holds what the non-test files need. TestOnly holds what only the tests need. A test import that the chain does
// not hold is listed in TestOnlyMissing, so only the test files that need it are left out. Any other failure to fetch
// is an error. It is the Resolve of a releases.Builder.
func (f *Fetcher) Resolve(ctx context.Context, pkg, examples string) (releases.Deps, error) {
	mod, err := gnomod.ParseDir(pkg)
	if err != nil {
		return releases.Deps{}, fmt.Errorf("read gnomod.toml: %w", err)
	}

	// A test of the package may import the package itself.
	r := &resolver{f: f, ctx: ctx, examples: examples, seen: map[string]bool{mod.Module: true}}

	var out releases.Deps

	imports, err := Imports(pkg)
	if err == nil {
		err = r.visit(imports, &out.Deploy)
	}

	if err != nil {
		return releases.Deps{}, err
	}

	testImports, err := TestImports(pkg)
	if err != nil {
		return releases.Deps{}, err
	}

	for _, imp := range testImports {
		err = r.visit([]string{imp}, &out.TestOnly)

		switch {
		case errors.Is(err, ErrNotAvailable):
			out.TestOnlyMissing = append(out.TestOnlyMissing, imp)
		case err != nil:
			return releases.Deps{}, err
		default:
		}
	}

	return out, nil
}

// forgetFailure drops a failed fetch so the next ask tries again. Only a package the chain does not hold stays a miss,
// since a busy node or a timeout says nothing about the package.
func (f *Fetcher) forgetFailure(path string, entry *fetched) {
	if entry.err == nil || errors.Is(entry.err, ErrNotAvailable) {
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if f.done[path] == entry {
		delete(f.done, path)
	}
}

// download writes the package into dir, which appears only when it is complete.
func (f *Fetcher) download(ctx context.Context, path, dir string) error {
	names, err := f.Client.Files(ctx, path)
	if err != nil {
		return err
	}

	err = os.MkdirAll(f.Dir, dirMode)
	if err != nil {
		return fmt.Errorf("make directory: %w", err)
	}

	tmp, err := os.MkdirTemp(f.Dir, "tmp-")
	if err != nil {
		return fmt.Errorf("make directory: %w", err)
	}

	defer func() { _ = os.RemoveAll(tmp) }()

	err = f.copyFiles(ctx, path, names, tmp)
	if err != nil {
		return err
	}

	err = os.Rename(tmp, dir)
	if err != nil {
		return fmt.Errorf("keep package: %w", err)
	}

	return nil
}

// copyFiles writes the named files of the package into dir, and a module file when the chain has none.
func (f *Fetcher) copyFiles(ctx context.Context, path string, names []string, dir string) error {
	for _, name := range names {
		if name != filepath.Base(name) || name == ".." || name == "." {
			return fmt.Errorf("%w: file name %q", errAnswer, name)
		}

		body, err := f.Client.File(ctx, path, name)
		if err == nil {
			err = os.WriteFile(filepath.Join(dir, name), body, fileMode)
		}

		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}

	if slices.Contains(names, modFile) {
		return nil
	}

	mod := "module = " + strconv.Quote(path) + "\ngno = \"0.9\"\n"

	err := os.WriteFile(filepath.Join(dir, modFile), []byte(mod), fileMode)
	if err != nil {
		return fmt.Errorf("write %s: %w", modFile, err)
	}

	return nil
}
