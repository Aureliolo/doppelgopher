package releases_test

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Aureliolo/doppelgopher/internal/releases"
	"github.com/Aureliolo/doppelgopher/internal/testrealm"
)

type fake map[string]releases.Result

var errBuild = errors.New("does not build")

func (f fake) Check(_ string, ref releases.Ref) (releases.Result, error) {
	r, ok := f[ref.Name]
	if !ok {
		return releases.Result{}, errBuild
	}

	r.Ref = ref.Name

	return r, nil
}

type progressRun struct{ table, progress string }

// runProgress checks both refs through Progress and returns the table and what went to stderr.
func runProgress(t *testing.T, checker fake) progressRun {
	t.Helper()

	var log strings.Builder

	both := []releases.Ref{{Name: refMaster}, {Name: refOld}}

	got, err := releases.CheckAll(&releases.Progress{Checker: checker, W: &log}, "pkg", both)
	if err != nil {
		t.Fatal(err)
	}

	return progressRun{table: releases.Table("0.9", got), progress: log.String()}
}

func TestProgressWritesOneLinePerRefStartAndResult(t *testing.T) {
	t.Parallel()

	checker := fake{
		refOld:    {Tests: releases.TestsPass},
		refMaster: {Refused: "no cur", Tests: releases.TestsNotRun},
	}

	run := runProgress(t, checker)
	table, progress := run.table, run.progress

	if strings.Contains(table, "building") {
		t.Error("progress leaked into the table")
	}

	lines := strings.Split(strings.TrimSpace(progress), "\n")
	if len(lines) != 4 {
		t.Fatalf("want 4 lines, got %q", lines)
	}

	for _, want := range []string{
		"v1.8.1: building",
		"v1.8.1: deploy ok, tests pass, 0s",
		"master: building",
		"master: deploy refused: no cur, tests not run, 0s",
	} {
		if !slices.Contains(lines, want) {
			t.Errorf("progress lacks %q:\n%s", want, progress)
		}
	}
}

type probed struct {
	fake

	cached bool
	err    error
}

func (p probed) Cached(releases.Ref) (bool, error) { return p.cached, p.err }

func TestProgressSaysCachedWhenTheBuildIsReused(t *testing.T) {
	t.Parallel()

	var log strings.Builder

	checker := probed{fake: fake{refOld: {Tests: releases.TestsPass}}, cached: true}
	p := &releases.Progress{Checker: checker, W: &log}

	_, err := p.Check("pkg", releases.Ref{Name: refOld})
	if err != nil {
		t.Fatal(err)
	}

	got := log.String()
	if !strings.HasPrefix(got, "v1.8.1: cached\n") || strings.Contains(got, "building") {
		t.Errorf("progress %q", log.String())
	}
}

func TestMissingRefPrintsOneLine(t *testing.T) {
	t.Parallel()

	var log strings.Builder

	missing := fmt.Errorf("%w: v9", releases.ErrNoRef)
	p := &releases.Progress{Checker: probed{err: missing}, W: &log}

	_, err := releases.CheckAll(p, "pkg", []releases.Ref{{Name: "v9"}})
	if err == nil || err.Error() != "no such Gno ref: v9" || log.String() != "" {
		t.Errorf("error %v, progress %q", err, log.String())
	}
}

func TestProgressClosesABuildingLineWhenTheRefFails(t *testing.T) {
	t.Parallel()

	var log strings.Builder

	p := &releases.Progress{Checker: fake{}, W: &log}

	_, err := p.Check("pkg", releases.Ref{Name: "v9"})
	if !errors.Is(err, errBuild) {
		t.Fatalf("error %v", err)
	}

	if want := "v9: building\nv9: failed: does not build\n"; log.String() != want {
		t.Errorf("progress %q, want %q", log.String(), want)
	}
}

func TestProgressShowsHintAndFailureDetailUnderTheRow(t *testing.T) {
	t.Parallel()

	checker := fake{
		refOld: {
			Refused: "no mathx",
			Tests:   releases.TestsNotRun,
			Notes:   "v1.8.1: hint: pass -dep DIR",
		},
		refMaster: {
			Tests:        releases.TestsFail,
			FirstFailure: "TestPick",
			Notes:        "    Pick(1) = 2, want 1\n    second",
		},
	}

	run := runProgress(t, checker)
	table, progress := run.table, run.progress

	for _, want := range []string{
		"v1.8.1: hint: pass -dep DIR\n",
		"tests fail: TestPick, 0s\n    Pick(1) = 2, want 1\n    second\n",
	} {
		if !strings.Contains(progress, want) {
			t.Errorf("progress lacks %q:\n%s", want, progress)
		}
	}

	if strings.Contains(table, "want 1") || strings.Contains(table, "-dep") {
		t.Errorf("progress text leaked into the table:\n%s", table)
	}
}

func TestATestFailureAtOneRefIsNotADeployFailure(t *testing.T) {
	t.Parallel()

	refs := []releases.Ref{{Name: refOld}, {Name: refMaster}}
	checker := fake{
		refOld:    {Tests: releases.TestsPass},
		refMaster: {Tests: releases.TestsFail, FirstFailure: "TestTotal"},
	}

	got, err := releases.CheckAll(checker, "pkg", refs)
	if err != nil {
		t.Fatal(err)
	}

	if got[1].Refused != "" || !got[1].Broken() || releases.FirstBreak(got) != refMaster {
		t.Fatalf("results %+v", got)
	}

	table := releases.Table("0.9", got)
	wants := []string{
		"gnomod.toml gno: 0.9",
		"v1.8.1  ok      pass",
		"master  ok      fail: TestTotal",
		"First break: master",
	}

	for _, want := range wants {
		if !strings.Contains(table, want) {
			t.Errorf("table lacks %q:\n%s", want, table)
		}
	}
}

func TestARefusedDeploySaysTestsNotRun(t *testing.T) {
	t.Parallel()

	results := []releases.Result{{Ref: refMaster, Refused: "bad cur", Tests: releases.TestsNotRun}}

	for _, out := range []string{releases.Table("0.9", results), releases.Markdown("0.9", results)} {
		if strings.Count(out, "bad cur") != 1 || !strings.Contains(out, "not run") ||
			!strings.Contains(out, "First break: master") {
			t.Errorf("wrong output:\n%s", out)
		}
	}
}

func TestMarkdownEscapesPipes(t *testing.T) {
	t.Parallel()

	results := []releases.Result{{Ref: refMaster, Refused: "a | b", Tests: releases.TestsNone}}
	md := releases.Markdown("0.9", results)

	wants := []string{
		"| ref | deploy | tests |",
		"| master | refused: a \\| b | none |",
		"First break: master",
	}
	for _, want := range wants {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q:\n%s", want, md)
		}
	}
}

func TestCheckAllStopsOnAToolError(t *testing.T) {
	t.Parallel()

	_, err := releases.CheckAll(fake{}, "pkg", []releases.Ref{{Name: "v9"}})
	if !errors.Is(err, errBuild) || !strings.Contains(err.Error(), "v9") {
		t.Fatalf("error %v", err)
	}
}

const (
	refOld        = "v1.8.1"
	refMaster     = "master"
	fileProbe     = "probe.gno"
	fileProbeTest = "probe_test.gno"
	filetest      = "package main\n\nimport \"gno.land/r/demo/probe\"\n\nfunc main() {\n" +
		"\tprintln(probe.Total())\n}\n\n// Output:\n// 4\n"
	usersImport = "package probe\n\nimport \"gno.land/r/sys/users\"\n\n" +
		"func Total() bool { return users.IsNameTaken(\"nobodyzzz123\") }\n"
	importing = "package probe\n\nimport \"gno.land/p/nt/ufmt/v0\"\n\n" +
		"func Total() string { return ufmt.Sprintf(\"%d\", 3) }\n"
)

// TestRealRefs builds Gno v1.8.1 and master, which takes a few minutes.
func TestRealRefs(t *testing.T) {
	t.Parallel()

	if os.Getenv("DOPPELGOPHER_GNO") == "" {
		t.Skip("DOPPELGOPHER_GNO is not set, run: eval \"$(bash scripts/gno.sh)\"")
	}

	src, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}

	cache := t.TempDir()
	b := &releases.Builder{Src: src, Work: t.TempDir(), CacheDir: cache}
	both := []releases.Ref{{Name: refOld, Version: refOld}, {Name: refMaster, Version: refMaster}}

	// The subtests run in parallel after this function returns, so the cache is checked once they are done.
	t.Cleanup(func() { checkCache(t, cache, both) })

	for _, tc := range realCases(both) {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := releases.CheckAll(b, testrealm.Write(t, tc.files), tc.refs)
			if err != nil {
				t.Fatal(err)
			}

			for _, r := range got {
				if (r.Refused != "") != (tc.want == releases.TestsNotRun) || r.Tests != tc.want {
					t.Fatalf("results %+v", got)
				}
			}
		})
	}
}

// checkCache wants one finished entry per ref and no temporary one.
func checkCache(t *testing.T, cache string, refs []releases.Ref) {
	t.Helper()

	entries, err := os.ReadDir(cache)
	if err != nil || len(entries) != len(refs) {
		t.Errorf("cache holds %d entries (%v), want one per ref", len(entries), err)
	}

	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "tmp-") {
			t.Errorf("temporary entry %s left in the cache", e.Name())
		}
	}
}

type realCase struct {
	name, want string
	files      map[string]string
	refs       []releases.Ref
}

func realCases(both []releases.Ref) []realCase {
	source := "package probe\n\nfunc Total() int { return 3 }\n"

	return []realCase{
		{
			"clean realm works everywhere",
			releases.TestsPass,
			map[string]string{
				fileProbe:     source,
				fileProbeTest: testFile("if Total() != 3 {\n\t\tt.Fatal(\"bad\")\n\t}"),
			},
			both,
		},
		{
			"a refused deploy does not run the tests",
			releases.TestsNotRun,
			map[string]string{
				fileProbe:     "package probe\n\nfunc Total() int {\n\tcur := 0\n\tcur++\n\n\treturn cur\n}\n",
				fileProbeTest: testFile("if Total() != 1 {\n\t\tt.Fatal(\"bad\")\n\t}"),
			},
			both[1:],
		},
		{
			"a failing test is a test failure", releases.TestsFail,
			map[string]string{fileProbe: source, fileProbeTest: testFile("t.Fatal(\"bad\")")},
			both[:1],
		},
		{
			"a failing filetest is a test failure", releases.TestsFail,
			map[string]string{fileProbe: source, "z_total_filetest.gno": filetest},
			both[:1],
		},
		{
			"a gno.land import resolves from the ref's examples",
			releases.TestsPass,
			map[string]string{
				fileProbe:     importing,
				fileProbeTest: testFile("if Total() != \"3\" {\n\t\tt.Fatal(\"bad\")\n\t}"),
			},
			both[:1],
		},
		{
			"a panicking test is a test failure", releases.TestsFail,
			map[string]string{fileProbe: source, fileProbeTest: testFile("panic(\"boom\")")},
			both[:1],
		},
		{
			"a test file that does not parse is a test failure", releases.TestsFail,
			map[string]string{fileProbe: source, fileProbeTest: "package probe\n\nfunc (\n"},
			both[:1],
		},
		{
			"a gno.land/r import resolves from the ref's examples",
			releases.TestsPass,
			map[string]string{
				fileProbe:     usersImport,
				fileProbeTest: testFile("if Total() {\n\t\tt.Fatal(\"bad\")\n\t}"),
			},
			both[:1],
		},
	}
}

func testFile(body string) string {
	return "package probe\n\nimport \"testing\"\n\nfunc TestTotal(t *testing.T) {\n\t" + body + "\n}\n"
}

func TestNoTestsIsNotReportedAsWorking(t *testing.T) {
	t.Parallel()

	results := []releases.Result{
		{Ref: refOld, Tests: releases.TestsNone},
		{Ref: refMaster, Tests: releases.TestsNone},
	}

	for _, out := range []string{releases.Table("0.9", results), releases.Markdown("0.9", results)} {
		if strings.Contains(out, "Works at every ref") ||
			!strings.Contains(out, "Deploys at every ref") || !strings.Contains(out, "no tests") {
			t.Errorf("wrong verdict:\n%s", out)
		}
	}

	if releases.FirstBreak(results) != "" {
		t.Fatal("no tests is not a break")
	}
}

type countingProbe struct {
	fake

	missing string
	checks  *int
}

func (c countingProbe) Check(pkg string, ref releases.Ref) (releases.Result, error) {
	*c.checks++

	return c.fake.Check(pkg, ref)
}

func (c countingProbe) Cached(ref releases.Ref) (bool, error) {
	if ref.Name == c.missing {
		return false, fmt.Errorf("%w: %s", releases.ErrNoRef, ref.Name)
	}

	return false, nil
}

func TestAMissingRefAmongSeveralFailsBeforeAnyBuild(t *testing.T) {
	t.Parallel()

	var log strings.Builder

	checks := 0
	checker := countingProbe{
		fake:    fake{refOld: {Tests: releases.TestsPass}},
		missing: "v9.9.9",
		checks:  &checks,
	}
	p := &releases.Progress{Checker: checker, W: &log}

	_, err := releases.CheckAll(p, "pkg", []releases.Ref{{Name: refOld}, {Name: "v9.9.9"}})
	if err == nil || err.Error() != "no such Gno ref: v9.9.9" || checks != 0 || log.String() != "" {
		t.Errorf("error %v, builds %d, progress %q", err, checks, log.String())
	}
}

type slowProbe struct {
	fake

	mu      *sync.Mutex
	probes  map[string]int
	running *int
	peak    *int
}

func (s slowProbe) Cached(ref releases.Ref) (bool, error) {
	s.mu.Lock()
	s.probes[ref.Name]++
	*s.running++
	*s.peak = max(*s.peak, *s.running)
	s.mu.Unlock()

	time.Sleep(50 * time.Millisecond)

	s.mu.Lock()
	*s.running--
	s.mu.Unlock()

	return false, nil
}

func TestEachRefIsProbedOnceAndTheProbesOverlap(t *testing.T) {
	t.Parallel()

	var (
		mu            sync.Mutex
		running, peak int
	)

	names := []string{"a", "b", "c", "d", "e", "f"}
	results := fake{}
	refs := make([]releases.Ref, 0, len(names))

	for _, name := range names {
		results[name] = releases.Result{Tests: releases.TestsPass}
		refs = append(refs, releases.Ref{Name: name})
	}

	probes := map[string]int{}
	checker := slowProbe{fake: results, mu: &mu, probes: probes, running: &running, peak: &peak}
	p := &releases.Progress{Checker: checker, W: io.Discard}

	_, err := releases.CheckAll(p, "pkg", refs)
	if err != nil {
		t.Fatal(err)
	}

	for _, name := range names {
		if probes[name] != 1 {
			t.Errorf("ref %s probed %d times, want 1", name, probes[name])
		}
	}

	if peak < 2 {
		t.Errorf("at most %d probes at once, want them to overlap", peak)
	}
}

const (
	badDep     = "package depp\n\nfunc One() int {\n\tcur := 0\n\tcur++\n\n\treturn cur\n}\n"
	depImport  = "package probe\n\nimport \"gno.land/p/demo/depp\"\n\nfunc Total() int { return depp.One() }\n"
	depModBody = "module = \"gno.land/p/demo/depp\"\ngno = \"0.9\"\n"
)

func writeBadDep(t *testing.T) string {
	t.Helper()

	dep := testrealm.Write(t, map[string]string{"depp.gno": badDep})

	err := os.WriteFile(filepath.Join(dep, "gnomod.toml"), []byte(depModBody), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	return dep
}

func checkAtMaster(t *testing.T, b *releases.Builder, files map[string]string) releases.Result {
	t.Helper()

	b.Src, b.Work, b.CacheDir = realSrc(t), t.TempDir(), t.TempDir()

	master := []releases.Ref{{Name: refMaster, Version: refMaster}}

	got, err := releases.CheckAll(b, testrealm.Write(t, files), master)
	if err != nil {
		t.Fatal(err)
	}

	return got[0]
}

func realSrc(t *testing.T) string {
	t.Helper()

	if os.Getenv("DOPPELGOPHER_GNO") == "" {
		t.Skip("DOPPELGOPHER_GNO is not set, run: eval \"$(bash scripts/gno.sh)\"")
	}

	src, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}

	return src
}

func TestChainDepBreakingANewDeployRuleIsAcceptedButTheRealmIsRefused(t *testing.T) {
	t.Parallel()

	dep := writeBadDep(t)
	b := &releases.Builder{Resolve: func(string, string) (releases.Deps, error) {
		return releases.Deps{Deploy: []string{dep}}, nil
	}}

	if got := checkAtMaster(t, b, map[string]string{fileProbe: depImport}); got.Refused != "" {
		t.Errorf("a dep the chain holds was refused: %s", got.Refused)
	}

	asRealm := strings.Replace(badDep, "package depp", "package probe", 1)

	realm := map[string]string{fileProbe: asRealm}
	if got := checkAtMaster(t, &releases.Builder{}, realm); got.Refused == "" {
		t.Error("the same code as the realm was accepted")
	}
}

func TestUserDepBreakingANewDeployRuleIsRefused(t *testing.T) {
	t.Parallel()

	b := &releases.Builder{Deps: []string{writeBadDep(t)}}

	if got := checkAtMaster(t, b, map[string]string{fileProbe: depImport}); got.Refused == "" {
		t.Error("a user dep that breaks a deploy rule was accepted")
	}
}
