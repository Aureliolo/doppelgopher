package main

import (
	"flag"
	"io"
	"os"

	"github.com/Aureliolo/doppelgopher/internal/persist"
)

const (
	defaultCases   = 100
	defaultWorkers = 4
	reportMode     = 0o600
)

// runPersist runs the persist check and writes its report to -out, or to stdout when -out is empty.
func runPersist(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("persist", flag.ContinueOnError)
	fs.SetOutput(stderr)

	opts := persist.Options{CaseTimeout: persist.DefaultCaseTimeout}
	out := fs.String("out", "", "report file, stdout when empty")
	fs.IntVar(&opts.Cases, "cases", defaultCases, "number of cases")
	fs.Int64Var(&opts.Seed, "seed", 1, "seed of the first case")
	fs.IntVar(&opts.Workers, "workers", defaultWorkers, "cases run in parallel")

	err := fs.Parse(args)
	if err != nil {
		return exitUsage
	}

	r, err := persist.Run(opts)
	if err != nil {
		say(stderr, err.Error())

		return exitUsage
	}

	data, err := r.Marshal()
	if err != nil {
		say(stderr, err.Error())

		return exitUsage
	}

	if *out == "" {
		_, _ = stdout.Write(data)

		return 0
	}

	err = os.WriteFile(*out, data, reportMode)
	if err != nil {
		say(stderr, err.Error())

		return exitUsage
	}

	return 0
}
