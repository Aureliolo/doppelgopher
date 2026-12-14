package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestShapesExitCodes(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	realm := filepath.Join(dir, "realm")

	err := os.Mkdir(realm, 0o700)
	if err != nil {
		t.Fatal(err)
	}

	source := "package own\n\nvar n int\n\nfunc Bump(cur realm) { n++ }\n\nfunc Peek(cur realm) int { return n }\n\n" +
		"func Fail(cur realm) { n += 10; panic(\"boom\") }\n\n" +
		"func Render(path string) string { return string(rune('0' + n)) }\n"

	err = os.WriteFile(filepath.Join(realm, "realm.gno"), []byte(source), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name  string
		calls string
		want  int
		out   string
	}{
		{"agree", "Bump\nPeek\n", 0, "both shapes agree"},
		{"differ", "Bump\nFail\nBump\n", 1, "call 3 (Bump) diverged"},
		{"undeclared", "Bump\nNope\n", 2, "Nope is not declared"},
		{"bad line", "Bump\nPeek \"open\n", 2, "line 2"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			file := filepath.Join(t.TempDir(), "calls.txt")

			err := os.WriteFile(file, []byte(tc.calls), 0o600)
			if err != nil {
				t.Fatal(err)
			}

			var out, errOut bytes.Buffer

			got := run([]string{"shapes", flagPkg, realm, "-calls", file}, &out, &errOut)
			if got != tc.want || !strings.Contains(out.String()+errOut.String(), tc.out) {
				t.Fatalf(
					"exit %d, want %d (stdout %q, stderr %q)",
					got,
					tc.want,
					out.String(),
					errOut.String(),
				)
			}
		})
	}
}
