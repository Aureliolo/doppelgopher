package lang_test

import (
	"go/ast"
	"go/build"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/Aureliolo/doppelgopher/internal/lang"
)

const (
	idAppendGrowth = "append-capacity-growth"
	idArrayOrder   = "out-of-order-array-literal"
)

func TestCaseIsDeterministic(t *testing.T) {
	t.Parallel()

	a := lang.Render(lang.Case(7, lang.ProbeCount()+3))
	if b := lang.Render(lang.Case(7, lang.ProbeCount()+3)); a != b {
		t.Fatal("the same seed and index gave two programs")
	}

	if c := lang.Render(lang.Case(8, lang.ProbeCount()+3)); a == c {
		t.Fatal("two seeds gave the same program")
	}
}

func TestProbesComeFirst(t *testing.T) {
	t.Parallel()

	for i := range lang.ProbeCount() {
		if units := lang.Case(1, i); len(units) != 1 || units[0].Final {
			t.Fatalf("case %d is not a single probe: %+v", i, units)
		}
	}
}

// typeCheck reports the problems of a program, as the Go compiler would see them.
func typeCheck(imp types.Importer, src string) []string {
	fset := token.NewFileSet()

	file, err := parser.ParseFile(fset, "main.go", src, 0)
	if err != nil {
		return []string{err.Error()}
	}

	var problems []string

	conf := types.Config{
		Importer: imp,
		Error:    func(err error) { problems = append(problems, err.Error()) },
	}

	_, _ = conf.Check("main", fset, []*ast.File{file}, nil)

	return problems
}

func TestEveryProgramCompiles(t *testing.T) {
	t.Parallel()

	// The source importer needs GOROOT, which a stripped test binary does not know.
	root, err := exec.CommandContext(t.Context(), "go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}

	build.Default.GOROOT = strings.TrimSpace(string(root))
	imp := importer.ForCompiler(token.NewFileSet(), "source", nil)

	const cases = 400

	for i := range cases {
		src := lang.Render(lang.Case(11, i))
		if problems := typeCheck(imp, src); len(problems) > 0 {
			t.Fatalf("case %d does not compile: %v\n%s", i, problems, src)
		}
	}
}

func TestRenderKeepsOnlyTheHelpersAProgramUses(t *testing.T) {
	t.Parallel()

	src := lang.Render([]lang.Unit{{Label: "x", Body: "return pB(true)"}})

	for _, want := range []string{"func pB(", "func try(", "func show(", "\"strconv\""} {
		if !strings.Contains(src, want) {
			t.Errorf("program lacks %q:\n%s", want, src)
		}
	}

	for _, unwanted := range []string{"func pF(", "func pSl(", "\"math\"", "\"strings\""} {
		if strings.Contains(src, unwanted) {
			t.Errorf("program has unused %q:\n%s", unwanted, src)
		}
	}
}

func outcome(goText, gnoText string) lang.Outcome {
	return lang.Outcome{Go: lang.Output{Text: goText}, Gno: lang.Output{Text: gnoText}}
}

func failed(o lang.Outcome, goFailed, gnoFailed bool) lang.Outcome {
	o.Go.Failed, o.Gno.Failed = goFailed, gnoFailed

	return o
}

func TestClassify(t *testing.T) {
	t.Parallel()

	const (
		one  = "@alpha: 1 \n"
		two  = "@beta: 2 \n"
		pnc  = "@beta: PANIC error:runtime error: index out of range [3] with length 0\n"
		pnc2 = "@beta: PANIC error:runtime error: nil slice index\n"
	)

	timedOut := outcome(one, one)
	timedOut.Gno.TimedOut = true

	buildFailed := outcome("# command-line-arguments\n", "")
	buildFailed.GoBuildFailed = true

	tests := []struct {
		name string
		o    lang.Outcome
		want []string
	}{
		{"same output", outcome(one+two, one+two), nil},
		{"value differs", outcome(one+two, one+"@beta: 3 \n"), []string{idBeta}},
		{"panic text differs", outcome(one+pnc, one+pnc2), []string{idPanicText}},
		{"panic against value", outcome(one+pnc, one+two), []string{idBeta}},
		{
			"gno stops after one line",
			outcome(one+two, one+"panic running expression main()\n"),
			[]string{idBeta},
		},
		{"gno prints nothing", outcome(one+two, "panic: x\n"), []string{idRejected}},
		{
			"two labels differ",
			outcome(one+two, "@alpha: 9 \n@beta: 9 \n"),
			[]string{"alpha", "beta"},
		},
		{
			"uncaught panic text differs",
			failed(outcome(one+"panic: a\n", one+"panic: b\n"), true, true),
			[]string{idPanicText},
		},
		{
			"uncaught panic text same",
			failed(outcome(one+"panic: a\n", one+"panic: a\n"), true, true),
			nil,
		},
		{"exit status differs", failed(outcome(one, one), false, true), []string{"exit-status"}},
		{idTimeout, timedOut, []string{idTimeout}},
		{"go build failure", buildFailed, []string{"go-build-failure"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := lang.Classify(tc.o); !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

const (
	idPanicText     = "panic-message-text"
	idTimeout       = "timeout"
	idBeta          = "beta"
	idRejected      = "gno-rejects-program"
	verdictKnown    = "known"
	verdictIntended = "intended"
	verdictNew      = "new"
)

func TestJudge(t *testing.T) {
	t.Parallel()

	tests := []struct {
		id      string
		verdict string
		issue   int
	}{
		{idPanicText, verdictKnown, 6538},
		{"interface-method-expression", verdictKnown, 5787},
		{"rune-slice-capacity", verdictIntended, 0},
		{"panic-nil-recover", verdictIntended, 0},
		{"math-log", verdictIntended, 0},
		{"math-log-normal-input", verdictNew, 0},
		{idAppendGrowth, verdictKnown, 6613},
		{"nil-dereference", verdictKnown, 6612},
		{idArrayOrder, verdictKnown, 6614},
		{"timeout", verdictNew, 0},
	}
	for _, tc := range tests {
		t.Run(tc.id, func(t *testing.T) {
			t.Parallel()

			j := lang.Judge(tc.id)
			if j.Verdict != tc.verdict || j.Issue != tc.issue || j.Title == "" {
				t.Fatalf("got %+v, want %s %d and a title", j, tc.verdict, tc.issue)
			}
		})
	}
}

func TestRunNeedsGnoRoot(t *testing.T) {
	t.Parallel()

	cfg := lang.Config{Gno: "gno", Ref: "v1", Cases: 1, Workers: 1}

	_, err := lang.Run(t.Context(), &cfg)
	if err == nil {
		t.Fatal("a run without GnoRoot was accepted")
	}
}

func TestJudgeNamesNewBucketsFromTheirID(t *testing.T) {
	t.Parallel()

	if got := lang.Judge("math-log-normal-input").Title; got != "math log normal input" {
		t.Fatalf("got %q", got)
	}
}

func TestRenderHasNoEmptyImportBlock(t *testing.T) {
	t.Parallel()

	src := lang.Render([]lang.Unit{{Label: "x", Body: "println(1)", Final: true}})
	if strings.Contains(src, "import") {
		t.Fatalf("a program that needs no package has an import block:\n%s", src)
	}
}

func TestShowKeepsTheStatementsAndDropsTheHarness(t *testing.T) {
	t.Parallel()

	src := lang.Show([]lang.Unit{{Label: "x", Body: "return pB(true)"}})

	if !strings.Contains(src, "try(\"x\", func() string { return pB(true) })") {
		t.Errorf("the checked statement is missing:\n%s", src)
	}

	for _, unwanted := range []string{"func try(", "func pB(", "func show(", "\"strconv\"", "import ("} {
		if strings.Contains(src, unwanted) {
			t.Errorf("shown program has %q:\n%s", unwanted, src)
		}
	}
}

func TestJudgeTitlesAFilteredNewBucketFromTheNewList(t *testing.T) {
	t.Parallel()

	j := lang.Judge("slice-to-array-pointer")
	if j.Verdict != verdictNew || strings.Contains(j.Title, "slice to array pointer") {
		t.Fatalf("got %+v", j)
	}
}

func TestMinMaxTitleDoesNotClaimGoRejectsThem(t *testing.T) {
	t.Parallel()

	got := lang.Judge("builtin-min-max").Title
	if !strings.Contains(got, "Go 1.21") || strings.Contains(got, "after Go 1.17") {
		t.Fatalf("got %q", got)
	}
}

func TestShortenedTitlesKeepWhatMakesThemTrue(t *testing.T) {
	t.Parallel()

	for id, want := range map[string][]string{
		idAppendGrowth:                {"quadratic gas"},
		"foreign-object-direct-write": {"direct"},
		idArrayOrder:                  {"Unsized array keys out of order: refused"},
	} {
		got := lang.Judge(id).Title
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: title %q lacks %q", id, got, w)
			}
		}
	}
}

func TestJudgeFoundIsNotAVerdict(t *testing.T) {
	t.Parallel()

	if j := lang.Judge("nil-dereference"); j.Verdict != verdictKnown {
		t.Fatalf("got %+v", j)
	}
}
