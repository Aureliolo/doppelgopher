package persist

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Aureliolo/doppelgopher/internal/report"
)

const (
	okDump = "state"
	// seedWithFindings is a seed whose first cases land in several buckets.
	seedWithFindings = 30290
)

func okShape() shapeResult { return shapeResult{dump: [2]string{okDump, okDump}} }

func failedShape(msg string) shapeResult { return shapeResult{err: msg} }

func ids(fs []finding) []string {
	out := make([]string, len(fs))
	for i, f := range fs {
		out[i] = f.id
	}

	slices.Sort(out)

	return out
}

func TestGenerateIsDeterministic(t *testing.T) {
	t.Parallel()

	a, b := generate(7), generate(7)
	if a.source("x") != b.source("x") || !slices.Equal(a.sequence, b.sequence) {
		t.Fatal("the same seed gave two programs")
	}

	if generate(8).source("x") == a.source("x") {
		t.Fatal("two seeds gave the same program")
	}
}

func shapes(one, many, batch shapeResult) caseResult {
	return caseResult{one: one, many: many, batch: batch}
}

func opFailed(msg string) caseResult {
	res := shapes(okShape(), okShape(), okShape())
	res.failures = []opFailure{{1, msg}}

	return res
}

type classifyCase struct {
	name string
	res  caseResult
	want []string
}

func classifyCases() []classifyCase {
	differing := okShape()
	differing.dump[1] = "other"

	unreal := failedShape("unexpected unreal object: type=y")

	return []classifyCase{
		{"all agree", shapes(okShape(), okShape(), okShape()), nil},
		{
			"direct write to a foreign object",
			opFailed("Op1: cannot directly modify readonly tainted object"),
			[]string{idForeignWrite},
		},
		{
			"unreal object in one operation",
			opFailed("Op1: unexpected unreal object: type=x"),
			[]string{idUnrealOneOp},
		},
		{
			"the generator's own nil dereference",
			opFailed("Op1: runtime error: nil pointer dereference"),
			nil,
		},
		{
			"an unrecognised operation failure",
			opFailed("Op1: something new"),
			[]string{idOpFailure},
		},
		{
			"unreal object only in one crossing call",
			shapes(okShape(), okShape(), unreal),
			[]string{idUnrealBatch},
		},
		{
			"unreal object in one transaction and one crossing call",
			shapes(unreal, okShape(), unreal),
			[]string{idUnrealOneTx},
		},
		{
			"another error in one crossing call",
			shapes(okShape(), okShape(), failedShape("other")),
			[]string{idShapeFailure},
		},
		{
			"state differs after commit",
			shapes(differing, okShape(), okShape()),
			[]string{idSilentDiffer},
		},
		{"deploy error", caseResult{deployErr: "bad"}, []string{idDeployError}},
	}
}

func TestClassify(t *testing.T) {
	t.Parallel()

	for _, tc := range classifyCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := ids(classify(&tc.res)); !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCollectKeepsFirstExampleAndVerdicts(t *testing.T) {
	t.Parallel()

	buckets, err := collect([]caseOutcome{
		{
			findings: []finding{{idForeignWrite, "l0", "r0"}, {idUnrealBatch, "l0", "r0"}},
			program:  "p0",
		},
		{
			findings: []finding{{idForeignWrite, "l1", "r1"}, {idUnrealOneOp, "l1", "r1"}},
			program:  "p1",
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	want := []report.Bucket{
		{
			ID:      idForeignWrite,
			Count:   2,
			Verdict: "intended",
			Title:   titles[idForeignWrite],
			Example: report.Example{Program: "p0", Left: "l0", Right: "r0"},
		},
		{
			ID:      idUnrealBatch,
			Count:   1,
			Verdict: "new",
			Title:   titles[idUnrealBatch],
			Example: report.Example{Program: "p0", Left: "l0", Right: "r0"},
		},
		{
			ID:      idUnrealOneOp,
			Count:   1,
			Verdict: "known",
			Issue:   5694,
			Title:   titles[idUnrealOneOp],
			Example: report.Example{Program: "p1", Left: "l1", Right: "r1"},
		},
	}
	if !slices.Equal(buckets, want) {
		t.Fatalf("got %+v, want %+v", buckets, want)
	}
}

// crossingCallProgram appends to a global slice, reslices it, and sends it to another realm.
// That works as separate transactions and as separate crossing calls, but not inside one crossing call.
func crossingCallProgram() program {
	return program{
		skeleton: `package @PKG@

import (
	"strconv"
	"strings"

	sink "gno.land/r/s@PKG@"
)

var sl = []int{1, 2, 3}

func Dump() string { return strconv.Itoa(len(sl)) + sink.Dump() }

func DumpC(cur realm) string { return Dump() }
`,
		ops:      []string{"sl = append(sl, 3)", "sl = sl[1:]", "sink.PutSlice(cross(cur), sl)"},
		sequence: []int{0, 1, 2},
	}
}

//nolint:paralleltest // boots keepers, so it runs alone to keep the load down
func TestUnrealObjectInsideOneCrossingCall(t *testing.T) {
	tc, err := loadToolchain()
	if err != nil {
		t.Fatal(err)
	}

	c, err := newChain(tc)
	if err != nil {
		t.Fatal(err)
	}

	res := execute(c, crossingCallProgram())
	if res.deployErr != "" || len(res.failures) != 0 || res.one.err != "" || res.many.err != "" {
		t.Fatalf("only the crossing call may fail: %+v", res)
	}

	if got := ids(classify(res)); !slices.Equal(got, []string{idUnrealBatch}) {
		t.Fatalf("got %v, batch result %q", got, res.batch.err)
	}
}

//nolint:paralleltest // boots keepers, so it runs alone to keep the load down
func TestRunReportIsValidAndIndependentOfWorkers(t *testing.T) {
	var reports [2][]byte

	for i, workers := range []int{1, 2} {
		r, err := Run(
			Options{
				Cases:       6,
				Seed:        seedWithFindings,
				Workers:     workers,
				CaseTimeout: DefaultCaseTimeout,
			},
		)
		if err != nil {
			t.Fatal(err)
		}

		if problems := r.Validate(); len(problems) > 0 {
			t.Fatalf("invalid report: %v", problems)
		}

		if r.Mode != "persist" || !strings.HasPrefix(r.Gno.Ref, "v") || len(r.Buckets) == 0 {
			t.Fatalf("unexpected report header or no buckets: %+v", r)
		}

		reports[i], err = r.Marshal()
		if err != nil {
			t.Fatal(err)
		}
	}

	if !bytes.Equal(reports[0], reports[1]) {
		t.Fatal("the same seed and cases gave different reports")
	}
}

func TestRunRejectsEmptyOptions(t *testing.T) {
	t.Parallel()

	for _, opts := range []Options{
		{Cases: 0, Workers: 1, CaseTimeout: time.Second},
		{Cases: 1, Workers: 0, CaseTimeout: time.Second},
		{Cases: 1, Workers: 1},
	} {
		_, err := Run(opts)
		if err == nil {
			t.Fatalf("%+v was accepted", opts)
		}
	}
}

//nolint:paralleltest // boots keepers, so it runs alone to keep the load down
func TestSlowCaseIsItsOwnBucket(t *testing.T) {
	r, err := Run(Options{Cases: 1, Seed: 1, Workers: 1, CaseTimeout: time.Nanosecond})
	if err != nil {
		t.Fatal(err)
	}

	if len(r.Buckets) != 1 || r.Buckets[0].ID != idTimeout || r.Buckets[0].Count != 1 {
		t.Fatalf("got %+v", r.Buckets)
	}
}
