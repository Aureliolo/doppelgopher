package forecast_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Aureliolo/doppelgopher/internal/forecast"
	"github.com/Aureliolo/doppelgopher/internal/releases"
)

const (
	pathA   = "gno.land/r/a"
	rpcName = "rpc"
)

const (
	realmPath = "gno.land/r/demo/shop"
	libPath   = "gno.land/p/demo/lib"
	basePath  = "gno.land/p/demo/base"
	exPath    = "gno.land/p/nt/ufmt/v0"
	refMaster = "master"
	refMain   = "v1.8.1"
	dirMode   = 0o700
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

func (c *fakeChain) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)

	var req queryBody

	_ = json.Unmarshal(body, &req)

	raw, _ := base64.StdEncoding.DecodeString(req.Params.Data)

	c.mu.Lock()
	c.count++
	c.mu.Unlock()

	answer := c.file(string(raw))
	if strings.HasPrefix(req.Params.Path, "vm/qpaths") {
		answer = baseAnswer{Error: nil, Data: c.paths(string(raw)), Log: ""}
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

	client, chain := serve(t, chainFiles{libPath: {"lib.gno": goFile("lib")}}, 1000)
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
			"shop.gno":      goFile("shop", libPath, exPath, "strings"),
			"shop_test.gno": goFile("shop_test", realmPath),
		},
		libPath:  {"lib.gno": goFile("lib", basePath, exPath)},
		basePath: {"base.gno": goFile("base")},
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

	deps, err := f.Resolve(context.Background(), realm, examples)
	if err != nil {
		t.Fatal(err)
	}

	names := make([]string, len(deps))
	for i, d := range deps {
		names[i] = filepath.Base(d)
	}

	want := []string{"gno.land__p__demo__base", "gno.land__p__demo__lib"}

	if !slices.Equal(names, want) {
		t.Fatalf("got %v, want %v", names, want)
	}
}

func TestResolveOfADepNotOnTheChainWrapsErrFetch(t *testing.T) {
	t.Parallel()

	client, _ := serve(t, chainFiles{realmPath: {"shop.gno": goFile("shop", libPath)}}, 1000)
	f := forecast.NewFetcher(client, t.TempDir(), 2)

	realm, err := f.Package(context.Background(), realmPath)
	if err != nil {
		t.Fatal(err)
	}

	_, err = f.Resolve(context.Background(), realm, t.TempDir())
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
		"master breaks 2 of 3 realms", "| gno.land/r/demo/refused | master | refused | cur is a keyword |", "## Skipped",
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

type constant struct{ res releases.Result }

func (c *constant) Check(string, releases.Ref) (releases.Result, error) { return c.res, nil }

func runRefused(t *testing.T, refused string) *forecast.Forecast {
	t.Helper()

	client, _ := serve(t, chainFiles{pathA: {"a.gno": goFile("a")}}, 1000)

	got, err := forecast.Run(context.Background(), &forecast.Config{
		RPC:          rpcName,
		Paths:        []string{pathA},
		Checker:      &constant{releases.Result{Refused: refused}},
		Source:       forecast.NewFetcher(client, t.TempDir(), 1),
		Workers:      1,
		FetchWorkers: 1,
		Log:          io.Discard,
		Refs:         []releases.Ref{{Name: refMaster, Version: refMaster}},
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

	if reason := got.Realms[0].Results[0].Reason; reason != "dep gno.land/p/demo/lib: lib.gno:1:1: bad" {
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
