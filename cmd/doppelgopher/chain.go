package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/Aureliolo/doppelgopher/internal/chain"
	"github.com/Aureliolo/doppelgopher/internal/report"
)

var errInvalidReport = errors.New("invalid report")

const (
	passwordEnv     = "DOPPELGOPHER_KEY_PASSWORD" //nolint:gosec // the variable's name, not a secret
	defaultGasFee   = "1000000ugnot"
	defaultGas      = 100_000_000
	defaultIntended = "internal/lang/data/intended.json"
	defaultKnown    = "internal/lang/data/known.json"
)

// chainFlags are the flags both realm commands share.
type chainFlags struct {
	target chain.Target
	dry    bool
}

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
	fs.StringVar(&t.GasFee, "gas-fee", defaultGasFee, "gas fee for each transaction")
	fs.Int64Var(&t.GasWanted, "gas-wanted", defaultGas, "gas limit for each transaction")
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

	for i, call := range calls {
		if c.dry {
			say(stdout, chain.Shell(c.target.Argv(call)))

			continue
		}

		hash, err := c.target.Send(ctx, call, os.Getenv(passwordEnv))
		if err != nil {
			say(stderr, err.Error())

			return exitFound
		}

		say(stdout, labels[i]+hash)
	}

	return 0
}

// submitCmd sends one report to the realm.
func submitCmd(args []string, stdout, stderr io.Writer) int {
	fs, c := newChainFlags("submit", stderr)
	path := fs.String("report", "", "run report to send (required)")

	if fs.Parse(args) != nil {
		return exitUsage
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

	return c.dispatch([]chain.Call{chain.SubmitCall(r)}, []string{""}, stdout, stderr)
}

// catalogueCmd sets the bucket catalogue entries. Only the realm's deployer may do this.
func catalogueCmd(args []string, stdout, stderr io.Writer) int {
	fs, c := newChainFlags("catalogue", stderr)
	path := fs.String("report", "", "run report whose buckets are added with their examples")
	intendedPath := fs.String("intended", defaultIntended, "intended-differences list")
	knownPath := fs.String("known", defaultKnown, "known-issues list")

	if fs.Parse(args) != nil {
		return exitUsage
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

	var r *report.Report
	if *path != "" {
		r, err = readValid(*path)
		if err != nil {
			say(stderr, err.Error())

			return exitFound
		}
	}

	calls := chain.CatalogueCalls(intended, known, r)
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
