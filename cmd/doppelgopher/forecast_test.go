package main

import (
	"bytes"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/Aureliolo/doppelgopher/internal/forecast"
)

const flagOut = "-out"

func sampleForecast(commits map[string]string) *forecast.Forecast {
	return &forecast.Forecast{
		Tool:    "doppelgopher",
		Format:  1,
		RPC:     "rpc",
		Refs:    []string{refMaster, refV181},
		Commits: commits,
		Realms: []forecast.Realm{
			{Path: "gno.land/r/a", Skipped: "", Results: []forecast.RefResult{
				{Ref: refMaster, Status: forecast.StatusRefused, Reason: "cur"},
				{Ref: refV181, Status: forecast.StatusOK, Reason: ""},
			}},
			{Path: "gno.land/r/b", Skipped: "", Results: []forecast.RefResult{
				{Ref: refMaster, Status: forecast.StatusOK, Reason: ""},
				{Ref: refV181, Status: forecast.StatusOK, Reason: ""},
			}},
		},
	}
}

func TestForecastCallsSendMainnetsRefFirstWithItsCommitAndBreaks(t *testing.T) {
	t.Parallel()

	sha := func(c string) string { return strings.Repeat(c, 40) }

	calls, err := forecastCalls(
		sampleForecast(map[string]string{refMaster: sha("b"), refV181: sha("a")}),
		&bytes.Buffer{},
	)
	if err != nil || len(calls) != 2 {
		t.Fatalf("%v, %d calls", err, len(calls))
	}

	want := [][]string{
		{refV181, sha("a"), "2", "0", ""},
		{refMaster, sha("b"), "2", "1", "gno.land/r/a\trefused\tcur"},
	}

	for i, call := range calls {
		if call.Func != "SubmitForecast" || !slices.Equal(call.Args, want[i]) {
			t.Errorf("call %d: %s %q", i, call.Func, call.Args)
		}
	}
}

func TestForecastCallsSendTheFullBrokenCountBesideTheCappedList(t *testing.T) {
	t.Parallel()

	f := sampleForecast(map[string]string{
		refMaster: strings.Repeat("b", 40),
		refV181:   strings.Repeat("a", 40),
	})
	f.Realms = nil

	for i := range forecast.MaxBreakLines + 5 {
		f.Realms = append(f.Realms, forecast.Realm{
			Path: fmt.Sprintf("gno.land/r/n%d", i), Skipped: "",
			Results: []forecast.RefResult{
				{Ref: refMaster, Status: forecast.StatusRefused, Reason: "cur"},
				{Ref: refV181, Status: forecast.StatusOK, Reason: ""},
			},
		})
	}

	calls, err := forecastCalls(f, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}

	args := calls[1].Args
	if args[3] != "305" || strings.Count(args[4], "\n")+1 != forecast.MaxBreakLines {
		t.Fatalf("broken %s, %d lines", args[3], strings.Count(args[4], "\n")+1)
	}
}

func TestForecastCallsRefuseARefWithoutACommit(t *testing.T) {
	t.Parallel()

	_, err := forecastCalls(sampleForecast(map[string]string{refV181: "abc"}), &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "no commit") {
		t.Fatalf("got %v", err)
	}
}

func TestForecastSubmitNeedsTheChainFlags(t *testing.T) {
	t.Parallel()

	var out, errOut bytes.Buffer

	got := run([]string{"forecast", "-submit"}, &out, &errOut)

	if got != 2 || !strings.Contains(errOut.String(), "-realm") {
		t.Fatalf("exit %d, stderr %q", got, errOut.String())
	}
}

func TestForecastOutsideTheCloneSaysToPassSrc(t *testing.T) {
	t.Parallel()

	wantSrcHint(t, []string{"forecast", "-src", t.TempDir(), flagOut, t.TempDir()})
}

func TestForecastSubmitsWantTwoHundredMillionGasUnlessTold(t *testing.T) {
	t.Parallel()

	fs, c := forecastChainFlags(io.Discard)
	if c.target.GasWanted != 200_000_000 {
		t.Fatalf("default gas %d", c.target.GasWanted)
	}

	err := fs.Parse([]string{"-gas-wanted", "5"})
	if err != nil || c.target.GasWanted != 5 {
		t.Fatalf("gas %d, %v", c.target.GasWanted, err)
	}
}

func TestForecastHelpShowsTheTwoHundredMillionGasDefault(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	fs, _ := forecastChainFlags(&out)
	fs.PrintDefaults()

	if !strings.Contains(out.String(), "(default 200000000)") {
		t.Fatalf("help:\n%s", out.String())
	}
}

func TestForecastConsoleListsTestsPartlyRunWithTheReason(t *testing.T) {
	t.Parallel()

	f := sampleForecast(nil)
	f.Realms[1].Results[0].Partial = "2 test files need gno.land/p/x"

	lines := strings.Join(uncheckedLines(f), "\n")
	if !strings.Contains(
		lines,
		"tests partly run gno.land/r/b at master: 2 test files need gno.land/p/x",
	) {
		t.Fatalf("lines %q", lines)
	}
}
