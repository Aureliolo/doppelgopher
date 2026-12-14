package persist

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gnolang/gno/tm2/pkg/std"
)

const (
	abortRealm = `package own

import "strconv"

var n int

func Bump(cur realm) int { n++; return n }

func BumpThenFail(cur realm) {
	n += 10
	panic("boom")
}

func Render(path string) string { return strconv.Itoa(n) }
`
	gateRealm = `package own

import "strconv"

var n int

func GateA(cur realm) int { return gate(cur) }

func GateB(cur realm) int { return gate(cur) }

func gate(cur realm) int {
	if !cur.Previous().IsUserCall() {
		panic("not a user")
	}

	n++

	return n
}

func Render(path string) string { return strconv.Itoa(n) }
`
)

func realmDir(t *testing.T, source string) string {
	t.Helper()

	dir := t.TempDir()

	err := os.WriteFile(filepath.Join(dir, "realm.gno"), []byte(source), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	return dir
}

func depDir(t *testing.T, files map[string]string) string {
	t.Helper()

	dir := t.TempDir()

	for name, body := range files {
		err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}

	return dir
}

func parse(t *testing.T, text string) []Call {
	t.Helper()

	calls, err := ParseCalls(strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}

	return calls
}

func TestShapesDeploysADepBeforeTheRealm(t *testing.T) {
	t.Parallel()

	const source = "package own\n\nimport \"gno.land/p/demo/depp\"\n\nfunc One(cur realm) int { return depp.One() }\n"

	dep := depDir(t, map[string]string{
		"gnomod.toml": "module = \"gno.land/p/demo/depp\"\ngno = \"0.9\"\n",
		"depp.gno":    "package depp\n\nfunc One() int { return 1 }\n",
	})

	calls := parse(t, "One\n")

	_, _, err := CheckShapes(realmDir(t, source), calls)
	if err == nil {
		t.Fatal("deployed without its dep")
	}

	diffs, agreed, err := CheckShapes(realmDir(t, source), calls, dep)
	if err != nil || len(diffs) != 0 || len(agreed) == 0 {
		t.Fatalf("with dep: diffs %v, agreed %v, error %v", diffs, agreed, err)
	}
}

func TestShapesReportsTheDivergingCall(t *testing.T) {
	t.Parallel()

	diffs, _, err := CheckShapes(realmDir(t, abortRealm), parse(t, "Bump\nBumpThenFail\nBump\n"))
	if err != nil {
		t.Fatal(err)
	}

	text := strings.Join(diffs, "\n")
	if !strings.Contains(text, "call 3 (Bump) diverged") ||
		strings.Contains(text, "call 2 (BumpThenFail) diverged") {
		t.Fatalf("wrong differences:\n%s", text)
	}

	want := "Render after the last call diverged\n  one transaction each: 2\n  one transaction:      0"
	if !strings.Contains(text, want) {
		t.Fatalf("wrong Render difference:\n%s", text)
	}

	if !strings.Contains(text, "call 2 (BumpThenFail) aborted the one transaction") {
		t.Fatalf("no rollback line:\n%s", text)
	}
}

func TestShapesReportsARollbackThatRenderHides(t *testing.T) {
	t.Parallel()

	source := "package own\n\nvar n int\n\nfunc Bump(cur realm) int { n++; return n }\n\n" +
		"func Fail(cur realm) { panic(\"boom\") }\n"

	diffs, _, err := CheckShapes(realmDir(t, source), parse(t, "Bump\nFail\n"))
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(strings.Join(diffs, "\n"), "call 2 (Fail) aborted the one transaction") {
		t.Fatalf("rollback not reported: %v", diffs)
	}
}

func TestShapesDeploysUnderThePackageName(t *testing.T) {
	t.Parallel()

	source := "package counter\n\nvar n int\n\nfunc Bump(cur realm) int { n++; return n }\n"

	diffs, _, err := CheckShapes(realmDir(t, source), parse(t, "Bump\n"))
	if err != nil || len(diffs) > 0 {
		t.Fatalf("err %v, diffs %v", err, diffs)
	}
}

func TestRunOneSurvivesOutOfGasOnTheFirstCall(t *testing.T) {
	t.Parallel()

	tc, err := loadToolchain()
	if err != nil {
		t.Fatal(err)
	}

	spin := "package own\n\nvar n int\n\nfunc Spin(cur realm) { for { n++ } }\n"

	realm, err := readRealm(realmDir(t, spin))
	if err != nil {
		t.Fatal(err)
	}

	c, err := newChain(tc)
	if err != nil {
		t.Fatal(err)
	}

	err = c.deploy(realm.path, realm.files)
	if err != nil {
		t.Fatal(err)
	}

	c.gasLimit = 10_000_000

	out := runOne(c, realm.path, parse(t, "Spin\n"))
	if out.abortedAt != 1 || len(out.calls) != 1 || out.calls[0].err == "" {
		t.Fatalf("outcome %+v", out)
	}
}

func TestShapesAgreeOnAnIsUserGate(t *testing.T) {
	t.Parallel()

	diffs, _, err := CheckShapes(realmDir(t, gateRealm), parse(t, "GateA\nGateB\n"))
	if err != nil {
		t.Fatal(err)
	}

	if len(diffs) > 0 {
		t.Fatalf("unexpected differences: %v", diffs)
	}
}

func TestParseCalls(t *testing.T) {
	t.Parallel()

	calls := parse(t, "# comment\n\nSet \"two words\" 7 # trailing\nGet\n")
	if len(calls) != 2 || calls[0].Fn != "Set" ||
		strings.Join(calls[0].Args, "|") != "two words|7" {
		t.Fatalf("wrong calls: %v", calls)
	}

	for text, line := range map[string]string{
		"Get\n1bad\n":        "line 2",
		"Get\nSet \"open\n":  "line 2",
		"# only a comment\n": "no calls",
	} {
		_, err := ParseCalls(strings.NewReader(text))
		if err == nil || !strings.Contains(err.Error(), line) {
			t.Errorf("%q: error %v, want %q", text, err, line)
		}
	}
}

func TestShapesDeploysTheRealmsExampleImports(t *testing.T) {
	t.Parallel()

	source := "package own\n\nimport \"gno.land/p/nt/ufmt/v0\"\n\n" +
		"func Label(cur realm) string { return ufmt.Sprintf(\"%d\", 3) }\n"

	diffs, agreed, err := CheckShapes(realmDir(t, source), parse(t, "Label\n"))
	if err != nil || len(diffs) > 0 {
		t.Fatalf("err %v, diffs %v", err, diffs)
	}

	if !strings.Contains(strings.Join(agreed, "\n"), "call 1 (Label): ok: 3") {
		t.Fatalf("agreed %v", agreed)
	}
}

func TestShapesNamesAMissingImport(t *testing.T) {
	t.Parallel()

	source := "package own\n\nimport \"gno.land/p/nobody/missing\"\n\nvar _ = missing.X\n\nfunc Bump(cur realm) {}\n"

	_, _, err := CheckShapes(realmDir(t, source), parse(t, "Bump\n"))
	if err == nil || !strings.Contains(err.Error(), "gno.land/p/nobody/missing") {
		t.Fatalf("error %v does not name the import", err)
	}
}

func TestShapesShowsThePanicTextAndNoEmptyOk(t *testing.T) {
	t.Parallel()

	diffs, _, err := CheckShapes(realmDir(t, abortRealm), parse(t, "Bump\nBumpThenFail\n"))
	if err != nil {
		t.Fatal(err)
	}

	text := strings.Join(diffs, "\n")
	if !strings.Contains(text, "panic: boom") {
		t.Fatalf("wrong text:\n%s", text)
	}

	source := "package own\n\nfunc Nop(cur realm) {}\n"

	_, agreed, err := CheckShapes(realmDir(t, source), parse(t, "Nop\n"))
	if err != nil || len(agreed) != 1 || agreed[0] != "call 1 (Nop): ok" {
		t.Fatalf("err %v, agreed %q", err, agreed)
	}
}

func TestShapesDepIsNotBlamedOnTheExamples(t *testing.T) {
	t.Parallel()

	const source = "package own\n\nimport \"gno.land/p/demo/depp\"\n\nvar _ int = depp.Name\n\nfunc One(cur realm) {}\n"

	dep := depDir(t, map[string]string{
		"gnomod.toml": "module = \"gno.land/p/demo/depp\"\ngno = \"0.9\"\n",
		"depp.gno":    "package depp\n\nconst Name = \"x\"\n",
	})

	_, _, err := CheckShapes(realmDir(t, source), parse(t, "One\n"), dep)
	if err == nil ||
		!strings.HasPrefix(err.Error(), "deploy realm: ") ||
		strings.Contains(err.Error(), "examples lack") {
		t.Fatalf("error %v, want a realm deploy failure that does not blame the examples", err)
	}
}

func TestCheckDeclaredRefusesAFileThatDoesNotParse(t *testing.T) {
	t.Parallel()

	files := []*std.MemFile{{Name: "realm.gno", Body: "package own\n\nfunc ("}}

	err := checkDeclared(files, parse(t, "One\n"))
	if err == nil || errors.Is(err, errCalls) {
		t.Fatalf("error %v, want a parse error", err)
	}
}
