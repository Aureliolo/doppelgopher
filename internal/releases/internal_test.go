package releases

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	if got != "    Output diff:\n    -4\n    +3" {
		t.Fatalf("detail %q", got)
	}
}

func TestFiletestDetailKeepsADiffLineThatSaysFailed(t *testing.T) {
	t.Parallel()

	out := "=== RUN   ./z_a_filetest.gno\n--- FAIL: ./z_a_filetest.gno (elapsed: 0.00s)\nOutput diff:\n" +
		"--- Expected\n+++ Actual\n@@ -1 +1 @@\n-transfer ok\n+transfer failed\n\n./z_a_filetest.gno failed\n"

	got := failureDetail(out, "./z_a_filetest.gno")
	if got != "    Output diff:\n    -transfer ok\n    +transfer failed" {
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
