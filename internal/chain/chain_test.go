package chain_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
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
	fakeEnv        = "DOPPELGOPHER_FAKE_GNOKEY"
	validPath      = "../report/testdata/valid.json"
	runnerFiletest = "../../realm/filetests/z_runner_filetest.gno"
	fakeHash       = "aGFzaA=="
	timeoutID      = "timeout"
	mapOrderID     = "map-iteration-order"
	listedID       = "a-first"
	testGasFee     = "1ugnot"
	testGasWant    = 5
)

// TestMain lets the test binary stand in for gnokey in mode "chain".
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

	os.Exit(1)
}

// fakeChain answers like gnokey against a flaky node. FAKE_FAILS broadcasts fail first with
// FAKE_ERROR, counted in the file FAKE_COUNT. Each sign appends its arguments and stdin to the
// file FAKE_SIGNS and writes a signature unique to that signing into the transaction file, and each
// broadcast appends the transaction file's bytes to FAKE_SENT. FAKE_PRICE is the auth/gasprice
// answer, and FAKE_RENDER the runner page.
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
		return fakeRender()
	case strings.HasPrefix(args, "maketx call"):
		_, _ = os.Stdout.WriteString("{\"msg\":[],\"signatures\":null}\n")
	case strings.HasPrefix(args, "query auth/accounts/"):
		_, _ = os.Stdout.WriteString(
			"height: 0\ndata: {\"BaseAccount\":{\"account_number\":\"7\",\"sequence\":\"3\"}}\n")
	case strings.HasPrefix(args, "sign "):
		fakeSign(args)
	default:
		prev, _ := os.ReadFile(os.Getenv("FAKE_COUNT")) //nolint:gosec // a test stand-in
		n := len(prev)

		//nolint:gosec // a test stand-in
		_ = os.WriteFile(os.Getenv("FAKE_COUNT"), append(prev, 'x'), 0o600)

		fakeAppend("FAKE_SENT", fakeTxFile(args)+"\n")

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

func fakeRender() bool {
	if fakeRenderFails() {
		_, _ = os.Stderr.WriteString("request timed out\n")

		return false
	}

	_, _ = os.Stdout.WriteString("height: 0\ndata: " + os.Getenv("FAKE_RENDER") + "\n")

	return true
}

// fakeRenderFails counts runner page reads in FAKE_RENDER_COUNT and fails the first
// FAKE_RENDER_FAILS of them.
func fakeRenderFails() bool {
	fails, _ := strconv.Atoi(os.Getenv("FAKE_RENDER_FAILS"))
	path := os.Getenv("FAKE_RENDER_COUNT")
	prev, _ := os.ReadFile(path) //nolint:gosec // a test stand-in

	_ = os.WriteFile(path, append(prev, 'x'), 0o600) //nolint:gosec // a test stand-in

	return len(prev) < fails
}

func fakeAppend(env, text string) {
	path := os.Getenv(env)
	prev, _ := os.ReadFile(path) //nolint:gosec // a test stand-in

	_ = os.WriteFile(path, append(prev, text...), 0o600) //nolint:gosec // a test stand-in
}

// fakeTxFile is the content of the transaction file, the last argument of sign and broadcast.
func fakeTxFile(args string) string {
	fields := strings.Fields(args)
	data, _ := os.ReadFile(fields[len(fields)-1]) //nolint:gosec // a test stand-in

	return string(data)
}

func fakeSign(args string) {
	stdin, _ := io.ReadAll(os.Stdin)
	prev, _ := os.ReadFile(os.Getenv("FAKE_SIGNS")) //nolint:gosec // a test stand-in
	n := strings.Count(string(prev), "\n")

	fakeAppend("FAKE_SIGNS", args+" | stdin "+strings.TrimSpace(string(stdin))+"\n")

	fields := strings.Fields(args)
	path := fields[slices.Index(fields, "-tx-path")+1]
	unsigned, _ := os.ReadFile(path) //nolint:gosec // a test stand-in

	signed := slices.Concat(unsigned, []byte("signature-"+strconv.Itoa(n)))

	_ = os.WriteFile(path, signed, 0o600) //nolint:gosec // a test stand-in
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
		{ID: mapOrderID, Title: "listed", Link: "", Issue: 0, Found: false},
		{ID: listedID, Title: "A", Link: "", Issue: 0, Found: false},
	}
	known := []report.ListEntry{{ID: "z-last", Title: "Z", Link: "", Issue: 12, Found: false}}
	calls := chain.CatalogueCalls(intended, known, readValid(t))
	ids, verdicts := make([]string, len(calls)), make([]string, len(calls))

	for i, c := range calls {
		ids[i], verdicts[i] = c.Args[0], c.Args[2]
	}

	wantIDs := []string{listedID, mapOrderID, timeoutID, "z-last"}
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

func TestCatalogueCallsNameTheReleaseOfTheExample(t *testing.T) {
	t.Parallel()

	r := readValid(t)
	intended := []report.ListEntry{{ID: listedID, Title: "A", Link: "", Issue: 0, Found: false}}
	calls := chain.CatalogueCalls(intended, nil, r)

	got := map[string]string{}
	for _, c := range calls {
		got[c.Args[0]] = c.Args[8]
	}

	if got[listedID] != "" || got[timeoutID] != r.Gno.Ref || r.Gno.Ref == "" {
		t.Fatalf("refs %v, want the report's %q only for its own buckets", got, r.Gno.Ref)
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

	listed := []report.ListEntry{{ID: timeoutID, Title: "listed", Link: "", Issue: 0, Found: false}}

	for _, c := range chain.CatalogueCalls(listed, nil, readValid(t)) {
		if c.Args[0] == timeoutID && (c.Args[1] != "Case timed out" || c.Args[6] != "ok\n") {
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

// The password reaches gnokey sign on stdin only, and the transaction file is gone afterwards.
//
//nolint:paralleltest // t.Setenv in the helper
func TestSignTakesThePasswordOnStdinOnly(t *testing.T) {
	tgt := chainTarget(t, 0, "", "")

	hash, err := tgt.SendRetrying(
		context.Background(), chain.Call{Func: "F", Args: []string{"a"}}, "secret", nil, nil)
	if err != nil || hash != fakeHash {
		t.Fatalf("hash %q, err %v", hash, err)
	}

	signs := signings(t)
	if len(signs) != 1 || !strings.HasSuffix(signs[0], "| stdin secret") ||
		strings.Contains(strings.Split(signs[0], " | ")[0], "secret") {
		t.Fatalf("sign calls %q, want the password on stdin only", signs)
	}

	fields := strings.Fields(signs[0])
	path := fields[slices.Index(fields, "-tx-path")+1]

	_, err = os.Stat(path)
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("signed transaction %s was left behind: %v", path, err)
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

	dir := t.TempDir()

	t.Setenv("FAKE_COUNT", filepath.Join(dir, "count"))
	t.Setenv("FAKE_SIGNS", filepath.Join(dir, "signs"))
	t.Setenv("FAKE_SENT", filepath.Join(dir, "sent"))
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

// signings is how many times the call was signed, and sent the bytes of each broadcast.
func signings(t *testing.T) []string {
	t.Helper()

	data, _ := os.ReadFile(os.Getenv("FAKE_SIGNS")) //nolint:gosec // the test's own temp file

	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

func sent(t *testing.T) []string {
	t.Helper()

	data, _ := os.ReadFile(os.Getenv("FAKE_SENT")) //nolint:gosec // the test's own temp file

	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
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

	return retryWithStoreOf(t, readValid(t), render)
}

func retryWithStoreOf(t *testing.T, r *report.Report, render string) retryResult {
	t.Helper()

	tgt := chainTarget(t, 1, "request timed out", render)
	stored := func(ctx context.Context) (bool, error) { return tgt.Stored(ctx, r, 0) }

	hash, err := tgt.SendRetrying(
		context.Background(), chain.SubmitCall(r), "p", []time.Duration{tick}, stored)

	return retryResult{hash: hash, err: err, sent: broadcasts(t)}
}

//nolint:paralleltest // t.Setenv in the helper
func TestRetrySkipsAReportThatLanded(t *testing.T) {
	r, row := realmRunReport(t), realmRunLine(t)

	res := retryWithStoreOf(t, r, row)
	if res.err != nil || res.hash != "" || res.sent != 1 {
		t.Fatalf("%+v, want no hash and one broadcast only", res)
	}
}

//nolint:paralleltest // t.Setenv in the helper
func TestRetrySkipsAReportThatLandedForTheOfficialRunner(t *testing.T) {
	r, row := realmRunReport(t), realmRunLine(t)
	row = strings.Replace(row, " on "+r.Gno.Ref+" ",
		" on ["+r.Gno.Ref+"](/r/doppelgopher/doppelgopher:release/"+r.Gno.Ref+") ", 1)

	res := retryWithStoreOf(t, r, row)
	if res.err != nil || res.hash != "" || res.sent != 1 {
		t.Fatalf("%+v, want no hash and one broadcast only", res)
	}
}

//nolint:paralleltest // t.Setenv in the helper
func TestStoredNeedsARunNumberAboveTheOneNotedBefore(t *testing.T) {
	r, row := realmRunReport(t), realmRunLine(t)
	older := strings.Replace(row, "Run 1,", "Run 4,", 1)
	newer := strings.Replace(row, "Run 1,", "Run 5,", 1)

	cases := []struct {
		name, page string
		want       bool
	}{
		{"last night's identical line", "- " + older, false},
		{"tonight's line", "- " + older + "\n- " + newer, true},
		{"no line", "No runs from this address.", false},
	}

	for _, c := range cases {
		tgt := chainTarget(t, 0, "", c.page)

		got, err := tgt.Stored(context.Background(), r, 4)
		if err != nil || got != c.want {
			t.Errorf("%s: stored %v, err %v, want %v", c.name, got, err, c.want)
		}
	}
}

//nolint:paralleltest // t.Setenv in the helper
func TestNewestRunReadsTheHighestNumber(t *testing.T) {
	row := realmRunLine(t)
	page := "- " + strings.Replace(row, "Run 1,", "Run 7,", 1) + "\n- " +
		strings.Replace(row, "Run 1,", "Run 12,", 1) + "\n- " + row

	got, err := chainTarget(t, 0, "", page).NewestRun(context.Background())
	if err != nil || got != 12 {
		t.Fatalf("newest %d, err %v, want 12", got, err)
	}
}

func failRenders(t *testing.T, n int) {
	t.Helper()
	t.Setenv("FAKE_RENDER_COUNT", filepath.Join(t.TempDir(), "renders"))
	t.Setenv("FAKE_RENDER_FAILS", strconv.Itoa(n))
}

//nolint:paralleltest // t.Setenv in the helper
func TestNewestRunReadRetriesThenSubmitSendsOnce(t *testing.T) {
	tgt := chainTarget(t, 0, "", "- "+realmRunLine(t))
	failRenders(t, 1)

	waits := []time.Duration{time.Millisecond, time.Millisecond}

	newest, err := tgt.NewestRunRetrying(context.Background(), waits)
	if err != nil || newest != 1 {
		t.Fatalf("newest %d, err %v, want 1", newest, err)
	}

	_, err = tgt.SendRetrying(context.Background(), chain.Call{Func: "F"}, "p", waits, nil)
	if err != nil || broadcasts(t) != 1 {
		t.Fatalf("err %v, %d broadcasts, want one", err, broadcasts(t))
	}
}

//nolint:paralleltest // t.Setenv in the helper
func TestNewestRunReadThatAlwaysFailsSendsNothing(t *testing.T) {
	tgt := chainTarget(t, 0, "", "- "+realmRunLine(t))
	failRenders(t, 100)

	newest, err := tgt.NewestRunRetrying(
		context.Background(), []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond})
	if err == nil || newest != 0 {
		t.Fatalf("newest %d, err %v, want an error", newest, err)
	}

	//nolint:gosec // the test's own temp file
	data, _ := os.ReadFile(os.Getenv("FAKE_RENDER_COUNT"))
	if len(data) != 4 || broadcasts(t) != 0 {
		t.Fatalf("%d reads, %d broadcasts, want 4 and 0", len(data), broadcasts(t))
	}
}

func realmRunReport(t *testing.T) *report.Report {
	t.Helper()

	r := readValid(t)
	r.Mode, r.Gno.Ref, r.Gno.Commit, r.Cases = "lang", "v1.8.1", strings.Repeat("1", 40), 100
	r.Buckets = r.Buckets[:1]

	return r
}

// realmRunLine returns the run line the realm itself printed in its runner filetest, and
// realmRunReport the report that line stands for.
func realmRunLine(t *testing.T) string {
	t.Helper()

	data, err := os.ReadFile(runnerFiletest)
	if err != nil {
		t.Fatal(err)
	}

	const prefix = "// - Run 1, "

	for line := range strings.SplitSeq(string(data), "\n") {
		if !strings.HasPrefix(line, prefix) {
			continue
		}

		return strings.TrimPrefix(line, "// ")
	}

	t.Fatalf("no %q line in %s", prefix, runnerFiletest)

	return ""
}

//nolint:paralleltest // t.Setenv in the helper
func TestRetrySendsAgainWhenReportDidNotLand(t *testing.T) {
	res := retryWithStore(t, "No runs from this address.")
	if res.err != nil || res.hash != fakeHash || res.sent != 2 {
		t.Fatalf("%+v, want the hash after two broadcasts", res)
	}
}

func TestCatalogueMarksOwnFindsFromTheKnownList(t *testing.T) {
	t.Parallel()

	known := []report.ListEntry{
		{ID: "mine", Title: "M", Link: "", Issue: 7, Found: true},
		{ID: "theirs", Title: "T", Link: "", Issue: 8, Found: false},
	}
	rep := readValid(t)
	rep.Buckets = []report.Bucket{
		{
			ID:      "mine",
			Count:   1,
			Verdict: "known",
			Issue:   7,
			Title:   "M",
			Example: report.Example{Program: "p", Left: "l", Right: "r"},
		},
	}

	got := map[string]string{}
	for _, c := range chain.CatalogueCalls(nil, known, rep) {
		got[c.Args[0]] = c.Args[4]
	}

	if got["mine"] != "true" || got["theirs"] != "false" {
		t.Fatalf("found flags %v", got)
	}
}

// A timeout may hide a landed broadcast, so the retry sends the very same bytes.
//
//nolint:paralleltest // t.Setenv in the helper
func TestRetryBroadcastsTheSameSignedBytesAfterATimeout(t *testing.T) {
	res := retryWithStore(t, "No runs from this address.")
	if res.err != nil || res.hash != fakeHash || res.sent != 2 {
		t.Fatalf("%+v, want the hash after two broadcasts", res)
	}

	if n := len(signings(t)); n != 1 {
		t.Fatalf("signed %d times, want once", n)
	}

	if bytes := sent(t); len(bytes) != 2 || bytes[0] != bytes[1] {
		t.Fatalf("broadcast bytes %q, want the same twice", bytes)
	}
}

//nolint:paralleltest // t.Setenv in the helper
func TestStaleSequenceRejectedInCheckTxIsSignedAgainOnce(t *testing.T) {
	tgt := chainTarget(t, 99,
		"check transaction failed: std.UnauthorizedError: signature verification failed", "")

	_, err := tgt.SendRetrying(
		context.Background(), chain.Call{Func: "F"}, "p", []time.Duration{tick, tick, tick}, nil)
	if err == nil || broadcasts(t) != 2 || len(signings(t)) != 2 {
		t.Fatalf("err %v, broadcasts %d, signings %d, want 2 and 2",
			err, broadcasts(t), len(signings(t)))
	}

	if bytes := sent(t); bytes[0] == bytes[1] {
		t.Fatalf("broadcast bytes %q, want a new signature", bytes)
	}
}

// A mempool that already knows the transaction means an earlier broadcast landed or is pending.
//
//nolint:paralleltest // t.Setenv in the helper
func TestRebroadcastOfAKnownTransactionCountsAsSent(t *testing.T) {
	for _, known := range []string{"tx already exists in cache", "duplicate transaction"} {
		tgt := chainTarget(t, 2, "request timed out||broadcasting bytes: "+known, "")

		hash, err := tgt.SendRetrying(
			context.Background(),
			chain.Call{Func: "F"},
			"p",
			[]time.Duration{tick, tick, tick},
			nil,
		)
		if err != nil || hash != "" || broadcasts(t) != 2 || len(signings(t)) != 1 {
			t.Fatalf("%s: hash %q, err %v, broadcasts %d, signings %d, want sent after 2 and 1",
				known, hash, err, broadcasts(t), len(signings(t)))
		}
	}
}

//nolint:paralleltest // t.Setenv in the helper
func TestPendingCacheHitCountsOnlyWhenStoredSaysYes(t *testing.T) {
	fake := "timed out waiting for tx to be included in a block||" +
		"broadcasting bytes: error on broadcastTxCommit: Tx already exists in cache"
	tgt := chainTarget(t, 2, fake, "")
	stored := func(context.Context) (bool, error) { return false, nil }

	waits := []time.Duration{tick, tick, tick}

	call := chain.Call{Func: "Submit"}

	hash, err := tgt.SendRetrying(context.Background(), call, "p", waits, stored)
	if err == nil && hash == "" {
		t.Error("a cache hit was reported as stored while stored said no")
	}
}
