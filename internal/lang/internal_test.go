package lang

import (
	"context"
	"math"
	"os"
	"slices"
	"strconv"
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
		Timeout: 10 * time.Minute,
		TempDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(r.close)

	return r
}

func TestDropSubnormalLogFaults(t *testing.T) {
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
		{"subnormal", []Unit{unit("5e-324")}, []string{unrelated}},
		{"normal", []Unit{unit("2.2250738585072014e-308")}, []string{idMathLogNorm, unrelated}},
		{"ordinary", []Unit{unit("1.5")}, []string{idMathLogNorm, unrelated}},
		{
			"both",
			[]Unit{unit("5e-324"), unit("1e30")},
			[]string{idMathLogNorm, unrelated},
		},
	}

	for _, tc := range tests {
		got := dropSubnormalLogFaults(append([]string{idMathLog}, other...), tc.units, always)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}

	got := dropSubnormalLogFaults(
		[]string{idMathLog},
		[]Unit{unit("5e-324"), unit("1e30")},
		subnormalInput,
	)
	if len(got) != 0 {
		t.Errorf("a subnormal or non-differing input made a bucket: %v", got)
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

	out, built := r.runGo(t.Context(), dir, src, 10*time.Minute)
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

func TestClassifyDropsSubnormalLogFaultsByInput(t *testing.T) {
	t.Parallel()

	const big, tiny = "1e30", "5e-324"

	tests := []struct {
		label, call, lit string
		want             []string
	}{
		{idMathLog, "math.Log(a)", big, []string{idMathLogNorm}},
		{idMathLog, "math.Log(a)", tiny, nil},
		{idMathLog10, "math.Log10(a)", big, []string{idMathLog10}},
		{idMathLog10, "math.Log10(a)", tiny, nil},
		{idMathPow, "math.Pow(a, 0.1)", big, []string{idMathPow}},
		{idMathPow, "math.Pow(a, 0.1)", tiny, nil},
	}
	for _, tc := range tests {
		r := &runner{stub: func(_ context.Context, src string) Outcome {
			gno := "@" + tc.label + ": 3ff0000000000000 \n"
			if strings.Contains(src, big) || strings.Contains(src, tiny) {
				gno = "@" + tc.label + ": 4000000000000000 \n"
			}

			goText := "@" + tc.label + ": 3ff0000000000000 \n"

			return Outcome{Go: Output{Text: goText}, Gno: Output{Text: gno}}
		}}
		body := "var a float64 = " + tc.lit + "; return pF(" + tc.call + ")"
		u := Unit{Label: tc.label, Body: body}

		got := r.classify(t.Context(), []Unit{u})
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s %s: got %v, want %v", tc.label, tc.lit, got, tc.want)
		}
	}
}

func TestDropSubnormalLogFaultsKeepsEachLabelApart(t *testing.T) {
	t.Parallel()

	units := []Unit{
		{Label: idMathLog, Body: "var a float64 = 5e-324; return pF(math.Log(a))"},
		{Label: idMathPow, Body: "var a float64 = 1e30; return pF(math.Pow(a, 0.1))"},
	}
	always := func(Unit) bool { return true }

	got := dropSubnormalLogFaults([]string{idMathLog, idMathPow}, units, always)
	if !slices.Equal(got, []string{idMathPow}) {
		t.Errorf("got %v, want only %s", got, idMathPow)
	}
}

const idMathExp = "math-exp"

func TestClassifyMathWithinOneUlp(t *testing.T) {
	t.Parallel()

	bits := func(v float64) string { return strconv.FormatUint(math.Float64bits(v), 16) + " " }
	next := func(v float64, n uint64) string { return strconv.FormatUint(math.Float64bits(v)+n, 16) + " " }
	negZero := math.Copysign(0, -1)

	tests := []struct {
		name, label, goVal, gnoVal string
		want                       []string
	}{
		{"pow 1.5 1.5", idMathPow, bits(1.8371173070873836), bits(1.8371173070873834), nil},
		{"exp 1.5", idMathExp, bits(4.4816890703380645), next(4.4816890703380645, 1), nil},
		{"two ulps", idMathExp, bits(1.5), next(1.5, 2), []string{idMathExp}},
		{"negative zero", idMathPow, bits(0), bits(negZero), []string{idMathPow}},
		{"nan against number", idMathExp, "NaN ", bits(1), []string{idMathExp}},
		{"infinity", idMathExp, bits(math.MaxFloat64), bits(math.Inf(1)), []string{idMathExp}},
		{"non-math label", "int-add", bits(1.5), next(1.5, 1), []string{"int-add"}},
	}

	for _, tc := range tests {
		got := Classify(Outcome{
			Go:  Output{Text: "@" + tc.label + ": " + tc.goVal + "\n"},
			Gno: Output{Text: "@" + tc.label + ": " + tc.gnoVal + "\n"},
		})
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
