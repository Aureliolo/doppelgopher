package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Aureliolo/doppelgopher/internal/chain"
	"github.com/Aureliolo/doppelgopher/internal/forecast"
	"github.com/Aureliolo/doppelgopher/internal/releases"
)

const (
	defaultRPC      = "https://rpc.gno.land:443"
	defaultRealms   = "gno.land/r/"
	defaultRefs     = "v1.9.0,master"
	defaultFetchers = 6
	mainnetRef      = "v1.9.0"
	submitForecast  = "SubmitForecast"
	forecastFile    = "forecast.json"
	maxForecastRows = 5000
	forecastGas     = 200_000_000
	dirMode         = 0o700
	forecastFormat  = 1
)

var (
	errForecastInput = errors.New("cannot run the forecast")
	commitHex        = regexp.MustCompile("^[0-9a-f]{40}$")
)

// forecastFlags are the flags of forecast beside the chain's own.
type forecastFlags struct {
	forecastSetup

	summary string
	from    string
	merge   string
	submit  bool
}

func newForecastFlags(fs *flag.FlagSet) *forecastFlags {
	var o forecastFlags

	fs.StringVar(
		&o.rpc,
		"rpc",
		defaultRPC,
		"RPC address of the chain whose realms are read and checked (not the board, see -remote)",
	)
	fs.StringVar(
		&o.prefixes,
		"prefix",
		defaultRealms,
		"comma-separated path prefixes whose packages are checked",
	)
	fs.StringVar(
		&o.pathsFile,
		"paths",
		"",
		"file with one package path per line, instead of listing the chain",
	)
	fs.StringVar(&o.refs, "refs", defaultRefs, "comma-separated Gno refs")
	fs.StringVar(
		&o.out,
		"out",
		"forecast-out",
		"directory for forecast.json and the fetched sources",
	)
	fs.StringVar(&o.summary, "summary", "", "also write the summary as Markdown to this file")
	fs.StringVar(
		&o.from,
		"from",
		"",
		"use the forecast.json of an earlier run instead of running (only -summary, -submit and the chain flags apply)",
	)
	fs.StringVar(
		&o.merge,
		"merge",
		"",
		"comma-separated forecast.json files of runs over different realms, joined into -out instead of running",
	)
	fs.StringVar(
		&o.src,
		"src",
		".",
		"root of this repository, which the per-ref binaries are built from",
	)
	fs.BoolVar(
		&o.noCache,
		"no-cache",
		false,
		"build every ref afresh and keep nothing between runs",
	)
	fs.IntVar(&o.workers, "j", releases.MaxWorkers, "realms checked at once")
	fs.IntVar(&o.fetchWorkers, "fetch-j", defaultFetchers, "chain queries at once")
	fs.BoolVar(&o.submit, "submit", false,
		"send the results to the scoreboard realm (needs -realm, -remote, -chainid and -key)")

	return &o
}

// forecastChainFlags are the chain flags with the gas limit a forecast submit needs, which -gas-wanted still sets.
func forecastChainFlags(stderr io.Writer) (*flag.FlagSet, *chainFlags) {
	fs, c := newChainFlagsWithGas("forecast", stderr, forecastGas)

	// The shared usage says "(required)", which only holds for submit and catalogue.
	for name, usage := range map[string]string{
		"realm":   "package path of the scoreboard realm (needed with -submit)",
		"remote":  "RPC address of the chain the scoreboard realm is on (needed with -submit)",
		"chainid": "chain id of the scoreboard chain (needed with -submit)",
		"key":     "name of the key in the gnokey keybase (needed with -submit)",
	} {
		fs.Lookup(name).Usage = usage
	}

	return fs, c
}

// forecastCmd checks the realms deployed on a chain against Gno refs and says which ones break. Exit 0 when it ran.
func forecastCmd(args []string, stdout, stderr io.Writer) int {
	fs, c := forecastChainFlags(stderr)
	o := newForecastFlags(fs)

	if code, done := parseFlags(fs, args); done {
		return code
	}

	if o.submit && !c.complete() {
		say(stderr, "forecast -submit needs -realm, -remote, -chainid and -key")

		return exitUsage
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	result, err := obtainForecast(ctx, o, stderr)
	if err != nil {
		say(stderr, err.Error())

		return exitUsage
	}

	say(stdout, result.Headline())

	for _, line := range uncheckedLines(result) {
		say(stdout, line)
	}

	if !o.submit {
		return 0
	}

	return submitForecastResult(c, result, stdout, stderr)
}

// obtainForecast loads the file named by -from, else runs the forecast and writes its files.
func obtainForecast(
	ctx context.Context,
	o *forecastFlags,
	stderr io.Writer,
) (*forecast.Forecast, error) {
	if o.from != "" {
		return useForecastFile(o)
	}

	if o.merge != "" {
		return mergeForecasts(o)
	}

	if o.submit && !slices.Contains(strings.Split(o.refs, ","), mainnetRef) {
		o.refs = mainnetRef + "," + o.refs
	}

	result, err := runForecast(ctx, &o.forecastSetup, stderr)
	if err != nil {
		return nil, err
	}

	return result, writeForecast(result, o.out, o.summary)
}

// mergeForecasts joins the -merge files and writes the result.
func mergeForecasts(o *forecastFlags) (*forecast.Forecast, error) {
	var parts []*forecast.Forecast

	for name := range strings.SplitSeq(o.merge, ",") {
		part, err := loadForecast(name)
		if err != nil {
			return nil, err
		}

		parts = append(parts, part)
	}

	result, err := forecast.Merge(parts)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errForecastInput, err)
	}

	return result, writeForecast(result, o.out, o.summary)
}

// useForecastFile loads the -from file and writes the summary from it when asked.
func useForecastFile(o *forecastFlags) (*forecast.Forecast, error) {
	result, err := loadForecast(o.from)
	if err != nil {
		return nil, err
	}

	if o.submit && !slices.Contains(result.Refs, mainnetRef) {
		return nil, fmt.Errorf(
			"%w: %s has no %s result, which -submit needs",
			errForecastInput, o.from, mainnetRef,
		)
	}

	if o.summary == "" {
		return result, nil
	}

	err = os.WriteFile(o.summary, []byte(result.Markdown()), reportMode)
	if err != nil {
		return nil, fmt.Errorf("write summary: %w", err)
	}

	return result, nil
}

// loadForecast reads a forecast.json that writeForecast wrote.
func loadForecast(path string) (*forecast.Forecast, error) {
	data, err := os.ReadFile(path) //nolint:gosec // the operator's own flag
	if err != nil {
		return nil, fmt.Errorf("%w: read -from: %w", errForecastInput, err)
	}

	var f forecast.Forecast

	err = json.Unmarshal(data, &f)
	if err != nil {
		return nil, fmt.Errorf("%w: %s is not a forecast file: %w", errForecastInput, path, err)
	}

	if f.Tool != "doppelgopher" || f.Format != forecastFormat {
		return nil, fmt.Errorf(
			"%w: %s is tool %q format %d, want doppelgopher format %d",
			errForecastInput, path, f.Tool, f.Format, forecastFormat,
		)
	}

	return &f, nil
}

// uncheckedLines are the console lines for the realms that were not fully checked: first the ones that could not be
// checked, then the ones whose tests only partly ran.
func uncheckedLines(result *forecast.Forecast) []string {
	unchecked, partly := result.Unchecked(), result.PartlyRun()
	lines := make([]string, 0, len(unchecked)+len(partly))

	for _, u := range unchecked {
		lines = append(
			lines,
			fmt.Sprintf(
				"could not check %s at %s: %s",
				u.Path,
				cmp.Or(u.Ref, "all refs"),
				u.Reason,
			),
		)
	}

	for _, u := range partly {
		lines = append(lines, fmt.Sprintf("tests partly run %s at %s: %s", u.Path, u.Ref, u.Reason))
	}

	return lines
}

func submitForecastResult(c *chainFlags, result *forecast.Forecast, stdout, stderr io.Writer) int {
	calls, err := forecastCalls(result, stderr)
	if err != nil {
		say(stderr, err.Error())

		return exitFound
	}

	return c.dispatchByFirstArg(calls, stdout, stderr)
}

type forecastSetup struct {
	rpc, pathsFile, refs, out, src, prefixes string
	noCache                                  bool
	workers, fetchWorkers                    int
}

func runForecast(
	ctx context.Context,
	s *forecastSetup,
	progress io.Writer,
) (*forecast.Forecast, error) {
	err := checkSrc(s.src)
	if err != nil {
		return nil, err
	}

	src, err := filepath.Abs(s.src)
	if err != nil {
		return nil, fmt.Errorf("find repository: %w", err)
	}

	refs, err := refsFor(s.refs, src)
	if err != nil {
		return nil, err
	}

	client := forecast.NewClient(s.rpc)

	paths, err := realmPaths(ctx, client, s)
	if err != nil {
		return nil, err
	}

	cache, err := cacheDir(s.noCache)
	if err != nil {
		return nil, err
	}

	work, err := os.MkdirTemp("", "doppelgopher-forecast-")
	if err != nil {
		return nil, fmt.Errorf("make work directory: %w", err)
	}

	defer func() { _ = os.RemoveAll(work) }()

	fetcher := forecast.NewFetcher(client, filepath.Join(s.out, "src"), s.fetchWorkers)

	base := &releases.Builder{Src: src, Work: work, CacheDir: cache}

	builder, err := newBuilder(ctx, client, fetcher, base, refs)
	if err != nil {
		return nil, err
	}

	say(progress, fmt.Sprintf("%d realms, refs %s", len(paths), s.refs))

	return forecast.Run(ctx, &forecast.Config{ //nolint:wrapcheck // Run names its own failures
		RPC:          s.rpc,
		Paths:        paths,
		Refs:         refs,
		Checker:      builder,
		Source:       fetcher,
		Baseline:     mainnetRef,
		Workers:      s.workers,
		FetchWorkers: s.fetchWorkers,
		Log:          progress,
	})
}

// newBuilder sets what a forecast needs on b: the fetcher for its deps and the chain's latest block, which the
// realms are deployed at. It builds every ref, so a missing one fails before any realm is checked.
func newBuilder(
	ctx context.Context,
	client *forecast.Client,
	fetcher *forecast.Fetcher,
	b *releases.Builder,
	refs []releases.Ref,
) (*releases.Builder, error) {
	var err error

	b.BlockHeight, b.BlockTime, err = client.LatestBlock(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errForecastInput, err)
	}

	b.Resolve = func(pkg, examples string) (releases.Deps, error) {
		return fetcher.Resolve(ctx, pkg, examples)
	}

	for _, ref := range refs {
		_, err = b.Cached(ref)
		if err != nil {
			return nil, err //nolint:wrapcheck // names the ref
		}
	}

	return b, nil
}

// realmPaths are the packages to check: the lines of -paths, else the chain's listing of each prefix.
func realmPaths(ctx context.Context, client *forecast.Client, s *forecastSetup) ([]string, error) {
	var (
		paths []string
		err   error
	)

	if s.pathsFile != "" {
		paths, err = readPathsFile(s.pathsFile)
	} else {
		paths, err = listPrefixes(ctx, client, strings.Split(s.prefixes, ","))
	}

	if err != nil {
		return nil, err
	}

	slices.Sort(paths)

	paths = slices.Compact(paths)
	if len(paths) == 0 {
		return nil, fmt.Errorf("%w: no packages to check", errForecastInput)
	}

	return paths, nil
}

func readPathsFile(name string) ([]string, error) {
	data, err := os.ReadFile(name) //nolint:gosec // the operator's own flag
	if err != nil {
		return nil, fmt.Errorf("%w: read -paths: %w", errForecastInput, err)
	}

	var paths []string

	for line := range strings.Lines(string(data)) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			paths = append(paths, line)
		}
	}

	return paths, nil
}

func listPrefixes(
	ctx context.Context,
	client *forecast.Client,
	prefixes []string,
) ([]string, error) {
	var paths []string

	for _, prefix := range prefixes {
		listed, err := client.ListPaths(ctx, prefix)
		if err != nil {
			return nil, fmt.Errorf("%w: list %s: %w", errForecastInput, prefix, err)
		}

		paths = append(paths, listed...)
	}

	return paths, nil
}

func writeForecast(f *forecast.Forecast, outDir, summary string) error {
	data, err := f.JSON()
	if err != nil {
		return err //nolint:wrapcheck // names itself
	}

	err = os.MkdirAll(outDir, dirMode)
	if err != nil {
		return fmt.Errorf("make -out directory: %w", err)
	}

	err = os.WriteFile(filepath.Join(outDir, forecastFile), data, reportMode)
	if err != nil {
		return fmt.Errorf("write forecast: %w", err)
	}

	if summary == "" {
		return nil
	}

	err = os.WriteFile(summary, []byte(f.Markdown()), reportMode)
	if err != nil {
		return fmt.Errorf("write summary: %w", err)
	}

	return nil
}

// forecastCalls is one SubmitForecast call for each ref, the ref mainnet runs first.
func forecastCalls(f *forecast.Forecast, stderr io.Writer) ([]chain.Call, error) {
	refs := slices.Clone(f.Refs)
	slices.SortStableFunc(refs, func(a, b string) int { return cmp.Compare(rank(a), rank(b)) })

	calls := make([]chain.Call, 0, len(refs))

	for _, ref := range refs {
		total := f.Checked(ref)
		if total < 1 || total > maxForecastRows {
			return nil, fmt.Errorf(
				"%w: %d realms checked at %s, the board takes 1 to %d",
				errForecastInput,
				total,
				ref,
				maxForecastRows,
			)
		}

		if !commitHex.MatchString(f.Commits[ref]) {
			return nil, fmt.Errorf("%w: no commit for %s", errForecastInput, ref)
		}

		if more := f.OverLimit(ref); more > 0 {
			say(
				stderr,
				fmt.Sprintf(
					"%s: %d breaks over the board's limit were left out of the list, the count is sent in full",
					ref,
					more,
				),
			)
		}

		calls = append(
			calls,
			chain.Call{
				Func: submitForecast,
				Args: []string{
					ref,
					f.Commits[ref],
					f.Total(ref),
					strconv.Itoa(len(f.Breaks(ref))),
					f.BreakLines(ref),
				},
			},
		)
	}

	return calls, nil
}

// rank puts the ref mainnet runs before the others.
func rank(ref string) int {
	if ref == mainnetRef {
		return 0
	}

	return 1
}
