package persist

import (
	"bytes"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Aureliolo/doppelgopher/internal/report"
)

const (
	okDump = "state"
	// vmCrash is how a Go runtime panic inside the VM reads, which must not pass for the generator's own nil dereference.
	vmCrash = "VM call panic: runtime error: invalid memory address or nil pointer dereference"
	// seedWithFindings is a seed whose first 12 cases land in a bucket, so there is an example to measure.
	seedWithFindings = 30290
	// maxExample is the longest example text, in bytes, that the scoreboard realm accepts.
	maxExample = 4000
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

func testChain(t *testing.T) *chain {
	t.Helper()

	tc, err := loadToolchain()
	if err != nil {
		t.Fatal(err)
	}

	c, err := newChain(tc)
	if err != nil {
		t.Fatal(err)
	}

	return c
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
	res.failures = []opFailure{{op: 1, msg: msg}}

	return res
}

func opFailedAlone(msg, alone string) caseResult {
	res := opFailed(msg)
	res.failures[0].checked = true
	res.failures[0].alone = alone

	return res
}

type classifyCase struct {
	name string
	res  caseResult
	want []string
}

func classifyCases() []classifyCase {
	return slices.Concat(shapeCases(), operationCases())
}

func shapeCases() []classifyCase {
	differing := okShape()
	differing.dump[1] = "other"

	unreal := failedShape("unexpected unreal object: type=y")

	return []classifyCase{
		{"all agree", shapes(okShape(), okShape(), okShape()), nil},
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
		{
			"the last read fails only in the many-transaction run",
			shapes(okShape(), failedShape("VM call panic: something broke"), okShape()),
			[]string{idShapeFailure},
		},
	}
}

func secondFailureWorksAlone() caseResult {
	const refused = "cannot directly modify readonly tainted object"

	res := opFailedAlone("Op1: "+refused, refused)
	res.failures = append(res.failures, opFailure{op: 4, msg: "Op2: " + refused, checked: true})

	return res
}

func operationCases() []classifyCase {
	return []classifyCase{
		{
			"direct write to a foreign object",
			opFailed("Op1: cannot directly modify readonly tainted object"),
			[]string{idForeignWrite},
		},
		{
			"unreal object in one operation",
			opFailed("Op1: unexpected unreal object: type=*gnolang.HeapItemValue"),
			[]string{idUnrealOneOp},
		},
		{
			"unreal object of another type in one operation",
			opFailed("Op1: unexpected unreal object: type=*gnolang.ArrayValue"),
			[]string{idUnrealOtherOp},
		},
		{
			"a crash of the VM that reads like the generator's nil dereference",
			opFailed("Op3: " + vmCrash),
			[]string{idOpFailure},
		},
		{
			"a refused write that works inside one transaction",
			opFailedAlone("Op1: cannot directly modify readonly tainted object", ""),
			[]string{idOpAloneOnly},
		},
		{
			"a refused write that is also refused inside one transaction",
			opFailedAlone(
				"Op1: cannot directly modify readonly tainted object",
				"cannot directly modify readonly tainted object",
			),
			[]string{idForeignWrite},
		},
		{
			"a second failure of the same cause that works inside one transaction",
			secondFailureWorksAlone(),
			[]string{idForeignWrite, idOpAloneOnly},
		},
		{
			"an operation that runs out of gas",
			opFailed("Op1: out of gas in location: CPUCycles"),
			[]string{idTimeout},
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
	c := testChain(t)

	res := execute(c, crossingCallProgram(), nil)
	if res.deployErr != "" || len(res.failures) != 0 || res.one.err != "" || res.many.err != "" {
		t.Fatalf("only the crossing call may fail: %+v", res)
	}

	if got := ids(classify(res)); !slices.Equal(got, []string{idUnrealBatch}) {
		t.Fatalf("got %v, batch result %q", got, res.batch.err)
	}
}

func checkExampleSizes(t *testing.T, r *report.Report) {
	t.Helper()

	for _, b := range r.Buckets {
		for _, text := range []string{b.Example.Program, b.Example.Left, b.Example.Right} {
			if len(text) > maxExample {
				t.Fatalf(
					"bucket %s has an example of %d bytes, the cap is %d",
					b.ID,
					len(text),
					maxExample,
				)
			}
		}
	}
}

//nolint:paralleltest // boots keepers, so it runs alone to keep the load down
func TestRunReportIsValidAndIndependentOfWorkers(t *testing.T) {
	var reports [2][]byte

	for i, workers := range []int{1, 2} {
		r, err := Run(
			Options{
				Cases:       12,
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

		checkExampleSizes(t, r)

		reports[i], err = r.Marshal()
		if err != nil {
			t.Fatal(err)
		}
	}

	if !bytes.Equal(reports[0], reports[1]) {
		t.Fatal("the same seed and cases gave different reports")
	}
}

//nolint:paralleltest // boots keepers, so it runs alone to keep the load down
func TestEveryFailedOperationIsReplayed(t *testing.T) {
	p := crossingCallProgram()
	p.ops = []string{"sl = append(sl, 1)", "panic(\"boom\")"}
	p.sequence = []int{0, 1, 1, 0, 1}

	res := execute(testChain(t), p, nil)
	if res.deployErr != "" || len(res.failures) != 3 {
		t.Fatalf("want three failed operations: %+v", res)
	}

	for _, f := range res.failures {
		if !f.checked || f.alone == "" {
			t.Fatalf("failure of position %d was not replayed: %+v", f.op, f)
		}
	}
}

func TestProgramTextOmitsTheEmptyReplayLine(t *testing.T) {
	t.Parallel()

	p := crossingCallProgram()
	p.sequence = []int{0}

	text := programText(p, []opFailure{{op: 0, msg: "Op0: boom"}})
	if strings.Contains(text, "run as one transaction") {
		t.Fatalf("empty line printed:\n%s", text)
	}
}

func TestPruneKeepsOnlyWhatTheOperationsReach(t *testing.T) {
	t.Parallel()

	p := generate(seedWithFindings)
	p.ops = []string{"pi.ID += 1"}
	p.sequence = []int{0}

	small, ok := pruned(p)
	if !ok {
		t.Fatal("the source did not parse")
	}

	text := small.source("x")
	if len(text) > maxExample/2 || strings.Contains(text, "sink") || strings.Contains(text, "avl") {
		t.Fatalf("not pruned (%d bytes):\n%s", len(text), text)
	}

	if !strings.Contains(text, "func op0(") || !strings.Contains(text, "pi.ID += 1") {
		t.Fatalf("the operation is gone:\n%s", text)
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

func TestRandomProgramsCarryNoPlantedCase(t *testing.T) {
	t.Parallel()

	planted := 0

	for seed := range int64(500) {
		ops := generate(seed).ops

		startsWithAppend := strings.HasPrefix(ops[0], "sl2 = append(sl2,")
		if startsWithAppend && ops[2] == "sink.PutSlice(cross(cur), sl2)" {
			planted++
		}
	}

	if planted != 0 {
		t.Fatalf("%d of 500 programs start with the crossing-call case", planted)
	}
}

func TestTimedOutCaseIsStoppedAndWaitedFor(t *testing.T) {
	t.Parallel()

	var running atomic.Int32

	out := runWithTimeout(
		time.Millisecond,
		func(stop *atomic.Bool) caseOutcome {
			running.Add(1)
			defer running.Add(-1)

			for !stop.Load() {
				time.Sleep(time.Millisecond)
			}

			return caseOutcome{}
		},
		func() caseOutcome { return caseOutcome{program: "timed out"} },
	)

	if out.program != "timed out" || running.Load() != 0 {
		t.Fatalf("outcome %+v, %d cases still running", out, running.Load())
	}
}

//nolint:paralleltest // boots keepers, so it runs alone to keep the load down
func TestRunawayTransactionRunsOutOfGas(t *testing.T) {
	c := testChain(t)

	c.gasLimit = 1000

	err := c.deployRealm(realmPath("gas"), sinkSource("gas"))
	if err == nil || opFailureID(firstLine(err)) != idTimeout {
		t.Fatalf("got %v", err)
	}
}

//nolint:paralleltest // boots keepers, so it runs alone to keep the load down
func TestShrinkKeepsOnlyWhatTheBucketNeeds(t *testing.T) {
	tc, err := loadToolchain()
	if err != nil {
		t.Fatal(err)
	}

	p := crossingCallProgram()
	p.ops = append(p.ops, "sl = append(sl, 9)")
	p.sequence = []int{3, 3, 0, 1, 2, 3}

	small := shrink(tc, p, idUnrealBatch)
	if small == nil {
		t.Fatal("the full program did not fire the bucket")
	}

	if len(small.prog.sequence) > 3 || len(small.prog.ops) > 3 {
		t.Fatalf("not shrunk: ops %v, sequence %v", small.prog.ops, small.prog.sequence)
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
