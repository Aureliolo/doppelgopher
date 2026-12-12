package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Aureliolo/doppelgopher/internal/releases"
)

const curRealm = "package probe\n\nfunc Total() int {\n\tcur := 0\n\tcur++\n\n\treturn cur\n}\n"

func TestMasterIsCheckedLast(t *testing.T) {
	t.Parallel()

	got := masterLast([]releases.Ref{{Name: refMaster}, {Name: "v1.7.0"}, {Name: "v1.8.1"}})

	if got[0].Name != "v1.7.0" || got[1].Name != "v1.8.1" || got[2].Name != refMaster {
		t.Fatalf("order %+v", got)
	}
}

func TestReleasesNeedsAPackage(t *testing.T) {
	t.Parallel()

	var out, errOut bytes.Buffer
	if got := run([]string{"releases"}, &out, &errOut); got != 2 {
		t.Fatalf("exit %d, want 2", got)
	}
}

func assertProgressOnStderr(t *testing.T, stdout, stderr string) {
	t.Helper()

	for _, want := range []string{"v1.8.1: building", "master: deploy refused"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr lacks %q:\n%s", want, stderr)
		}
	}

	if strings.Contains(stdout, "building") {
		t.Errorf("progress leaked into stdout:\n%s", stdout)
	}
}

// TestReleasesLocalNamedCur builds Gno v1.8.1 and master, which takes a few minutes.
// Gno PR 6208 makes master refuse a local variable named cur.
func TestReleasesLocalNamedCur(t *testing.T) {
	t.Parallel()

	if os.Getenv("DOPPELGOPHER_GNO") == "" {
		t.Skip("DOPPELGOPHER_GNO is not set, run: eval \"$(bash scripts/gno.sh)\"")
	}

	dir := t.TempDir()
	files := map[string]string{
		"gnomod.toml": "module = \"gno.land/r/demo/probe\"\ngno = \"0.9\"\n",
		"probe.gno":   curRealm,
	}

	for name, body := range files {
		err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}

	summary := filepath.Join(t.TempDir(), "summary.md")

	var out, errOut bytes.Buffer

	args := []string{
		"releases",
		"-pkg",
		dir,
		"-refs",
		"v1.8.1,master",
		"-src",
		"../..",
		"-summary",
		summary,
	}
	if got := run(args, &out, &errOut); got != 1 {
		t.Fatalf("exit %d, want 1\nstdout %s\nstderr %s", got, out.String(), errOut.String())
	}

	table := out.String()
	for _, want := range []string{"gnomod.toml gno: 0.9", "v1.8.1  ok", "master  refused: ", "First break: master"} {
		if !strings.Contains(table, want) {
			t.Errorf("table lacks %q:\n%s", want, table)
		}
	}

	assertProgressOnStderr(t, table, errOut.String())

	md, err := os.ReadFile(summary) //nolint:gosec // a temp file of this test
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(md), "| master | refused: ") {
		t.Errorf("summary:\n%s", md)
	}
}
