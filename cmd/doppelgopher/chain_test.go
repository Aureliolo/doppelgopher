package main

import (
	"bytes"
	"strings"
	"testing"
)

const (
	validReport   = "../../internal/report/testdata/valid.json"
	badReport     = "../../internal/report/testdata/bad.json"
	missingFile   = "missing.json"
	cmdSubmit     = "submit"
	cmdCatalogue  = "catalogue"
	flagDry       = "-dry"
	flagReport    = "-report"
	flagChainID   = "-chainid"
	listIntended  = "testdata/intended.json"
	listKnown     = "testdata/known.json"
	setBucketFunc = "'-func' 'SetBucket'"
)

func realmFlags(realm, remote, key string) []string {
	return []string{"-realm", realm, "-remote", remote, flagChainID, "dev", "-key", key}
}

func dryFlags() []string {
	return realmFlags("gno.land/r/x/doppelgopher", "rpc:1", "k")
}

func listFlags() []string {
	return []string{"-intended", listIntended, "-known", listKnown}
}

func TestSubmitDry(t *testing.T) {
	t.Parallel()

	var out, errOut bytes.Buffer

	args := append([]string{cmdSubmit, flagDry, flagReport, validReport}, dryFlags()...)
	if got := run(args, &out, &errOut); got != 0 {
		t.Fatalf("exit %d, stderr %q", got, errOut.String())
	}

	want := "'-func' 'Submit' '-args' 'lang' '-args' 'master' '-args' '0123456789abcdef0123456789abcdef01234567' " +
		"'-args' 'go1.27.4' '-args' '42' '-args' '100' '-args' 'map-iteration-order:7;timeout:2' "
	if !strings.Contains(out.String(), want) || strings.Count(out.String(), "\n") != 1 {
		t.Fatalf("got %q", out.String())
	}
}

// wantExit runs the command and requires the exit code and an empty stdout.
func wantExit(t *testing.T, args []string, want int) {
	t.Helper()

	var out, errOut bytes.Buffer
	if got := run(args, &out, &errOut); got != want || out.Len() != 0 {
		t.Errorf(
			"%v: exit %d, want %d (stdout %q, stderr %q)",
			args,
			got,
			want,
			out.String(),
			errOut.String(),
		)
	}
}

func TestSubmitRefusals(t *testing.T) {
	t.Parallel()

	dry := append([]string{cmdSubmit, flagDry}, dryFlags()...)
	noKey := []string{
		cmdSubmit,
		flagReport,
		validReport,
		"-realm",
		"r",
		"-remote",
		"x",
		flagChainID,
		"dev",
	}

	wantExit(t, append([]string{cmdSubmit}, dryFlags()...), exitUsage)
	wantExit(t, noKey, exitUsage)
	wantExit(t, append(dry, flagReport, badReport), exitFound)
	wantExit(t, append(dry, flagReport, missingFile), exitFound)
}

func TestCatalogueDry(t *testing.T) {
	t.Parallel()

	var out, errOut bytes.Buffer

	args := append([]string{cmdCatalogue, flagDry, flagReport, validReport}, listFlags()...)
	if got := run(append(args, dryFlags()...), &out, &errOut); got != 0 {
		t.Fatalf("exit %d, stderr %q", got, errOut.String())
	}

	if n := strings.Count(out.String(), setBucketFunc); n != 4 {
		t.Fatalf("want one SetBucket command per bucket, got %d in %q", n, out.String())
	}

	for _, id := range []string{"map-iteration-order", "panic-message-text", "rune-slice-capacity", "timeout"} {
		if !strings.Contains(out.String(), setBucketFunc+" '-args' '"+id+"'") {
			t.Errorf("no SetBucket for %s in %q", id, out.String())
		}
	}
}

func TestCatalogueMissingList(t *testing.T) {
	t.Parallel()

	var out, errOut bytes.Buffer

	args := append([]string{cmdCatalogue, flagDry, "-intended", missingFile}, dryFlags()...)
	if got := run(args, &out, &errOut); got != exitFound {
		t.Fatalf("exit %d, want %d", got, exitFound)
	}
}
