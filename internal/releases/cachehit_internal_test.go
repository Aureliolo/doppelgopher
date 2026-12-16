package releases

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const movingRef = "master"

// fakeGo stands in for the go command: refs resolve to commits, builds write empty binaries.
type fakeGo struct {
	mu      sync.Mutex
	commits map[string]string
	root    string
	gets    []string
}

func (f *fakeGo) run(args ...string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	joined := strings.Join(args, " ")
	last := args[len(args)-1]

	switch {
	case args[0] == "get":
		f.gets = append(f.gets, joined)
	case args[0] == "list" && strings.Contains(joined, ".Origin"):
		_, version, _ := strings.Cut(last, "@")

		return f.commits[version], nil
	case args[0] == "list":
		return f.root, nil
	case args[0] == "build":
		for i, a := range args {
			if a == "-o" {
				err := os.WriteFile(args[i+1], []byte("binary"), fileMode)
				if err != nil {
					return "", fmt.Errorf("fake build: %w", err)
				}
			}
		}
	default:
	}

	return "", nil
}

func newFakeSrc(t *testing.T) string {
	t.Helper()

	src := t.TempDir()

	for _, name := range []string{"go.mod", "go.sum"} {
		err := os.WriteFile(filepath.Join(src, name), []byte(name), fileMode)
		if err != nil {
			t.Fatal(err)
		}
	}

	for _, name := range []string{"cmd", "internal"} {
		err := os.Mkdir(filepath.Join(src, name), dirMode)
		if err != nil {
			t.Fatal(err)
		}
	}

	return src
}

func buildAt(t *testing.T, src, cache string, f *fakeGo) {
	t.Helper()

	b := &Builder{Src: src, Work: t.TempDir(), CacheDir: cache, run: f.run}

	_, err := b.build(Ref{Name: movingRef, Version: movingRef})
	if err != nil {
		t.Fatal(err)
	}
}

func TestCacheHitSkipsTheBuildAndANewCommitMisses(t *testing.T) {
	t.Parallel()

	root := t.TempDir()

	err := os.MkdirAll(filepath.Join(root, "examples"), dirMode)
	if err != nil {
		t.Fatal(err)
	}

	src, cache := newFakeSrc(t), t.TempDir()
	f := &fakeGo{commits: map[string]string{movingRef: "aaa"}, root: root}

	buildAt(t, src, cache, f)

	if len(f.gets) != 1 || !strings.Contains(f.gets[0], "@aaa") ||
		strings.Contains(f.gets[0], "@"+movingRef) {
		t.Fatalf("want one go get at the resolved commit, got %v", f.gets)
	}

	buildAt(t, src, cache, f)

	if len(f.gets) != 1 {
		t.Fatalf("a cached ref was built again: %v", f.gets)
	}

	f.commits[movingRef] = "bbb"

	buildAt(t, src, cache, f)

	if len(f.gets) != 2 || !strings.Contains(f.gets[1], "@bbb") {
		t.Fatalf("a new commit did not rebuild: %v", f.gets)
	}
}

var errUnknownRevision = errors.New("go list: invalid version: unknown revision v9.9.9")

var errNetwork = errors.New("go list: invalid version: Get proxy.golang.org: connection refused")

var missingRef = Ref{Name: "v9.9.9", Version: "v9.9.9"}

func TestCachedTellsAReusedBuildAndAMissingRef(t *testing.T) {
	t.Parallel()

	src, cache := newFakeSrc(t), t.TempDir()
	root := rootWithExamples(t)

	f := &fakeGo{commits: map[string]string{movingRef: "c1"}, root: root}
	b := &Builder{Src: src, Work: t.TempDir(), CacheDir: cache, run: f.run}
	ref := Ref{Name: movingRef, Version: movingRef}

	got, err := b.Cached(ref)
	if err != nil || got {
		t.Fatalf("before a build: %v, %v", got, err)
	}

	buildAt(t, src, cache, f)

	got, err = b.Cached(ref)
	if err != nil || !got {
		t.Fatalf("after a build: %v, %v", got, err)
	}

	gone := &Builder{Src: src, Work: t.TempDir(), run: func(...string) (string, error) {
		return "", errUnknownRevision
	}}

	_, err = gone.Cached(missingRef)
	if !errors.Is(err, ErrNoRef) {
		t.Fatalf("missing ref gave %v", err)
	}

	down := &Builder{Src: src, Work: t.TempDir(), run: func(...string) (string, error) {
		return "", errNetwork
	}}

	_, err = down.Cached(missingRef)
	if err == nil || errors.Is(err, ErrNoRef) {
		t.Fatalf("a network error gave %v", err)
	}
}

func rootWithExamples(t *testing.T) string {
	t.Helper()

	root := t.TempDir()

	err := os.MkdirAll(filepath.Join(root, "examples"), dirMode)
	if err != nil {
		t.Fatal(err)
	}

	return root
}

var errResolve = errors.New("cannot resolve")

func TestResolveReplacesDepsAndItsErrorEndsTheCheck(t *testing.T) {
	t.Parallel()

	root := rootWithExamples(t)

	f := &fakeGo{commits: map[string]string{movingRef: "c1"}, root: root}

	b := &Builder{
		Src:  newFakeSrc(t),
		Work: t.TempDir(),
		run:  f.run,
		Resolve: func(_, examples string) ([]string, error) {
			if examples != filepath.Join(root, "examples") {
				t.Errorf("examples %q", examples)
			}

			return nil, errResolve
		},
	}
	ref := Ref{Name: movingRef, Version: movingRef}

	_, err := b.Check(t.TempDir(), ref)
	if !errors.Is(err, errResolve) {
		t.Fatalf("Check gave %v", err)
	}

	commit, err := b.Commit(ref)
	if err != nil || commit != "c1" {
		t.Fatalf("Commit gave %q, %v", commit, err)
	}
}

func TestWorkspaceReplacesAnExamplePackageAtTheSamePath(t *testing.T) {
	t.Parallel()

	root, pkg, ws := t.TempDir(), t.TempDir(), t.TempDir()
	old := filepath.Join(root, "examples", "gno.land", "r", "x")

	for path, body := range map[string]string{
		filepath.Join(old, "old.gno"):        "package x",
		filepath.Join(pkg, "new.gno"):        "package x",
		filepath.Join(pkg, "gnomod.toml"):    "module = \"gno.land/r/x\"\ngno = \"0.9\"\n",
		filepath.Join(root, "examples", "k"): "",
	} {
		err := os.MkdirAll(filepath.Dir(path), dirMode)
		if err == nil {
			err = os.WriteFile(path, []byte(body), fileMode)
		}

		if err != nil {
			t.Fatal(err)
		}
	}

	dir, err := workspace(tools{gnoRoot: root}, pkg, nil, ws)
	if err != nil {
		t.Fatal(err)
	}

	_, oldErr := os.Stat(filepath.Join(dir, "old.gno"))
	_, newErr := os.Stat(filepath.Join(dir, "new.gno"))

	if !errors.Is(oldErr, os.ErrNotExist) || newErr != nil {
		t.Fatalf("old %v, new %v", oldErr, newErr)
	}
}
