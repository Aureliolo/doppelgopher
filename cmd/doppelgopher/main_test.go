package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	cmdLang   = "lang"
	flagCases = "-cases"
)

func TestRunExitCodes(t *testing.T) {
	t.Parallel()

	const (
		cmdValidate = "validate"
		testdata    = "../../internal/report/testdata/"
	)

	tests := []struct {
		name string
		args []string
		want int
	}{
		{"no args", nil, 2},
		{"lang without a gno binary", []string{cmdLang}, 2},
		{"lang with a bad flag", []string{cmdLang, "-nope"}, 2},
		{"lang with a ref only", []string{cmdLang, "-gno-ref", "v1"}, 2},
		{"persist without cases", []string{cmdPersist, flagCases, "0"}, 2},
		{"persist unknown flag", []string{cmdPersist, "-nope"}, 2},
		{"validate -h", []string{cmdValidate, "-h"}, 0},
		{"validate -help", []string{cmdValidate, "-help"}, 0},
		{"validate --help", []string{cmdValidate, "--help"}, 0},
		{"validate good", []string{cmdValidate, testdata + "valid.json"}, 0},
		{"validate missing file", []string{cmdValidate, "nope.json"}, 1},
		{"validate bad report", []string{cmdValidate, testdata + "bad.json"}, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var out, errOut bytes.Buffer
			if got := run(tc.args, &out, &errOut); got != tc.want {
				t.Fatalf("exit %d, want %d (stderr %q)", got, tc.want, errOut.String())
			}
		})
	}
}

func TestLangWritesAReportThatValidates(t *testing.T) {
	t.Parallel()

	gno := os.Getenv("DOPPELGOPHER_GNO")
	if gno == "" {
		t.Skip("DOPPELGOPHER_GNO is not set, run: eval \"$(bash scripts/gno.sh)\"")
	}

	out := filepath.Join(t.TempDir(), "report.json")
	args := []string{
		cmdLang,
		"-gno",
		gno,
		"-gnoroot",
		os.Getenv("DOPPELGOPHER_GNOROOT"),
		"-gno-ref",
		os.Getenv("DOPPELGOPHER_GNO_REF"),
		flagCases,
		"3",
		"-seed",
		"5",
		"-workers",
		"2",
		"-out",
		out,
	}

	var stdout, stderr bytes.Buffer
	if got := run(args, &stdout, &stderr); got != 0 {
		t.Fatalf("lang exit %d: %s", got, stderr.String())
	}

	if got := run([]string{"validate", out}, &stdout, &stderr); got != 0 {
		t.Fatalf("validate exit %d: %s", got, stderr.String())
	}
}

const cmdPersist = "persist"

//nolint:paralleltest // boots keepers, so it runs alone to keep the load down
func TestPersistWritesReportThatValidates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.json")

	var out, errOut bytes.Buffer

	args := []string{cmdPersist, flagCases, "3", "-seed", "30290", "-workers", "1", "-out", path}

	got := run(args, &out, &errOut)
	if got != 0 {
		t.Fatalf("persist exit %d (stderr %q)", got, errOut.String())
	}

	out.Reset()
	errOut.Reset()

	if got := run([]string{"validate", path}, &out, &errOut); got != 0 {
		t.Fatalf("validate exit %d (stderr %q)", got, errOut.String())
	}

	if !strings.HasPrefix(out.String(), "ok") {
		t.Fatalf("validate said %q", out.String())
	}
}

func TestHelpListsEveryCommand(t *testing.T) {
	t.Parallel()

	for _, arg := range []string{"--help", "-h", "help"} {
		var out, errOut bytes.Buffer

		if got := run([]string{arg}, &out, &errOut); got != 0 {
			t.Fatalf("%s: exit %d", arg, got)
		}

		for name := range strings.FieldsSeq("lang persist shapes validate submit catalogue releases deploy") {
			if !strings.Contains(out.String(), "  "+name+" ") {
				t.Errorf("%s: help lacks %s:\n%s", arg, name, out.String())
			}
		}
	}

	var out, errOut bytes.Buffer
	if got := run([]string{"nope"}, &out, &errOut); got != 2 {
		t.Fatalf("bad command: exit %d", got)
	}

	if !strings.Contains(errOut.String(), "unknown command: nope\nusage: doppelgopher") {
		t.Fatalf("bad command said %q", errOut.String())
	}
}

func TestCommandHelpPrintsFlagsAndExitsZero(t *testing.T) {
	t.Parallel()

	for cmd := range strings.FieldsSeq("lang persist shapes validate submit catalogue releases deploy") {
		var out, errOut bytes.Buffer

		if got := run([]string{cmd, "-h"}, &out, &errOut); got != 0 {
			t.Errorf("%s -h: exit %d (stderr %q)", cmd, got, errOut.String())
		}

		if out.String()+errOut.String() == "" || strings.Contains(errOut.String(), "needs") {
			t.Errorf("%s -h: stdout %q, stderr %q", cmd, out.String(), errOut.String())
		}
	}
}
