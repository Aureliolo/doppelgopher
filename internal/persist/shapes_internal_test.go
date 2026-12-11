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
	if !strings.Contains(text, "call 3 (Bump) diverged") || strings.Contains(text, "call 2") {
		t.Fatalf("wrong differences:\n%s", text)
	}

	if !strings.Contains(text, "Render after the last call diverged") {
		t.Fatalf("no Render difference:\n%s", text)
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
