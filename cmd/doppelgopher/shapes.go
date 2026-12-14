package main

import (
	"flag"
	"io"
	"os"

	"github.com/Aureliolo/doppelgopher/internal/persist"
)

// shapesCmd runs the calls on the realm in -pkg in the two transaction shapes and prints any difference.
func shapesCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("shapes", flag.ContinueOnError)
	fs.SetOutput(stderr)

	pkg := fs.String("pkg", "", "directory of the realm")
	callsFile := fs.String("calls", "", "file with one call per line")
	deps := depFlag(fs)

	if code, done := parseFlags(fs, args); done {
		return code
	}

	if *pkg == "" || *callsFile == "" {
		say(stderr, "usage: doppelgopher shapes -pkg DIR -calls FILE [-dep DIR]")

		return exitUsage
	}

	f, err := os.Open(*callsFile)
	if err != nil {
		say(stderr, err.Error())

		return exitUsage
	}

	defer func() { _ = f.Close() }()

	calls, err := persist.ParseCalls(f)
	if err != nil {
		say(stderr, *callsFile+": "+err.Error())

		return exitUsage
	}

	diffs, agreed, err := persist.CheckShapes(*pkg, calls, *deps...)
	if err != nil {
		say(stderr, err.Error())

		return exitUsage
	}

	for _, d := range diffs {
		say(stdout, d)
	}

	if len(diffs) > 0 {
		return exitFound
	}

	for _, line := range agreed {
		say(stdout, line)
	}

	say(stdout, "both shapes agree")

	return 0
}
