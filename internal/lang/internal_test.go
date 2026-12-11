package lang

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func testRunner(t *testing.T, gno string) *runner {
	t.Helper()

	r, err := newRunner(t.Context(), &Config{
		Gno:     gno,
		GnoRoot: os.Getenv("DOPPELGOPHER_GNOROOT"),
		Workers: 1,
		Timeout: time.Minute,
		TempDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(r.close)

	return r
}

func TestSplitMathLogKeepsIntendedForSubnormalInputsOnly(t *testing.T) {
	t.Parallel()

	unit := func(lit string) Unit {
		return Unit{Label: idMathLog, Body: "var a float64 = " + lit + "; return pF(math.Log(a))"}
	}
	always := func(Unit) bool { return true }

	const unrelated = "slice-copy"

	other := []string{unrelated}
	tests := []struct {
		name  string
		units []Unit
		want  []string
	}{
		{"subnormal", []Unit{unit("5e-324")}, []string{idMathLog, unrelated}},
		{"normal", []Unit{unit("2.2250738585072014e-308")}, []string{idMathLogNorm, unrelated}},
		{"ordinary", []Unit{unit("1.5")}, []string{idMathLogNorm, unrelated}},
		{
			"both",
			[]Unit{unit("5e-324"), unit("1e30")},
			[]string{idMathLog, idMathLogNorm, unrelated},
		},
	}

	for _, tc := range tests {
		got := splitMathLog(append([]string{idMathLog}, other...), tc.units, always)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}

	got := splitMathLog([]string{idMathLog}, []Unit{unit("5e-324"), unit("1e30")}, subnormalInput)
	if !slices.Equal(got, []string{idMathLog}) {
		t.Errorf("a normal input that does not differ made a new bucket: %v", got)
	}
}

func TestBuiltProgramIgnoresCallerGODEBUG(t *testing.T) {
	gno := os.Getenv("DOPPELGOPHER_GNO")
	if gno == "" {
		t.Skip("DOPPELGOPHER_GNO is not set, run: eval \"$(bash scripts/gno.sh)\"")
	}

	t.Setenv("GODEBUG", "panicnil=1")

	const src = `package main

func main() {
	defer func() { println(recover() != nil) }()
	panic(nil)
}
`

	r := testRunner(t, gno)
	dir := <-r.slots

	out, built := r.runGo(t.Context(), dir, src, time.Minute)
	if !built || out.Text != "true\n" {
		t.Fatalf("built %v, output %q, want the default panic(nil) behaviour", built, out.Text)
	}
}

func TestClassifyBlamesTheRejectedUnitNotTheFirstOne(t *testing.T) {
	t.Parallel()

	gno := os.Getenv("DOPPELGOPHER_GNO")
	if gno == "" {
		t.Skip("DOPPELGOPHER_GNO is not set, run: eval \"$(bash scripts/gno.sh)\"")
	}

	innocent := normal[slices.IndexFunc(normal, func(u Unit) bool { return u.Label == "closure-counter" })]
	rejected := probes[slices.IndexFunc(probes, func(u Unit) bool { return u.Label == "slice-to-array-pointer" })]

	got := testRunner(t, gno).classify(t.Context(), []Unit{innocent, rejected})
	if !slices.Equal(got, []string{"slice-to-array-pointer"}) {
		t.Fatalf("got %v, want the rejected unit's label only", got)
	}
}

func TestClassifySplitsMathLogByInput(t *testing.T) {
	t.Parallel()

	unit := func(lit string) Unit {
		return Unit{Label: idMathLog, Body: "var a float64 = " + lit + "; return pF(math.Log(a))"}
	}
	r := &runner{stub: func(_ context.Context, src string) Outcome {
		gno := "@math-log: 1 \n"
		if strings.Contains(src, "1e30") || strings.Contains(src, "5e-324") {
			gno = "@math-log: 2 \n"
		}

		return Outcome{Go: Output{Text: "@math-log: 1 \n"}, Gno: Output{Text: gno}}
	}}

	tests := []struct {
		lit  string
		want string
	}{{"1e30", idMathLogNorm}, {"5e-324", idMathLog}}
	for _, tc := range tests {
		got := r.classify(t.Context(), []Unit{unit(tc.lit)})
		if !slices.Equal(got, []string{tc.want}) {
			t.Errorf("%s: got %v, want %v", tc.lit, got, tc.want)
		}
	}
}
