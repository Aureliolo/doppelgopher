package lang

import (
	"os"
	"slices"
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
