package forecast_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Aureliolo/doppelgopher/internal/forecast"
	"github.com/Aureliolo/doppelgopher/internal/releases"
)

const (
	pathA   = "gno.land/r/a"
	rpcName = "rpc"
)

const (
	fileLib      = "lib.gno"
	fileShop     = "shop.gno"
	fileShopTest = "shop_test.gno"
	fileBase     = "base.gno"
	fileA        = "a.gno"
	realmPath    = "gno.land/r/demo/shop"
	libPath      = "gno.land/p/demo/lib"
	basePath     = "gno.land/p/demo/base"
	exPath       = "gno.land/p/nt/ufmt/v0"
	refMaster    = "master"
	refMain      = "v1.8.1"
	dirMode      = 0o700
)

// chainFiles is a fake chain: package path to file name to text.
type chainFiles map[string]map[string]string

type queryParams struct {
	Path string `json:"path"`
	Data string `json:"data"`
}

type queryBody struct {
	Params queryParams `json:"params"`
}

//nolint:tagliatelle // the node's JSON
type baseAnswer struct {
	Error map[string]string `json:"Error"`
	Data  []byte            `json:"Data"`
	Log   string            `json:"Log"`
}

// fakeChain answers abci_query like a node, and counts the queries.
type fakeChain struct {
	files chainFiles
	limit int
	mu    sync.Mutex
	count int
}

type query struct {
	body       []byte
	path, data string
}

// readQuery is the request's body, its path and its decoded data.
func readQuery(r *http.Request) query {
	body, _ := io.ReadAll(r.Body)

	var req queryBody

	_ = json.Unmarshal(body, &req)
	raw, _ := base64.StdEncoding.DecodeString(req.Params.Data)

	return query{body: body, path: req.Params.Path, data: string(raw)}
}

func (c *fakeChain) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := readQuery(r)

	c.mu.Lock()
	c.count++
	c.mu.Unlock()

	answer := c.file(q.data)
	if strings.HasPrefix(q.path, "vm/qpaths") {
		answer = baseAnswer{Error: nil, Data: c.paths(q.data), Log: ""}
	}

	type response struct {
		ResponseBase baseAnswer `json:"ResponseBase"` //nolint:tagliatelle // the node's JSON
	}

	type result struct {
		Response response `json:"response"`
	}

	type reply struct {
		Result result `json:"result"`
	}

	err := json.NewEncoder(w).Encode(reply{result{response{answer}}})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)

		return
	}
}

func (c *fakeChain) paths(prefix string) []byte {
	var out []string

	for p := range c.files {
		if strings.HasPrefix(p, prefix) {
			out = append(out, p)
		}
	}

	slices.Sort(out)

	return []byte(strings.Join(out[:min(len(out), c.limit)], "\n"))
}

func (c *fakeChain) file(target string) baseAnswer {
	pkg, name := target, ""
	if _, ok := c.files[pkg]; !ok {
		pkg, name = filepath.ToSlash(filepath.Dir(pkg)), filepath.Base(pkg)
	}

	pkgFiles, ok := c.files[pkg]

	switch {
	case !ok:
		return baseAnswer{
			Error: map[string]string{"@type": "/vm.InvalidPackageError"}, Data: nil,
			Log: "Msg Traces:\n    0  errors.go:103 - package \"" + pkg + "\" is not available\n",
		}
	case name == "":
		names := make([]string, 0, len(pkgFiles))
		for n := range pkgFiles {
			names = append(names, n)
		}

		slices.Sort(names)

		return baseAnswer{Error: nil, Data: []byte(strings.Join(names, "\n")), Log: ""}
	default:
		return baseAnswer{Error: nil, Data: []byte(pkgFiles[name]), Log: ""}
	}
}

func serve(t *testing.T, files chainFiles, limit int) (*forecast.Client, *fakeChain) {
	t.Helper()

	chain := &fakeChain{files: files, limit: limit, mu: sync.Mutex{}, count: 0}
	srv := httptest.NewServer(chain)
	t.Cleanup(srv.Close)

	c := forecast.NewClient(srv.URL)
	c.Wait = 0
	c.Limit = max(limit, 1)

	return c, chain
}

func goFile(pkg string, imports ...string) string {
	lines := []string{"package " + pkg, "", "import ("}
	for _, i := range imports {
		lines = append(lines, "\t\""+i+"\"")
	}

	return strings.Join(append(lines, ")", ""), "\n")
}

func readFile(t *testing.T, parts ...string) string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(parts...)) //nolint:gosec // a test's own directory
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

func TestFetchWritesThePackageWithAModuleFileAndKeepsIt(t *testing.T) {
	t.Parallel()

	client, chain := serve(t, chainFiles{libPath: {fileLib: goFile("lib")}}, 1000)
	dir := t.TempDir()

	got, err := forecast.NewFetcher(client, dir, 2).Package(context.Background(), libPath)
	if err != nil {
		t.Fatal(err)
	}

	if mod := readFile(t, got, "gnomod.toml"); !strings.Contains(mod, `module = "`+libPath+`"`) {
		t.Fatalf("module file %q", mod)
	}

	if src := readFile(t, got, "lib.gno"); src != goFile("lib") {
		t.Fatalf("source %q", src)
	}

	before := chain.count

	_, err = forecast.NewFetcher(client, dir, 2).Package(context.Background(), libPath)
	if err != nil || chain.count != before {
		t.Fatalf("a kept package was fetched again: %v, %d queries", err, chain.count-before)
	}
}

func TestFetchOfAMissingPackageWrapsErrFetch(t *testing.T) {
	t.Parallel()

	client, _ := serve(t, chainFiles{}, 1000)

	_, err := forecast.NewFetcher(client, t.TempDir(), 2).Package(context.Background(), realmPath)
	if !errors.Is(err, forecast.ErrFetch) || !errors.Is(err, forecast.ErrNotAvailable) {
		t.Fatalf("got %v", err)
	}
}

func TestListPathsAsksAgainForEachNamespaceWhenTheNodeCutsTheList(t *testing.T) {
	t.Parallel()

	want := []string{
		"gno.land/r/a/one",
		"gno.land/r/a/three",
		"gno.land/r/a/two",
		"gno.land/r/b/x",
		"gno.land/r/c",
	}
	all := chainFiles{}

	for _, p := range want {
		all[p] = map[string]string{}
	}

	client, _ := serve(t, all, 3)

	got, err := client.ListPaths(context.Background(), "gno.land/r/")
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestResolveFetchesWhatTheExamplesLackAndDepsComeFirst(t *testing.T) {
	t.Parallel()

	client, _ := serve(t, chainFiles{
		realmPath: {
			fileShop:     goFile("shop", libPath, exPath, "strings"),
			fileShopTest: goFile("shop_test", realmPath),
		},
		libPath:  {fileLib: goFile("lib", basePath, exPath)},
		basePath: {fileBase: goFile("base")},
	}, 1000)

	f := forecast.NewFetcher(client, t.TempDir(), 2)
	examples := t.TempDir()

	err := os.MkdirAll(filepath.Join(examples, filepath.FromSlash(exPath)), dirMode)
	if err != nil {
		t.Fatal(err)
	}

	realm, err := f.Package(context.Background(), realmPath)
	if err != nil {
		t.Fatal(err)
	}

	resolved, err := f.Resolve(context.Background(), realm, examples)
	if err != nil {
		t.Fatal(err)
	}

	names := make([]string, len(resolved.Deploy))
	for i, d := range resolved.Deploy {
		names[i] = filepath.Base(d)
	}

	want := []string{"gno.land__p__demo__base", "gno.land__p__demo__lib"}

	if !slices.Equal(names, want) {
		t.Fatalf("got %v, want %v", names, want)
	}
}

func TestResolveOfADepNotOnTheChainWrapsErrFetch(t *testing.T) {
	t.Parallel()

	_, err := resolveFiles(t, chainFiles{realmPath: {fileShop: goFile("shop", libPath)}})
	if !errors.Is(err, forecast.ErrFetch) || !strings.Contains(err.Error(), libPath) {
		t.Fatalf("got %v", err)
	}
}

// scripted is a checker that answers by the realm's directory name and the ref.
type scripted map[string]releases.Result

var errTool = errors.New("tool fault\nsecond line")

func (s scripted) Check(pkg string, ref releases.Ref) (releases.Result, error) {
	key := filepath.Base(pkg) + " " + ref.Name

	switch key {
	case "gno.land__r__demo__gone " + refMain:
		return releases.Result{}, forecast.ErrFetch
	case "gno.land__r__demo__tool " + refMaster:
		return releases.Result{}, errTool
	default:
	}

	res := s[key]
	res.Ref = ref.Name

	return res, nil
}

func (scripted) Commit(releases.Ref) (string, error) { return strings.Repeat("a", 40), nil }

func runScripted(t *testing.T) *forecast.Forecast {
	t.Helper()

	paths := []string{
		"gno.land/r/demo/ok", "gno.land/r/demo/refused", "gno.land/r/demo/failing",
		"gno.land/r/demo/gone", "gno.land/r/demo/tool", "gno.land/r/demo/missing",
	}
	files := chainFiles{}

	for _, p := range paths[:5] {
		files[p] = map[string]string{"x.gno": goFile("x")}
	}

	client, _ := serve(t, files, 1000)
	checker := scripted{
		"gno.land__r__demo__refused " + refMaster: {
			Refused: "cur is a keyword\nmore",
			Tests:   releases.TestsNotRun,
		},
		"gno.land__r__demo__failing " + refMaster: {
			Tests:        releases.TestsFail,
			FirstFailure: "TestBuy",
			Notes:        "    want 3, got 2\n    more",
		},
		"gno.land__r__demo__ok " + refMaster: {Tests: releases.TestsPass},
	}

	got, err := forecast.Run(context.Background(), &forecast.Config{
		RPC:     rpcName,
		Paths:   paths,
		Checker: checker,
		Source:  forecast.NewFetcher(client, t.TempDir(), 2),
		Refs: []releases.Ref{
			{Name: refMain, Version: refMain},
			{Name: refMaster, Version: refMaster},
		},
		Workers:      3,
		FetchWorkers: 2,
		Log:          io.Discard,
	})
	if err != nil {
		t.Fatal(err)
	}

	return got
}

func TestRunNamesRefusedAndFailingRealmsAndCountsTheRest(t *testing.T) {
	t.Parallel()

	got := runScripted(t)

	breaks := got.Breaks(refMaster)
	if len(breaks) != 2 || breaks[0].Path != "gno.land/r/demo/failing" ||
		breaks[0].Kind != "fail" ||
		breaks[0].Reason != "TestBuy: want 3, got 2" ||
		breaks[1].Kind != "refused" ||
		breaks[1].Reason != "cur is a keyword" {
		t.Fatalf("breaks %+v", breaks)
	}

	if len(got.Breaks(refMain)) != 0 || got.Skipped() != 2 || got.Checked(refMaster) != 3 {
		t.Fatalf("%d breaks at the old ref, %d skipped, %d checked at master",
			len(got.Breaks(refMain)), got.Skipped(), got.Checked(refMaster))
	}
}

func TestRunSkipsWhatItCannotFetchWithTheReasonAndNeverDropsIt(t *testing.T) {
	t.Parallel()

	got := runScripted(t)
	skipped := map[string]string{}

	for _, r := range got.Realms {
		if r.Skipped != "" {
			skipped[r.Path] = r.Skipped
		}
	}

	if !strings.Contains(skipped["gno.land/r/demo/missing"], "is not on the chain") ||
		skipped["gno.land/r/demo/gone"] == "" {
		t.Fatalf("skipped %v", skipped)
	}

	if len(got.Realms) != 6 {
		t.Fatalf("%d realms kept", len(got.Realms))
	}
}

func TestOutputsCarryTheBreaksAndTheErrors(t *testing.T) {
	t.Parallel()

	got := runScripted(t)

	lines, more := got.BreakLines(refMaster), got.OverLimit(refMaster)
	want := "gno.land/r/demo/failing\tfail\tTestBuy: want 3, got 2\ngno.land/r/demo/refused\trefused\tcur is a keyword"

	if more != 0 || lines != want {
		t.Fatalf("lines %q, %d more", lines, more)
	}

	md := got.Markdown()
	for _, text := range []string{
		"master: checked 3, broken 2, could not check 3", "gno.land/r/demo/tool", "tool fault", "gno.land/r/demo/gone",
		"| gno.land/r/demo/refused | master | refused | cur is a keyword |", "## Could not check",
	} {
		if !strings.Contains(md, text) {
			t.Errorf("summary lacks %q:\n%s", text, md)
		}
	}

	data, err := got.JSON()
	if err != nil || !json.Valid(data) || !strings.Contains(string(data), "tool fault") {
		t.Fatalf("json %v: %s", err, data)
	}
}

type constant struct {
	res releases.Result
	err error
}

func (c *constant) Check(string, releases.Ref) (releases.Result, error) { return c.res, c.err }

func runRefused(t *testing.T, refused string) *forecast.Forecast {
	t.Helper()

	return runChecker(t, &constant{res: releases.Result{Refused: refused}, err: nil})
}

func runChecker(t *testing.T, checker releases.Checker) *forecast.Forecast {
	t.Helper()

	return runRefs(t, checker, "", releases.Ref{Name: refMaster, Version: refMaster})
}

func runTwoRefs(t *testing.T, checker releases.Checker) *forecast.Forecast {
	t.Helper()

	return runRefs(
		t,
		checker,
		refMain,
		releases.Ref{Name: refMain, Version: refMain},
		releases.Ref{Name: refMaster, Version: refMaster},
	)
}

func runRefs(
	t *testing.T,
	checker releases.Checker,
	baseline string,
	refs ...releases.Ref,
) *forecast.Forecast {
	t.Helper()

	client, _ := serve(t, chainFiles{pathA: {fileA: goFile("a")}}, 1000)

	got, err := forecast.Run(context.Background(), &forecast.Config{
		RPC:          rpcName,
		Paths:        []string{pathA},
		Checker:      checker,
		Source:       forecast.NewFetcher(client, t.TempDir(), 1),
		Workers:      1,
		FetchWorkers: 1,
		Log:          io.Discard,
		Baseline:     baseline,
		Refs:         refs,
	})
	if err != nil {
		t.Fatal(err)
	}

	return got
}

func TestADepRefusalNamesThePackageNotTheLocalDirectory(t *testing.T) {
	t.Parallel()

	refused := "dep C:\\work\\run\\src\\gno.land__p__demo__lib: lib.gno:1:1: bad"

	got := runRefused(t, refused)

	if reason := got.Realms[0].Results[0].Reason; reason != "dep gno.land/p/demo/lib: bad" {
		t.Fatalf("reason %q", reason)
	}
}

func TestReasonsStayOnePrintableLineWithinTheBoardsLimit(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("é", 150) + "\nsecond"

	got := runRefused(t, "\x00tab\there "+long)

	one := got.Realms[0].Results[0].Reason
	if len(one) > forecast.MaxReason || strings.ContainsAny(one, "\n\t\x00") ||
		!strings.Contains(one, "tab here") {
		t.Fatalf("reason %q (%d bytes)", one, len(one))
	}
}

// resolveFiles puts the files on a fake chain and resolves the realm's imports against empty examples.
func resolveFiles(t *testing.T, files chainFiles) (releases.Deps, error) {
	t.Helper()

	client, _ := serve(t, files, 1000)

	return resolveWith(t, client)
}

func resolveWith(t *testing.T, client *forecast.Client) (releases.Deps, error) {
	t.Helper()

	f := forecast.NewFetcher(client, t.TempDir(), 2)

	realm, err := f.Package(context.Background(), realmPath)
	if err != nil {
		t.Fatal(err)
	}

	deps, err := f.Resolve(context.Background(), realm, t.TempDir())
	if err != nil {
		return deps, fmt.Errorf("resolve: %w", err)
	}

	return deps, nil
}

func TestResolveKeepsTestOnlyImportsOutOfTheDeploy(t *testing.T) {
	t.Parallel()

	got, err := resolveFiles(t, chainFiles{
		realmPath: {
			fileShop:     goFile("shop", libPath),
			fileShopTest: goFile("shop_test", basePath),
		},
		libPath:  {fileLib: goFile("lib")},
		basePath: {fileBase: goFile("base")},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(got.Deploy) != 1 || !strings.HasSuffix(got.Deploy[0], "gno.land__p__demo__lib") ||
		len(got.TestOnly) != 1 || !strings.HasSuffix(got.TestOnly[0], "gno.land__p__demo__base") ||
		len(got.TestOnlyMissing) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestResolveOfAMissingTestOnlyImportListsItAndIsNotAnError(t *testing.T) {
	t.Parallel()

	got, err := resolveFiles(t, chainFiles{realmPath: {
		fileShop:                goFile("shop"),
		"z_broken_filetest.gno": goFile("main", basePath),
	}})
	if err != nil {
		t.Fatalf("resolve failed: %v", err)
	}

	if !slices.Equal(got.TestOnlyMissing, []string{basePath}) || len(got.Deploy) != 0 {
		t.Fatalf("got %+v", got)
	}
}

// flaky answers HTTP 400 for the first fails queries about the package that holds bad, then like the fake chain.
type flaky struct {
	chain *fakeChain
	bad   string
	fails int
	mu    sync.Mutex
}

func (f *flaky) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := readQuery(r)

	f.mu.Lock()
	fail := strings.HasPrefix(q.data, f.bad) && f.fails > 0

	if fail {
		f.fails--
	}

	f.mu.Unlock()

	if fail {
		http.Error(w, "busy", http.StatusBadRequest)

		return
	}

	r.Body = io.NopCloser(strings.NewReader(string(q.body)))
	f.chain.ServeHTTP(w, r)
}

func serveFlaky(t *testing.T, files chainFiles, bad string, fails int) *forecast.Client {
	t.Helper()

	srv := httptest.NewServer(&flaky{
		chain: &fakeChain{files: files, limit: 1000, mu: sync.Mutex{}, count: 0},
		bad:   bad, fails: fails, mu: sync.Mutex{},
	})
	t.Cleanup(srv.Close)

	c := forecast.NewClient(srv.URL)
	c.Wait = 0

	return c
}

func TestResolveOfAFailedTestOnlyFetchIsAnErrorNotTestsNotRun(t *testing.T) {
	t.Parallel()

	client := serveFlaky(t, chainFiles{
		realmPath: {fileShop: goFile("shop"), fileShopTest: goFile("shop_test", basePath)},
		basePath:  {fileBase: goFile("base")},
	}, basePath, 1000)

	_, err := resolveWith(t, client)
	if !errors.Is(err, forecast.ErrFetch) || errors.Is(err, forecast.ErrNotAvailable) {
		t.Fatalf("got %v", err)
	}
}

func TestAFailedFetchIsTriedAgainOnTheNextAskButAMissingPackageIsNot(t *testing.T) {
	t.Parallel()

	client := serveFlaky(t, chainFiles{basePath: {fileBase: goFile("base")}}, basePath, 1)
	f := forecast.NewFetcher(client, t.TempDir(), 1)

	_, err := f.Package(context.Background(), basePath)
	if err == nil {
		t.Fatal("the first ask should fail")
	}

	_, err = f.Package(context.Background(), basePath)
	if err != nil {
		t.Fatalf("the second ask should fetch again: %v", err)
	}
}

func TestTestsThatCouldNotRunAreReportedWithTheReason(t *testing.T) {
	t.Parallel()

	got := runChecker(t, &constant{res: releases.Result{
		Tests: releases.TestsNotRun,
		Notes: "test import gno.land/p/x is not on the chain",
	}, err: nil})

	res := got.Realms[0].Results[0]
	if res.Status != forecast.StatusOK ||
		!strings.Contains(res.Reason, "tests not run: test import gno.land/p/x") {
		t.Fatalf("result %+v", res)
	}
}

var errBare = errors.New("gno test: exit status 1\ngno: downloading x\nrealm.gno:3:1: undefined: y")

func TestABareExitReasonCarriesTheFirstUsefulOutputLine(t *testing.T) {
	t.Parallel()

	res := runChecker(t, &constant{res: releases.Result{}, err: errBare}).Realms[0].Results[0]
	if res.Status != forecast.StatusError || res.Reason != "gno test: realm.gno:3:1: undefined: y" {
		t.Fatalf("result %+v", res)
	}
}

func TestHeadlineCountsCheckedBrokenAndUncheckedPerRef(t *testing.T) {
	t.Parallel()

	got := runScripted(t)
	head := got.Headline()

	for _, want := range []string{
		"v1.8.1: checked 4, broken 0, could not check 2",
		"master: checked 3, broken 2, could not check 3",
		"total",
	} {
		if !strings.Contains(head, want) {
			t.Errorf("headline lacks %q:\n%s", want, head)
		}
	}

	if len(got.Unchecked()) != 3 || got.Total(refMaster) != "3" {
		t.Fatalf("unchecked %+v", got.Unchecked())
	}
}

func TestReasonsDropTheFilePositionAndCutAtAWordBoundary(t *testing.T) {
	t.Parallel()

	long := "gno.land/r/demo/x/x.gno:9:7: " + strings.Repeat("word ", 60)
	got := runRefused(t, long).Realms[0].Results[0].Reason

	if strings.Contains(got, "x.gno") || len(got) > forecast.MaxReason ||
		!strings.HasSuffix(got, "word...") {
		t.Fatalf("reason %q", got)
	}

	fromDep := "dep C:\\w\\gno.land__p__demo__lib: gno.land/p/demo/lib/lib.gno:206:2: `cur` is a keyword"
	if got = runRefused(t, fromDep).Realms[0].Results[0].Reason; got != "dep gno.land/p/demo/lib: `cur` is a keyword" {
		t.Fatalf("reason %q", got)
	}
}

func TestACutReasonKeepsMostOfItsTextAndEndsWithTheCutMark(t *testing.T) {
	t.Parallel()

	long := "a " + strings.Repeat("x", 300)
	got := runRefused(t, long).Realms[0].Results[0].Reason

	if len(got) != forecast.MaxReason || !strings.HasSuffix(got, "...") ||
		!strings.HasPrefix(got, "a xxx") {
		t.Fatalf("reason %q (%d bytes)", got, len(got))
	}

	multi := strings.Repeat("é", 150)
	got = runRefused(t, multi).Realms[0].Results[0].Reason

	if len(got) > forecast.MaxReason || !strings.HasSuffix(got, "é...") || !utf8.ValidString(got) {
		t.Fatalf("reason %q (%d bytes)", got, len(got))
	}

	exact := strings.Repeat("y", forecast.MaxReason)
	if got = runRefused(t, exact).Realms[0].Results[0].Reason; got != exact {
		t.Fatalf("an exact fit was cut: %q", got)
	}
}

func TestLocalPathsWithSpacesNeverReachAReason(t *testing.T) {
	t.Parallel()

	for _, in := range []string{
		"dep C:\\Users\\Some One\\out\\src\\gno.land__p__demo__lib: lib.gno:1:1: bad",
		"C:\\Users\\Some One\\out\\src\\gno.land__r__demo__x\\x.gno:3:1: bad",
		"open C:\\Users\\Some One\\AppData\\Local\\doppelgopher\\gno\\y.gno: bad",
	} {
		got := runRefused(t, in).Realms[0].Results[0].Reason
		if strings.Contains(got, "Some") || strings.Contains(got, "C:") ||
			!strings.Contains(got, "bad") {
			t.Errorf("%q gave %q", in, got)
		}
	}
}

func TestAPackagePathWithBackslashesIsWrittenWithSlashes(t *testing.T) {
	t.Parallel()

	in := "gno.land\\r\\g1abc\\cribb:0: runtime error: x\\y"
	got := runRefused(t, in).Realms[0].Results[0].Reason

	if want := "gno.land/r/g1abc/cribb:0: runtime error: x\\y"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestTestsPartlyRunAreCountedAndListedWithTheReason(t *testing.T) {
	t.Parallel()

	got := runChecker(t, &constant{res: releases.Result{
		Tests:   releases.TestsPass,
		Skipped: "2 test files need gno.land/p/x, which is not on the chain",
	}, err: nil})

	res := got.Realms[0].Results[0]
	if res.Status != forecast.StatusOK || !strings.Contains(res.Partial, "gno.land/p/x") ||
		len(got.PartlyRun()) != 1 {
		t.Fatalf("result %+v", res)
	}

	md := got.Markdown()
	for _, want := range []string{"## Tests partly run", "gno.land/p/x, which is not on the chain"} {
		if !strings.Contains(md, want) {
			t.Errorf("summary lacks %q:\n%s", want, md)
		}
	}

	if !strings.Contains(got.Headline(), "tests partly run 1") {
		t.Errorf("headline lacks the count:\n%s", got.Headline())
	}
}

// byRef answers with the result for the ref's name.
type byRef map[string]releases.Result

func (b byRef) Check(
	_ string,
	ref releases.Ref,
) (releases.Result, error) {
	return b[ref.Name], nil
}

func TestARealmTheBaselineRefusesIsNotCheckedAtAnyRefAndNeverCounted(t *testing.T) {
	t.Parallel()

	refused := releases.Result{
		Refused: "VM panic: implementation is not initialized",
		Tests:   releases.TestsNotRun,
	}
	got := runTwoRefs(t, byRef{refMain: refused, refMaster: refused})

	if got.Skipped() != 1 || got.Checked(refMain) != 0 || got.Checked(refMaster) != 0 ||
		len(got.Breaks("")) != 0 {
		t.Fatalf("skipped %d, checked %d and %d, breaks %v",
			got.Skipped(), got.Checked(refMain), got.Checked(refMaster), got.Breaks(""))
	}

	unchecked := got.Unchecked()
	if len(unchecked) != 1 || unchecked[0].Ref != "" ||
		!strings.Contains(unchecked[0].Reason, "implementation is not initialized") ||
		!strings.Contains(unchecked[0].Reason, refMain) {
		t.Fatalf("unchecked %+v", unchecked)
	}
}

func TestABaselineRefusalNamesALaterBreakForAnotherReason(t *testing.T) {
	t.Parallel()

	got := runTwoRefs(t, byRef{
		refMain: {
			Refused: "VM panic: implementation is not initialized", Tests: releases.TestsNotRun,
		},
		refMaster: {
			Refused: shadowReason, Tests: releases.TestsNotRun,
		},
	})

	unchecked := got.Unchecked()
	if len(got.Breaks("")) != 0 || len(unchecked) != 1 ||
		!strings.Contains(unchecked[0].Reason, shadowReason) ||
		!strings.Contains(unchecked[0].Reason, refMaster) {
		t.Fatalf("breaks %v, unchecked %+v", got.Breaks(""), unchecked)
	}
}

func TestLatestBlockRetriesATooManyRequestsAnswer(t *testing.T) {
	t.Parallel()

	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(http.StatusTooManyRequests)

			return
		}

		_, _ = io.WriteString(
			w,
			`{"result":{"sync_info":{"latest_block_height":"5","latest_block_time":"2026-12-01T10:20:30Z"}}}`,
		)
	}))
	t.Cleanup(srv.Close)

	client := forecast.NewClient(srv.URL)
	client.Wait = time.Millisecond

	height, _, err := client.LatestBlock(context.Background())
	if err != nil || height != 5 {
		t.Fatalf("height %d, error %v after %d calls", height, err, calls)
	}
}

func TestARefusalOnlyAfterTheBaselineStillCountsAsABreak(t *testing.T) {
	t.Parallel()

	got := runTwoRefs(t, byRef{
		refMain:   {Tests: releases.TestsPass},
		refMaster: {Refused: "cur is a keyword", Tests: releases.TestsNotRun},
	})

	if got.Skipped() != 0 || len(got.Breaks(refMaster)) != 1 || got.Checked(refMaster) != 1 {
		t.Fatalf("skipped %d, breaks %v", got.Skipped(), got.Breaks(refMaster))
	}
}

const shadowReason = "builtin identifiers cannot be shadowed: address"

func TestARuleRefusalAtTheBaselineIsABreakAtEveryRefItFails(t *testing.T) {
	t.Parallel()

	rule := releases.Result{
		Refused: shadowReason, Tests: releases.TestsNotRun,
	}
	got := runTwoRefs(t, byRef{refMain: rule, refMaster: rule})

	if got.Skipped() != 0 || got.Checked(refMain) != 1 || got.Checked(refMaster) != 1 ||
		len(got.Breaks(refMain)) != 1 || len(got.Breaks(refMaster)) != 1 ||
		got.Breaks(refMain)[0].Kind != forecast.StatusRefused ||
		got.Breaks(refMain)[0].Reason != shadowReason {
		t.Fatalf("skipped %d, breaks %v", got.Skipped(), got.Breaks(""))
	}
}

func TestADepRefusalAtTheBaselineStaysCouldNotCheck(t *testing.T) {
	t.Parallel()

	dep := releases.Result{
		Refused: "dep gno.land/r/x/lib: VM panic: implementation is not initialized",
	}
	got := runTwoRefs(t, byRef{refMain: dep, refMaster: dep})

	if got.Skipped() != 1 || len(got.Breaks("")) != 0 {
		t.Fatalf("skipped %d, breaks %v", got.Skipped(), got.Breaks(""))
	}
}

func TestATestFailureAtTheBaselineIsStillABreak(t *testing.T) {
	t.Parallel()

	fail := releases.Result{Tests: releases.TestsFail, FirstFailure: "TestBuy"}
	got := runTwoRefs(t, byRef{refMain: fail, refMaster: fail})

	if got.Skipped() != 0 || len(got.Breaks(refMain)) != 1 {
		t.Fatalf("skipped %d, breaks %v", got.Skipped(), got.Breaks(refMain))
	}
}

func TestAGasOnlyFiletestDiffPassesAndIsNotedInTheSummary(t *testing.T) {
	t.Parallel()

	gas := releases.Result{
		Tests:        releases.TestsFail,
		FirstFailure: "./z_a_filetest.gno",
		GasOnly:      true,
	}
	got := runTwoRefs(t, byRef{refMain: {Tests: releases.TestsPass}, refMaster: gas})

	res := got.Realms[0].Results[1]
	if res.Status != forecast.StatusOK || res.Broken() || got.Checked(refMaster) != 1 ||
		len(got.Breaks("")) != 0 || len(got.GasOnly()) != 1 {
		t.Fatalf("result %+v", res)
	}

	md := got.Markdown()
	for _, text := range []string{"gas golden differs only, counted as passing: 1", "z_a_filetest.gno"} {
		if !strings.Contains(md, text) {
			t.Errorf("summary lacks %q:\n%s", text, md)
		}
	}
}

func statusClient(t *testing.T, status string) *forecast.Client {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, status)
	}))
	t.Cleanup(srv.Close)

	return forecast.NewClient(srv.URL)
}

func TestLatestBlockReadsHeightAndTimeFromStatus(t *testing.T) {
	t.Parallel()

	client := statusClient(
		t,
		`{"result":{"sync_info":{"latest_block_height":"987","latest_block_time":"2026-12-01T10:20:30.5Z"}}}`,
	)

	height, at, err := client.LatestBlock(context.Background())
	if err != nil || height != 987 ||
		!at.Equal(time.Date(2026, time.December, 1, 10, 20, 30, 500000000, time.UTC)) {
		t.Fatalf("height %d, time %v, error %v", height, at, err)
	}
}

func TestLatestBlockRefusesAStatusWithoutABlock(t *testing.T) {
	t.Parallel()

	client := statusClient(t, `{"result":{"sync_info":{"latest_block_height":"0"}}}`)

	_, _, err := client.LatestBlock(context.Background())
	if err == nil {
		t.Fatal("accepted a status with no block")
	}
}
