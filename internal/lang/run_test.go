package lang_test

import (
	"bytes"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Aureliolo/doppelgopher/internal/lang"
	"github.com/Aureliolo/doppelgopher/internal/report"
)

// gnoConfig reads the pinned gno build that scripts/gno.sh exports, and skips when it is not set.
func gnoConfig(t *testing.T) lang.Config {
	t.Helper()

	gno := os.Getenv("DOPPELGOPHER_GNO")
	if gno == "" {
		t.Skip("DOPPELGOPHER_GNO is not set, run: eval \"$(bash scripts/gno.sh)\"")
	}

	commit, err := lang.BinaryCommit(gno)
	if err != nil {
		t.Fatal(err)
	}

	return lang.Config{
		Gno:     gno,
		GnoRoot: os.Getenv("DOPPELGOPHER_GNOROOT"),
		Ref:     os.Getenv("DOPPELGOPHER_GNO_REF"),
		Commit:  commit,
		Cases:   40,
		Seed:    1,
		Workers: 2,
		Timeout: 10 * time.Minute,
		TempDir: t.TempDir(),
	}
}

func TestRunIsRepeatableAndBucketsWhatItFinds(t *testing.T) {
	t.Parallel()

	cfg := gnoConfig(t)
	second := cfg
	second.TempDir = t.TempDir()

	var (
		wg     sync.WaitGroup
		runs   [2]*report.Report
		errs   [2]error
		things = [2]lang.Config{cfg, second}
	)

	for i := range things {
		wg.Go(func() { runs[i], errs[i] = lang.Run(t.Context(), &things[i]) })
	}

	wg.Wait()

	for i := range runs {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
	}

	a, _ := runs[0].Marshal()
	b, _ := runs[1].Marshal()

	if !bytes.Equal(a, b) {
		t.Fatalf("two runs with one seed differ:\n%s\n%s", a, b)
	}

	if problems := runs[0].Validate(); len(problems) > 0 {
		t.Fatalf("report is invalid: %v", problems)
	}

	checkBuckets(t, runs[0])

	for _, dir := range []string{cfg.TempDir, second.TempDir} {
		if left, _ := os.ReadDir(dir); len(left) > 0 {
			t.Fatalf("work dir not removed: %v", left)
		}
	}
}

func checkBuckets(t *testing.T, r *report.Report) {
	t.Helper()

	want := map[string]struct {
		verdict string
		issue   int
	}{
		idAppendGrowth:                {verdictKnown, 6613},
		idArrayOrder:                  {verdictKnown, 6614},
		"interface-method-expression": {verdictKnown, 5787},
		"slice-to-array-pointer":      {verdictKnown, 4337},
		idPanicText:                   {verdictKnown, 6538},
		"panic-nil-recover":           {verdictIntended, 0},
	}

	for _, b := range r.Buckets {
		if got := strings.Count(b.Example.Program, "\ttry("); got > 1 {
			t.Errorf("bucket %s example keeps %d checked statements, want 1 at most", b.ID, got)
		}

		if w, ok := want[b.ID]; ok {
			if b.Verdict != w.verdict || b.Issue != w.issue {
				t.Errorf(
					"bucket %s is %s %d, want %s %d",
					b.ID,
					b.Verdict,
					b.Issue,
					w.verdict,
					w.issue,
				)
			}

			delete(want, b.ID)
		}
	}

	for id := range want {
		t.Errorf("bucket %s not found", id)
	}
}
