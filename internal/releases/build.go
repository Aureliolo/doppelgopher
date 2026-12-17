package releases

import (
	"bytes"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gnolang/gno/gnovm/pkg/gnomod"
)

const (
	gnoModule  = "github.com/gnolang/gno"
	exitRefuse = 1
	dirMode    = 0o700
	fileMode   = 0o600

	maxDetailLines = 3
	maxDetailWidth = 200
)

var (
	unknownImport = regexp.MustCompile(`could not import (\S+) \(unknown import path`)
	runLine       = regexp.MustCompile(`(?m)^\s*=== RUN\s+(\S+)`)
	failedTest    = regexp.MustCompile(`(?m)^\s*--- FAIL: (\S+)`)
	// toolFault marks gno output that only the tool can cause: a package fetched from the network. A realm's own
	// tests can panic or fail to load, so those stay test failures.
	// diffHeader is a line that opens a filetest diff, such as "Gas diff:". diffHeaderIn finds it in the output,
	// where several diffs of one test are joined by "; ".
	diffHeader   = regexp.MustCompile(`^\w+ diff:$`)
	diffHeaderIn = regexp.MustCompile(`(?m)(?:^|; )(\w+) diff:$`)
	toolFault    = regexp.MustCompile(`get rpc url|\[test system panic\]`)
)

// Builder checks a package at each ref. For a ref it builds this repository's own binary against that Gno release,
// which deploys the package through the release's keeper, and the release's gno CLI, which runs its tests.
// The repository's go.mod is never changed: each ref gets a copy of it. Builds use a private Go cache.
type Builder struct {
	// Src is the root of this repository.
	Src string
	// Work is a scratch directory the caller removes. It holds the Go cache and gno's home.
	Work string
	// Deps are package directories deployed, and copied into the test workspace, before the package.
	Deps []string
	// Resolve, when set, replaces Deps with the deps of one package, given the ref's examples directory.
	// Its error is returned by Check as it is.
	Resolve func(pkg, examples string) (Deps, error)
	// CacheDir holds the finished builds of refs, keyed by commit, for later runs. Empty means no cache.
	CacheDir string
	// BlockHeight and BlockTime are the block the deploy runs at, the keeper's defaults when zero.
	BlockHeight int64
	BlockTime   time.Time

	// run replaces the go command in tests.
	run func(args ...string) (string, error)

	mu     sync.Mutex
	builds map[string]*build
}

// Deps are the packages a package needs. Deploy ones go on the chain before it, in order. TestOnly ones are only
// copied into the test workspace. TestOnlyMissing are the test imports that are not on the chain: the test files that
// import one of them are left out of the run.
type Deps struct {
	Deploy, TestOnly, TestOnlyMissing []string
}

// build is the outcome of building one ref, made once however many packages are checked at it.
type build struct {
	tools

	once sync.Once
	err  error
}

type tools struct {
	doppelgopher, gno, gnoRoot string
}

// Check deploys the package in pkg at ref and runs its tests there.
func (b *Builder) Check(pkg string, ref Ref) (Result, error) {
	t, err := b.build(ref)
	if err != nil {
		return Result{}, err
	}

	deps := Deps{Deploy: b.Deps}

	if b.Resolve != nil {
		deps, err = b.Resolve(pkg, filepath.Join(t.gnoRoot, "examples"))
		if err != nil {
			return Result{}, err
		}
	}

	res := Result{Ref: ref.Name}

	depFlag := "-dep"
	if b.Resolve != nil {
		depFlag = "-chain-dep"
	}

	res.Refused, err = deploy(t, pkg, deps.Deploy, depFlag, b.blockArgs())
	if err != nil {
		return Result{}, err
	}

	if res.Refused != "" {
		res.Refused = string(scrub([]byte(res.Refused), "", t.gnoRoot, userCache()))
		res.Tests = TestsNotRun
		res.Notes = depHint(res.Refused, t.gnoRoot, ref.Name)

		return res, nil
	}

	err = b.test(t, pkg, deps, &res)

	return res, err
}

// Commit is the commit the ref resolves to.
func (b *Builder) Commit(ref Ref) (string, error) {
	modfile, err := b.prepare(ref)
	if err != nil {
		return "", err
	}

	return b.commitOf(ref, modfile)
}

// Cached reports whether the ref's build is already in the cache. It fails with ErrNoRef for a ref that does not exist.
func (b *Builder) Cached(ref Ref) (bool, error) {
	modfile, err := b.prepare(ref)
	if err != nil {
		return false, err
	}

	commit, err := b.commitOf(ref, modfile)
	if err != nil || b.CacheDir == "" {
		return false, err
	}

	digest, err := srcDigest(b.Src)
	if err != nil {
		return false, err
	}

	_, ok := lookup(b.CacheDir, cacheKey(commit, digest))

	return ok, nil
}

func (b *Builder) build(ref Ref) (tools, error) {
	b.mu.Lock()

	if b.builds == nil {
		b.builds = map[string]*build{}
	}

	bd, ok := b.builds[ref.Name]
	if !ok {
		bd = &build{}
		b.builds[ref.Name] = bd
	}

	b.mu.Unlock()

	bd.once.Do(func() { bd.tools, bd.err = b.buildOnce(ref) })

	return bd.tools, bd.err
}

func (b *Builder) goCmd(args ...string) (string, error) {
	if b.run != nil {
		return b.run(args...)
	}

	cmd := exec.Command("go", args...) //nolint:gosec,noctx // fixed program, arguments made here
	cmd.Dir = b.Src
	cmd.Env = append(
		os.Environ(),
		"GOCACHE="+filepath.Join(b.Work, "gocache"),
		"GOFLAGS=-modcacherw",
	)

	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("go %s: %w\n%s", strings.Join(args, " "), err, out)
	}

	return strings.TrimSpace(string(out)), nil
}

// refDir is the ref's work directory.
func (b *Builder) refDir(ref Ref) string { return filepath.Join(b.Work, ref.Name) }

// prepare gives the ref its work directory with a copy of the module files, and returns the -modfile flag.
func (b *Builder) prepare(ref Ref) (string, error) {
	dir := b.refDir(ref)

	err := os.MkdirAll(dir, dirMode)
	if err != nil {
		return "", fmt.Errorf("make work directory: %w", err)
	}

	for _, name := range []string{"go.mod", "go.sum"} {
		//nolint:gosec // the repository's own files
		data, readErr := os.ReadFile(filepath.Join(b.Src, name))
		if readErr != nil {
			return "", fmt.Errorf("read %s: %w", name, readErr)
		}

		//nolint:gosec // under the scratch directory
		err = os.WriteFile(filepath.Join(dir, "m"+filepath.Ext(name)), data, fileMode)
		if err != nil {
			return "", fmt.Errorf("copy %s: %w", name, err)
		}
	}

	return "-modfile=" + filepath.Join(dir, "m.mod"), nil
}

func (b *Builder) buildOnce(ref Ref) (tools, error) {
	modfile, err := b.prepare(ref)
	if err != nil {
		return tools{}, err
	}

	if b.CacheDir == "" {
		return b.compile(ref.Version, modfile, b.refDir(ref))
	}

	return b.cachedBuild(ref, modfile)
}

// cachedBuild returns the cache's build of the ref, making it first when the cache has none.
func (b *Builder) cachedBuild(ref Ref, modfile string) (tools, error) {
	commit, err := b.commitOf(ref, modfile)
	if err != nil {
		return tools{}, err
	}

	digest, err := srcDigest(b.Src)
	if err != nil {
		return tools{}, err
	}

	key := cacheKey(commit, digest)

	if t, ok := lookup(b.CacheDir, key); ok {
		return t, nil
	}

	tmp, err := newEntryDir(b.CacheDir)
	if err != nil {
		return tools{}, err
	}

	t, err := b.compile(commit, modfile, tmp)
	if err != nil {
		_ = os.RemoveAll(tmp)

		return tools{}, err
	}

	return publish(b.CacheDir, key, tmp, t.gnoRoot)
}

// replayTag selects the deploy that waives admission-only rules for packages the chain already holds. Only a Gno
// that has the genesis replay marker can build it.
const replayTag = "gno_replay"

// buildTags puts -tags replayTag in front of args when the Gno source at root has the genesis replay marker.
func buildTags(root string, args ...string) []string {
	//nolint:gosec // a path inside the module cache
	src, err := os.ReadFile(filepath.Join(root, "tm2", "pkg", "sdk", "auth", "ante.go"))
	if err != nil || !bytes.Contains(src, []byte("GenesisReplayKey")) {
		return args
	}

	return append([]string{"-tags", replayTag}, args...)
}

// compile builds the two binaries at version into out. A cached build passes the commit it keyed on, so a moving
// ref cannot be stored under another commit's key.
func (b *Builder) compile(version, modfile, out string) (tools, error) {
	t := entryTools(out)

	_, err := b.goCmd(
		"get",
		modfile,
		gnoModule+"@"+version,
		gnoModule+"/gnovm/cmd/gno@"+version,
	)
	if err != nil {
		return tools{}, err
	}

	t.gnoRoot, err = b.goCmd("list", modfile, "-m", "-f", "{{.Dir}}", gnoModule)
	if err != nil {
		return tools{}, err
	}

	_, err = b.goCmd(
		append(
			[]string{"build", modfile},
			buildTags(t.gnoRoot, "-o", t.doppelgopher, "./cmd/doppelgopher")...)...)
	if err != nil {
		return tools{}, err
	}

	_, err = b.goCmd("build", modfile, "-o", t.gno, gnoModule+"/gnovm/cmd/gno")

	return t, err
}

func exe() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}

	return ""
}

// deploy returns the refusal's reason, empty when the package deployed.
func deploy(t tools, pkg string, deps []string, depFlag string, block []string) (string, error) {
	args := append([]string{"deploy", "-pkg", pkg}, block...)

	for _, dep := range deps {
		args = append(args, depFlag, dep)
	}

	//nolint:gosec,noctx // a binary built above
	cmd := exec.Command(t.doppelgopher, args...)

	var stdout, stderr bytes.Buffer

	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	err := cmd.Run()
	if err == nil {
		return "", nil
	}

	exitErr := &exec.ExitError{}
	if errors.As(err, &exitErr) && exitErr.ExitCode() == exitRefuse {
		return strings.TrimSpace(stdout.String()), nil
	}

	return "", fmt.Errorf("deploy: %w\n%s", err, stderr.String())
}

// blockArgs are the deploy flags for the builder's block.
func (b *Builder) blockArgs() []string {
	var args []string

	if b.BlockHeight != 0 {
		args = append(args, "-height", strconv.FormatInt(b.BlockHeight, 10))
	}

	if !b.BlockTime.IsZero() {
		args = append(args, "-time", b.BlockTime.UTC().Format(time.RFC3339Nano))
	}

	return args
}

// hasTests reports whether the package has tests or filetests.
func hasTests(pkg string) (bool, error) {
	for _, pattern := range []string{"*_test.gno", "*_filetest.gno"} {
		files, err := filepath.Glob(filepath.Join(pkg, pattern))
		if err != nil {
			return false, fmt.Errorf("find tests: %w", err)
		}

		if len(files) > 0 {
			return true, nil
		}
	}

	return false, nil
}

// workspace copies the package next to the ref's own examples under ws and returns the package's directory.
// gno resolves gno.land imports only inside a workspace.
func workspace(t tools, pkg string, deps []string, ws string) (string, error) {
	mod, err := gnomod.ParseDir(pkg)
	if err != nil {
		return "", fmt.Errorf("read gnomod.toml: %w", err)
	}

	root := filepath.Join(ws, "src")
	dir := filepath.Join(root, filepath.FromSlash(mod.Module))
	examples := filepath.Join(t.gnoRoot, "examples", "gno.land")

	err = errors.Join(
		os.MkdirAll(root, dirMode),
		os.WriteFile(filepath.Join(root, "gnowork.toml"), nil, fileMode),
		copyTree(examples, filepath.Join(root, "gno.land")),
		removeFiles(dir),
		copyTree(pkg, dir),
	)

	for _, dep := range deps {
		depMod, depErr := gnomod.ParseDir(dep)
		if depErr != nil {
			return "", fmt.Errorf("read gnomod.toml of dep %s: %w", dep, depErr)
		}

		depDir := filepath.Join(root, filepath.FromSlash(depMod.Module))
		err = errors.Join(err, removeFiles(depDir), copyTree(dep, depDir))
	}

	if err != nil {
		return "", fmt.Errorf("make workspace: %w", err)
	}

	return dir, nil
}

// test runs the package's tests and filetests with the ref's gno and records the outcome and the first failure in res.
func (b *Builder) test(t tools, pkg string, deps Deps, res *Result) error {
	res.Tests = TestsNone

	found, err := hasTests(pkg)
	if err != nil || !found {
		return err
	}

	ws, err := os.MkdirTemp(b.Work, "ws-")
	if err != nil {
		return fmt.Errorf("make workspace: %w", err)
	}

	defer func() { _ = os.RemoveAll(ws) }()

	dir, err := workspace(t, pkg, slices.Concat(deps.Deploy, deps.TestOnly), ws)
	if err != nil {
		return err
	}

	allGone, err := dropMissing(dir, deps.TestOnlyMissing, res)
	if err != nil || allGone {
		return err
	}

	cmd := exec.Command(t.gno, "test", "-v", ".") //nolint:gosec,noctx // a binary built above
	cmd.Dir = dir

	cmd.Env = append(os.Environ(), "GNOROOT="+t.gnoRoot, "GNOHOME="+filepath.Join(ws, "home"))

	out, err := cmd.CombinedOutput()

	return outcome(t, ws, out, err, res)
}

// outcome records what gno test's output and exit say about the package.
func outcome(t tools, ws string, out []byte, err error, res *Result) error {
	if err == nil {
		res.Tests = TestsPass

		return nil
	}

	exitErr := &exec.ExitError{}
	if !errors.As(err, &exitErr) {
		return fmt.Errorf("gno test: %w", err)
	}

	out = scrub(out, ws, t.gnoRoot, userCache())

	if toolFault.Match(out) {
		return fmt.Errorf("gno test: %w\n%s", err, out)
	}

	res.Tests = TestsFail
	res.FirstFailure = firstReason(string(out))
	res.GasOnly = onlyGasDiffs(string(out))

	if m := failedTest.FindSubmatch(out); m != nil {
		res.FirstFailure = string(m[1])
		res.Notes = failureDetail(string(out), res.FirstFailure)
	}

	return nil
}

// dropMissing leaves out the test files that need a missing package and records it in res. It reports whether that left
// no test to run, which makes the outcome TestsNotRun.
func dropMissing(dir string, missing []string, res *Result) (bool, error) {
	if len(missing) == 0 {
		return false, nil
	}

	note, err := dropTestsNeeding(dir, missing)
	if err != nil {
		return false, err
	}

	res.Skipped = note

	left, err := hasTests(dir)
	if err != nil || left {
		return false, err
	}

	res.Tests, res.Notes = TestsNotRun, note

	return true, nil
}

// scrub removes the workspace's own path and every given root from gno's output, so a reason names the package and not
// this machine. A root is matched with either kind of slash.
func scrub(out []byte, ws string, roots ...string) []byte {
	if ws != "" {
		root := filepath.Join(ws, "src") + string(filepath.Separator)
		out = bytes.ReplaceAll(out, []byte(root), nil)
		out = bytes.ReplaceAll(out, []byte(ws), []byte("."))
	}

	for _, r := range roots {
		if r == "" {
			continue
		}

		for _, form := range []string{r, filepath.ToSlash(r)} {
			out = bytes.ReplaceAll(out, []byte(form+"/"), nil)
			out = bytes.ReplaceAll(out, []byte(form+string(filepath.Separator)), nil)
			out = bytes.ReplaceAll(out, []byte(form), nil)
		}
	}

	return out
}

// userCache is the user's cache directory, empty when there is none.
func userCache() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}

	return dir
}

// ImportsOf are the import paths of the .gno file, none when it does not parse.
func ImportsOf(name string) []string {
	parsed, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
	if err != nil {
		return nil
	}

	out := make([]string, 0, len(parsed.Imports))

	for _, spec := range parsed.Imports {
		imp, _ := strconv.Unquote(spec.Path.Value)
		out = append(out, imp)
	}

	return out
}

// dropTestsNeeding deletes the test files in dir that import one of the missing packages and says which and why.
// A file that does not parse stays: gno reports it.
func dropTestsNeeding(dir string, missing []string) (string, error) {
	var (
		dropped []string
		needed  []string
	)

	for _, pattern := range []string{"*_test.gno", "*_filetest.gno"} {
		files, err := filepath.Glob(filepath.Join(dir, pattern))
		if err != nil {
			return "", fmt.Errorf("find tests: %w", err)
		}

		for _, name := range files {
			for _, imp := range ImportsOf(name) {
				if !slices.Contains(missing, imp) {
					continue
				}

				err = os.Remove(name)
				if err != nil {
					return "", fmt.Errorf("remove %s: %w", filepath.Base(name), err)
				}

				dropped = append(dropped, filepath.Base(name))
				if !slices.Contains(needed, imp) {
					needed = append(needed, imp)
				}

				break
			}
		}
	}

	if len(dropped) == 0 {
		return "", nil
	}

	slices.Sort(needed)

	return fmt.Sprintf(
		"%d test files need %s, which is not on the chain",
		len(dropped), strings.Join(needed, ", "),
	), nil
}

// depHint says to pass -dep when the refusal is an import that is neither standard library nor in the ref's examples.
func depHint(refused, gnoRoot, ref string) string {
	m := unknownImport.FindStringSubmatch(refused)
	if len(m) < 2 || !strings.HasPrefix(m[1], "gno.land/") {
		return ""
	}

	_, err := os.Stat(filepath.Join(gnoRoot, "examples", filepath.FromSlash(m[1])))
	if err == nil {
		return ""
	}

	return fmt.Sprintf(
		"%s: hint: %s is not in its examples. If it is your own package, pass -dep DIR for it.",
		ref, m[1],
	)
}

// failureDetail is the first lines a test printed before its FAIL line, such as its t.Fatalf text, indented.
func failureDetail(out, test string) string {
	var (
		lines []string
		ends  func(string) bool
	)

	for line := range strings.Lines(out) {
		line = strings.TrimSpace(line)

		if ends == nil {
			ends = detailStart(line, test)

			continue
		}

		if ends(line) {
			if len(lines) > 0 || !strings.HasPrefix(line, "--- FAIL: ") ||
				strings.HasSuffix(test, "_filetest.gno") {
				break
			}

			// A test that printed nothing before its FAIL line has its message after it.
			ends = endsAfterFail

			continue
		}

		if line != "" && !isDiffHeader(line) && len(lines) < maxDetailLines {
			lines = append(lines, "    "+line[:min(len(line), maxDetailWidth)])
		}
	}

	return strings.Join(lines, "\n")
}

// detailStart says how the detail of test ends when line opens it, or is nil. A filetest's detail runs past
// its own "--- FAIL" line and ends at "<file> failed".
func detailStart(line, test string) func(string) bool {
	if !strings.HasPrefix(line, "=== RUN") || !strings.HasSuffix(line, " "+test) {
		return nil
	}

	if strings.HasSuffix(test, "_filetest.gno") {
		return endsFiletest
	}

	return endsTest
}

// isDiffHeader is a line that frames a filetest's diff or fail line and says nothing about what differed.
func isDiffHeader(line string) bool {
	return diffHeader.MatchString(line) || line == "--- Expected" || line == "+++ Actual" ||
		strings.HasPrefix(line, "--- FAIL: ") || strings.HasPrefix(line, "@@")
}

// onlyGasDiffs reports whether the output's failures are all filetests with a Gas diff and no other diff.
func onlyGasDiffs(out string) bool {
	failed := failedTest.FindAllStringSubmatch(out, -1)
	gas := 0

	if hasPanicLine(out) || hasUnfinishedRun(out) {
		return false
	}

	for _, f := range failed {
		if !strings.HasSuffix(f[1], "_filetest.gno") {
			return false
		}
	}

	for _, m := range diffHeaderIn.FindAllStringSubmatch(out, -1) {
		if m[1] != "Gas" {
			return false
		}

		gas++
	}

	return gas > 0 && gas == len(failed)
}

func hasPanicLine(out string) bool {
	for line := range strings.Lines(out) {
		if strings.HasPrefix(strings.TrimSpace(line), "panic:") {
			return true
		}
	}

	return false
}

func hasUnfinishedRun(out string) bool {
	for _, run := range runLine.FindAllStringSubmatch(out, -1) {
		pattern := `(?m)^\s*--- (?:PASS|FAIL|SKIP): ` + regexp.QuoteMeta(run[1]) + `(?:\s|$)`
		if !regexp.MustCompile(pattern).MatchString(out) {
			return true
		}
	}

	return false
}

func endsAfterFail(line string) bool {
	return endsTest(line) || strings.HasPrefix(line, "FAIL") || strings.HasPrefix(line, "ok ")
}

func endsTest(line string) bool {
	return strings.HasPrefix(line, "=== RUN") || strings.HasPrefix(line, "---")
}

func endsFiletest(line string) bool {
	return line == "FAIL" || strings.HasPrefix(line, "FAIL\t") ||
		strings.HasSuffix(line, "_filetest.gno failed")
}

// firstReason is the first panic line of gno's output, else its first line that is not a note about copying a
// package or a test's framing.
func firstReason(out string) string {
	for line := range strings.Lines(out) {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "panic:") {
			return line
		}
	}

	for line := range strings.Lines(out) {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "gno: downloading") &&
			!strings.HasPrefix(line, "=== ") && !strings.HasPrefix(line, "--- ") {
			return line
		}
	}

	return "no output"
}

// removeFiles deletes the files directly in dir, so a package that is also in the examples replaces theirs. Packages
// below dir are other packages and stay.
func removeFiles(dir string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("list %s: %w", dir, err)
	}

	for _, e := range entries {
		if e.IsDir() {
			// gno reads a filetests directory as part of the package, so a copy of it would clash with the new files.
			if e.Name() == "filetests" {
				err = os.RemoveAll(filepath.Join(dir, e.Name()))
				if err != nil {
					return fmt.Errorf("remove %s: %w", e.Name(), err)
				}
			}

			continue
		}

		err = os.Remove(filepath.Join(dir, e.Name()))
		if err != nil {
			return fmt.Errorf("remove %s: %w", e.Name(), err)
		}
	}

	return nil
}

func copyTree(from, to string) error {
	err := filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err //nolint:wrapcheck // wrapped below
		}

		target := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(target, dirMode)
		}

		// A link makes the workspace of a ref's thousands of example files cheap. A copy is the fallback.
		linkErr := os.Link(path, target) //nolint:gosec // both sit in directories this builder owns
		if linkErr == nil {
			return nil
		}

		data, err := os.ReadFile(path) //nolint:gosec // a package directory or the ref's examples
		if err != nil {
			return err //nolint:wrapcheck // wrapped below
		}

		// Removed first, so a write never reaches a linked file.
		err = os.Remove(target)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err //nolint:wrapcheck // wrapped below
		}

		return os.WriteFile(target, data, fileMode) //nolint:gosec // under the scratch directory
	})
	if err != nil {
		return fmt.Errorf("copy %s: %w", from, err)
	}

	return nil
}
