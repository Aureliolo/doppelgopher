package main

import (
	"bytes"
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
