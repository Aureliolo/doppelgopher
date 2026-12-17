package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Aureliolo/doppelgopher/internal/releases"
)

const (
	cmdReleases = "releases"
	flagPkg     = "-pkg"
	flagRefs    = "-refs"
	flagSrc     = "-src"
	refV181     = "v1.8.1"
)

const curRealm = "package probe\n\nfunc Total() int {\n\tcur := 0\n\tcur++\n\n\treturn cur\n}\n"

func TestMasterIsCheckedLast(t *testing.T) {
	t.Parallel()

	got := masterLast([]releases.Ref{{Name: refMaster}, {Name: "v1.7.0"}, {Name: refV181}})

	if got[0].Name != "v1.7.0" || got[1].Name != "v1.8.1" || got[2].Name != refMaster {
		t.Fatalf("order %+v", got)
	}
}

func TestReleasesOutsideTheCloneSaysToPassSrc(t *testing.T) {
	t.Parallel()

	pkg := t.TempDir()
	writePkg(t, pkg, "gno.land/r/demo/probe", "probe", curRealm)

	wantSrcHint(t, []string{cmdReleases, flagPkg, pkg, flagRefs, refV181, flagSrc, t.TempDir()})
}

// wantSrcHint runs the command and wants exit 2 with the hint to pass -src.
func wantSrcHint(t *testing.T, args []string) {
	t.Helper()

	var out, errOut bytes.Buffer
	if got := run(args, &out, &errOut); got != 2 || !strings.Contains(errOut.String(), "-src DIR") {
		t.Fatalf("exit %d, stderr %q", got, errOut.String())
	}
}

func TestNoCacheTurnsTheCacheDirOff(t *testing.T) {
	t.Parallel()

	off, err := cacheDir(true)
	if err != nil || off != "" {
		t.Fatalf("-no-cache gave %q, %v", off, err)
	}

	on, err := cacheDir(false)
	if err != nil || filepath.Base(on) != "doppelgopher" {
		t.Fatalf("default gave %q, %v", on, err)
	}
}

func TestReleasesNeedsAPackage(t *testing.T) {
	t.Parallel()

	var out, errOut bytes.Buffer
	if got := run([]string{cmdReleases}, &out, &errOut); got != 2 {
		t.Fatalf("exit %d, want 2", got)
	}
}

const depPkg = "package depp\n\nfunc One() int { return 1 }\n"

const depRealm = "package probe\n\nimport \"gno.land/p/demo/depp\"\n\nfunc Total() int { return depp.One() }\n"

const depRealmTest = "package probe\n\nimport (\n\t\"testing\"\n\n\t\"gno.land/p/demo/depp\"\n)\n\n" +
	"func TestTotal(t *testing.T) {\n\tif Total() != depp.One() {\n\t\tt.Fatal(\"total differs\")\n\t}\n}\n"

func writePkg(t *testing.T, dir, module, name, body string, extra ...string) {
	t.Helper()

	files := map[string]string{
		"gnomod.toml": "module = \"" + module + "\"\ngno = \"0.9\"\n",
		name + ".gno": body,
	}

	for _, test := range extra {
		files[name+"_test.gno"] = test
	}

	for file, text := range files {
		err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}
}

// TestReleasesDepDeploysFirst checks that a realm importing a p/ package of its own deploys with -dep.
// Without the dep the deploy is refused, which TestDeployPutsADepFirstAndNamesItOnRefusal covers.
func TestReleasesDepDeploysFirst(t *testing.T) {
	t.Parallel()

	if os.Getenv("DOPPELGOPHER_GNO") == "" {
		t.Skip("DOPPELGOPHER_GNO is not set, run: eval \"$(bash scripts/gno.sh)\"")
	}

	realm, dep := t.TempDir(), t.TempDir()
	writePkg(t, realm, "gno.land/r/demo/probe", "probe", depRealm, depRealmTest)
	writePkg(t, dep, "gno.land/p/demo/depp", "depp", depPkg)

	args := []string{
		cmdReleases, flagPkg, realm, "-dep", dep, flagRefs, refV181, flagSrc, "../..", "-no-cache",
	}

	var out, errOut bytes.Buffer

	got := run(args, &out, &errOut)
	if got != 0 || !strings.Contains(out.String(), "v1.8.1  ok      pass") {
		t.Fatalf("with -dep: exit %d\nstdout %s\nstderr %s", got, out.String(), errOut.String())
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
		cmdReleases,
		flagPkg,
		dir,
		"-refs",
		"v1.8.1,master",
		flagSrc,
		"../..",
		"-no-cache",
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
