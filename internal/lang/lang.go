package lang

import (
	"context"
	"debug/buildinfo"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Aureliolo/doppelgopher/internal/reduce"
	"github.com/Aureliolo/doppelgopher/internal/report"
)

const maxSummary = 600

// Config describes one lang run.
type Config struct {
	Gno     string // path to the gno binary
	GnoRoot string // GNOROOT for that binary
	Ref     string // release tag or branch of the binary
	Commit  string // 40-hex commit of the binary
	Cases   int
	Seed    int64
	Workers int
	Timeout time.Duration
	TempDir string // where the private work dir goes, empty for the OS temp dir
}

var errConfig = errors.New("bad lang config")

// BinaryCommit reads the commit a Go binary was built from.
func BinaryCommit(path string) (string, error) {
	info, err := buildinfo.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read build info of %s: %w", path, err)
	}

	for _, s := range info.Settings {
		if s.Key == "vcs.revision" {
			return s.Value, nil
		}
	}

	return "", fmt.Errorf(
		"%w: %s carries no vcs.revision, pass the commit explicitly",
		errConfig,
		path,
	)
}

// bucket collects the cases that share one id.
type bucket struct {
	id    string
	count int
	first int
}

// Run generates the cases, runs each under Go and Gno, buckets the differences and reduces each bucket's example.
func Run(ctx context.Context, cfg *Config) (*report.Report, error) {
	if cfg.Cases <= 0 || cfg.Workers <= 0 || cfg.Gno == "" || cfg.Ref == "" || cfg.GnoRoot == "" {
		return nil, fmt.Errorf(
			"%w: need cases and workers above 0, a gno binary, its GNOROOT and a ref",
			errConfig,
		)
	}

	run, err := newRunner(ctx, cfg)
	if err != nil {
		return nil, err
	}
	defer run.close()

	ids := make([][]string, cfg.Cases)
	forEach(cfg.Cases, cfg.Workers, func(i int) {
		ids[i] = run.classify(ctx, Case(cfg.Seed, i))
	})

	buckets := collect(ids)
	examples := make([]report.Example, len(buckets))
	forEach(len(buckets), cfg.Workers, func(i int) {
		examples[i] = run.example(ctx, buckets[i].id, Case(cfg.Seed, buckets[i].first))
	})

	err = ctx.Err()
	if err != nil {
		return nil, fmt.Errorf("run cancelled: %w", err)
	}

	out := make([]report.Bucket, len(buckets))
	for i, b := range buckets {
		j := Judge(b.id)
		out[i] = report.Bucket{
			ID:      b.id,
			Count:   b.count,
			Verdict: j.Verdict,
			Issue:   j.Issue,
			Title:   j.Title,
			Example: examples[i].Capped(),
		}
	}

	return &report.Report{
		Tool: report.Tool, Format: report.Format, Mode: "lang",
		Gno: report.Gno{Ref: cfg.Ref, Commit: cfg.Commit},
		Go:  run.goVersion, Seed: cfg.Seed, Cases: cfg.Cases, Buckets: out,
	}, nil
}

// collect counts the cases per id and remembers the first case of each, sorted by id.
func collect(ids [][]string) []bucket {
	byID := map[string]*bucket{}

	for i, caseIDs := range ids {
		for _, id := range caseIDs {
			b, ok := byID[id]
			if !ok {
				b = &bucket{id: id, first: i}
				byID[id] = b
			}

			b.count++
		}
	}

	out := make([]bucket, 0, len(byID))
	for _, b := range byID {
		out = append(out, *b)
	}

	slices.SortFunc(out, func(a, b bucket) int { return strings.Compare(a.id, b.id) })

	return out
}

// classify buckets one program. A program Gno rejects whole is blamed on the units it rejects alone,
// since the rejection message names none of them.
func (r *runner) classify(ctx context.Context, units []Unit) []string {
	ids := r.classifyAll(ctx, units)
	if !slices.ContainsFunc(goLogIDs, func(id string) bool { return slices.Contains(ids, id) }) {
		return ids
	}

	return dropSubnormalLogFaults(ids, units, func(u Unit) bool {
		return slices.Contains(r.classifyOne(ctx, u), u.Label)
	})
}

func (r *runner) classifyAll(ctx context.Context, units []Unit) []string {
	ids := Classify(r.execute(ctx, Render(units)))
	if !slices.Contains(ids, idRejected) {
		return ids
	}

	rejected := ids[:0:0]

	for _, u := range units {
		alone := len(units) == 1 || slices.Contains(r.classifyOne(ctx, u), idRejected)
		if alone {
			rejected = append(rejected, u.Label)
		}
	}

	if len(rejected) == 0 {
		return ids
	}

	for _, id := range ids {
		if id != idRejected {
			rejected = append(rejected, id)
		}
	}

	slices.Sort(rejected)

	return slices.Compact(rejected)
}

func (r *runner) classifyOne(ctx context.Context, u Unit) []string {
	return Classify(r.execute(ctx, Render([]Unit{u})))
}

// example cuts the units down while the program still lands in bucket id, then shows both outputs.
func (r *runner) example(ctx context.Context, id string, units []Unit) report.Example {
	if id != idTimeout {
		units = reduce.Slice(units, func(us []Unit) bool {
			return slices.Contains(r.classify(ctx, us), id)
		})
	}

	src := Render(units)
	o := r.execute(ctx, src)

	return report.Example{Program: Show(units), Left: summary(o.Go), Right: summary(o.Gno)}
}

// summary is the part of an output that matters: the checked lines and the panic line, else its head.
// It keeps the lines that name the difference. Go's "panic({0x..})" lines hold raw addresses that change per run.
func summary(o Output) string {
	var parts []string

	for l := range strings.Lines(o.Text) {
		l = strings.TrimRight(l, "\r\n")

		isPanic := strings.HasPrefix(l, "panic") && !strings.HasPrefix(l, "panic({")
		if strings.HasPrefix(l, "@") || isPanic {
			parts = append(parts, l)
		}
	}

	if len(parts) == 0 {
		parts = append(parts, strings.TrimSpace(o.Text))
	}

	if o.TimedOut {
		parts = append(parts, "(timed out)")
	}

	return truncate(strings.Join(parts, "\n"))
}

func truncate(s string) string {
	if len(s) <= maxSummary {
		return s
	}

	return strings.ToValidUTF8(s[:maxSummary], "") + "..."
}

// forEach calls fn for 0..n-1 on at most workers goroutines.
func forEach(n, workers int, fn func(i int)) {
	next := make(chan int)

	var wg sync.WaitGroup

	for range min(workers, n) {
		wg.Go(func() {
			for i := range next {
				fn(i)
			}
		})
	}

	for i := range n {
		next <- i
	}

	close(next)
	wg.Wait()
}
