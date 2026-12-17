package main

import (
	"bytes"
	"cmp"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Aureliolo/doppelgopher/internal/chain"
	"github.com/Aureliolo/doppelgopher/internal/chain/fakegnokey"
)

const (
	runnerFiletest = "../../realm/filetests/z_runner_filetest.gno"
	validReport    = "../../internal/report/testdata/valid.json"
	badReport      = "../../internal/report/testdata/bad.json"
	missingFile    = "missing.json"
	cmdSubmit      = "submit"
	cmdCatalogue   = "catalogue"
	flagDry        = "-dry"
	flagReport     = "-report"
	flagChainID    = "-chainid"
	listIntended   = "../../internal/lang/data/intended.json"
	listKnown      = "../../internal/lang/data/known.json"
	setBucketFunc  = "'-func' 'SetBucket'"
	flagGasFee     = "-gas-fee"
	heldRun        = "Run 1, 2009-02-13 23:31 UTC, lang on master ([01234567](https://example.test/c)), " +
		"100 cases, 2 differences"
)

// TestMain lets the test binary stand in for gnokey when fakegnokey.Env is set.
func TestMain(m *testing.M) {
	if code, ok := fakegnokey.Serve(); ok {
		os.Exit(code)
	}

	m.Run()
}

func realmFlags(realm, remote, key string) []string {
	return []string{flagRealm, realm, flagRemote, remote, flagChainID, "dev", flagKey, key}
}

func dryFlags() []string {
	return realmFlags("gno.land/r/x/doppelgopher", "rpc:1", "k")
}

func listFlags() []string {
	return []string{"-intended", listIntended, "-known", listKnown}
}

// listLen counts the entries of both verdict lists, each of which gets one SetBucket.
func listLen(t *testing.T) int {
	t.Helper()

	total := 0

	for _, p := range []string{listIntended, listKnown} {
		list, err := chain.ReadList(p)
		if err != nil {
			t.Fatal(err)
		}

		total += len(list)
	}

	return total
}

func TestSubmitDry(t *testing.T) {
	t.Parallel()

	var out, errOut bytes.Buffer

	args := append([]string{cmdSubmit, flagDry, flagReport, validReport}, dryFlags()...)
	if got := run(args, &out, &errOut); got != 0 {
		t.Fatalf("exit %d, stderr %q", got, errOut.String())
	}

	want := "'-func' 'Submit' '-args' 'lang' '-args' 'master' '-args' '0123456789abcdef0123456789abcdef01234567' " +
		"'-args' 'go1.27.4' '-args' '42' '-args' '100' '-args' 'map-iteration-order:7;timeout:2' "
	if !strings.Contains(out.String(), want) || strings.Count(out.String(), "\n") != 1 {
		t.Fatalf("got %q", out.String())
	}
}

func TestSubmitDryPassesMaxDeposit(t *testing.T) {
	t.Parallel()

	var out, errOut bytes.Buffer

	args := append(
		[]string{cmdSubmit, flagDry, flagReport, validReport, "-max-deposit", "5000000ugnot"},
		dryFlags()...)
	if got := run(args, &out, &errOut); got != 0 {
		t.Fatalf("exit %d, stderr %q", got, errOut.String())
	}

	if !strings.Contains(out.String(), "'-max-deposit' '5000000ugnot' '-broadcast'") {
		t.Fatalf("got %q", out.String())
	}
}

// wantExit runs the command and requires the exit code and an empty stdout.
func wantExit(t *testing.T, args []string, want int) {
	t.Helper()

	var out, errOut bytes.Buffer
	if got := run(args, &out, &errOut); got != want || out.Len() != 0 {
		t.Errorf(
			"%v: exit %d, want %d (stdout %q, stderr %q)",
			args,
			got,
			want,
			out.String(),
			errOut.String(),
		)
	}
}

func TestSubmitRefusals(t *testing.T) {
	t.Parallel()

	dry := append([]string{cmdSubmit, flagDry}, dryFlags()...)
	noKey := []string{
		cmdSubmit,
		flagReport,
		validReport,
		"-realm",
		"r",
		"-remote",
		"x",
		flagChainID,
		"dev",
	}

	wantExit(t, append([]string{cmdSubmit}, dryFlags()...), exitUsage)
	wantExit(t, noKey, exitUsage)
	wantExit(t, append(dry, flagReport, badReport), exitFound)
	wantExit(t, append(dry, flagReport, missingFile), exitFound)
}

func TestCatalogueDry(t *testing.T) {
	t.Parallel()

	out := catalogueDry(t, validReport)

	if n, want := strings.Count(out, setBucketFunc), listLen(t)+2; n != want {
		t.Fatalf("want one SetBucket command per bucket, got %d in %q", n, out)
	}

	for _, id := range []string{"map-iteration-order", "panic-message-text", "rune-slice-capacity", "timeout"} {
		if !strings.Contains(out, setBucketFunc+" '-args' '"+id+"'") {
			t.Errorf("no SetBucket for %s in %q", id, out)
		}
	}
}

// catalogueDry runs a dry catalogue over the reports and returns what it printed.
func catalogueDry(t *testing.T, reports ...string) string {
	t.Helper()

	args := []string{cmdCatalogue, flagDry}
	for _, r := range reports {
		args = append(args, flagReport, r)
	}

	var out, errOut bytes.Buffer

	args = append(append(args, listFlags()...), dryFlags()...)
	if got := run(args, &out, &errOut); got != 0 {
		t.Fatalf("exit %d, stderr %q", got, errOut.String())
	}

	return out.String()
}

func TestCatalogueDryTakesManyReports(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile(validReport)
	if err != nil {
		t.Fatal(err)
	}

	other := filepath.Join(t.TempDir(), "other.json")
	renamed := strings.Replace(string(data), "map-iteration-order", "another-bucket", 1)

	//nolint:gosec // a path in the test's own temp dir
	err = os.WriteFile(other, []byte(renamed), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	out := catalogueDry(t, validReport, other)

	if n, want := strings.Count(out, setBucketFunc), listLen(t)+3; n != want {
		t.Fatalf("want one SetBucket per bucket of both reports, got %d in %q", n, out)
	}

	if !strings.Contains(out, setBucketFunc+" '-args' 'another-bucket'") {
		t.Errorf("no SetBucket for the second report in %q", out)
	}
}

func TestCatalogueMissingList(t *testing.T) {
	t.Parallel()

	var out, errOut bytes.Buffer

	args := append([]string{cmdCatalogue, flagDry, "-intended", missingFile}, dryFlags()...)
	if got := run(args, &out, &errOut); got != exitFound {
		t.Fatalf("exit %d, want %d", got, exitFound)
	}
}

// otherRun is a run line that does not match the valid report.
func otherRun(t *testing.T) string {
	t.Helper()

	return fakegnokey.RunLine(t, runnerFiletest)
}

type submitResult struct{ code, reads, sends int }

// submitAgainstFake runs a real submit with a fake gnokey whose first renderFails runner page
// reads fail, and returns the exit code and how many reads and broadcasts happened.
func submitAgainstFake(t *testing.T, renderFails int, run1 string, extra ...string) submitResult {
	t.Helper()

	dir := t.TempDir()
	counts := map[string]string{
		"FAKE_COUNT": "count", "FAKE_SIGNS": "signs", "FAKE_SENT": "sent",
		"FAKE_RENDER_COUNT": "reads",
	}

	for env, name := range counts {
		t.Setenv(env, filepath.Join(dir, name))
	}

	t.Setenv(fakegnokey.Env, "chain")
	t.Setenv("FAKE_FAILS", cmp.Or(os.Getenv("FAKE_FAILS"), "0"))
	t.Setenv("FAKE_RENDER_FAILS", strconv.Itoa(renderFails))

	t.Setenv("FAKE_RENDER", "- "+run1)

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	saved := retryWaits
	retryWaits = []time.Duration{time.Millisecond, time.Millisecond}

	t.Cleanup(func() { retryWaits = saved })

	var out, errOut bytes.Buffer

	args := append(
		[]string{cmdSubmit, flagReport, validReport, "-gnokey", self, flagGasFee, "1ugnot"},
		dryFlags()...)
	code := run(append(args, extra...), &out, &errOut)

	count := func(name string) int {
		data, _ := os.ReadFile(filepath.Join(dir, name)) //nolint:gosec // the test's own temp file

		return len(data)
	}

	return submitResult{code, count("reads"), count("count")}
}

//nolint:paralleltest // see submitAgainstFake
func TestSubmitRetriesTheNewestRunReadThenSendsOnce(t *testing.T) {
	got := submitAgainstFake(t, 1, otherRun(t))
	if got != (submitResult{0, 2, 1}) {
		t.Fatalf("exit, reads, broadcasts %v, want 0, 2, 1", got)
	}
}

//nolint:paralleltest // see submitAgainstFake
func TestSubmitWithAnUnreadableNewestRunSendsNothing(t *testing.T) {
	got := submitAgainstFake(t, 100, otherRun(t))
	if got != (submitResult{exitFound, 3, 0}) {
		t.Fatalf("exit, reads, broadcasts %v, want %d, 3, 0", got, exitFound)
	}
}

//nolint:paralleltest // see submitAgainstFake
func TestSubmitSkipStoredSendsNothingWhenTheBoardHoldsTheReport(t *testing.T) {
	got := submitAgainstFake(t, 0, heldRun, "-skip-stored")
	if got != (submitResult{0, 2, 0}) {
		t.Fatalf("exit, reads, broadcasts %v, want 0, 2, 0", got)
	}
}

//nolint:paralleltest // see submitAgainstFake
func TestSubmitWithoutSkipStoredSendsAgain(t *testing.T) {
	got := submitAgainstFake(t, 0, heldRun)
	if got != (submitResult{0, 1, 1}) {
		t.Fatalf("exit, reads, broadcasts %v, want 0, 1, 1", got)
	}
}

//nolint:paralleltest // see submitAgainstFake
func TestSubmitCheckStoredRetriesTheReadAndSendsNothing(t *testing.T) {
	got := submitAgainstFake(t, 1, heldRun, "-check-stored")
	if got != (submitResult{0, 2, 0}) {
		t.Fatalf("exit, reads, broadcasts %v, want 0, 2, 0", got)
	}
}

func TestSubmitStopsBeforeSendingWhenTheBalanceIsLow(t *testing.T) {
	t.Setenv("FAKE_COINS", "500ugnot")

	got := submitAgainstFake(t, 0, otherRun(t), "-min-balance", "501")
	if got != (submitResult{exitPoor, 0, 0}) {
		t.Fatalf("exit, reads, broadcasts %v, want %d, 0, 0", got, exitPoor)
	}
}

func TestSubmitSendsWhenTheBalanceCoversTheRun(t *testing.T) {
	t.Setenv("FAKE_COINS", "500ugnot")

	got := submitAgainstFake(t, 0, otherRun(t), "-min-balance", "500")
	if got != (submitResult{0, 1, 1}) {
		t.Fatalf("exit, reads, broadcasts %v, want 0, 1, 1", got)
	}
}

// The board shows 5 runs a page, so a report 12 runs back is on page 3.
func TestSubmitSkipStoredReadsEveryPageOfTheRunnerPage(t *testing.T) {
	t.Setenv("FAKE_PAGE_SIZE", "5")

	runs := strings.TrimSuffix(strings.Repeat(otherRun(t)+"\n- ", 11), "\n- ") + "\n- " + heldRun
	got := submitAgainstFake(t, 0, runs, "-skip-stored")

	if got != (submitResult{0, 4, 0}) {
		t.Fatalf("exit, reads, broadcasts %v, want 0, 4, 0", got)
	}
}

func TestSubmitTreatsTheRealmsDuplicateRefusalAsStored(t *testing.T) {
	t.Setenv("FAKE_FAILS", "1")
	t.Setenv(
		"FAKE_ERROR",
		"panic: "+chain.DuplicateRunMsg+", mode, release, commit, seed and cases",
	)

	got := submitAgainstFake(t, 0, otherRun(t))
	if got != (submitResult{0, 1, 1}) {
		t.Fatalf("exit, reads, broadcasts %v, want 0, 1, 1", got)
	}
}

func TestCatalogueStopsBeforeACallWhenTheBalanceFallsBelowTheFloor(t *testing.T) {
	dir := t.TempDir()

	for env, name := range map[string]string{"FAKE_COUNT": "count", "FAKE_SIGNS": "signs", "FAKE_SENT": "sent"} {
		t.Setenv(env, filepath.Join(dir, name))
	}

	t.Setenv(fakegnokey.Env, "chain")
	t.Setenv("FAKE_FAILS", "0")
	t.Setenv("FAKE_COINS", "1000ugnot")
	t.Setenv("FAKE_SPEND", "400")

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	args := append([]string{
		cmdCatalogue,
		flagReport,
		validReport,
		"-gnokey",
		self,
		flagGasFee,
		"1ugnot",
		"-min-balance",
		"500",
	}, append(listFlags(), dryFlags()...)...)

	var out, errOut bytes.Buffer

	if code := run(args, &out, &errOut); code != exitPoor {
		t.Fatalf("exit %d, want %d, stderr %q", code, exitPoor, errOut.String())
	}

	data, _ := os.ReadFile(filepath.Join(dir, "count")) //nolint:gosec // the test's own temp file
	if len(data) != 2 {
		t.Fatalf("%d broadcasts, want 2 (1000 and 600 pass the 500 floor, 200 does not)", len(data))
	}
}
