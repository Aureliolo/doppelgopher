package persist_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

const ownerRealm = `package home

import "chain/runtime/unsafe"

var owner = address("g176nfw8ucuyrv7kpdzjqugx4zvuj8g2f8dwud5d")

func init() {
	if unsafe.OriginCaller() != owner {
		panic("deployed by its owner only")
	}
}
`

func writeMod(t *testing.T, dir, body string) {
	t.Helper()

	err := os.WriteFile(filepath.Join(dir, "gnomod.toml"), []byte(body), 0o600)
	if err != nil {
		t.Fatal(err)
	}
}

func TestDeployRunsAsTheCreatorTheModuleFileNames(t *testing.T) {
	t.Parallel()

	dir := realm(t, ownerRealm)

	writeMod(t, dir, "module = \"gno.land/r/probe/home\"\ngno = \"0.9\"\n")

	if !errors.Is(persist.Deploy(dir), persist.ErrRefused) {
		t.Fatal("an owner-only realm deployed by a stranger")
	}

	writeMod(
		t,
		dir,
		"module = \"gno.land/r/probe/home\"\ngno = \"0.9\"\n\n[addpkg]\n"+
			"  creator = \"g176nfw8ucuyrv7kpdzjqugx4zvuj8g2f8dwud5d\"\n",
	)

	err := persist.Deploy(dir)
	if err != nil {
		t.Fatal(err)
	}
}

func TestDeployRunsAsTheAddressInTheRealmPath(t *testing.T) {
	t.Parallel()

	dir := realm(t, ownerRealm)

	writeMod(
		t,
		dir,
		"module = \"gno.land/r/g176nfw8ucuyrv7kpdzjqugx4zvuj8g2f8dwud5d/home\"\ngno = \"0.9\"\n",
	)

	err := persist.Deploy(dir)
	if err != nil {
		t.Fatal(err)
	}
}

func TestDeployWithAnUnusableCreatorIsAnErrorNotARefusal(t *testing.T) {
	t.Parallel()

	dir := realm(t, ownerRealm)

	writeMod(
		t,
		dir,
		"module = \"gno.land/r/probe/home\"\ngno = \"0.9\"\n\n[addpkg]\n  creator = \"not-an-address\"\n",
	)

	err := persist.Deploy(dir)
	if err == nil || errors.Is(err, persist.ErrRefused) ||
		!strings.Contains(err.Error(), "creator") {
		t.Fatalf("error %v, want a plain error naming the creator", err)
	}
}

const oldClockRealm = "package probe\n\nimport \"time\"\n\n" +
	"func init() {\n\tif time.Now().Year() < 2020 {\n\t\tpanic(\"clock is in the past\")\n\t}\n}\n"

func TestDeployAtGivesTheRealmTheBlockTime(t *testing.T) {
	t.Parallel()

	block := persist.Block{Height: 123, Time: time.Date(2026, time.March, 5, 10, 0, 0, 0, time.UTC)}

	err := persist.DeployAt(block, realm(t, oldClockRealm), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
}

func TestDeployWithoutABlockStillHasARealTime(t *testing.T) {
	t.Parallel()

	err := persist.Deploy(realm(t, oldClockRealm))
	if err != nil {
		t.Fatal(err)
	}
}
