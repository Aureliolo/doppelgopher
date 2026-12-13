package chain_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Aureliolo/doppelgopher/internal/chain"
	"github.com/Aureliolo/doppelgopher/internal/report"
	"github.com/gnolang/gno/tm2/pkg/amino"
	"github.com/gnolang/gno/tm2/pkg/std"
)

const (
	fakeEnv     = "DOPPELGOPHER_FAKE_GNOKEY"
	validPath   = "../report/testdata/valid.json"
	fakeHash    = "aGFzaA=="
	timeoutID   = "timeout"
	mapOrderID  = "map-iteration-order"
	testGasFee  = "1ugnot"
	testGasWant = 5
)

// TestMain lets the test binary stand in for gnokey. In mode "hash" it prints a transaction hash.
// In mode "echo" it prints its arguments and stdin and no hash.
func TestMain(m *testing.M) {
	mode := os.Getenv(fakeEnv)
	if mode == "" {
		m.Run()

		return
	}

	if mode == "chain" {
		if !fakeChain() {
			os.Exit(1)
		}

		return
	}

	if mode == "hash" {
		_, _ = os.Stdout.WriteString("OK!\nTX HASH:    " + fakeHash + "\n")

		return
	}

	stdin := make([]byte, 64)
	n, _ := os.Stdin.Read(stdin)
	_, _ = os.Stdout.WriteString(
		"args " + strings.Join(os.Args[1:], " ") + "\nstdin " + string(stdin[:n]),
	)
}

// fakeChain answers like gnokey against a flaky node. FAKE_FAILS maketx calls fail first with
// FAKE_ERROR, counted in the file FAKE_COUNT. FAKE_PRICE is the auth/gasprice answer, and
// FAKE_RENDER the runner page.
func fakeChain() bool {
	args := strings.Join(os.Args[1:], " ")

	switch {
	case strings.HasPrefix(args, "query auth/gasprice"):
		price := os.Getenv("FAKE_PRICE")
		if price == "" {
			_, _ = os.Stderr.WriteString("502 Bad Gateway\n")

			return false
		}

		_, _ = os.Stdout.WriteString("height: 0\ndata: " + price + "\n")
	case strings.HasPrefix(args, "list"):
		_, _ = os.Stdout.WriteString("0. k (local) - addr: g1abc pub: gpub1x, path: <nil>\n")
	case strings.HasPrefix(args, "query vm/qrender"):
		_, _ = os.Stdout.WriteString("height: 0\ndata: " + os.Getenv("FAKE_RENDER") + "\n")
	default:
		prev, _ := os.ReadFile(os.Getenv("FAKE_COUNT")) //nolint:gosec // a test stand-in
		n := len(prev)

		//nolint:gosec // a test stand-in
		_ = os.WriteFile(os.Getenv("FAKE_COUNT"), append(prev, 'x'), 0o600)

		fails, _ := strconv.Atoi(os.Getenv("FAKE_FAILS"))
		if n < fails {
			// FAKE_ERROR may list one error per attempt, separated by ||. The last one repeats.
			errs := strings.Split(os.Getenv("FAKE_ERROR"), "||")
			_, _ = os.Stderr.WriteString(errs[min(n, len(errs)-1)] + "\n")

			return false
		}

		_, _ = os.Stdout.WriteString("TX HASH:    " + fakeHash + "\n")
	}

	return true
}

func readValid(t *testing.T) *report.Report {
	t.Helper()

	r, err := report.ReadFile(validPath)
	if err != nil {
		t.Fatal(err)
	}

	return r
}

func newTarget(gnokey, home string) *chain.Target {
	return &chain.Target{
		Gnokey:    gnokey,
		Realm:     "gno.land/r/x/doppelgopher",
		Remote:    "rpc:1",
		ChainID:   "dev",
		Key:       "k",
		Home:      home,
		GasFee:    testGasFee,
		GasWanted: testGasWant,
	}
}

func TestSubmitCall(t *testing.T) {
	t.Parallel()

	got := chain.SubmitCall(readValid(t))
	want := chain.Call{Func: "Submit", Args: []string{
		"lang", "master", "0123456789abcdef0123456789abcdef01234567", "go1.27.4",
		"42", "100", "map-iteration-order:7;timeout:2",
	}}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestCatalogueCalls(t *testing.T) {
	t.Parallel()

	intended := []report.ListEntry{
		{ID: mapOrderID, Title: "listed", Link: "", Issue: 0},
		{ID: "a-first", Title: "A", Link: "", Issue: 0},
	}
	known := []report.ListEntry{{ID: "z-last", Title: "Z", Link: "", Issue: 12}}
	calls := chain.CatalogueCalls(intended, known, readValid(t))
	ids, verdicts := make([]string, len(calls)), make([]string, len(calls))

	for i, c := range calls {
		ids[i], verdicts[i] = c.Args[0], c.Args[2]
	}

	wantIDs := []string{"a-first", mapOrderID, timeoutID, "z-last"}
	if !reflect.DeepEqual(ids, wantIDs) {
		t.Fatalf("ids %v, want %v", ids, wantIDs)
	}

	wantVerdicts := []string{"intended", "intended", "new", "known"}
	if !reflect.DeepEqual(verdicts, wantVerdicts) {
		t.Fatalf("verdicts %v, want %v", verdicts, wantVerdicts)
	}

	if issue := calls[3].Args[3]; issue != "12" {
		t.Fatalf("known issue %q, want 12", issue)
	}
}

func TestCatalogueCallsTakeTheUnionOfReports(t *testing.T) {
	t.Parallel()

	first, second := readValid(t), readValid(t)
	second.Buckets = []report.Bucket{
		{
			ID:      "extra-bucket",
			Count:   1,
			Verdict: "new",
			Issue:   0,
			Title:   "Extra",
			Example: report.Example{},
		},
		first.Buckets[1],
	}

	calls := chain.CatalogueCalls(nil, nil, first, nil, second)
	ids := make([]string, len(calls))

	for i, c := range calls {
		ids[i] = c.Args[0]
	}

	want := []string{"extra-bucket", mapOrderID, timeoutID}
	if !reflect.DeepEqual(ids, want) {
		t.Fatalf("ids %v, want %v", ids, want)
	}
}

func TestCatalogueKeepsReportExample(t *testing.T) {
	t.Parallel()

	listed := []report.ListEntry{{ID: timeoutID, Title: "listed", Link: "", Issue: 0}}

	for _, c := range chain.CatalogueCalls(listed, nil, readValid(t)) {
		if c.Args[0] == timeoutID && (c.Args[1] != "Case timed out" || c.Args[5] != "ok\n") {
			t.Fatalf("report bucket lost: %v", c.Args)
		}
	}
}

func TestArgvAndShell(t *testing.T) {
	t.Parallel()

	got := chain.Shell(
		newTarget("gnokey", "").Argv(chain.Call{Func: "F", Args: []string{"", "it's"}}),
	)
	want := "'gnokey' 'maketx' 'call' '-pkgpath' 'gno.land/r/x/doppelgopher' '-func' 'F' '-args' '' " +
		"'-args' 'it'\\''s' '-gas-fee' '1ugnot' '-gas-wanted' '5' '-broadcast' '-chainid' 'dev' " +
		"'-remote' 'rpc:1' '-insecure-password-stdin' 'k'"

	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestSend(t *testing.T) {
	t.Setenv(fakeEnv, "hash")

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	hash, err := newTarget(
		self,
		"",
	).Send(context.Background(), chain.Call{Func: "F", Args: []string{"a"}}, "secret")
	if err != nil || hash != fakeHash {
		t.Fatalf("hash %q, err %v", hash, err)
	}
}

// TestSendWithoutHashFails also shows what gnokey was given, since the error carries its output.
func TestSendWithoutHashFails(t *testing.T) {
	t.Setenv(fakeEnv, "echo")

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	_, err = newTarget(
		self,
		"h",
	).Send(context.Background(), chain.Call{Func: "F", Args: []string{"a"}}, "secret")
	if err == nil {
		t.Fatal("want an error when gnokey prints no hash")
	}

	for _, want := range []string{"-home h k", "-args a", "stdin secret\n"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
}

func TestReadList(t *testing.T) {
	t.Parallel()

	list, err := chain.ReadList("../../cmd/doppelgopher/testdata/known.json")
	if err != nil || len(list) != 1 || list[0].Issue != 6538 {
		t.Fatalf("list %v, err %v", list, err)
	}

	_, err = chain.ReadList("missing.json")
	if err == nil {
		t.Fatal("want an error for a missing list")
	}
}

const tick = time.Millisecond

// priceAns is the auth/gasprice answer as the node marshals it: indented over several lines.
var priceAns = func() string {
	b, err := amino.MarshalJSONIndent(
		std.GasPrice{Gas: 1000, Price: std.Coin{Denom: "ugnot", Amount: 1}}, "", "  ")
	if err != nil {
		panic(err)
	}

	return string(b)
}()

// chainTarget is a target whose gnokey is the fake chain, counting broadcasts in the returned file.
func chainTarget(
	t *testing.T, fails int, errText, render string,
) *chain.Target {
	t.Helper()
	t.Setenv(fakeEnv, "chain")

	t.Setenv("FAKE_COUNT", filepath.Join(t.TempDir(), "count"))
	t.Setenv("FAKE_FAILS", strconv.Itoa(fails))
	t.Setenv("FAKE_ERROR", errText)
	t.Setenv("FAKE_RENDER", render)
	t.Setenv("FAKE_PRICE", priceAns)

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	return newTarget(self, "h")
}

func broadcasts(t *testing.T) int {
	t.Helper()

	data, _ := os.ReadFile(os.Getenv("FAKE_COUNT")) //nolint:gosec // the test's own temp file

	return len(data)
}

//nolint:paralleltest // t.Setenv in the helper
func TestResolveFeeIsTwiceTheMinimumRoundedUp(t *testing.T) {
	tgt := chainTarget(t, 0, "", "")
	tgt.GasFee, tgt.GasWanted = "", 100_000_000
	tgt.ResolveFee(context.Background(), "fallback")

	if tgt.GasFee != "200000ugnot" {
		t.Fatalf("fee %q, want 200000ugnot", tgt.GasFee)
	}

	tgt.GasFee, tgt.GasWanted = "", 1500
	tgt.ResolveFee(context.Background(), "fallback")

	if tgt.GasFee != "4ugnot" {
		t.Fatalf("fee %q, want 4ugnot (1.5 rounds up to 2, doubled)", tgt.GasFee)
	}
}

//nolint:paralleltest // t.Setenv in the helper
func TestResolveFeeKeepsExplicitFee(t *testing.T) {
	tgt := chainTarget(t, 0, "", "")
	tgt.ResolveFee(context.Background(), "fallback")

	if tgt.GasFee != testGasFee {
		t.Fatalf("fee %q, want it untouched", tgt.GasFee)
	}
}

func TestResolveFeeFallsBackWhenPriceFails(t *testing.T) {
	tgt := chainTarget(t, 0, "", "")
	t.Setenv("FAKE_PRICE", "")

	tgt.GasFee = ""
	tgt.ResolveFee(context.Background(), "fallback")

	if tgt.GasFee != "fallback" {
		t.Fatalf("fee %q, want fallback", tgt.GasFee)
	}
}

//nolint:paralleltest // t.Setenv in the helper
func TestSendRetriesTransientErrors(t *testing.T) {
	tgt := chainTarget(t, 2, "502 Bad Gateway", "")
	waits := []time.Duration{tick, tick, tick}

	hash, err := tgt.SendRetrying(context.Background(), chain.Call{Func: "F"}, "p", waits, nil)
	if err != nil || hash != fakeHash || broadcasts(t) != 3 {
		t.Fatalf("hash %q, err %v, broadcasts %d", hash, err, broadcasts(t))
	}
}

//nolint:paralleltest // t.Setenv in the helper
func TestSendGivesUpAfterThreeRetries(t *testing.T) {
	tgt := chainTarget(t, 99, "dial tcp: connection refused", "")
	waits := []time.Duration{tick, tick, tick}

	_, err := tgt.SendRetrying(context.Background(), chain.Call{Func: "F"}, "p", waits, nil)
	if err == nil || broadcasts(t) != 4 {
		t.Fatalf("err %v, broadcasts %d, want an error after 4", err, broadcasts(t))
	}
}

//nolint:paralleltest // t.Setenv in the helper
func TestSendDoesNotRetryRefusedTransactions(t *testing.T) {
	tgt := chainTarget(t, 99, "run is invalid: cases must be positive", "")

	_, err := tgt.SendRetrying(
		context.Background(), chain.Call{Func: "F"}, "p", []time.Duration{tick}, nil)
	if err == nil || broadcasts(t) != 1 {
		t.Fatalf("err %v, broadcasts %d, want one", err, broadcasts(t))
	}
}

//nolint:paralleltest // t.Setenv in the helper
func TestSendNeverSignsAgainAfterAStaleSequence(t *testing.T) {
	stale := "std.UnauthorizedError: signature verification failed. Verify correct account"
	tgt := chainTarget(t, 99, stale, "")

	var log strings.Builder

	tgt.Log = &log

	asked := 0
	stored := func(context.Context) (bool, error) {
		asked++

		return asked == 2, nil
	}

	hash, err := tgt.SendRetrying(
		context.Background(), chain.Call{Func: "F"}, "p", []time.Duration{tick, tick, tick}, stored)
	if err != nil || hash != "" || broadcasts(t) != 1 || asked != 2 {
		t.Fatalf("hash %q, err %v, broadcasts %d, asked %d", hash, err, broadcasts(t), asked)
	}

	if !strings.Contains(log.String(), "signature verification failed") {
		t.Fatalf("log %q does not say why", log.String())
	}
}

//nolint:paralleltest // t.Setenv in the helper
func TestSendDoesNotRepeatAStaleSequenceWithoutStored(t *testing.T) {
	tgt := chainTarget(t, 99, "signature verification failed", "")

	_, err := tgt.SendRetrying(
		context.Background(), chain.Call{Func: "F"}, "p", []time.Duration{tick, tick}, nil)
	if err == nil || broadcasts(t) != 1 {
		t.Fatalf("err %v, broadcasts %d, want an error after 1", err, broadcasts(t))
	}
}

//nolint:paralleltest // t.Setenv in the helper
func TestSendSignsAgainAfterARejectedStaleSequence(t *testing.T) {
	tgt := chainTarget(t, 1,
		"check transaction failed: std.UnauthorizedError: signature verification failed", "")

	hash, err := tgt.SendRetrying(
		context.Background(), chain.Call{Func: "F"}, "p", []time.Duration{tick, tick, tick}, nil)
	if err != nil || hash != fakeHash || broadcasts(t) != 2 {
		t.Fatalf("hash %q, err %v, broadcasts %d, want the hash after 2", hash, err, broadcasts(t))
	}
}

// After a timeout the first run may be pending, so the stale sequence that follows must stop
// all signing, even when the next question to the realm fails.
//
//nolint:paralleltest // t.Setenv in the helper
func TestSendNeverSignsAgainAfterATimeoutThenAStaleSequence(t *testing.T) {
	tgt := chainTarget(t, 2,
		"request timed out||check transaction failed: signature verification failed", "")
	asked := 0
	stored := func(context.Context) (bool, error) {
		asked++
		if asked == 2 {
			//nolint:err113 // a test error
			return false, errors.New("gnokey query: exit status 1\n502 Bad Gateway")
		}

		return false, nil
	}

	_, err := tgt.SendRetrying(
		context.Background(), chain.Call{Func: "F"}, "p", []time.Duration{tick, tick, tick}, stored)
	if err == nil || broadcasts(t) != 2 || asked != 3 {
		t.Fatalf("err %v, broadcasts %d, asked %d, want 2 broadcasts, 3 questions",
			err, broadcasts(t), asked)
	}
}

// retryResult is what a retried send came to.
type retryResult struct {
	hash string
	err  error
	sent int
}

// retryWithStore sends the sample report with one timeout failure, the realm showing render.
func retryWithStore(t *testing.T, render string) retryResult {
	t.Helper()

	r := readValid(t)
	tgt := chainTarget(t, 1, "request timed out", render)
	stored := func(ctx context.Context) (bool, error) { return tgt.Stored(ctx, r) }

	hash, err := tgt.SendRetrying(
		context.Background(), chain.SubmitCall(r), "p", []time.Duration{tick}, stored)

	return retryResult{hash: hash, err: err, sent: broadcasts(t)}
}

//nolint:paralleltest // t.Setenv in the helper
func TestRetrySkipsAReportThatLanded(t *testing.T) {
	r := readValid(t)
	row := fmt.Sprintf("| 7 | %s | %s | %s | %d | %d | %d |",
		r.Mode, r.Gno.Ref, r.Gno.Commit[:8], r.Seed, r.Cases, len(r.Buckets))

	res := retryWithStore(t, row)
	if res.err != nil || res.hash != "" || res.sent != 1 {
		t.Fatalf("%+v, want no hash and one broadcast only", res)
	}
}

//nolint:paralleltest // t.Setenv in the helper
func TestRetrySendsAgainWhenReportDidNotLand(t *testing.T) {
	res := retryWithStore(t, "No runs from this address.")
	if res.err != nil || res.hash != fakeHash || res.sent != 2 {
		t.Fatalf("%+v, want the hash after two broadcasts", res)
	}
}
