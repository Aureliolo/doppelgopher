package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const (
	maxJobMinutes = 20
	tagFirst      = "v1.7.0"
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

	commits["master"] = commits["not-a-release"]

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

	if want := []string{"master", tagFirst, "v1.7.1", "v1.10.0"}; !slices.Equal(refs, want) {
		t.Fatalf("refs %v, want %v", refs, want)
	}
}

type strategy struct {
	FailFast *bool `yaml:"fail-fast"` //nolint:tagliatelle // GitHub's own key
}

type step struct {
	Name string `yaml:"name"`
	Run  string `yaml:"run"`
	If   string `yaml:"if"`
}

type job struct {
	TimeoutMinutes int      `yaml:"timeout-minutes"` //nolint:tagliatelle // GitHub's own key
	Strategy       strategy `yaml:"strategy"`
	Steps          []step   `yaml:"steps"`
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

// TestNightlySubmitNeedsKeyAndRealm checks that, without the key and the realm, nothing is sent.
func TestNightlySubmitNeedsKeyAndRealm(t *testing.T) {
	t.Parallel()

	for _, s := range readWorkflow(t).Jobs["submit"].Steps {
		gated := strings.Contains(s.If, "GNO_KEY_ARMOR") && strings.Contains(s.If, "GNO_REALM")
		if strings.Contains(s.Run, "submit") && !gated {
			t.Errorf("step %q submits without checking the key and the realm", s.Name)
		}
	}
}
