// Command doppelgopher is a differential tester for the GnoVM.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/Aureliolo/doppelgopher/internal/report"
)

const (
	usage     = "usage: doppelgopher lang|persist|validate <report.json>|submit|catalogue|releases|deploy"
	exitFound = 1
	exitUsage = 2
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// say writes one line. A failed write to stdout or stderr has nowhere to be reported.
func say(w io.Writer, s string) {
	_, _ = fmt.Fprintln(w, s)
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		say(stderr, usage)

		return exitUsage
	}

	switch args[0] {
	case "lang":
		return langCmd(args[1:], stdout, stderr)
	case "persist":
		return runPersist(args[1:], stdout, stderr)
	case "validate":
		return validate(args[1:], stdout, stderr)
	case "submit":
		return submitCmd(args[1:], stdout, stderr)
	case "catalogue":
		return catalogueCmd(args[1:], stdout, stderr)
	case "releases":
		return releasesCmd(args[1:], stdout, stderr)
	case "deploy":
		return deployCmd(args[1:], stdout, stderr)
	default:
		say(stderr, usage)

		return exitUsage
	}
}

func validate(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		say(stderr, usage)

		return exitUsage
	}

	r, err := report.ReadFile(args[0])
	if err != nil {
		say(stderr, err.Error())

		return exitFound
	}

	problems := r.Validate()
	for _, p := range problems {
		say(stderr, p)
	}

	if len(problems) > 0 {
		return exitFound
	}

	say(stdout, "ok")

	return 0
}
