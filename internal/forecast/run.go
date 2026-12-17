package forecast

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/Aureliolo/doppelgopher/internal/releases"
)

// Statuses of a realm at a ref.
const (
	StatusOK      = "ok"
	StatusRefused = "refused"
	StatusFail    = "fail"
	// StatusError is a check that could not run: the realm is neither known to work nor to break.
	StatusError = "error"
)

const (
	// MaxReason is the longest reason, in bytes, that the scoreboard takes.
	MaxReason = 200
	// cutMark ends a reason that was cut. minWordCut is how far into the reason a word boundary may cut it.
	cutMark    = "..."
	minWordCut = 150
)

// GasOnlyReason starts the reason of a check that passed but for the gas golden of a filetest.
const GasOnlyReason = "gas golden differs only"

// RefResult is what one ref says about one realm.
type RefResult struct {
	Ref    string `json:"ref"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
	// Partial says why the realm's tests only partly ran at this ref, empty when they all did.
	Partial string `json:"partial,omitempty"`
}

// Broken reports whether the realm is refused at the ref or a test fails there.
func (r RefResult) Broken() bool { return r.Status == StatusRefused || r.Status == StatusFail }

// Realm is one realm of the chain with its result at each ref.
// A realm that could not be checked is skipped, with the reason.
type Realm struct {
	Path    string      `json:"path"`
	Skipped string      `json:"skipped,omitempty"`
	Results []RefResult `json:"results,omitempty"`
}

// Forecast is the outcome of a run.
type Forecast struct {
	Tool    string            `json:"tool"`
	Format  int               `json:"format"`
	RPC     string            `json:"rpc"`
	Refs    []string          `json:"refs"`
	Commits map[string]string `json:"commits"`
	Realms  []Realm           `json:"realms"`
}

// Committer is a checker that knows the commit of a ref.
type Committer interface {
	Commit(ref releases.Ref) (string, error)
}

// Source gives the directory of a package of the chain.
type Source interface {
	Package(ctx context.Context, path string) (string, error)
}

// Config is what Run needs.
type Config struct {
	RPC     string
	Paths   []string
	Refs    []releases.Ref
	Checker releases.Checker
	Source  Source
	// Baseline is the ref the chain runs. A realm it refuses for a VM panic or a refused dependency was accepted by
	// the chain, so the sandbox lacks state and the realm is left out at every ref. A refusal by a language rule of the
	// realm's own source is a break like any other. Empty means no baseline.
	Baseline string
	// Workers is how many realms are checked at once, FetchWorkers how many are fetched at once.
	Workers      int
	FetchWorkers int
	// Log gets one line per realm.
	Log io.Writer
}

type ready struct {
	index int
	path  string
	dir   string
	err   error
}

// Run checks every path at every ref. A realm is fetched while others are checked.
func Run(ctx context.Context, cfg *Config) (*Forecast, error) {
	out := &Forecast{
		Tool:   "doppelgopher",
		Format: 1,
		RPC:    cfg.RPC,
		Refs: make(
			[]string,
			len(cfg.Refs),
		),
		Commits: map[string]string{},
		Realms:  make([]Realm, len(cfg.Paths)),
	}

	for i, ref := range cfg.Refs {
		out.Refs[i] = ref.Name

		c, ok := cfg.Checker.(Committer)
		if !ok {
			continue
		}

		commit, err := c.Commit(ref)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", ref.Name, err)
		}

		out.Commits[ref.Name] = commit
	}

	fetchedRealms := fetchAll(ctx, cfg)

	var (
		checkers sync.WaitGroup
		logMu    sync.Mutex
	)

	for range max(cfg.Workers, 1) {
		checkers.Go(func() {
			for r := range fetchedRealms {
				if ctx.Err() != nil {
					continue
				}

				out.Realms[r.index] = checkRealm(cfg, r)

				logMu.Lock()
				_, _ = fmt.Fprintln(cfg.Log, describe(out.Realms[r.index]))
				logMu.Unlock()
			}
		})
	}

	checkers.Wait()

	if ctx.Err() != nil {
		return nil, fmt.Errorf("forecast stopped: %w", ctx.Err())
	}

	slices.SortFunc(out.Realms, func(a, b Realm) int { return strings.Compare(a.Path, b.Path) })

	return out, nil
}

// fetchAll starts fetching every path and returns the channel the fetched realms arrive on, closed when all are in.
func fetchAll(ctx context.Context, cfg *Config) <-chan ready {
	queue := make(chan int)
	fetchedRealms := make(chan ready, len(cfg.Paths))

	var fetchers sync.WaitGroup

	for range max(cfg.FetchWorkers, 1) {
		fetchers.Go(func() {
			for i := range queue {
				dir, err := cfg.Source.Package(ctx, cfg.Paths[i])
				fetchedRealms <- ready{index: i, path: cfg.Paths[i], dir: dir, err: err}
			}
		})
	}

	go func() {
		defer close(queue)

		for i := range cfg.Paths {
			select {
			case queue <- i:
			case <-ctx.Done():
				return
			}
		}
	}()

	go func() {
		fetchers.Wait()
		close(fetchedRealms)
	}()

	return fetchedRealms
}

func describe(r Realm) string {
	if r.Skipped != "" {
		return r.Path + ": skipped, " + r.Skipped
	}

	parts := make([]string, len(r.Results))
	for i, res := range r.Results {
		parts[i] = res.Ref + " " + res.Status
		if res.Partial != "" {
			parts[i] += " (tests partly run)"
		}
	}

	return r.Path + ": " + strings.Join(parts, ", ")
}

// checkRealm runs the checker at each ref in turn. A package missing from the chain skips the realm.
func checkRealm(cfg *Config, r ready) Realm {
	realm := Realm{Path: r.path, Skipped: "", Results: nil}

	if r.err != nil {
		realm.Skipped = reasonLine(r.err.Error())

		return realm
	}

	for _, ref := range cfg.Refs {
		res, err := cfg.Checker.Check(r.dir, ref)

		switch {
		case errors.Is(err, ErrFetch):
			return Realm{Path: r.path, Skipped: reasonLine(err.Error()), Results: nil}
		case err != nil:
			realm.Results = append(
				realm.Results,
				RefResult{Ref: ref.Name, Status: StatusError, Reason: errorReason(err.Error())},
			)
		default:
			realm.Results = append(realm.Results, refResult(ref.Name, &res))
		}
	}

	if cfg.Baseline != "" {
		if base, ok := refusedBy(realm.Results, cfg.Baseline); ok && sandboxLimit(base.Reason) {
			return Realm{
				Path:    r.path,
				Skipped: reasonLine(baselineRefusal(base, realm.Results)),
				Results: nil,
			}
		}
	}

	return realm
}

func refusedBy(results []RefResult, ref string) (RefResult, bool) {
	for _, res := range results {
		if res.Ref == ref && res.Status == StatusRefused {
			return res, true
		}
	}

	return RefResult{}, false
}

// sandboxLimit reports whether a refusal at the baseline comes from the sandbox lacking chain state, a VM panic or a
// refused dependency, and not from a language rule in the realm's own source.
func sandboxLimit(reason string) bool {
	return strings.HasPrefix(reason, "VM panic") || strings.HasPrefix(reason, "dep ")
}

func baselineRefusal(base RefResult, results []RefResult) string {
	parts := []string{"refused at " + base.Ref + ", which the chain runs: " + base.Reason}

	for _, res := range results {
		if res.Ref != base.Ref && res.Broken() && res.Reason != base.Reason {
			parts = append(parts, "broken at "+res.Ref+" for another reason: "+res.Reason)
		}
	}

	return strings.Join(parts, "; ")
}

func refResult(ref string, res *releases.Result) RefResult {
	out := RefResult{Ref: ref, Status: StatusOK, Reason: "", Partial: ""}

	if res.Skipped != "" {
		out.Partial = reasonLine(res.Skipped)
	}

	switch {
	case res.Refused != "":
		out.Status, out.Reason = StatusRefused, reasonLine(
			filePosition.ReplaceAllString(
				depDir.ReplaceAllStringFunc(
					localPath.ReplaceAllString(res.Refused, ""),
					packagePath,
				),
				"$1",
			),
		)
	case res.Tests == releases.TestsNotRun:
		out.Reason = reasonLine("tests not run: " + res.Notes)
	case res.Tests == releases.TestsFail && res.GasOnly:
		out.Reason = reasonLine(GasOnlyReason + ": " + res.FirstFailure)
	case res.Tests == releases.TestsFail:
		out.Status, out.Reason = StatusFail, reasonLine(res.FirstFailure)

		first, _, _ := strings.Cut(strings.TrimSpace(res.Notes), "\n")

		if first = strings.TrimSpace(first); first != "" {
			out.Reason = reasonLine(res.FirstFailure + ": " + first)
		}
	default:
	}

	return out
}

// localPath is an absolute Windows path, up to and including its last directory, whatever spaces its names hold.
var localPath = regexp.MustCompile(`[A-Za-z]:[\\/](?:[^\\/:"<>|]+[\\/])+`)

// slashedPackage is a gno.land package path that a Windows run wrote with backslashes.
var slashedPackage = regexp.MustCompile(`gno\.land(?:\\[^\\\s:]+)+`)

// filePosition is the file and line of an error, at the start of a reason or after its dep prefix. The text after
// it says what is wrong, and the board shows the realm and the ref already.
var filePosition = regexp.MustCompile(`(^|dep \S+: )\S+\.gno:\d+(?::\d+)?: `)

// depDir is how the deploy names a dependency: by the directory it was fetched into.
var depDir = regexp.MustCompile(`dep (?:\S*[\\/])?gno\.land__\S+?:\s`)

// packagePath turns the fetched directory in a deploy's "dep DIR: " back into the package's path.
func packagePath(m string) string {
	_, name, _ := strings.Cut(m, "gno.land__")
	name = "gno.land__" + strings.TrimSuffix(strings.TrimSpace(name), ":")

	return "dep " + strings.ReplaceAll(name, pathJoin, "/") + ": "
}

// bareExit is a first line that only says a tool exited.
var bareExit = regexp.MustCompile(`^(.*?):? exit status \d+$`)

// errorReason is reasonLine of a tool's error, with the first useful line of the tool's output in place of a bare
// "exit status N".
func errorReason(s string) string {
	first, rest, _ := strings.Cut(strings.TrimSpace(s), "\n")

	m := bareExit.FindStringSubmatch(strings.TrimSpace(first))
	if m == nil {
		return reasonLine(s)
	}

	for line := range strings.Lines(rest) {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "gno: downloading") {
			return reasonLine(m[1] + ": " + line)
		}
	}

	return reasonLine(s)
}

// reasonLine is the first line of s, printable, without local paths, at most MaxReason bytes. A line that is cut ends
// in cutMark, inside the limit.
func reasonLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	line = localPath.ReplaceAllString(line, "")
	line = slashedPackage.ReplaceAllStringFunc(line, func(p string) string {
		return strings.ReplaceAll(p, "\\", "/")
	})

	line = strings.Map(func(r rune) rune {
		if r == utf8.RuneError || !unicode.IsPrint(r) {
			return ' '
		}

		return r
	}, line)

	line = strings.TrimSpace(line)
	if len(line) <= MaxReason {
		return line
	}

	cut := MaxReason - len(cutMark)
	for !utf8.RuneStart(line[cut]) {
		cut--
	}

	if space := strings.LastIndexByte(line[:cut], ' '); space >= minWordCut {
		cut = space
	}

	return strings.TrimSpace(line[:cut]) + cutMark
}

// Checked is how many realms were checked at ref, the ones whose check at it ran.
func (f *Forecast) Checked(ref string) int {
	n := 0

	for _, r := range f.Realms {
		for _, res := range r.Results {
			if res.Ref == ref && res.Status != StatusError {
				n++
			}
		}
	}

	return n
}

// Break is one realm that is refused or fails at a ref.
type Break struct {
	Path, Ref, Kind, Reason string
}

// Breaks lists the breaks at ref, or at every ref when ref is empty, by path.
func (f *Forecast) Breaks(ref string) []Break {
	var out []Break

	for _, refName := range f.Refs {
		if ref != "" && ref != refName {
			continue
		}

		for _, r := range f.Realms {
			for _, res := range r.Results {
				if res.Ref == refName && res.Broken() {
					out = append(
						out,
						Break{Path: r.Path, Ref: refName, Kind: res.Status, Reason: res.Reason},
					)
				}
			}
		}
	}

	return out
}

// PartlyRun lists the checks whose tests only partly ran, by path.
func (f *Forecast) PartlyRun() []Unchecked {
	var out []Unchecked

	for _, r := range f.Realms {
		for _, res := range r.Results {
			if res.Partial != "" {
				out = append(out, Unchecked{Path: r.Path, Ref: res.Ref, Reason: res.Partial})
			}
		}
	}

	return out
}

// GasOnly lists the checks that count as passing though a filetest's gas golden differs, by path.
func (f *Forecast) GasOnly() []Unchecked {
	var out []Unchecked

	for _, r := range f.Realms {
		for _, res := range r.Results {
			if res.Status == StatusOK && strings.HasPrefix(res.Reason, GasOnlyReason) {
				out = append(out, Unchecked{Path: r.Path, Ref: res.Ref, Reason: res.Reason})
			}
		}
	}

	return out
}

// Unchecked is a realm that could not be checked, at one ref or, when Ref is empty, at all of them.
type Unchecked struct {
	Path, Ref, Reason string
}

// Unchecked lists the realms that were skipped and the checks that ended in an error, by path.
func (f *Forecast) Unchecked() []Unchecked {
	var out []Unchecked

	for _, r := range f.Realms {
		if r.Skipped != "" {
			out = append(out, Unchecked{Path: r.Path, Ref: "", Reason: r.Skipped})
		}

		for _, res := range r.Results {
			if res.Status == StatusError {
				out = append(out, Unchecked{Path: r.Path, Ref: res.Ref, Reason: res.Reason})
			}
		}
	}

	return out
}

// Errors is how many checks at ref ended in an error.
func (f *Forecast) Errors(ref string) int {
	n := 0

	for _, r := range f.Realms {
		for _, res := range r.Results {
			if res.Ref == ref && res.Status == StatusError {
				n++
			}
		}
	}

	return n
}

// Skipped is how many realms could not be checked.
func (f *Forecast) Skipped() int {
	n := 0

	for _, r := range f.Realms {
		if r.Skipped != "" {
			n++
		}
	}

	return n
}
