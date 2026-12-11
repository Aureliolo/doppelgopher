package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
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
		{"lang not built", []string{"lang"}, 2},
		{"persist without cases", []string{cmdPersist, "-cases", "0"}, 2},
		{"persist unknown flag", []string{cmdPersist, "-nope"}, 2},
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

const cmdPersist = "persist"

//nolint:paralleltest // boots keepers, so it runs alone to keep the load down
func TestPersistWritesReportThatValidates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.json")

	var out, errOut bytes.Buffer

	args := []string{cmdPersist, "-cases", "3", "-seed", "30290", "-workers", "1", "-out", path}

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
