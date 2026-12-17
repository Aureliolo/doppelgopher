package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Aureliolo/doppelgopher/internal/forecast"
)

const (
	flagOut     = "-out"
	flagRealm   = "-realm"
	flagRemote  = "-remote"
	flagKey     = "-key"
	cmdForecast = "forecast"
)

func sampleForecast(commits map[string]string) *forecast.Forecast {
	return &forecast.Forecast{
		Tool:    "doppelgopher",
		Format:  1,
		RPC:     "rpc",
		Refs:    []string{refMaster, mainnetRef},
		Commits: commits,
		Realms: []forecast.Realm{
			{Path: "gno.land/r/a", Skipped: "", Results: []forecast.RefResult{
				{Ref: refMaster, Status: forecast.StatusRefused, Reason: "cur"},
				{Ref: mainnetRef, Status: forecast.StatusOK, Reason: ""},
			}},
			{Path: "gno.land/r/b", Skipped: "", Results: []forecast.RefResult{
				{Ref: refMaster, Status: forecast.StatusOK, Reason: ""},
				{Ref: mainnetRef, Status: forecast.StatusOK, Reason: ""},
			}},
		},
	}
}

func TestForecastCallsSendMainnetsRefFirstWithItsCommitAndBreaks(t *testing.T) {
	t.Parallel()

	sha := func(c string) string { return strings.Repeat(c, 40) }

	calls, err := forecastCalls(
		sampleForecast(map[string]string{refMaster: sha("b"), mainnetRef: sha("a")}),
		&bytes.Buffer{},
	)
	if err != nil || len(calls) != 2 {
		t.Fatalf("%v, %d calls", err, len(calls))
	}

	want := [][]string{
		{mainnetRef, sha("a"), "2", "0", ""},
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
		refMaster:  strings.Repeat("b", 40),
		mainnetRef: strings.Repeat("a", 40),
	})
	f.Realms = nil

	for i := range forecast.MaxBreakLines + 5 {
		f.Realms = append(f.Realms, forecast.Realm{
			Path: fmt.Sprintf("gno.land/r/n%d", i), Skipped: "",
			Results: []forecast.RefResult{
				{Ref: refMaster, Status: forecast.StatusRefused, Reason: "cur"},
				{Ref: mainnetRef, Status: forecast.StatusOK, Reason: ""},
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

	_, err := forecastCalls(sampleForecast(map[string]string{mainnetRef: "abc"}), &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "no commit") {
		t.Fatalf("got %v", err)
	}
}

func TestForecastSubmitNeedsTheChainFlags(t *testing.T) {
	t.Parallel()

	var out, errOut bytes.Buffer

	got := run([]string{cmdForecast, "-submit"}, &out, &errOut)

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

func writeSample(t *testing.T, f *forecast.Forecast) string {
	t.Helper()

	data, err := f.JSON()
	if err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(t.TempDir(), forecastFile)

	err = os.WriteFile(path, data, reportMode)
	if err != nil {
		t.Fatal(err)
	}

	return path
}

func fromArgs(path string, extra ...string) []string {
	return append([]string{
		cmdForecast, "-from", path, flagRealm, "gno.land/r/x", flagRemote, "http://r",
		flagChainID, "c", flagKey, "k", "-submit", "-dry",
	}, extra...)
}

func TestForecastFromSubmitsTheSameCallsAsTheResultItCameFrom(t *testing.T) {
	t.Parallel()

	sha := func(c string) string { return strings.Repeat(c, 40) }
	f := sampleForecast(map[string]string{refMaster: sha("b"), mainnetRef: sha("a")})
	f.Realms[0].Results[1] = forecast.RefResult{
		Ref: mainnetRef, Status: forecast.StatusFail, Reason: "old", Partial: "",
	}

	calls, err := forecastCalls(f, io.Discard)
	if err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer

	path := writeSample(t, f)
	summary := filepath.Join(t.TempDir(), "s.md")

	if got := run(fromArgs(path, "-summary", summary), &out, &errOut); got != 0 {
		t.Fatalf("exit %d, %q", got, errOut.String())
	}

	var want bytes.Buffer

	fs, c := forecastChainFlags(io.Discard)

	err = fs.Parse([]string{
		flagRealm, "gno.land/r/x", flagRemote, "http://r", flagChainID, "c", flagKey, "k", "-dry",
	})
	if err != nil {
		t.Fatal(err)
	}

	if code := c.dispatch(calls, nil, &want, io.Discard); code != 0 {
		t.Fatalf("expected calls: exit %d", code)
	}

	twoCalls := strings.Count(want.String(), "SubmitForecast") == 2
	if !twoCalls || !strings.HasSuffix(out.String(), want.String()) {
		t.Errorf("calls differ:\ngot  %q\nwant %q", out.String(), want.String())
	}

	_, err = os.Stat(summary)
	if err != nil {
		t.Errorf("summary not written: %v", err)
	}
}

func TestForecastFromWithoutTheBaselineSendsNothing(t *testing.T) {
	t.Parallel()

	f := sampleForecast(map[string]string{refMaster: strings.Repeat("b", 40)})
	f.Refs = []string{refMaster}

	var out, errOut bytes.Buffer

	got := run(fromArgs(writeSample(t, f)), &out, &errOut)
	named := strings.Contains(errOut.String(), "has no "+mainnetRef+" result")

	if got != 2 || !named || out.Len() != 0 {
		t.Fatalf("exit %d, stdout %q, stderr %q", got, out.String(), errOut.String())
	}
}

func TestForecastFromRefusesBadFiles(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	notJSON := filepath.Join(dir, "a.json")
	other := filepath.Join(dir, "b.json")

	err := os.WriteFile(notJSON, []byte("nope"), reportMode)
	if err != nil {
		t.Fatal(err)
	}

	err = os.WriteFile(other, []byte("{\"tool\":\"doppelgopher\",\"format\":2}"), reportMode)
	if err != nil {
		t.Fatal(err)
	}

	for name, c := range map[string]struct{ path, msg string }{
		"missing":  {filepath.Join(dir, "none.json"), "read -from"},
		"not json": {notJSON, "is not a forecast file"},
		"format":   {other, "format 2"},
	} {
		var out, errOut bytes.Buffer

		got := run([]string{cmdForecast, "-from", c.path}, &out, &errOut)
		if got != 2 || !strings.Contains(errOut.String(), c.msg) || out.Len() != 0 {
			t.Errorf("%s: exit %d, stderr %q", name, got, errOut.String())
		}
	}
}

func TestForecastMergeJoinsPartsIntoOneFile(t *testing.T) {
	t.Parallel()

	commits := map[string]string{
		refMaster:  strings.Repeat("b", 40),
		mainnetRef: strings.Repeat("a", 40),
	}
	whole := sampleForecast(commits)
	one, two := sampleForecast(commits), sampleForecast(commits)
	one.Realms, two.Realms = whole.Realms[:1], whole.Realms[1:]
	out := t.TempDir()

	var stdout, errOut bytes.Buffer

	got := run(
		[]string{
			cmdForecast,
			"-merge",
			writeSample(t, one) + "," + writeSample(t, two),
			flagOut,
			out,
		},
		&stdout,
		&errOut,
	)
	if got != 0 {
		t.Fatalf("exit %d, stderr %q", got, errOut.String())
	}

	merged, err := loadForecast(filepath.Join(out, forecastFile))
	if err != nil {
		t.Fatal(err)
	}

	if len(merged.Realms) != 2 || merged.Realms[0].Path != "gno.land/r/a" ||
		merged.Realms[1].Path != "gno.land/r/b" {
		t.Fatalf("realms %+v", merged.Realms)
	}
}
