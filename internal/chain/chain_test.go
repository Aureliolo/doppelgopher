package chain_test

import (
	"context"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/Aureliolo/doppelgopher/internal/chain"
	"github.com/Aureliolo/doppelgopher/internal/report"
)

const (
	fakeEnv     = "DOPPELGOPHER_FAKE_GNOKEY"
	validPath   = "../report/testdata/valid.json"
	fakeHash    = "aGFzaA=="
	timeoutID   = "timeout"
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
		{ID: "map-iteration-order", Title: "listed", Link: "", Issue: 0},
		{ID: "a-first", Title: "A", Link: "", Issue: 0},
	}
	known := []report.ListEntry{{ID: "z-last", Title: "Z", Link: "", Issue: 12}}
	calls := chain.CatalogueCalls(intended, known, readValid(t))
	ids, verdicts := make([]string, len(calls)), make([]string, len(calls))

	for i, c := range calls {
		ids[i], verdicts[i] = c.Args[0], c.Args[2]
	}

	wantIDs := []string{"a-first", "map-iteration-order", timeoutID, "z-last"}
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
