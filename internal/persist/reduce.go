package persist

import (
	"slices"
	"strings"
	"sync"

	"github.com/Aureliolo/doppelgopher/internal/report"
)

// maxTrials bounds the runs one example may cost to shrink.
const (
	maxTrials = 80
	halve     = 2
)

// noShrink are the buckets whose example is not a program that runs to a difference.
var noShrink = map[string]bool{idTimeout: true, idDeployError: true}

// shrinkExamples replaces each bucket's example by a smaller program that still lands in the bucket.
// A bucket whose example cannot be reproduced keeps the full case.
func shrinkExamples(tc *toolchain, workers int, outcomes []caseOutcome, buckets []report.Bucket) {
	var wg sync.WaitGroup

	slots := make(chan struct{}, max(workers, 1))

	for i := range buckets {
		b := &buckets[i]
		if noShrink[b.ID] {
			continue
		}

		o := firstOutcome(outcomes, b.ID)
		if o == nil || o.prog == nil {
			continue
		}

		wg.Go(func() {
			slots <- struct{}{}

			defer func() { <-slots }()

			if s := shrink(tc, *o.prog, b.ID); s != nil {
				b.Example = report.Example{
					Program: programText(s.prog, s.failures),
					Left:    s.f.left,
					Right:   s.f.right,
				}
			}
		})
	}

	wg.Wait()
}

func firstOutcome(outcomes []caseOutcome, id string) *caseOutcome {
	for i := range outcomes {
		if slices.ContainsFunc(outcomes[i].findings, func(f finding) bool { return f.id == id }) {
			return &outcomes[i]
		}
	}

	return nil
}

// shrunk is a smaller program, the finding it gives and the operations that failed on their own in it.
type shrunk struct {
	prog     program
	f        finding
	failures []opFailure
}

// shrinker runs trials of smaller programs against one bucket id.
type shrinker struct {
	tc     *toolchain
	id     string
	trials int
}

// try runs q and returns it with its evidence when it still fires the bucket, or nil.
func (s *shrinker) try(q program) *shrunk {
	if s.trials >= maxTrials {
		return nil
	}

	s.trials++

	return s.run(q)
}

// run is try without the limit on trials.
func (s *shrinker) run(q program) *shrunk {
	if len(q.sequence) == 0 {
		return nil
	}

	c, err := newChain(s.tc)
	if err != nil {
		return nil
	}

	res := execute(c, q, nil)
	for _, f := range classify(res) {
		if f.id == s.id {
			return &shrunk{prog: q, f: f, failures: res.failures}
		}
	}

	return nil
}

// shrink drops operations from the sequence in halving chunks, then the operations nothing calls any more, keeping
// every cut after which bucket id still fires. It is nil when the full program does not fire it.
func shrink(tc *toolchain, p program, id string) *shrunk {
	s := &shrinker{tc: tc, id: id}

	best := s.try(p)
	if best == nil {
		return nil
	}

	for chunk := len(p.sequence) / halve; chunk >= 1; chunk /= halve {
		for start := 0; start < len(best.prog.sequence); {
			cut := slices.Concat(
				best.prog.sequence[:start],
				best.prog.sequence[min(start+chunk, len(best.prog.sequence)):],
			)

			next := s.try(program{skeleton: p.skeleton, ops: p.ops, sequence: cut})
			if next != nil {
				best = next
			} else {
				start += chunk
			}
		}
	}

	if q := compact(best.prog); len(q.ops) < len(best.prog.ops) {
		if next := s.try(q); next != nil {
			best = next
		}
	}

	if q, ok := pruned(best.prog); ok {
		if next := s.run(q); next != nil {
			best = next
		}
	}

	return best
}

// pruned is p with the realm source cut down to what its operations reach.
func pruned(p program) (program, bool) {
	text, err := pruneSource(p.source(pruneName))
	if err != nil {
		return p, false
	}

	p.skeleton = strings.ReplaceAll(text, pruneName, pkgToken)
	p.ops = nil

	return p, true
}

// compact keeps only the operations the sequence calls, renumbered in order of first use.
func compact(p program) program {
	index := map[int]int{}

	var ops []string

	sequence := make([]int, len(p.sequence))

	for i, op := range p.sequence {
		n, seen := index[op]
		if !seen {
			n = len(ops)
			index[op] = n
			ops = append(ops, p.ops[op])
		}

		sequence[i] = n
	}

	return program{skeleton: p.skeleton, ops: ops, sequence: sequence}
}
