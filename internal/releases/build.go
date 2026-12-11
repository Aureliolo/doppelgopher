package releases

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
)

const (
	gnoModule  = "github.com/gnolang/gno"
	exitRefuse = 1
	dirMode    = 0o700
	fileMode   = 0o600
)

var failedTest = regexp.MustCompile(`(?m)^\s*--- FAIL: (\S+)`)

// Builder checks a package at each ref. For a ref it builds this repository's own binary against that Gno release,
// which deploys the package through the release's keeper, and the release's gno CLI, which runs its tests.
// The repository's go.mod is never changed: each ref gets a copy of it. Builds use a private Go cache.
type Builder struct {
	// Src is the root of this repository.
	Src string
	// Work is a scratch directory the caller removes. It holds the Go cache and gno's home.
	Work string

	mu     sync.Mutex
	builds map[string]*build
}

// build is the outcome of building one ref, made once however many packages are checked at it.
type build struct {
	tools

	once sync.Once
	err  error
}

type tools struct {
	doppelgopher, gno, gnoRoot, gnoHome string
}

// Check deploys the package in pkg at ref and runs its tests there.
func (b *Builder) Check(pkg string, ref Ref) (Result, error) {
	t, err := b.build(ref)
	if err != nil {
		return Result{}, err
	}

	res := Result{Ref: ref.Name}

	res.Refused, err = deploy(t, pkg)
	if err != nil {
		return Result{}, err
	}

	err = test(t, pkg, &res)

	return res, err
}

func (b *Builder) build(ref Ref) (tools, error) {
	b.mu.Lock()

	if b.builds == nil {
		b.builds = map[string]*build{}
	}

	bd, ok := b.builds[ref.Name]
	if !ok {
		bd = &build{}
		b.builds[ref.Name] = bd
	}

	b.mu.Unlock()

	bd.once.Do(func() { bd.tools, bd.err = b.buildOnce(ref) })

	return bd.tools, bd.err
}

func (b *Builder) goCmd(args ...string) (string, error) {
	cmd := exec.Command("go", args...) //nolint:gosec,noctx // fixed program, arguments made here
	cmd.Dir = b.Src
	cmd.Env = append(
		os.Environ(),
		"GOCACHE="+filepath.Join(b.Work, "gocache"),
		"GOFLAGS=-modcacherw",
	)

	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("go %s: %w\n%s", strings.Join(args, " "), err, out)
	}

	return strings.TrimSpace(string(out)), nil
}

func (b *Builder) buildOnce(ref Ref) (tools, error) {
	dir := filepath.Join(b.Work, ref.Name)

	err := os.MkdirAll(dir, dirMode)
	if err != nil {
		return tools{}, fmt.Errorf("make work directory: %w", err)
	}

	for _, name := range []string{"go.mod", "go.sum"} {
		//nolint:gosec // the repository's own files
		data, readErr := os.ReadFile(filepath.Join(b.Src, name))
		if readErr != nil {
			return tools{}, fmt.Errorf("read %s: %w", name, readErr)
		}

		//nolint:gosec // under the scratch directory
		err = os.WriteFile(filepath.Join(dir, "m"+filepath.Ext(name)), data, fileMode)
		if err != nil {
			return tools{}, fmt.Errorf("copy %s: %w", name, err)
		}
	}

	modfile := "-modfile=" + filepath.Join(dir, "m.mod")
	t := tools{
		doppelgopher: filepath.Join(dir, "dg"+exe()),
		gno:          filepath.Join(dir, "gno"+exe()),
		gnoHome:      filepath.Join(b.Work, "gnohome"),
	}

	steps := [][]string{
		{
			"get",
			modfile,
			gnoModule + "@" + ref.Version,
			gnoModule + "/gnovm/cmd/gno@" + ref.Version,
		},
		{"build", modfile, "-o", t.doppelgopher, "./cmd/doppelgopher"},
		{"build", modfile, "-o", t.gno, gnoModule + "/gnovm/cmd/gno"},
	}
	for _, args := range steps {
		_, err = b.goCmd(args...)
		if err != nil {
			return tools{}, err
		}
	}

	t.gnoRoot, err = b.goCmd("list", modfile, "-m", "-f", "{{.Dir}}", gnoModule)

	return t, err
}

func exe() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}

	return ""
}

// deploy returns the refusal's reason, empty when the package deployed.
func deploy(t tools, pkg string) (string, error) {
	//nolint:gosec,noctx // a binary built above
	cmd := exec.Command(t.doppelgopher, "deploy", "-pkg", pkg)

	var stdout, stderr bytes.Buffer

	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	err := cmd.Run()
	if err == nil {
		return "", nil
	}

	exitErr := &exec.ExitError{}
	if errors.As(err, &exitErr) && exitErr.ExitCode() == exitRefuse {
		return strings.TrimSpace(stdout.String()), nil
	}

	return "", fmt.Errorf("deploy: %w\n%s", err, stderr.String())
}

// test runs the package's tests with the ref's gno and records the outcome and the first failure in res.
func test(t tools, pkg string, res *Result) error {
	files, err := filepath.Glob(filepath.Join(pkg, "*_test.gno"))
	if err != nil {
		return fmt.Errorf("find tests: %w", err)
	}

	res.Tests = TestsNone

	if len(files) == 0 {
		return nil
	}

	cmd := exec.Command(t.gno, "test", "-v", ".") //nolint:gosec,noctx // a binary built above
	cmd.Dir = pkg

	cmd.Env = append(os.Environ(), "GNOROOT="+t.gnoRoot, "GNOHOME="+t.gnoHome)

	out, err := cmd.CombinedOutput()
	if err == nil {
		res.Tests = TestsPass

		return nil
	}

	exitErr := &exec.ExitError{}
	if !errors.As(err, &exitErr) {
		return fmt.Errorf("gno test: %w", err)
	}

	res.Tests = TestsFail
	res.FirstFailure = firstReason(string(out))

	if m := failedTest.FindSubmatch(out); m != nil {
		res.FirstFailure = string(m[1])
	}

	return nil
}

// firstReason is the first line of gno's output that is not a note about copying a package.
func firstReason(out string) string {
	for line := range strings.Lines(out) {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "gno: downloading") {
			return line
		}
	}

	return "no output"
}
