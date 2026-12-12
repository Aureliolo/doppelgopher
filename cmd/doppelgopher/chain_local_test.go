package main

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Aureliolo/doppelgopher/internal/chain"
	"github.com/Aureliolo/doppelgopher/internal/report"
)

const (
	localPassword = "local-test-password"
	localTimeout  = 3 * time.Minute
	localChainID  = "dev"
	// requireEnv makes a missing tool a failure, so a gate run cannot pass on a skip.
	requireEnv = "DOPPELGOPHER_REQUIRE_CHAIN"
)

// localChain is a throwaway gnoland node with one funded key, all inside a temp dir.
type localChain struct {
	t       *testing.T
	gnokey  string
	home    string
	rpc     string
	address string
}

func envOrSkip(t *testing.T, name string) string {
	t.Helper()

	v := os.Getenv(name)
	if v == "" && os.Getenv(requireEnv) != "" {
		t.Fatalf("%s is not set, and %s demands the local chain test to run", name, requireEnv)
	}

	if v == "" {
		t.Skipf("%s is not set: run scripts/chain.sh to build gnoland and gnokey", name)
	}

	return v
}

func freePort(t *testing.T) int {
	t.Helper()

	//nolint:noctx // a loopback listener that is closed at once needs no context
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = l.Close() }()

	tcp, ok := l.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatal("not a TCP address")
	}

	return tcp.Port
}

// command builds a child process of the test. The binaries come from scripts/chain.sh.
func command(t *testing.T, name string, args ...string) *exec.Cmd {
	t.Helper()

	//nolint:gosec // the test's own pinned binaries
	return exec.CommandContext(t.Context(), name, args...)
}

func mustRun(t *testing.T, stdin, name string, args ...string) string {
	t.Helper()

	cmd := command(t, name, args...)
	cmd.Stdin = strings.NewReader(stdin)

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s: %v\n%s", filepath.Base(name), args[0], err, out)
	}

	return string(out)
}

// createKey adds the funded key to a new keybase. gnokey add prints the key's mnemonic,
// which nothing here keeps or shows.
func (lc *localChain) createKey() {
	lc.t.Helper()

	add := command(lc.t, lc.gnokey, "add", "-home", lc.home, "-insecure-password-stdin", "deployer")
	add.Stdin = strings.NewReader(localPassword + "\n" + localPassword + "\n")

	err := add.Run()
	if err != nil {
		lc.t.Fatalf("gnokey add: %v", err)
	}

	list := mustRun(lc.t, "", lc.gnokey, "list", "-home", lc.home)
	lc.address = regexp.MustCompile(`addr: (g1\w+)`).FindStringSubmatch(list)[1]
}

// startNode funds the key in genesis and starts the node, which is killed when the test ends.
func (lc *localChain) startNode(dir string) {
	lc.t.Helper()

	gnoland := envOrSkip(lc.t, "DOPPELGOPHER_GNOLAND")
	gnoroot := envOrSkip(lc.t, "DOPPELGOPHER_GNOROOT")

	lc.t.Setenv("GNOROOT", gnoroot)

	balances := filepath.Join(dir, "balances.txt")
	funds := []byte(lc.address + "=1000000000000ugnot\n")

	err := os.WriteFile(balances, funds, 0o600)
	if err != nil {
		lc.t.Fatal(err)
	}

	cfg, data := filepath.Join(dir, "node", "config", "config.toml"), filepath.Join(dir, "node")
	p2p := fmt.Sprintf("tcp://127.0.0.1:%d", freePort(lc.t))

	mustRun(lc.t, "", gnoland, "config", "init", "-config-path", cfg)
	mustRun(lc.t, "", gnoland, "config", "set", "-config-path", cfg, "rpc.laddr", "tcp://"+lc.rpc)
	mustRun(lc.t, "", gnoland, "config", "set", "-config-path", cfg, "p2p.laddr", p2p)

	node := command(lc.t, gnoland, "start", "-lazy", "-data-dir", data, "-chainid", localChainID,
		"-genesis", filepath.Join(dir, "genesis.json"), "-gnoroot-dir", gnoroot,
		"-genesis-balances-file", balances, "-skip-genesis-sig-verification",
		"-skip-failing-genesis-txs", "-log-level", "error")

	err = node.Start()
	if err != nil {
		lc.t.Fatal(err)
	}

	lc.t.Cleanup(func() {
		_ = node.Process.Kill()
		_ = node.Wait()
	})
}

// startLocalChain makes a key, funds it in genesis, starts the node and waits for its first block.
func startLocalChain(t *testing.T) *localChain {
	t.Helper()

	dir := t.TempDir()
	lc := &localChain{
		t: t, gnokey: envOrSkip(t, "DOPPELGOPHER_GNOKEY"), home: filepath.Join(dir, "keys"),
		rpc: fmt.Sprintf("127.0.0.1:%d", freePort(t)), address: "",
	}

	lc.createKey()
	lc.startNode(dir)
	lc.waitForBlock()

	return lc
}

func (lc *localChain) waitForBlock() {
	lc.t.Helper()

	deadline := time.Now().Add(localTimeout)
	for time.Now().Before(deadline) {
		req, _ := http.NewRequestWithContext(
			lc.t.Context(),
			http.MethodGet,
			"http://"+lc.rpc+"/status",
			http.NoBody,
		)

		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			var body bytes.Buffer

			_, _ = body.ReadFrom(resp.Body)
			_ = resp.Body.Close()

			if !strings.Contains(body.String(), `"latest_block_height": "0"`) {
				return
			}
		}

		time.Sleep(time.Second)
	}

	lc.t.Fatal("local chain produced no block in time")
}

func (lc *localChain) gnokeyArgs(args ...string) []string {
	return append(args, "-home", lc.home, "-remote", lc.rpc)
}

// deploy adds the realm at gno.land/r/<address>/doppelgopher.
func (lc *localChain) deploy() string {
	lc.t.Helper()

	path := "gno.land/r/" + lc.address + "/doppelgopher"
	mustRun(
		lc.t,
		localPassword+"\n",
		lc.gnokey,
		lc.gnokeyArgs(
			"maketx",
			"addpkg",
			"-pkgpath",
			path,
			"-pkgdir",
			"../../realm",
			"-gas-fee",
			fallbackGasFee,
			"-gas-wanted",
			"100000000",
			"-broadcast",
			"-chainid",
			localChainID,
			"-insecure-password-stdin",
			"deployer",
		)...)

	return path
}

func (lc *localChain) render(realm, path string) string {
	lc.t.Helper()

	return mustRun(
		lc.t,
		"",
		lc.gnokey,
		lc.gnokeyArgs("query", "vm/qrender", "-data", realm+":"+path)...)
}

func (lc *localChain) flags(realm string) []string {
	return append(realmFlags(realm, lc.rpc, "deployer"), "-home", lc.home, "-gnokey", lc.gnokey)
}

// TestLocalChain sends a run and the catalogue to a real local node and reads them back from the realm's pages.
func TestLocalChain(t *testing.T) {
	lc := startLocalChain(t)
	realm := lc.deploy()

	t.Setenv(passwordEnv, localPassword)

	// The node's minimum is 1ugnot per 1000 gas, so 100M gas costs 100000ugnot and the fee is twice that.
	tgt := chain.Target{Gnokey: lc.gnokey, Remote: lc.rpc, GasWanted: 100_000_000}
	tgt.ResolveFee(context.Background(), "FALLBACK")

	if tgt.GasFee != "200000ugnot" {
		t.Fatalf("fee resolved from the node is %q, want 200000ugnot", tgt.GasFee)
	}

	var out, errOut bytes.Buffer

	submit := append([]string{cmdSubmit, flagReport, validReport}, lc.flags(realm)...)
	if got := run(submit, &out, &errOut); got != 0 {
		t.Fatalf("submit exit %d, stderr %q", got, errOut.String())
	}

	runLine := regexp.MustCompile(`- Run 1, \d{4}-\d\d-\d\d \d\d:\d\d UTC, `)

	hash := regexp.MustCompile(`^[A-Za-z0-9+/]{43}=$`)
	if !hash.MatchString(strings.TrimSpace(out.String())) {
		t.Fatalf("submit printed %q, want a transaction hash", out.String())
	}

	out.Reset()

	catalogue := append([]string{cmdCatalogue, flagReport, validReport}, listFlags()...)

	catalogue = append(catalogue, lc.flags(realm)...)
	if got := run(catalogue, &out, &errOut); got != 0 {
		t.Fatalf("catalogue exit %d, stderr %q", got, errOut.String())
	}

	runner := lc.render(realm, "runner/"+lc.address)
	if !runLine.MatchString(runner) || !strings.Contains(runner, "- Run 1, ") ||
		!strings.Contains(runner, "lang on master, commit [01234567]") ||
		!strings.Contains(runner, "seed 42, 100 cases, 2 buckets") {
		t.Fatalf("runner page does not show the run:\n%s", runner)
	}

	if bucket := lc.render(realm, "bucket/timeout"); !strings.Contains(bucket, "Case timed out") {
		t.Fatalf("bucket page does not show the catalogue entry:\n%s", bucket)
	}

	lc.submitPersist(realm)
}

// submitPersist sends a persist report, whose go version is the empty string, and reads it back.
func (lc *localChain) submitPersist(realm string) {
	lc.t.Helper()

	r, err := report.ReadFile(validReport)
	if err != nil {
		lc.t.Fatal(err)
	}

	r.Mode, r.Go, r.Seed = cmdPersist, "", 43

	data, err := r.Marshal()
	if err != nil {
		lc.t.Fatal(err)
	}

	path := filepath.Join(lc.t.TempDir(), "persist.json")

	err = os.WriteFile(path, data, 0o600)
	if err != nil {
		lc.t.Fatal(err)
	}

	var out, errOut bytes.Buffer

	args := append([]string{cmdSubmit, flagReport, path}, lc.flags(realm)...)
	if got := run(args, &out, &errOut); got != 0 {
		lc.t.Fatalf("persist submit exit %d, stderr %q", got, errOut.String())
	}

	runner := lc.render(realm, "runner/"+lc.address)
	if !strings.Contains(runner, "- Run 2, ") ||
		!strings.Contains(runner, "persist on master, commit [01234567]") ||
		!strings.Contains(runner, "seed 43, 100 cases, 2 buckets") {
		lc.t.Fatalf("runner page does not show the persist run:\n%s", runner)
	}
}

// TestLocalChainDemandsItsToolsWhenRequired runs TestLocalChain in a child process with no tools:
// it skips by default and must fail when the gate demands it.
func TestLocalChainDemandsItsToolsWhenRequired(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		require string
		wantOK  bool
	}{{"", true}, {"1", false}} {
		//nolint:gosec // the test binary itself
		cmd := exec.CommandContext(
			t.Context(),
			os.Args[0],
			"-test.run=^TestLocalChain$",
			"-test.count=1",
		)

		cmd.Env = append(
			os.Environ(),
			"DOPPELGOPHER_GNOKEY=",
			"DOPPELGOPHER_GNOLAND=",
			"DOPPELGOPHER_GNOROOT=",
			requireEnv+"="+tc.require,
		)

		out, err := cmd.CombinedOutput()
		if (err == nil) != tc.wantOK {
			t.Errorf("require %q: err %v, want ok %v\n%s", tc.require, err, tc.wantOK, out)
		}
	}
}
