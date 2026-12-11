package persist_test

import (
	"errors"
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
