package releases

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeEntry(t *testing.T, dir, gnoRoot string) {
	t.Helper()

	err := errors.Join(
		os.MkdirAll(filepath.Join(gnoRoot, "examples"), dirMode),
		os.MkdirAll(dir, dirMode),
	)
	if err != nil {
		t.Fatal(err)
	}

	e := entryTools(dir)
	for _, path := range []string{e.doppelgopher, e.gno} {
		err = os.WriteFile(path, []byte("binary"), fileMode)
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestPublishedBuildIsFoundAgain(t *testing.T) {
	t.Parallel()

	cache, gnoRoot := t.TempDir(), t.TempDir()

	tmp, err := newEntryDir(cache)
	if err != nil {
		t.Fatal(err)
	}

	writeEntry(t, tmp, gnoRoot)

	if _, ok := lookup(cache, "k"); ok {
		t.Fatal("found an entry before it was published")
	}

	got, err := publish(cache, "k", tmp, gnoRoot)
	if err != nil || got.gnoRoot != gnoRoot {
		t.Fatalf("publish gave %+v, %v", got, err)
	}

	again, ok := lookup(cache, "k")
	if !ok || again != got {
		t.Fatalf("lookup gave %+v, %v, want %+v", again, ok, got)
	}

	_, err = os.Stat(tmp)
	if !os.IsNotExist(err) {
		t.Fatalf("temporary entry left behind: %v", err)
	}
}

func TestHalfWrittenEntryIsNeverUsed(t *testing.T) {
	t.Parallel()

	cache, gnoRoot := t.TempDir(), t.TempDir()

	// A build that died before the rename leaves only a temporary directory.
	tmp, err := newEntryDir(cache)
	if err != nil {
		t.Fatal(err)
	}

	writeEntry(t, tmp, gnoRoot)

	if _, ok := lookup(cache, filepath.Base(tmp)); ok {
		t.Fatal("used an entry without its gnoroot file")
	}

	// A key directory missing a binary is not used either.
	broken := filepath.Join(cache, "broken")
	writeEntry(t, broken, gnoRoot)

	err = os.WriteFile(filepath.Join(broken, gnoRootFile), []byte(gnoRoot), fileMode)
	if err != nil {
		t.Fatal(err)
	}

	err = os.Remove(entryTools(broken).gno)
	if err != nil {
		t.Fatal(err)
	}

	if _, ok := lookup(cache, "broken"); ok {
		t.Fatal("used an entry without its gno binary")
	}
}

func TestCacheKeyFollowsCommitAndSource(t *testing.T) {
	t.Parallel()

	src := newFakeSrc(t)

	before, err := srcDigest(src)
	if err != nil {
		t.Fatal(err)
	}

	err = os.WriteFile(filepath.Join(src, "go.sum"), []byte("changed"), fileMode)
	if err != nil {
		t.Fatal(err)
	}

	after, err := srcDigest(src)
	if err != nil {
		t.Fatal(err)
	}

	key := cacheKey("abc", before)
	if key == cacheKey("abc", after) || key == cacheKey("abd", before) {
		t.Fatal("key ignores the commit or the source")
	}
}

func TestFailureDetailIsTheTestsOwnMessage(t *testing.T) {
	t.Parallel()

	out := "=== RUN   TestA\nok\n--- PASS: TestA\n=== RUN   TestB\nPick(1) = 2, want 1\nsecond\nthird\nfourth\n" +
		"--- FAIL: TestB (0.00s)\n=== RUN   TestC\nnot this\n--- FAIL: TestC\n"

	got := failureDetail(out, "TestB")
	if got != "    Pick(1) = 2, want 1\n    second\n    third" {
		t.Fatalf("detail %q", got)
	}
}

func TestFailureDetailOfAFiletestFollowsItsFailLine(t *testing.T) {
	t.Parallel()

	out := "=== RUN   ./z_total_filetest.gno\n--- FAIL: ./z_total_filetest.gno (elapsed: 0.00s, gas: 1)\nOutput diff:\n" +
		"--- Expected\n+++ Actual\n@@ -1 +1 @@\n-4\n+3\n\n./z_total_filetest.gno failed\nFAIL\t.\t0.02s\n"

	got := failureDetail(out, "./z_total_filetest.gno")
	if got != "    -4\n    +3" {
		t.Fatalf("detail %q", got)
	}
}

func TestFiletestDetailKeepsADiffLineThatSaysFailed(t *testing.T) {
	t.Parallel()

	out := "=== RUN   ./z_a_filetest.gno\n--- FAIL: ./z_a_filetest.gno (elapsed: 0.00s)\nOutput diff:\n" +
		"--- Expected\n+++ Actual\n@@ -1 +1 @@\n-transfer ok\n+transfer failed\n\n./z_a_filetest.gno failed\n"

	got := failureDetail(out, "./z_a_filetest.gno")
	if got != "    -transfer ok\n    +transfer failed" {
		t.Fatalf("detail %q", got)
	}
}

func TestDepHintOnlyForAnImportTheRefLacks(t *testing.T) {
	t.Parallel()

	root := t.TempDir()

	err := os.MkdirAll(filepath.Join(root, "examples", "gno.land", "p", "nt", "ufmt"), dirMode)
	if err != nil {
		t.Fatal(err)
	}

	refuse := func(imp string) string {
		return "x.gno:6:2: could not import " + imp + " (unknown import path \"" + imp + "\")"
	}

	got := depHint(refuse("gno.land/p/me/mathx"), root, "v1.8.1")
	if !strings.Contains(got, "gno.land/p/me/mathx") || !strings.Contains(got, "-dep DIR") ||
		strings.Contains(got, "\n") {
		t.Fatalf("hint %q", got)
	}

	for _, refused := range []string{
		refuse("gno.land/p/nt/ufmt"),
		refuse("strconv"),
		"x.gno:1:1: undefined: foo",
	} {
		if got := depHint(refused, root, "v1.8.1"); got != "" {
			t.Errorf("hint %q for %q", got, refused)
		}
	}
}

func writeFiles(t *testing.T, files map[string]string) {
	t.Helper()

	for path, body := range files {
		err := errors.Join(
			os.MkdirAll(filepath.Dir(path), dirMode),
			os.WriteFile(path, []byte(body), fileMode),
		)
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestWorkspaceKeepsAPackageWhoseDepIsItsParent(t *testing.T) {
	t.Parallel()

	root, pkg, dep, ws := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	writeFiles(t, map[string]string{
		filepath.Join(root, "examples", "gno.land", "k"): "",
		filepath.Join(pkg, "relay.gno"):                  "package relay",
		filepath.Join(pkg, "gnomod.toml"):                "module = \"gno.land/r/a/v9/relay\"\ngno = \"0.9\"\n",
		filepath.Join(dep, "v9.gno"):                     "package v9",
		filepath.Join(dep, "gnomod.toml"):                "module = \"gno.land/r/a/v9\"\ngno = \"0.9\"\n",
	})

	dir, err := workspace(tools{gnoRoot: root}, pkg, []string{dep}, ws)
	if err != nil {
		t.Fatal(err)
	}

	_, err = os.Stat(filepath.Join(dir, "relay.gno"))
	if err != nil {
		t.Fatalf("the package was removed from its own workspace: %v", err)
	}
}

func TestScrubRemovesTheWorkspacePathFromOutput(t *testing.T) {
	t.Parallel()

	ws := filepath.Join(t.TempDir(), "ws-1")
	out := ws + string(
		filepath.Separator,
	) + "src" + string(
		filepath.Separator,
	) + "gno.land: bad (in " + ws + ")"

	got := string(scrub([]byte(out), ws))
	if got != "gno.land: bad (in .)" {
		t.Fatalf("got %q", got)
	}
}

func TestWorkspaceKeepsExamplePackagesBelowTheReplacedOne(t *testing.T) {
	t.Parallel()

	root, pkg, ws := t.TempDir(), t.TempDir(), t.TempDir()
	vm := filepath.Join(root, "examples", "gno.land", "r", "tests", "vm")
	writeFiles(t, map[string]string{
		filepath.Join(vm, "old.gno"):                      "package old",
		filepath.Join(vm, "filetests", "z0_filetest.gno"): "package main",
		filepath.Join(vm, "subtests", "s.gno"):            "package subtests",
		filepath.Join(pkg, "tests.gno"):                   "package tests",
		filepath.Join(pkg, "gnomod.toml"):                 "module = \"gno.land/r/tests/vm\"\ngno = \"0.9\"\n",
	})

	dir, err := workspace(tools{gnoRoot: root}, pkg, nil, ws)
	if err != nil {
		t.Fatal(err)
	}

	_, err = os.Stat(filepath.Join(dir, "subtests", "s.gno"))
	if err != nil {
		t.Fatalf("a nested example package was removed: %v", err)
	}

	_, err = os.Stat(filepath.Join(dir, "old.gno"))
	if err == nil {
		t.Fatal("a file of the replaced example package is still there")
	}

	// gno reads a filetests directory as part of the package, so the example's would clash with the new files.
	_, err = os.Stat(filepath.Join(dir, "filetests"))
	if err == nil {
		t.Fatal("the example's filetests directory is still there")
	}
}

func TestTestFilesThatNeedAMissingPackageAreDroppedAndTheRestKept(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFiles(t, map[string]string{
		filepath.Join(dir, "a.gno"):                 "package a\n",
		filepath.Join(dir, "a_test.gno"):            "package a\n\nimport \"gno.land/p/demo/ok\"\n",
		filepath.Join(dir, "b_test.gno"):            "package a\n\nimport (\n\t\"gno.land/r/test/gone\"\n)\n",
		filepath.Join(dir, "z_broken_filetest.gno"): "package main\n\nimport \"gno.land/r/test/gone\"\n",
	})

	note, err := dropTestsNeeding(dir, []string{"gno.land/r/test/gone"})
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(note, "2 test files") || !strings.Contains(note, "gno.land/r/test/gone") {
		t.Fatalf("note %q", note)
	}

	for name, want := range map[string]bool{
		"a.gno": true, "a_test.gno": true, "b_test.gno": false, "z_broken_filetest.gno": false,
	} {
		_, statErr := os.Stat(filepath.Join(dir, name))
		if (statErr == nil) != want {
			t.Errorf("%s kept: %v", name, statErr == nil)
		}
	}
}

func TestScrubRemovesTheGnoRootAndCacheWhateverTheirSpacesAndSlashes(t *testing.T) {
	t.Parallel()

	root := filepath.Join(t.TempDir(), "Some One", "gno")
	cache := filepath.Join(t.TempDir(), "My Cache")
	out := root + string(
		filepath.Separator,
	) + "examples: bad, " + filepath.ToSlash(
		cache,
	) + "/doppelgopher/x: worse"

	got := string(scrub([]byte(out), filepath.Join(t.TempDir(), "ws"), root, cache))
	if got != "examples: bad, doppelgopher/x: worse" {
		t.Fatalf("got %q", got)
	}
}

func TestFailureDetailOfATestThatPrintsAfterItsFailLine(t *testing.T) {
	t.Parallel()

	out := "=== RUN   TestB\n--- FAIL: TestB (0.00s)\npanic: boom\nstack line\n=== RUN   TestC\n--- PASS: TestC\n"

	got := failureDetail(out, "TestB")
	if got != "    panic: boom\n    stack line" {
		t.Fatalf("detail %q", got)
	}
}

func TestFailureDetailOfAGasDiffSkipsItsHeader(t *testing.T) {
	t.Parallel()

	out := "=== RUN   ./z_a_filetest.gno\n--- FAIL: ./z_a_filetest.gno (elapsed: 0.00s, gas: 1)\nGas diff:\n" +
		"--- Expected\n+++ Actual\n@@ -1 +1 @@\n-1000\n+2000\n\n./z_a_filetest.gno failed\nFAIL\t.\t0.02s\n"

	got := failureDetail(out, "./z_a_filetest.gno")
	if got != "    -1000\n    +2000" {
		t.Fatalf("detail %q", got)
	}
}

func TestFirstReasonNeverIsABareRunLine(t *testing.T) {
	t.Parallel()

	got := firstReason("=== RUN   TestX\npanic: boom\n")
	if got != "panic: boom" {
		t.Fatalf("reason %q", got)
	}
}

func TestFirstReasonSkipsPassLines(t *testing.T) {
	t.Parallel()

	got := firstReason(
		"=== RUN   TestA\n--- PASS: TestA (0.00s)\n--- GAS:  1\n=== RUN   TestB\npanic: boom\n",
	)
	if got != "panic: boom" {
		t.Fatalf("reason %q", got)
	}

	got = firstReason("=== RUN   TestA\n--- PASS: TestA (0.00s)\nsomething broke\n")
	if got != "something broke" {
		t.Fatalf("reason %q", got)
	}
}

func TestOnlyGasDiffsRefusesAnEscapedPanic(t *testing.T) {
	t.Parallel()

	out := "=== RUN   TestA\n--- PASS: TestA (0.00s)\n--- GAS:  1\n=== RUN   TestB\n=== RUN   ./z_a_filetest.gno\n" +
		"--- FAIL: ./z_a_filetest.gno (elapsed: 0s, gas: 2)\nGas diff:\n-1\n+2\n\npanic: boom\n" +
		"go stacktrace:\n...; ./z_a_filetest.gno failed\nFAIL    . \t0.1s\n"
	if onlyGasDiffs(out) {
		t.Fatal("a panic hid behind a gas diff")
	}

	noRun := "--- FAIL: ./z_a_filetest.gno (elapsed: 0s)\nGas diff:\n-1\n+2\n\npanic: boom\n"
	if onlyGasDiffs(noRun) {
		t.Fatal("a panic line hid behind a gas diff")
	}
}

func TestOnlyGasDiffsNeedsEveryFailureToBeAGasDiffOfAFiletest(t *testing.T) {
	t.Parallel()

	gas := "--- FAIL: ./z_a_filetest.gno (elapsed: 0s)\nGas diff:\n-1\n+2\n"
	both := "--- FAIL: ./z_b_filetest.gno (elapsed: 0s)\nGas diff:\n-1\n+2\n; Output diff:\n-a\n+b\n"
	unit := "--- FAIL: TestX (0s)\n"

	for out, want := range map[string]bool{
		gas:        true,
		gas + both: false,
		gas + unit: false,
		unit:       false,
		both:       false,
	} {
		if got := onlyGasDiffs(out); got != want {
			t.Errorf("onlyGasDiffs(%q) = %v, want %v", out, got, want)
		}
	}
}

func TestBlockArgsNameTheBlockOnlyWhenSet(t *testing.T) {
	t.Parallel()

	if got := (&Builder{}).blockArgs(); len(got) != 0 {
		t.Fatalf("args %v for no block", got)
	}

	at := time.Date(2026, time.May, 1, 2, 3, 4, 500000000, time.UTC)

	b := &Builder{BlockHeight: 9, BlockTime: at}
	if got := strings.Join(b.blockArgs(), " "); got != "-height 9 -time 2026-05-01T02:03:04.5Z" {
		t.Fatalf("args %q", got)
	}
}
