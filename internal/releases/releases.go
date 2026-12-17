// Package releases checks one package against several Gno releases: does it deploy, and do its tests pass.
package releases

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"
)

// Test outcomes.
const (
	TestsPass = "pass"
	TestsFail = "fail"
	TestsNone = "none"
	// TestsNotRun is the outcome when the deploy was refused: the tests are not run at that ref.
	TestsNotRun = "not run"
)

// MaxWorkers is how many refs are checked at once.
const MaxWorkers = 4

// Ref is a Gno release to check: its name, and the module version that selects it (a commit, or the name itself).
type Ref struct {
	Name    string
	Version string
}

// Result is what one ref says about the package.
type Result struct {
	Ref string
	// Refused is the first line of the deploy gate's reason, empty when the package deployed.
	Refused string
	Tests   string
	// FirstFailure names the first failing test, or the first line of the output when none is named.
	FirstFailure string
	// Notes are extra lines for the progress output only: a hint for a refusal, or the failing test's message.
	Notes string
	// Skipped says which test files were left out because a package they import is not on the chain, empty when
	// every test ran.
	Skipped string
	// GasOnly is set with TestsFail when every failure is a filetest whose only difference is its Gas golden.
	GasOnly bool
}

// Broken reports whether the package does not deploy or its tests fail.
func (r *Result) Broken() bool { return r.Refused != "" || r.Tests == TestsFail }

// Checker checks the package in a directory at one ref.
type Checker interface {
	Check(pkg string, ref Ref) (Result, error)
}

// ErrNoRef is the error for a Gno ref that does not exist.
var ErrNoRef = errors.New("no such Gno ref")

// cacheProber is a Checker that can say before a check whether the ref's build is reused. Its error is ErrNoRef
// when the ref does not exist.
type cacheProber interface {
	Cached(ref Ref) (bool, error)
}

// Progress is a Checker that writes each ref's start and result row to W as they happen.
type Progress struct {
	Checker Checker
	W       io.Writer
	mu      sync.Mutex
	probed  map[string]probe
}

type probe struct {
	cached bool
	err    error
}

// Cached forwards the wrapped checker's probe, so CheckAll can find a missing ref before any build.
// Each ref is probed once: the answer is kept for Check.
func (p *Progress) Cached(ref Ref) (bool, error) {
	prober, ok := p.Checker.(cacheProber)
	if !ok {
		return false, nil
	}

	p.mu.Lock()
	known, seen := p.probed[ref.Name]
	p.mu.Unlock()

	if seen {
		return known.cached, known.err
	}

	cached, err := prober.Cached(ref)

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.probed == nil {
		p.probed = map[string]probe{}
	}

	p.probed[ref.Name] = probe{cached, err}

	return cached, err //nolint:wrapcheck // the error names the ref
}

// Check runs the wrapped checker and reports around it.
func (p *Progress) Check(pkg string, ref Ref) (Result, error) {
	state := "building"

	cached, err := p.Cached(ref)
	if errors.Is(err, ErrNoRef) {
		return Result{}, err
	}

	if err == nil && cached {
		state = "cached"
	}

	p.sayf("%s: %s", ref.Name, state)

	start := time.Now()

	res, err := p.Checker.Check(pkg, ref)
	if err == nil {
		c := res.cells()
		secs := int(time.Since(start).Seconds())
		row := fmt.Sprintf("%s: deploy %s, tests %s, %ds", ref.Name, c.deploy, c.tests, secs)

		if res.Notes != "" {
			row += "\n" + res.Notes
		}

		p.sayf("%s", row)
	} else {
		p.sayf("%s: failed: %v", ref.Name, err)
	}

	return res, err //nolint:wrapcheck // CheckAll names the ref
}

func (p *Progress) sayf(format string, args ...any) {
	p.mu.Lock()
	defer p.mu.Unlock()

	_, _ = fmt.Fprintf(p.W, format+"\n", args...)
}

// CheckAll runs the checker on every ref, at most MaxWorkers at once, and returns the results in the order of refs.
// A checker that can probe is asked about every ref first, so a missing one fails before any build starts.
func CheckAll(checker Checker, pkg string, refs []Ref) ([]Result, error) {
	sem := make(chan struct{}, MaxWorkers)

	if prober, ok := checker.(cacheProber); ok {
		probeErrs := make([]error, len(refs))

		var probes sync.WaitGroup

		for i, ref := range refs {
			probes.Go(func() {
				sem <- struct{}{}

				defer func() { <-sem }()

				_, probeErrs[i] = prober.Cached(ref)
			})
		}

		probes.Wait()

		for _, err := range probeErrs {
			if errors.Is(err, ErrNoRef) {
				return nil, err
			}
		}
	}

	results := make([]Result, len(refs))
	errs := make([]error, len(refs))

	var wg sync.WaitGroup

	for i, ref := range refs {
		wg.Go(func() {
			sem <- struct{}{}

			defer func() { <-sem }()

			results[i], errs[i] = checker.Check(pkg, ref)
		})
	}

	wg.Wait()

	for i, err := range errs {
		if errors.Is(err, ErrNoRef) {
			return nil, err
		}

		if err != nil {
			return nil, fmt.Errorf("%s: %w", refs[i].Name, err)
		}
	}

	return results, nil
}

// FirstBreak names the first ref that breaks the package, or returns "" when none does.
func FirstBreak(results []Result) string {
	for _, r := range results {
		if r.Broken() {
			return r.Ref
		}
	}

	return ""
}

type cells struct{ deploy, tests string }

func (r *Result) cells() cells {
	c := cells{deploy: "ok", tests: r.Tests}
	if r.Refused != "" {
		c.deploy = "refused: " + r.Refused
	}

	if r.Tests == TestsFail {
		c.tests = "fail: " + r.FirstFailure
	}

	return c
}

func verdict(results []Result) string {
	if ref := FirstBreak(results); ref != "" {
		return "First break: " + ref
	}

	ranTests := func(r Result) bool { return r.Tests != TestsNone }
	if len(results) > 0 && !slices.ContainsFunc(results, ranTests) {
		return "Deploys at every ref. The package has no tests, so that it works was not checked."
	}

	return "Works at every ref."
}

// Table is the plain-text table. gno is the gno field of gnomod.toml.
func Table(gno string, results []Result) string {
	rows := make([][3]string, 0, len(results)+1)
	rows = append(rows, [3]string{"ref", "deploy", "tests"})

	refWidth, deployWidth := len(rows[0][0]), len(rows[0][1])

	for _, r := range results {
		c := r.cells()
		rows = append(rows, [3]string{r.Ref, c.deploy, c.tests})
		refWidth, deployWidth = max(refWidth, len(r.Ref)), max(deployWidth, len(c.deploy))
	}

	lines := []string{"gnomod.toml gno: " + gno, ""}
	for _, row := range rows {
		lines = append(
			lines,
			fmt.Sprintf("%-*s  %-*s  %s", refWidth, row[0], deployWidth, row[1], row[2]),
		)
	}

	return strings.Join(append(lines, "", verdict(results), ""), "\n")
}

// Markdown is the same table for a GitHub job summary.
func Markdown(gno string, results []Result) string {
	lines := []string{
		"gnomod.toml gno: " + escape(gno),
		"",
		"| ref | deploy | tests |",
		"| --- | --- | --- |",
	}

	for _, r := range results {
		c := r.cells()
		lines = append(
			lines,
			fmt.Sprintf("| %s | %s | %s |", escape(r.Ref), escape(c.deploy), escape(c.tests)),
		)
	}

	return strings.Join(append(lines, "", verdict(results), ""), "\n")
}

func escape(s string) string { return strings.ReplaceAll(s, "|", "\\|") }
