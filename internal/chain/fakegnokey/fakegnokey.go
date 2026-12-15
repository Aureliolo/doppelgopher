// Package fakegnokey lets a test binary stand in for gnokey against a flaky node.
package fakegnokey

import (
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	// Env set to "chain" makes a binary that calls Serve in TestMain behave as gnokey.
	Env = "DOPPELGOPHER_FAKE_GNOKEY"
	// Hash is the transaction hash the fake prints for a broadcast that lands.
	Hash = "aGFzaA=="

	fileMode = 0o600
)

// Serve answers as gnokey when Env is set and returns the exit code and true. It returns false
// when Env is not set.
func Serve() (int, bool) {
	mode := os.Getenv(Env)
	if mode == "" {
		return 0, false
	}

	if mode == "chain" && chainMode() {
		return 0, true
	}

	return 1, true
}

// chainMode answers like gnokey against a flaky node. FAKE_FAILS broadcasts fail first with
// FAKE_ERROR, counted in the file FAKE_COUNT. Each sign appends its arguments and stdin to the
// file FAKE_SIGNS and writes a signature unique to that signing into the transaction file, and each
// broadcast appends the transaction file's bytes to FAKE_SENT. FAKE_PRICE is the auth/gasprice
// answer, FAKE_RENDER the runner page and FAKE_COINS the account's coins.
func chainMode() bool {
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
		fakeAccount()
	case strings.HasPrefix(args, "sign "):
		fakeSign(args)
	default:
		prev, _ := os.ReadFile(os.Getenv("FAKE_COUNT")) //nolint:gosec // a test stand-in
		n := len(prev)

		//nolint:gosec // a test stand-in
		_ = os.WriteFile(os.Getenv("FAKE_COUNT"), append(prev, 'x'), fileMode)

		fakeAppend("FAKE_SENT", fakeTxFile(args)+"\n")

		fails, _ := strconv.Atoi(os.Getenv("FAKE_FAILS"))
		if n < fails {
			// FAKE_ERROR may list one error per attempt, separated by ||. The last one repeats.
			errs := strings.Split(os.Getenv("FAKE_ERROR"), "||")
			_, _ = os.Stderr.WriteString(errs[min(n, len(errs)-1)] + "\n")

			return false
		}

		_, _ = os.Stdout.WriteString("TX HASH:    " + Hash + "\n")
	}

	return true
}

func fakeAccount() {
	coins := os.Getenv("FAKE_COINS")
	if coins == "" {
		coins = "1000000000000ugnot"
	}

	_, _ = os.Stdout.WriteString(
		"height: 0\ndata: {\"BaseAccount\":{\"account_number\":\"7\",\"sequence\":\"3\"," +
			"\"coins\":\"" + coins + "\"}}\n")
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

	_ = os.WriteFile(path, append(prev, 'x'), fileMode) //nolint:gosec // a test stand-in

	return len(prev) < fails
}

func fakeAppend(env, text string) {
	path := os.Getenv(env)
	prev, _ := os.ReadFile(path) //nolint:gosec // a test stand-in

	_ = os.WriteFile(path, append(prev, text...), fileMode) //nolint:gosec // a test stand-in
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

	_ = os.WriteFile(path, signed, fileMode) //nolint:gosec // a test stand-in
}

// RunLine is the first run line of the runner page example in the filetest at path.
func RunLine(t *testing.T, path string) string {
	t.Helper()

	data, err := os.ReadFile(path) //nolint:gosec // a test stand-in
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

	t.Fatalf("no %q line in %s", prefix, path)

	return ""
}
