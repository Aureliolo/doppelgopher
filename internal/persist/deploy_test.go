package persist_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Aureliolo/doppelgopher/internal/persist"
	"github.com/Aureliolo/doppelgopher/internal/testrealm"
)

func realm(t *testing.T, source string) string {
	t.Helper()

	return testrealm.Write(t, map[string]string{"probe.gno": source})
}

func TestDeployPutsImportedExamplesFirst(t *testing.T) {
	t.Parallel()

	dir := realm(
		t,
		"package probe\n\nimport \"gno.land/p/nt/ufmt/v0\"\n\nfunc Label() string { return ufmt.Sprintf(\"%d\", 3) }\n",
	)

	err := persist.Deploy(dir)
	if err != nil {
		t.Fatal(err)
	}
}

func TestDeployRefusesAMissingImport(t *testing.T) {
	t.Parallel()

	dir := realm(t, "package probe\n\nimport \"gno.land/p/nobody/missing\"\n\nvar _ = missing.X\n")

	err := persist.Deploy(dir)
	if !errors.Is(err, persist.ErrRefused) {
		t.Fatalf("error %v, want a refusal", err)
	}
}

func TestDeployPutsADepFirstAndNamesItOnRefusal(t *testing.T) {
	t.Parallel()

	dir := realm(
		t,
		"package probe\n\nimport \"gno.land/p/demo/depp\"\n\nfunc Total() int { return depp.One() }\n",
	)
	dep := testrealm.Write(
		t,
		map[string]string{"depp.gno": "package depp\n\nfunc One() int { return 1 }\n"},
	)

	err := os.WriteFile(
		filepath.Join(dep, "gnomod.toml"),
		[]byte("module = \"gno.land/p/demo/depp\"\ngno = \"0.9\"\n"),
		0o600,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !errors.Is(persist.Deploy(dir), persist.ErrRefused) {
		t.Fatal("deployed without its dep")
	}

	err = persist.Deploy(dir, dep)
	if err != nil {
		t.Fatal(err)
	}

	bad := testrealm.Write(t, map[string]string{"bad.gno": "package bad\n\nvar _ = missing\n"})

	err = persist.Deploy(dir, bad)
	if !errors.Is(err, persist.ErrRefused) || !strings.Contains(err.Error(), bad) {
		t.Fatalf("error %v, want a refusal naming %s", err, bad)
	}
}
