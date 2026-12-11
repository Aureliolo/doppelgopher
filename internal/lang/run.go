package lang

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	maxOutput   = 64 << 10
	waitDelay   = 2 * time.Second
	warmupLimit = 5 * time.Minute
	dirMode     = 0o750
	fileMode    = 0o600
)

// Output is what one implementation printed and how it ended.
type Output struct {
	Text     string
	Failed   bool
	TimedOut bool
}

// Outcome is the result of running one program under both implementations.
type Outcome struct {
	Go, Gno       Output
	GoBuildFailed bool
}

// runner runs programs in private slot directories under one temporary root.
type runner struct {
	cfg       *Config
	root      string
	slots     chan string
	goVersion string
	// stub replaces execute in tests that need no toolchain.
	stub func(ctx context.Context, src string) Outcome
}

var errToolchain = errors.New("toolchain")

// warmUnit touches every package the programs import.
var warmUnit = Unit{
	Label: "warm-up",
	Body:  "return pF(1) + strings.ToUpper(\"a\") + strconv.Itoa(utf8.RuneLen('a'))",
}

const warmWant = "@warm-up: 3ff0000000000000 A1\n"

func newRunner(ctx context.Context, cfg *Config) (*runner, error) {
	root, err := os.MkdirTemp(cfg.TempDir, "doppelgopher-lang-")
	if err != nil {
		return nil, fmt.Errorf("make work dir: %w", err)
	}

	r := &runner{cfg: cfg, root: root, slots: make(chan string, cfg.Workers)}

	for i := range cfg.Workers {
		dir := filepath.Join(root, "w"+strconv.Itoa(i))

		err = os.MkdirAll(dir, dirMode)
		if err != nil {
			r.close()

			return nil, fmt.Errorf("make slot dir: %w", err)
		}

		r.slots <- dir
	}

	err = os.MkdirAll(filepath.Join(root, "gotmp"), dirMode)
	if err != nil {
		r.close()

		return nil, fmt.Errorf("make temp dir: %w", err)
	}

	err = r.warmUp(ctx)
	if err != nil {
		r.close()

		return nil, err
	}

	return r, nil
}

// warmUp builds the standard library into the private cache once, so parallel first builds do not time out.
func (r *runner) warmUp(ctx context.Context) error {
	version := r.command(ctx, warmupLimit, r.root, r.goEnv(), "go", "env", "GOVERSION")
	if version.Failed {
		return fmt.Errorf("%w: go env GOVERSION: %s", errToolchain, version.Text)
	}

	r.goVersion = strings.TrimSpace(version.Text)

	dir := <-r.slots
	defer func() { r.slots <- dir }()

	src := Render([]Unit{warmUnit})

	out, built := r.runGo(ctx, dir, src, warmupLimit)
	if !built || out.Failed || out.Text != warmWant {
		return fmt.Errorf("%w: go warm-up program printed %q", errToolchain, out.Text)
	}

	// A broken GNOROOT or gno path would otherwise turn every case into a bogus finding.
	gnoOut := r.runGno(ctx, dir, src)
	if gnoOut.Failed || gnoOut.Text != warmWant {
		return fmt.Errorf("%w: gno warm-up program printed %q", errToolchain, gnoOut.Text)
	}

	return nil
}

func (r *runner) close() { _ = os.RemoveAll(r.root) }

func (r *runner) goEnv() []string {
	return []string{
		"GOCACHE=" + filepath.Join(r.root, "gocache"),
		"GOTMPDIR=" + filepath.Join(r.root, "gotmp"),
		"CGO_ENABLED=0",
		"GOFLAGS=",
		"GOOS=" + runtime.GOOS,
		"GOARCH=" + runtime.GOARCH,
		"GOAMD64=",
		"GOEXPERIMENT=",
		"GODEBUG=",
		"GOTOOLCHAIN=local",
	}
}

// programEnv pins what a built program reads at run time, so the caller's settings cannot change its output.
func programEnv() []string { return []string{"GODEBUG=", "GOTRACEBACK=single"} }

// execute runs src under Go and under Gno in a free slot.
func (r *runner) execute(ctx context.Context, src string) Outcome {
	if r.stub != nil {
		return r.stub(ctx, src)
	}

	dir := <-r.slots
	defer func() { r.slots <- dir }()

	goOut, built := r.runGo(ctx, dir, src, r.cfg.Timeout)
	if !built {
		return Outcome{Go: goOut, GoBuildFailed: true}
	}

	return Outcome{Go: goOut, Gno: r.runGno(ctx, dir, src)}
}

// runGo builds src and runs the binary. It reports whether the build worked.
func (r *runner) runGo(ctx context.Context, dir, src string, limit time.Duration) (Output, bool) {
	exe := filepath.Join(dir, "prog")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}

	defer func() { _ = os.Remove(exe) }()

	err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), fileMode)
	if err != nil {
		return Output{Text: err.Error(), Failed: true}, false
	}

	build := r.command(
		ctx,
		limit,
		dir,
		r.goEnv(),
		"go",
		"build",
		"-ldflags=-s -w",
		"-o",
		exe,
		"main.go",
	)
	if build.Failed {
		return build, false
	}

	return r.command(ctx, limit, dir, programEnv(), exe), true
}

func (r *runner) runGno(ctx context.Context, dir, src string) Output {
	err := os.WriteFile(filepath.Join(dir, "main.gno"), []byte(src), fileMode)
	if err != nil {
		return Output{Text: err.Error(), Failed: true}
	}

	env := []string{"GNOROOT=" + r.cfg.GnoRoot, "GNOHOME=" + filepath.Join(r.root, "gnohome")}

	return r.command(ctx, r.cfg.Timeout, dir, env, r.cfg.Gno, "run", "main.gno")
}

// command runs one process and returns its combined output, with the work dir paths removed.
func (r *runner) command(
	ctx context.Context, limit time.Duration, dir string, env []string, name string, args ...string,
) Output {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()

	//nolint:gosec // the binaries come from the caller's flags
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir

	cmd.Env = append(os.Environ(), env...)
	cmd.WaitDelay = waitDelay

	var buf bytes.Buffer

	cmd.Stdout, cmd.Stderr = &buf, &buf

	err := cmd.Run()
	text := buf.String()[:min(buf.Len(), maxOutput)]

	for _, p := range []string{r.root, filepath.ToSlash(r.root), r.cfg.GnoRoot} {
		if p != "" {
			text = strings.ReplaceAll(text, p, ".")
		}
	}

	return Output{
		Text:     text,
		Failed:   err != nil,
		TimedOut: err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded),
	}
}
