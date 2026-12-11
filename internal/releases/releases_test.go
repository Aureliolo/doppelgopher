package releases_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Aureliolo/doppelgopher/internal/releases"
	"github.com/Aureliolo/doppelgopher/internal/testrealm"
)

type fake map[string]releases.Result

var errBuild = errors.New("does not build")

func (f fake) Check(_ string, ref releases.Ref) (releases.Result, error) {
	r, ok := f[ref.Name]
	if !ok {
		return releases.Result{}, errBuild
	}

	r.Ref = ref.Name

	return r, nil
}

func TestATestFailureAtOneRefIsNotADeployFailure(t *testing.T) {
	t.Parallel()

	refs := []releases.Ref{{Name: refOld}, {Name: refMaster}}
	checker := fake{
		refOld:    {Tests: releases.TestsPass},
		refMaster: {Tests: releases.TestsFail, FirstFailure: "TestTotal"},
	}

	got, err := releases.CheckAll(checker, "pkg", refs)
	if err != nil {
		t.Fatal(err)
	}

	if got[1].Refused != "" || !got[1].Broken() || releases.FirstBreak(got) != refMaster {
		t.Fatalf("results %+v", got)
	}

	table := releases.Table("0.9", got)
	wants := []string{
		"gnomod.toml gno: 0.9",
		"v1.8.1  ok      pass",
		"master  ok      fail: TestTotal",
		"First break: master",
	}

	for _, want := range wants {
		if !strings.Contains(table, want) {
			t.Errorf("table lacks %q:\n%s", want, table)
		}
	}
}

func TestMarkdownEscapesPipes(t *testing.T) {
	t.Parallel()

	results := []releases.Result{{Ref: refMaster, Refused: "a | b", Tests: releases.TestsNone}}
	md := releases.Markdown("0.9", results)

	wants := []string{
		"| ref | deploy | tests |",
		"| master | refused: a \\| b | none |",
		"First break: master",
	}
	for _, want := range wants {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q:\n%s", want, md)
		}
	}
}

func TestCheckAllStopsOnAToolError(t *testing.T) {
	t.Parallel()

	_, err := releases.CheckAll(fake{}, "pkg", []releases.Ref{{Name: "v9"}})
	if !errors.Is(err, errBuild) || !strings.Contains(err.Error(), "v9") {
		t.Fatalf("error %v", err)
	}
}

const (
	refOld    = "v1.8.1"
	refMaster = "master"
)

// TestRealRefs builds Gno v1.8.1 and master, which takes a few minutes.
func TestRealRefs(t *testing.T) {
	t.Parallel()

	if os.Getenv("DOPPELGOPHER_GNO") == "" {
		t.Skip("DOPPELGOPHER_GNO is not set, run: eval \"$(bash scripts/gno.sh)\"")
	}

	src, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}

	b := &releases.Builder{Src: src, Work: t.TempDir()}
	refs := []releases.Ref{{Name: refOld, Version: refOld}, {Name: refMaster, Version: refMaster}}
	source := "package probe\n\nfunc Total() int { return 3 }\n"

	t.Run("clean realm works everywhere", func(t *testing.T) {
		t.Parallel()

		dir := testrealm.Write(t, map[string]string{
			"probe.gno":      source,
			"probe_test.gno": testFile("if Total() != 3 {\n\t\tt.Fatal(\"bad\")\n\t}"),
		})

		got, err := releases.CheckAll(b, dir, refs)
		if err != nil {
			t.Fatal(err)
		}

		if brk := releases.FirstBreak(got); brk != "" || got[0].Tests != releases.TestsPass {
			t.Fatalf("breaks at %q: %+v", brk, got)
		}
	})

	t.Run("a failing test is a test failure", func(t *testing.T) {
		t.Parallel()

		dir := testrealm.Write(t, map[string]string{
			"probe.gno":      source,
			"probe_test.gno": testFile("t.Fatal(\"bad\")"),
		})

		got, err := releases.CheckAll(b, dir, refs[:1])
		if err != nil {
			t.Fatal(err)
		}

		if got[0].Refused != "" || got[0].Tests != releases.TestsFail ||
			got[0].FirstFailure != "TestTotal" {
			t.Fatalf("results %+v", got)
		}
	})
}

func testFile(body string) string {
	return "package probe\n\nimport \"testing\"\n\nfunc TestTotal(t *testing.T) {\n\t" + body + "\n}\n"
}
