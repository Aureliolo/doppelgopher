// Command doppelgopher is a differential tester for the GnoVM.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/Aureliolo/doppelgopher/internal/report"
)

const help = `usage: doppelgopher COMMAND [flags]

  lang       run random Go programs under Go and Gno and report the differences
  persist    run random realms in three transaction shapes and report the differences
  shapes     run your calls on your realm as separate and as one transaction
  validate   check a run report file
  submit     send a run report to the scoreboard realm
  catalogue  set the scoreboard's bucket catalogue
  releases   deploy and test your package at each Gno release
  forecast   check every realm on mainnet against the next Gno releases
  deploy     put one package on the linked Gno release's keeper
`

const (
	usage     = "usage: doppelgopher lang|persist|shapes|validate <report.json>|submit|catalogue|releases|forecast|deploy"
	exitFound = 1
	exitUsage = 2
	// exitPoor is a balance below -min-balance: nothing was sent.
	exitPoor = 3
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// say writes one line. A failed write to stdout or stderr has nowhere to be reported.
func say(w io.Writer, s string) {
	_, _ = fmt.Fprintln(w, s)
}

func run(args []string, stdout, stderr io.Writer) int {
	commands := map[string]func([]string, io.Writer, io.Writer) int{
		"lang":      langCmd,
		"persist":   runPersist,
		"shapes":    shapesCmd,
		"validate":  validate,
		"submit":    submitCmd,
		"catalogue": catalogueCmd,
		"releases":  releasesCmd,
		"forecast":  forecastCmd,
		"deploy":    deployCmd,
	}

	if len(args) > 0 {
		switch args[0] {
		case "-h", "--help", "help":
			_, _ = io.WriteString(stdout, help)

			return 0
		}

		if cmd, ok := commands[args[0]]; ok {
			return cmd(args[1:], stdout, stderr)
		}
	}

	if len(args) > 0 {
		say(stderr, "unknown command: "+args[0])
	}

	say(stderr, usage)

	return exitUsage
}

// parseFlags parses args. When done is true the command returns code now: 0 after -h, 2 on a bad flag.
func parseFlags(fs *flag.FlagSet, args []string) (int, bool) {
	err := fs.Parse(args)

	switch {
	case err == nil:
		return 0, false
	case errors.Is(err, flag.ErrHelp):
		return 0, true
	default:
		return exitUsage, true
	}
}

func validate(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "-help" || args[0] == "--help") {
		say(stdout, "usage: doppelgopher validate <report.json>")

		return 0
	}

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
