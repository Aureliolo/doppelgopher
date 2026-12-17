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
	// skip, when set, tells whether a call is already on the board and need not be sent.
	skip       func(context.Context) (bool, error)
	skipStored bool
	minBalance int64
}

// retryWaits are the pauses before the repeats of a call that failed on a transient RPC error.
var retryWaits = []time.Duration{20 * time.Second, 60 * time.Second, 60 * time.Second}

func newChainFlags(name string, stderr io.Writer) (*flag.FlagSet, *chainFlags) {
	return newChainFlagsWithGas(name, stderr, defaultGas)
}

func newChainFlagsWithGas(name string, stderr io.Writer, gas int64) (*flag.FlagSet, *chainFlags) {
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
	fs.Int64Var(&t.GasWanted, "gas-wanted", gas, "gas limit for each transaction")
	fs.StringVar(&t.MaxDeposit, "max-deposit", "",
		"cap on the storage deposit of each transaction (default: gnokey's own)")
	fs.Int64Var(&c.minBalance, "min-balance", 0,
		"stop before any send when the key holds fewer ugnot than this (default: no check)")
	fs.BoolVar(&c.skipStored, "skip-stored", false,
		"submit only: send nothing when the board already holds a run like the report")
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

		for _, call := range calls {
			say(stdout, chain.Shell(c.target.Argv(call)))
		}

		return 0
	}

	c.target.ResolveFee(ctx, fallbackGasFee)

	if code := c.prepare(ctx, stderr); code != 0 {
		return code
	}

	for i, call := range calls {
		if i > 0 {
			if code := c.checkBalance(ctx, stderr); code != 0 {
				return code
			}
		}

		hash, err := c.send(ctx, call)
		if err != nil {
			say(stderr, err.Error())

			return exitFound
		}

		say(stdout, labels[i]+hash)
	}

	return 0
}

// prepare runs the checks before the first send: the balance, then the newest run on the board.
func (c *chainFlags) prepare(ctx context.Context, stderr io.Writer) int {
	code := c.checkBalance(ctx, stderr)
	if code != 0 {
		return code
	}

	if c.mark != nil {
		err := c.mark(ctx)
		if err != nil {
			say(stderr, err.Error())

			return exitFound
		}
	}

	return 0
}

// send is the transaction hash of call, or "already stored" when it need not go out again.
func (c *chainFlags) send(ctx context.Context, call chain.Call) (string, error) {
	if c.skip != nil {
		held, err := c.skip(ctx)
		if err != nil {
			return "", err
		}

		if held {
			return "already stored", nil
		}
	}

	hash, err := c.target.SendRetrying(ctx, call, os.Getenv(passwordEnv), retryWaits, c.stored)
	if chain.IsDuplicateRun(err) {
		return "already stored", nil
	}

	if err != nil {
		return "", fmt.Errorf("send: %w", err)
	}

	return cmp.Or(hash, "already stored"), nil
}

// checkBalance is 0, or the exit code of a key that holds less than -min-balance.
func (c *chainFlags) checkBalance(ctx context.Context, stderr io.Writer) int {
	if c.minBalance <= 0 {
		return 0
	}

	have, err := c.target.Balance(ctx, "ugnot")
	if err != nil {
		say(stderr, fmt.Sprintf("balance: %v", err))

		return exitFound
	}

	if have < c.minBalance {
		say(stderr, fmt.Sprintf("balance %dugnot is below the %dugnot this run needs, nothing sent",
			have, c.minBalance))

		return exitPoor
	}

	return 0
}

// submitCmd sends one report to the realm.
func submitCmd(args []string, stdout, stderr io.Writer) int {
	fs, c := newChainFlags("submit", stderr)
	path := fs.String("report", "", "run report to send (required)")
	checkStored := fs.Bool("check-stored", false,
		"print stored or pending for the report and send nothing")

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

	if *checkStored {
		return c.printStored(r, stdout, stderr)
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

	if c.skipStored {
		c.skip = func(ctx context.Context) (bool, error) { return c.target.StoredRetrying(ctx, r, 0, retryWaits) }
	}

	return c.dispatch([]chain.Call{chain.SubmitCall(r)}, []string{""}, stdout, stderr)
}

// printStored says on stdout whether the board already holds r.
func (c *chainFlags) printStored(r *report.Report, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	c.target.Log = stderr

	held, err := c.target.StoredRetrying(ctx, r, 0, retryWaits)
	if err != nil {
		say(stderr, err.Error())

		return exitFound
	}

	say(stdout, map[bool]string{true: "stored", false: "pending"}[held])

	return 0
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

	return c.dispatchByFirstArg(calls, stdout, stderr)
}

// dispatchByFirstArg sends calls, each labelled by its first argument.
func (c *chainFlags) dispatchByFirstArg(calls []chain.Call, stdout, stderr io.Writer) int {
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
