// Package persist runs the persist check: random realms with tangled package-level state run the same
// operations three ways inside an in-process Gno VM keeper, and the differences are put into buckets.
package persist

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Aureliolo/doppelgopher/internal/report"
)

// DefaultCaseTimeout is how long one case may run before it is reported as a timeout.
const DefaultCaseTimeout = 2 * time.Minute

// Options say what to run.
type Options struct {
	Cases       int
	Seed        int64
	Workers     int
	CaseTimeout time.Duration
}

var errOptions = errors.New("invalid options")

// caseOutcome is what one case contributes to the report.
type caseOutcome struct {
	findings []finding
	program  string
	prog     *program // nil when the case did not run
	failures []opFailure
	err      error
}

// Run runs Cases cases, case i from seed Seed+i, and returns the report. Workers only change how fast it runs.
func Run(opts Options) (*report.Report, error) {
	if opts.Cases <= 0 || opts.Workers <= 0 || opts.CaseTimeout <= 0 {
		return nil, fmt.Errorf(
			"%w: cases, workers and the case timeout must be positive",
			errOptions,
		)
	}

	tc, err := loadToolchain()
	if err != nil {
		return nil, err
	}

	outcomes := make([]caseOutcome, opts.Cases)
	jobs := make(chan int)

	var wg sync.WaitGroup

	for range min(opts.Workers, opts.Cases) {
		wg.Go(func() {
			for i := range jobs {
				seed := opts.Seed + int64(i)
				outcomes[i] = runWithTimeout(
					opts.CaseTimeout,
					func(stop *atomic.Bool) caseOutcome { return runCase(tc, seed, stop) },
					func() caseOutcome { return timedOut(seed, opts.CaseTimeout) },
				)
			}
		})
	}

	for i := range outcomes {
		jobs <- i
	}

	close(jobs)
	wg.Wait()

	buckets, err := collect(outcomes)
	if err != nil {
		return nil, err
	}

	shrinkExamples(tc, opts.Workers, outcomes, buckets)

	for i := range buckets {
		buckets[i].Example = buckets[i].Example.Capped()
	}

	return &report.Report{
		Tool:    report.Tool,
		Format:  report.Format,
		Mode:    "persist",
		Gno:     report.Gno{Ref: tc.ref, Commit: tc.commit},
		Seed:    opts.Seed,
		Cases:   opts.Cases,
		Buckets: buckets,
	}, nil
}

// runWithTimeout runs work and returns onTimeout() when it overruns limit. The overrunning work is told to stop and
// is waited for, so it never runs on beside the next case. The VM's gas limit bounds a call that cannot be told.
func runWithTimeout(
	limit time.Duration,
	work func(stop *atomic.Bool) caseOutcome,
	onTimeout func() caseOutcome,
) caseOutcome {
	var stop atomic.Bool

	done := make(chan caseOutcome, 1)

	go func() { done <- work(&stop) }()

	select {
	case out := <-done:
		return out
	case <-time.After(limit):
		stop.Store(true)
		<-done

		return onTimeout()
	}
}

func timedOut(seed int64, limit time.Duration) caseOutcome {
	return caseOutcome{
		findings: []finding{{idTimeout, "", fmt.Sprintf("no result after %s", limit)}},
		program:  programText(generate(seed), nil),
	}
}

func runCase(tc *toolchain, seed int64, stop *atomic.Bool) caseOutcome {
	c, err := newChain(tc)
	if err != nil {
		return caseOutcome{err: err}
	}

	p := generate(seed)
	res := execute(c, p, stop)

	return caseOutcome{
		findings: classify(res),
		program:  programText(p, res.failures),
		prog:     &p,
		failures: res.failures,
	}
}

// programText is the realm source and the operation order, which is all it takes to replay a case.
// When operations failed on their own, it also lists the operations that the other two shapes ran.
func programText(p program, failures []opFailure) string {
	text := p.source(shapeMany) + "\n// operations, in order: " + joinInts(p.sequence) + "\n"
	if kept := survivors(p.sequence, failures); len(kept) > 0 && len(failures) > 0 {
		text += "// run as one transaction and as one crossing call: " + joinInts(kept) + "\n"
	}

	return text
}

func joinInts(ns []int) string {
	parts := make([]string, len(ns))
	for i, n := range ns {
		parts[i] = strconv.Itoa(n)
	}

	return strings.Join(parts, ",")
}

// collect counts each bucket over the cases and keeps the example of the lowest-numbered case in it.
func collect(outcomes []caseOutcome) ([]report.Bucket, error) {
	byID := map[string]*report.Bucket{}

	for _, out := range outcomes {
		if out.err != nil {
			return nil, out.err
		}

		for _, f := range out.findings {
			b, ok := byID[f.id]
			if !ok {
				b = &report.Bucket{
					ID:      f.id,
					Verdict: verdictOf(f.id),
					Issue:   known[f.id],
					Title:   titles[f.id],
					Example: report.Example{Program: out.program, Left: f.left, Right: f.right},
				}
				byID[f.id] = b
			}

			b.Count++
		}
	}

	buckets := make([]report.Bucket, 0, len(byID))
	for _, b := range byID {
		buckets = append(buckets, *b)
	}

	slices.SortFunc(buckets, func(a, b report.Bucket) int { return strings.Compare(a.ID, b.ID) })

	return buckets, nil
}

func verdictOf(id string) string {
	switch {
	case intended[id]:
		return "intended"
	case known[id] != 0:
		return "known"
	default:
		return "new"
	}
}
