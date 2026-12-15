package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/Aureliolo/doppelgopher/internal/chain"
	"github.com/Aureliolo/doppelgopher/internal/report"
)

var errInvalidReport = errors.New("invalid report")

const (
	passwordEnv     = "DOPPELGOPHER_KEY_PASSWORD" //nolint:gosec // the variable's name, not a secret
	fallbackGasFee  = "1000000ugnot"
	defaultGas      = 100_000_000
	defaultIntended = "internal/lang/data/intended.json"
	defaultKnown    = "internal/lang/data/known.json"
)

// chainFlags are the flags both realm commands share.
type chainFlags struct {
	target chain.Target
	dry    bool
	// stored, when set, tells whether a retried call has already landed.
	stored func(context.Context) (bool, error)
	// mark, when set, runs before the first broadcast to note the newest run already stored.
	mark func(context.Context) error
}

// retryWaits are the pauses before the repeats of a call that failed on a transient RPC error.
var retryWaits = []time.Duration{20 * time.Second, 60 * time.Second, 60 * time.Second}

func newChainFlags(name string, stderr io.Writer) (*flag.FlagSet, *chainFlags) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)

	var c chainFlags

	t := &c.target
	fs.StringVar(&t.Realm, "realm", "", "package path of the scoreboard realm (required)")
	fs.StringVar(&t.Remote, "remote", "", "RPC address of the chain (required)")
	fs.StringVar(&t.ChainID, "chainid", "", "chain id (required)")
	fs.StringVar(&t.Key, "key", "", "name of the key in the gnokey keybase (required)")
	fs.StringVar(&t.Home, "home", "", "gnokey home directory (default: gnokey's own)")
	fs.StringVar(&t.Gnokey, "gnokey", "gnokey", "gnokey binary")
	fs.StringVar(&t.GasFee, "gas-fee", "",
		"gas fee for each transaction (default: twice the chain's minimum)")
	fs.Int64Var(&t.GasWanted, "gas-wanted", defaultGas, "gas limit for each transaction")
	fs.StringVar(&t.MaxDeposit, "max-deposit", "",
		"cap on the storage deposit of each transaction (default: gnokey's own)")
	fs.BoolVar(&c.dry, "dry", false, "print the gnokey commands and send nothing")

	return fs, &c
}

func (c *chainFlags) complete() bool {
	t := &c.target

	return t.Realm != "" && t.Remote != "" && t.ChainID != "" && t.Key != ""
}

// dispatch prints each call as a gnokey command when dry, else sends it and prints label and hash.
func (c *chainFlags) dispatch(calls []chain.Call, labels []string, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	c.target.Log = stderr

	if c.dry {
		c.target.GasFee = cmp.Or(c.target.GasFee, fallbackGasFee)
	} else {
		c.target.ResolveFee(ctx, fallbackGasFee)
	}

	if c.mark != nil && !c.dry {
		err := c.mark(ctx)
		if err != nil {
			say(stderr, err.Error())

			return exitFound
		}
	}

	for i, call := range calls {
		if c.dry {
			say(stdout, chain.Shell(c.target.Argv(call)))

			continue
		}

		hash, err := c.target.SendRetrying(ctx, call, os.Getenv(passwordEnv), retryWaits, c.stored)
		if err != nil {
			say(stderr, err.Error())

			return exitFound
		}

		if hash == "" {
			hash = "already stored"
		}

		say(stdout, labels[i]+hash)
	}

	return 0
}

// submitCmd sends one report to the realm.
func submitCmd(args []string, stdout, stderr io.Writer) int {
	fs, c := newChainFlags("submit", stderr)
	path := fs.String("report", "", "run report to send (required)")

	if code, done := parseFlags(fs, args); done {
		return code
	}

	if *path == "" || !c.complete() {
		say(stderr, "submit needs -report, -realm, -remote, -chainid and -key")

		return exitUsage
	}

	r, err := readValid(*path)
	if err != nil {
		say(stderr, err.Error())

		return exitFound
	}

	before := 0
	c.mark = func(ctx context.Context) error {
		newest, err := c.target.NewestRunRetrying(ctx, retryWaits)
		if err != nil {
			return fmt.Errorf("newest run: %w", err)
		}

		before = newest

		return nil
	}
	c.stored = func(ctx context.Context) (bool, error) { return c.target.Stored(ctx, r, before) }

	return c.dispatch([]chain.Call{chain.SubmitCall(r)}, []string{""}, stdout, stderr)
}

// reportPaths is a flag that may be given more than once.
type reportPaths []string

func (p *reportPaths) String() string { return strings.Join(*p, ",") }

func (p *reportPaths) Set(v string) error {
	*p = append(*p, v)

	return nil
}

// catalogueCmd sets the bucket catalogue entries. Only the realm's deployer may do this.
func catalogueCmd(args []string, stdout, stderr io.Writer) int {
	fs, c := newChainFlags("catalogue", stderr)

	var paths reportPaths

	fs.Var(&paths, "report", "run report whose buckets are added with their examples (repeatable)")
	intendedPath := fs.String("intended", defaultIntended, "intended-differences list")
	knownPath := fs.String("known", defaultKnown, "known-issues list")

	if code, done := parseFlags(fs, args); done {
		return code
	}

	if !c.complete() {
		say(stderr, "catalogue needs -realm, -remote, -chainid and -key")

		return exitUsage
	}

	intended, err := chain.ReadList(*intendedPath)
	if err != nil {
		say(stderr, err.Error())

		return exitFound
	}

	known, err := chain.ReadList(*knownPath)
	if err != nil {
		say(stderr, err.Error())

		return exitFound
	}

	reports := make([]*report.Report, 0, len(paths))

	for _, path := range paths {
		r, err := readValid(path)
		if err != nil {
			say(stderr, err.Error())

			return exitFound
		}

		reports = append(reports, r)
	}

	calls := chain.CatalogueCalls(intended, known, reports...)
	labels := make([]string, len(calls))

	for i, call := range calls {
		labels[i] = call.Args[0] + " "
	}

	return c.dispatch(calls, labels, stdout, stderr)
}

// readValid reads a report and refuses one that breaks the format.
func readValid(path string) (*report.Report, error) {
	r, err := report.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read report: %w", err)
	}

	if problems := r.Validate(); len(problems) > 0 {
		return nil, fmt.Errorf("%w: %s", errInvalidReport, problems[0])
	}

	return r, nil
}
