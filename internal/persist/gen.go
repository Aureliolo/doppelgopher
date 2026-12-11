package persist

import (
	_ "embed" // the realm skeleton, sink realm and operation templates are data files
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
)

const (
	minOps       = 25
	extraOps     = 21
	minSequence  = 6
	extraSeq     = 35
	keyChoices   = 4
	valueChoices = 9
	indexChoices = 10
	motifEvery   = 8
	pkgToken     = "@PKG@"
)

// motif sends a reslice of a freshly grown global slice to another realm. Random sequences rarely line
// these three operations up, and a run of a few hundred cases has to meet them to see how a crossing call differs.
var motif = []string{
	"sl2 = append(sl2, $K, $K)",
	"if len(sl2) > 0 { sl2 = sl2[1:] }",
	"sink.PutSlice(cross(cur), sl2)",
}

var (
	//go:embed realm.gno
	realmSkeleton string
	//go:embed sink.gno
	sinkSkeleton string
	//go:embed ops.txt
	opTemplates string
)

// program is a realm of tangled package-level state, its operations and the order they run in.
type program struct {
	skeleton string
	ops      []string
	sequence []int
}

// generate builds the program for a seed. The same seed always gives the same program.
func generate(seed int64) program {
	templates := strings.Split(strings.TrimSpace(opTemplates), "\n")
	r := rand.New(rand.NewPCG(uint64(seed), 0)) //nolint:gosec // reproducible, not security

	ops := make([]string, len(motif)+minOps+r.IntN(extraOps))
	for i := range ops {
		var template string
		if i < len(motif) {
			template = motif[i]
		} else {
			template = templates[r.IntN(len(templates))]
		}

		ops[i] = fill(template, r)
	}

	sequence := make([]int, minSequence+r.IntN(extraSeq))
	for i := range sequence {
		sequence[i] = r.IntN(len(ops))
	}

	if r.IntN(motifEvery) == 0 {
		at := r.IntN(len(sequence) + 1)
		sequence = slices.Insert(sequence, at, motifSequence()...)
	}

	return program{skeleton: realmSkeleton, ops: ops, sequence: sequence}
}

// fill replaces the placeholders of one operation template with seeded choices.
func fill(template string, r *rand.Rand) string {
	keys := [keyChoices]string{"a", "b", "c", "d"}
	key2, key := keys[r.IntN(keyChoices)], keys[r.IntN(keyChoices)]
	value, index := 1+r.IntN(valueChoices), r.IntN(indexChoices)

	return strings.NewReplacer(
		"$KEY2", key2,
		"$KEY", key,
		"$K", strconv.Itoa(value),
		"$I", strconv.Itoa(index),
	).Replace(template)
}

// motifSequence is the motif operations, which sit at the front of every realm, in order.
func motifSequence() []int {
	seq := make([]int, len(motif))
	for i := range seq {
		seq[i] = i
	}

	return seq
}

// source is the realm text for one deployed copy of the program, named pkg.
func (p program) source(pkg string) string {
	var sb strings.Builder

	sb.WriteString(p.skeleton)

	for i, op := range p.ops {
		n := strconv.Itoa(i)
		sb.WriteString("\nfunc op" + n + "(cur realm) {\n\t" + op + "\n}\n")
		sb.WriteString("\nfunc Op" + n + "(cur realm) { op" + n + "(cur) }\n")
	}

	sb.WriteString("\nfunc runOp(cur realm, n int) {\n\tswitch n {\n")

	for i := range p.ops {
		n := strconv.Itoa(i)
		sb.WriteString("\tcase " + n + ":\n\t\top" + n + "(cur)\n")
	}

	sb.WriteString("\t}\n}\n\nfunc Batch(cur realm, seq string) {\n")
	sb.WriteString(
		"\tfor _, p := range strings.Split(seq, \",\") {\n\t\tn, _ := strconv.Atoi(p)\n\t\trunOp(cur, n)\n\t}\n}\n",
	)

	return strings.ReplaceAll(sb.String(), pkgToken, pkg)
}

func sinkSource(pkg string) string {
	return strings.ReplaceAll(sinkSkeleton, pkgToken, pkg)
}
