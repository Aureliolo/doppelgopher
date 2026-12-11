package persist

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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

func parse(t *testing.T, text string) []Call {
	t.Helper()

	calls, err := ParseCalls(strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}

	return calls
}

func TestShapesReportsTheDivergingCall(t *testing.T) {
	t.Parallel()

	diffs, err := CheckShapes(realmDir(t, abortRealm), parse(t, "Bump\nBumpThenFail\nBump\n"))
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

	diffs, err := CheckShapes(realmDir(t, source), parse(t, "Bump\nFail\n"))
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

	diffs, err := CheckShapes(realmDir(t, source), parse(t, "Bump\n"))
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

	diffs, err := CheckShapes(realmDir(t, gateRealm), parse(t, "GateA\nGateB\n"))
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
