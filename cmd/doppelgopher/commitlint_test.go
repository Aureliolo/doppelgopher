package main

import (
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

type lintRun struct {
	code int
	out  string
}

func commitSubjects(t *testing.T, subjects ...string) lintRun {
	t.Helper()

	dir := t.TempDir()
	git(t, dir, "init", "-q")
	git(t, dir, "config", "user.name", "t")
	git(t, dir, "config", "user.email", "t@example.com")
	git(t, dir, "config", "commit.gpgsign", "false")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "chore: root")

	for _, s := range subjects {
		git(t, dir, "commit", "-q", "--allow-empty", "-m", s)
	}

	script, err := filepath.Abs("../../scripts/check-commits.sh")
	if err != nil {
		t.Fatal(err)
	}

	rng := "HEAD~" + strconv.Itoa(len(subjects)) + "..HEAD"

	//nolint:gosec // a fixed program with a script path the test made
	cmd := exec.CommandContext(t.Context(), "bash", script, rng)
	cmd.Dir = dir
	raw, _ := cmd.CombinedOutput()

	return lintRun{code: cmd.ProcessState.ExitCode(), out: string(raw)}
}

func TestCheckCommitsTitle(t *testing.T) {
	t.Parallel()

	script, err := filepath.Abs("../../scripts/check-commits.sh")
	if err != nil {
		t.Fatal(err)
	}

	for title, want := range map[string]int{"feat(cli): add a flag": 0, "Add a flag": 1} {
		//nolint:gosec // a fixed program with a script path the test made
		cmd := exec.CommandContext(t.Context(), "bash", script, "--title", title)
		out, _ := cmd.CombinedOutput()

		named := want == 0 || strings.Contains(string(out), title)

		if got := cmd.ProcessState.ExitCode(); got != want || !named {
			t.Errorf("%q: exit %d, want %d, output %q", title, got, want, out)
		}
	}
}

func TestCheckCommitsAcceptsConventionalSubjects(t *testing.T) {
	t.Parallel()

	good := []string{"feat: add a thing", "fix(realm)!: drop it", "ci: check it", "revert: undo it"}

	run := commitSubjects(t, good...)
	if run.code != 0 {
		t.Fatalf("exit %d, output %q", run.code, run.out)
	}
}

func TestCheckCommitsSkipsMergeCommits(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "config", "user.name", "t")
	git(t, dir, "config", "user.email", "t@example.com")
	git(t, dir, "config", "commit.gpgsign", "false")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "chore: root")
	git(t, dir, "checkout", "-q", "-b", "side")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "feat: side")
	git(t, dir, "checkout", "-q", "main")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "fix: main")
	git(t, dir, "merge", "-q", "--no-ff", "-m", "Merge side into main", "side")

	script, err := filepath.Abs("../../scripts/check-commits.sh")
	if err != nil {
		t.Fatal(err)
	}

	//nolint:gosec // a fixed program with a script path the test made
	cmd := exec.CommandContext(t.Context(), "bash", script, "HEAD~2..HEAD")
	cmd.Dir = dir

	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("merge commit was checked: %v, output %q", err, out)
	}
}

func TestCheckCommitsRejectsBadSubjects(t *testing.T) {
	t.Parallel()

	for _, bad := range []string{
		"Update the thing",
		"feat add a thing",
		"Feat: capital type",
		"wip: not a type",
		"fix:no space",
		"fix:",
		"feat: this subject runs past the seventy two character limit by a clear margin",
	} {
		run := commitSubjects(t, "fix: fine", bad)
		if run.code != 1 {
			t.Errorf("%q: exit %d, want 1", bad, run.code)
		}

		if !strings.Contains(run.out, bad) {
			t.Errorf("%q: output does not name it: %q", bad, run.out)
		}
	}
}
