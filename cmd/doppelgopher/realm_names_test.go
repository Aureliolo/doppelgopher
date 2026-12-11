package main

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// Gno master reserves `cur` for the crossing parameter, so the realm must not declare it as a local.
func TestRealmDeclaresNoLocalCur(t *testing.T) {
	t.Parallel()

	files, err := filepath.Glob("../../realm/*.gno")
	if err != nil || len(files) == 0 {
		t.Fatalf("realm files: %v, %d found", err, len(files))
	}

	local := regexp.MustCompile(`(\bcur\b\s*(,\s*\w+\s*)*:=)|(,\s*cur\s*:=)|(\bvar\s+cur\b)`)

	for _, f := range files {
		src, err := os.ReadFile(f) //nolint:gosec // paths come from a fixed glob
		if err != nil {
			t.Fatal(err)
		}

		if loc := local.FindIndex(src); loc != nil {
			t.Errorf("%s declares a local named cur at byte %d", f, loc[0])
		}
	}
}
