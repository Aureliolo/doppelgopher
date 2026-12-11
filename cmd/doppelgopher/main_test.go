package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

const cmdLang = "lang"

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
		{"persist not built", []string{"persist"}, 2},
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
		"-cases",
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
