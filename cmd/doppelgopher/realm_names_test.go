package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Aureliolo/doppelgopher/internal/chain"
)

// The CLI reads the realm's duplicate refusal by its text, so the realm must still say it.
func TestRealmPanicsWithTheDuplicateRunMessage(t *testing.T) {
	t.Parallel()

	src, err := os.ReadFile("../../realm/scoreboard.gno")
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(src), "panic(\""+chain.DuplicateRunMsg) {
		t.Errorf("realm/scoreboard.gno has no panic starting %q", chain.DuplicateRunMsg)
	}
}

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
