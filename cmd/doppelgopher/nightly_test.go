package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const (
	maxJobMinutes = 40
	tagFirst      = "v1.7.0"
	refMaster     = "master"
	networkOnyx   = "onyx"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()

	//nolint:gosec // a fixed program with arguments the test made
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}

	return strings.TrimSpace(string(out))
}

type matrixEntry struct {
	Ref    string `json:"ref"`
	Commit string `json:"commit"`
}

type matrix struct {
	Include []matrixEntry `json:"include"`
}

// TestGnoRefs lists master and the release tags from v1.7.0 on, oldest tag first, each with its commit.
func TestGnoRefs(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	git(t, repo, "init", "--quiet", "--initial-branch=master")
	git(t, repo, "config", "user.email", "t@example.com")
	git(t, repo, "config", "user.name", "t")

	commits := map[string]string{}

	for _, tag := range []string{"v1.6.9", tagFirst, "v1.7.1", "v1.8.0-rc.1", "v1.10.0", "not-a-release"} {
		git(t, repo, "commit", "--quiet", "--allow-empty", "-m", tag)

		if tag == tagFirst {
			git(t, repo, "tag", "-a", "-m", tag, tag)
		} else {
			git(t, repo, "tag", tag)
		}

		commits[tag] = git(t, repo, "rev-parse", "HEAD")
	}

	git(t, repo, "branch", "side")

	commits[refMaster] = commits["not-a-release"]

	//nolint:gosec // a repo script and a temp dir
	out, err := exec.CommandContext(t.Context(), "bash", "../../scripts/gno-refs.sh", repo).Output()
	if err != nil {
		t.Fatal(err)
	}

	var got matrix

	err = json.Unmarshal(out, &got)
	if err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}

	refs := make([]string, len(got.Include))

	for i, e := range got.Include {
		refs[i] = e.Ref

		if e.Commit != commits[e.Ref] {
			t.Errorf("%s: commit %s, want %s", e.Ref, e.Commit, commits[e.Ref])
		}
	}

	if want := []string{refMaster, tagFirst, "v1.7.1", "v1.10.0"}; !slices.Equal(refs, want) {
		t.Fatalf("refs %v, want %v", refs, want)
	}
}

type strategy struct {
	FailFast *bool `yaml:"fail-fast"` //nolint:tagliatelle // GitHub's own key
}

type step struct {
	Name string         `yaml:"name"`
	Run  string         `yaml:"run"`
	If   string         `yaml:"if"`
	Uses string         `yaml:"uses"`
	With map[string]any `yaml:"with"`

	TimeoutMinutes int `yaml:"timeout-minutes"` //nolint:tagliatelle // GitHub's own key
}

type job struct {
	TimeoutMinutes int               `yaml:"timeout-minutes"` //nolint:tagliatelle // GitHub's own key
	Strategy       strategy          `yaml:"strategy"`
	Steps          []step            `yaml:"steps"`
	Env            map[string]string `yaml:"env"`
}

type workflow struct {
	On   map[string]any `yaml:"on"`
	Jobs map[string]job `yaml:"jobs"`
}

func readWorkflow(t *testing.T) workflow {
	t.Helper()

	data, err := os.ReadFile(filepath.FromSlash("../../.github/workflows/nightly.yml"))
	if err != nil {
		t.Fatal(err)
	}

	var wf workflow

	err = yaml.Unmarshal(data, &wf)
	if err != nil {
		t.Fatal(err)
	}

	return wf
}

func TestNightlyRuns(t *testing.T) {
	t.Parallel()

	wf := readWorkflow(t)

	for _, trigger := range []string{"schedule", "workflow_dispatch"} {
		if _, ok := wf.On[trigger]; !ok {
			t.Errorf("no %s trigger", trigger)
		}
	}

	for name, j := range wf.Jobs {
		if j.TimeoutMinutes == 0 || j.TimeoutMinutes > maxJobMinutes {
			t.Errorf(
				"job %s: timeout-minutes %d, want 1 to %d",
				name,
				j.TimeoutMinutes,
				maxJobMinutes,
			)
		}
	}

	if ff := wf.Jobs["check"].Strategy.FailFast; ff == nil || *ff {
		t.Error("an unsupported ref must not cancel the others: fail-fast must be false")
	}
}

// TestNightlyKeepsSecretsFromBuiltCode checks that code built from Gno cannot reach the key through
// a shared Go cache, and that the key is only in the environment of the submitting step.
func TestNightlyKeepsSecretsFromBuiltCode(t *testing.T) {
	t.Parallel()

	wf := readWorkflow(t)

	for name, j := range wf.Jobs {
		for k, v := range j.Env {
			if strings.Contains(v, "secrets.") && !strings.Contains(v, "!= ''") {
				t.Errorf("job %s: %s passes a secret in the job env, want it on one step", name, k)
			}
		}

		for _, s := range j.Steps {
			cache, isBool := s.With["cache"].(bool)
			if strings.HasPrefix(s.Uses, "actions/setup-go") && (!isBool || cache) {
				t.Errorf("job %s: setup-go must set cache: false", name)
			}
		}
	}
}

// TestNightlySubmitNeedsKeyAndRealm checks that, without the key and the realm, nothing is sent.
func TestNightlySubmitNeedsKeyAndRealm(t *testing.T) {
	t.Parallel()

	for _, s := range readWorkflow(t).Jobs["submit"].Steps {
		gated := strings.Contains(s.If, "HAS_KEY") && strings.Contains(s.If, "GNO_REALM")
		if strings.Contains(s.Run, "submit") && !gated {
			t.Errorf("step %q submits without checking the key and the realm", s.Name)
		}
	}
}

// TestNightlyCheckKeepsFinishedReports checks that the check job's steps fit inside its limit and that
// each check's report is uploaded on its own, whatever happens to a later step or to the job.
func TestNightlyCheckKeepsFinishedReports(t *testing.T) {
	t.Parallel()

	check := readWorkflow(t).Jobs["check"]
	total, uploads := 0, 0

	for _, s := range check.Steps {
		if s.TimeoutMinutes == 0 {
			t.Errorf("step %q has no timeout-minutes", s.Name+s.Uses)
		}

		total += s.TimeoutMinutes

		if strings.HasPrefix(s.Uses, "actions/upload-artifact") {
			uploads++

			if !strings.Contains(s.If, "always()") {
				t.Errorf("upload %v must run with always(), got %q", s.With["name"], s.If)
			}
		}
	}

	if total > check.TimeoutMinutes {
		t.Errorf(
			"steps add up to %d minutes, over the job limit of %d",
			total,
			check.TimeoutMinutes,
		)
	}

	if uploads != 2 {
		t.Errorf("%d report uploads, want one after each of lang and persist", uploads)
	}
}

// fakeDG stands in for the built check: it writes a report to the -out path.
const fakeDG = `#!/bin/sh
while [ $# -gt 0 ]; do [ "$1" = -out ] && o="$2"; shift; done
printf '{\n  "gno": {\n    "ref": "x"\n  }\n}\n' >"$o"`

const fakeGo = `#!/bin/sh
# Stands in for go. FAKE_FAIL names the step that fails.
case "$1 $2" in
"mod download") [ "$FAKE_FAIL" = download ] && { echo "dial tcp: network is unreachable" >&2; exit 1; } ;;
"get "*) [ "$FAKE_FAIL" = get ] && { echo "proxy unreachable" >&2; exit 1; } ;;
"build "*)
	for last; do :; done
	[ "$FAKE_FAIL" = gno-build ] && [ "$last" = ./gnovm/cmd/gno ] && { echo "compile error" >&2; exit 1; }
	[ "$FAKE_FAIL" = dg-build ] && [ "$last" = ./cmd/doppelgopher ] && { echo "compile error" >&2; exit 1; }
	[ "$FAKE_FAIL" = persist-build ] && [ "$last" = ./cmd/doppelgopher ] && { echo "compile error" >&2; exit 1; }
	printf '%s\n' "$FAKE_DG" >"$3"
	chmod +x "$3"
	;;
esac
exit 0
`

// TestNightlyRunSeparatesUnsupportedFromFailed runs the script with a fake go: only a Gno that does not
// build is unsupported. A network, module or own-build failure fails the step.
func TestNightlyRunSeparatesUnsupportedFromFailed(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, mode, fail string
		wantOK           bool
		wantUnsupported  bool
	}{
		{"lang ok", cmdLang, "", true, false},
		{"lang gno does not build", cmdLang, "gno-build", true, true},
		{"lang download fails", cmdLang, "download", false, false},
		{"lang own build fails", cmdLang, "dg-build", false, false},
		{"persist ok", cmdPersist, "", true, false},
		{"persist does not build", cmdPersist, "persist-build", false, false},
		{"persist get fails", cmdPersist, "get", false, false},
		{"persist download fails", cmdPersist, "download", false, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			res := runNightly(t, tc.mode, tc.fail)
			out, text, err := res.out, res.summary, res.err

			if (err == nil) != tc.wantOK {
				t.Fatalf("err %v, want ok %v\n%s\nsummary: %s", err, tc.wantOK, out, text)
			}

			if got := strings.Contains(string(text), "unsupported"); got != tc.wantUnsupported {
				t.Fatalf(
					"unsupported %v, want %v\nsummary: %s\n%s",
					got,
					tc.wantUnsupported,
					text,
					out,
				)
			}
		})
	}
}

// submitWith runs nightly-submit.sh with a fake go and returns what the fake doppelgopher was given.
func submitWith(t *testing.T, network string, env ...string) (string, error) {
	t.Helper()

	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	log := filepath.Join(dir, "calls.log")

	err := os.MkdirAll(bin, 0o750)
	if err != nil {
		t.Fatal(err)
	}

	fakeGnokey := "#!/usr/bin/env bash\nexit 0\n"
	// A report whose name holds "stored" is held by the board. FAKE_FAIL names a report whose submit fails.
	fakeSubmit := "#!/usr/bin/env bash\necho \"$*\" >>\"$FAKE_LOG\"\n" +
		"if [[ \"$*\" == *-check-stored*stored.json* ]]; then echo stored; fi\n" +
		"if [ \"$1\" = submit ] && [ -n \"${FAKE_FAIL:-}\" ] && [[ \"$*\" == *\"$FAKE_FAIL\"* ]]; then exit 1; fi\n"
	fakeGoScript := "#!/usr/bin/env bash\n" +
		"if [ \"$1\" = install ]; then mkdir -p \"$GOBIN\"; printf '%s' '" + fakeGnokey + "' >\"$GOBIN/gnokey\"; " +
		"chmod +x \"$GOBIN/gnokey\"; else printf '%s' '" + fakeSubmit + "' >\"$3\"; chmod +x \"$3\"; fi\n"

	//nolint:gosec // a script the test must be able to run
	err = os.WriteFile(filepath.Join(bin, "go"), []byte(fakeGoScript), 0o700)
	if err != nil {
		t.Fatal(err)
	}

	cmd := exec.CommandContext(t.Context(), "bash", "../../scripts/nightly-submit.sh")

	cmd.Env = append(
		os.Environ(),
		"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"FAKE_LOG="+log,
		"GNO_KEY_ARMOR=armor",
		"DOPPELGOPHER_KEY_PASSWORD=pw",
		"GNO_REALM=gno.land/r/x/doppelgopher",
		"NETWORK="+network,
	)
	cmd.Env = append(cmd.Env, env...)

	out, err := cmd.CombinedOutput()
	calls, _ := os.ReadFile(log) //nolint:gosec // the test's own file

	return string(calls) + string(out), err //nolint:wrapcheck // the test reads the error as is
}

func TestNightlySubmitChoosesTheChain(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		network string
		want    []string
		not     []string
	}{
		{
			"",
			[]string{"-chainid onyx-1", "rpc.onyx.testnets.gno.land:443"},
			[]string{"gnoland-1", "-max-deposit", flagGasFee, "-gas-wanted", "-skip-stored", "-min-balance"},
		},
		{
			networkOnyx, []string{"-chainid onyx-1"}, []string{"gnoland-1"},
		},
		{
			"mainnet",
			[]string{
				"-remote https://rpc.gno.land:443", "-chainid gnoland-1",
				"-gas-fee 200000ugnot", "-gas-wanted 100000000", "-max-deposit 5000000ugnot", "-skip-stored",
				minBalanceOneReport, "-min-balance 8800000",
			},
			[]string{networkOnyx, "1000000ugnot"},
		},
	} {
		out, err := submitWith(t, tc.network, "REALM_INPUT=gno.land/r/x/doppelgopher")
		if err != nil {
			t.Fatalf("%q: %v\n%s", tc.network, err, out)
		}

		for _, w := range tc.want {
			if !strings.Contains(out, w) {
				t.Errorf("%q: missing %q in\n%s", tc.network, w, out)
			}
		}

		for _, n := range tc.not {
			if strings.Contains(out, n) {
				t.Errorf("%q: unexpected %q in\n%s", tc.network, n, out)
			}
		}
	}

	_, err := submitWith(t, "other")
	if err == nil {
		t.Error("an unknown network must fail")
	}
}

const (
	minBalanceOneReport  = "-min-balance 12200000"
	minBalanceTwoReports = "-min-balance 15600000"
)

func mainnetReports(t *testing.T, names ...string) string {
	t.Helper()

	dir := t.TempDir()

	for _, name := range names {
		err := os.WriteFile(filepath.Join(dir, name), []byte("{}"), 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}

	return "REPORTS_DIR=" + dir
}

// The balance is sized from the reports still to send, so held reports add nothing.
func TestNightlySubmitSizesTheBalanceFromTheReportsLeftToSend(t *testing.T) {
	t.Parallel()

	out, err := submitWith(t, "mainnet", "REALM_INPUT=gno.land/r/x/doppelgopher",
		mainnetReports(t, "a.json", "b-stored.json", "c.json"))
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	for _, w := range []string{minBalanceTwoReports, minBalanceOneReport} {
		if strings.Count(out, w) != 1 {
			t.Errorf("want %q once in\n%s", w, out)
		}
	}

	if strings.Contains(out, "-min-balance 19000000") {
		t.Errorf("a held report must not count toward the balance\n%s", out)
	}
}

// A first report that fails must not lift the balance check from the ones after it.
func TestNightlySubmitChecksTheBalanceAgainAfterAFailedFirstReport(t *testing.T) {
	t.Parallel()

	out, _ := submitWith(t, "mainnet", "REALM_INPUT=gno.land/r/x/doppelgopher",
		mainnetReports(t, "a.json", "c.json"), "FAKE_FAIL=a.json")

	for _, w := range []string{minBalanceTwoReports, minBalanceOneReport} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in\n%s", w, out)
		}
	}
}

func TestNightlySubmitRefusesMainnetWithoutAnExplicitRealm(t *testing.T) {
	t.Parallel()

	out, err := submitWith(t, "mainnet", "REALM_INPUT=")
	if err == nil || strings.Contains(out, "submit ") {
		t.Fatalf("a mainnet run with no realm input must stop before any call: %v\n%s", err, out)
	}
}

// The schedule's command lines are pinned whole, so nothing mainnet-only can creep into them.
func TestNightlySubmitScheduleCommandIsUnchanged(t *testing.T) {
	t.Parallel()

	home := regexp.MustCompile(`-home \S+`)
	gnokey := regexp.MustCompile(`-gnokey \S+`)
	lists := regexp.MustCompile(`-(intended|known) \S+`)
	repo := regexp.MustCompile(`-report \S+/reports/\*\.json`)
	common := " -realm gno.land/r/x/doppelgopher -remote https://rpc.onyx.testnets.gno.land:443" +
		" -chainid onyx-1 -key nightly -home H -gnokey G"

	for _, network := range []string{"", networkOnyx} {
		out, err := submitWith(t, network)
		if err != nil {
			t.Fatalf("%q: %v\n%s", network, err, out)
		}

		var lines []string

		for line := range strings.SplitSeq(out, "\n") {
			if strings.HasPrefix(line, "submit ") || strings.HasPrefix(line, "catalogue ") {
				lines = append(lines, line)
			}
		}

		got := repo.ReplaceAllString(strings.Join(lines, "\n"), "-report R")
		got = home.ReplaceAllString(got, "-home H")
		got = gnokey.ReplaceAllString(got, "-gnokey G")
		got = lists.ReplaceAllString(got, "-$1 X")

		want := "submit -report R" + common + "\n" +
			"catalogue -report R -realm gno.land/r/x/doppelgopher -intended X -known X" +
			" -remote https://rpc.onyx.testnets.gno.land:443 -chainid onyx-1 -key nightly -home H -gnokey G"

		if got != want {
			t.Errorf("%q:\ngot  %q\nwant %q", network, got, want)
		}
	}
}

// runNightly runs nightly-run.sh with a fake go and returns its output, its job summary and its error.
type nightlyRun struct {
	out, summary []byte
	err          error
}

func runNightly(t *testing.T, mode, fail string) nightlyRun {
	t.Helper()

	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")

	err := os.MkdirAll(bin, 0o750)
	if err != nil {
		t.Fatal(err)
	}

	//nolint:gosec // a script the test must be able to run
	err = os.WriteFile(filepath.Join(bin, "go"), []byte(fakeGo), 0o700)
	if err != nil {
		t.Fatal(err)
	}

	summary := filepath.Join(dir, "summary.md")

	//nolint:gosec // a repo script and a temp dir
	cmd := exec.CommandContext(t.Context(), "bash", "../../scripts/nightly-run.sh", mode)

	cmd.Env = append(
		os.Environ(),
		"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"FAKE_FAIL="+fail,
		"FAKE_DG="+fakeDG,
		"REF=master",
		"SEED=20260101",
		"CASES=1",
		"COMMIT=0123456789abcdef0123456789abcdef01234567",
		"GNO_SRC="+dir,
		"REPORT_DIR="+filepath.Join(dir, "reports"),
		"GITHUB_STEP_SUMMARY="+summary,
	)

	out, err := cmd.CombinedOutput()
	text, _ := os.ReadFile(summary) //nolint:gosec // the test's own file

	return nightlyRun{out, text, err}
}
