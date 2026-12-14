package main

import (
	"context"
	"flag"
	"io"
	"os"
	"os/signal"
	"time"

	"github.com/Aureliolo/doppelgopher/internal/lang"
)

const (
	defaultCases   = 200
	defaultWorkers = 4
	defaultTimeout = 30 * time.Second
	reportMode     = 0o600
)

// langCmd runs the lang check and writes its report.
func langCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("lang", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		cfg lang.Config
		out string
	)

	fs.StringVar(&cfg.Gno, "gno", "", "path to the gno binary (required)")
	fs.StringVar(
		&cfg.GnoRoot,
		"gnoroot",
		os.Getenv("GNOROOT"),
		"GNOROOT of that binary (default $GNOROOT)",
	)
	fs.StringVar(&cfg.Ref, "gno-ref", "", "release tag or branch of the binary (required)")
	fs.StringVar(
		&cfg.Commit,
		"gno-commit",
		"",
		"commit of the binary (default: read from the binary)",
	)
	fs.IntVar(&cfg.Cases, "cases", defaultCases, "number of cases")
	fs.Int64Var(&cfg.Seed, "seed", 1, "random seed")
	fs.IntVar(&cfg.Workers, "workers", defaultWorkers, "parallel workers")
	fs.DurationVar(&cfg.Timeout, "timeout", defaultTimeout, "limit for each build or run")
	fs.StringVar(&out, "out", "report.json", "report file to write")

	if code, done := parseFlags(fs, args); done {
		return code
	}

	if cfg.Gno == "" || cfg.Ref == "" {
		say(stderr, "lang needs -gno and -gno-ref")

		return exitUsage
	}

	return writeLangReport(&cfg, out, stdout, stderr)
}

func writeLangReport(cfg *lang.Config, out string, stdout, stderr io.Writer) int {
	if cfg.Commit == "" {
		commit, err := lang.BinaryCommit(cfg.Gno)
		if err != nil {
			say(stderr, err.Error())

			return exitUsage
		}

		cfg.Commit = commit
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	r, err := lang.Run(ctx, cfg)
	if err != nil {
		say(stderr, err.Error())

		return exitFound
	}

	data, err := r.Marshal()
	if err == nil {
		err = os.WriteFile(out, data, reportMode)
	}

	if err != nil {
		say(stderr, err.Error())

		return exitFound
	}

	say(stdout, "wrote "+out)

	return 0
}
