package persist

import "strings"

// Bucket ids. Each names a cause, never a seed.
const (
	idDeployError     = "realm-deploy-error"
	idForeignWrite    = "foreign-object-direct-write"
	idUnrealOneOp     = "unreal-object-single-op"
	idUnrealBatch     = "unreal-object-one-crossing-call"
	idUnrealOneTx     = "unreal-object-one-transaction"
	idOpFailure       = "unclassified-op-failure"
	idShapeFailure    = "unclassified-shape-failure"
	idSilentDiffer    = "silent-state-difference"
	idTimeout         = "timeout"
	issueUnrealObject = 5694
)

const (
	msgReadonly = "cannot directly modify readonly tainted object"
	msgUnreal   = "unexpected unreal object"
	msgNilDeref = "nil pointer dereference"
)

// finding is one bucket a case landed in, with the evidence that case gives for it.
type finding struct {
	id    string
	left  string
	right string
}

// classify turns the three shapes of one case into findings, at most one per bucket id.
// An operation that dereferences nil is the generator's own pattern and is not a finding.
func classify(res *caseResult) []finding {
	if res.deployErr != "" {
		return []finding{{idDeployError, "not run", res.deployErr}}
	}

	var out []finding

	seen := map[string]bool{}
	add := func(f finding) {
		if !seen[f.id] {
			seen[f.id] = true
			out = append(out, f)
		}
	}

	for _, f := range res.failures {
		if id := opFailureID(f.msg); id != "" {
			add(finding{id, "not run: the operation fails as a transaction of its own", f.msg})
		}
	}

	for _, f := range shapeFindings(res) {
		add(f)
	}

	return out
}

// shapeFindings are the differences between the one-transaction, many-transaction and crossing-call runs.
func shapeFindings(res *caseResult) []finding {
	var out []finding

	one, batch, many := res.one, res.batch, res.many

	switch {
	case one.err == "":
	case strings.Contains(one.err, msgUnreal):
		out = append(out, finding{idUnrealOneTx, one.String(), many.String()})
	default:
		out = append(out, finding{idShapeFailure, one.String(), many.String()})
	}

	if batch.err != "" {
		out = append(out, batchFailure(res))
	}

	for _, shape := range []shapeResult{one, batch} {
		if shape.err == "" && many.err == "" && !shape.agreesWith(many) {
			out = append(out, finding{idSilentDiffer, shape.String(), many.String()})
		}
	}

	return out
}

// batchFailure names why the crossing-call run failed. An unreal object that the one-transaction run also hit
// is already reported for that run.
func batchFailure(res *caseResult) finding {
	switch {
	case !strings.Contains(res.batch.err, msgUnreal):
		return finding{idShapeFailure, res.batch.String(), res.many.String()}
	case res.one.err == "":
		return finding{idUnrealBatch, res.batch.String(), res.many.String()}
	default:
		return finding{idUnrealOneTx, res.batch.String(), res.many.String()}
	}
}

// opFailureID names the cause of an operation that failed on its own, or "" for the generator's own nil dereference.
func opFailureID(msg string) string {
	switch {
	case strings.Contains(msg, msgReadonly):
		return idForeignWrite
	case strings.Contains(msg, msgUnreal):
		return idUnrealOneOp
	case strings.Contains(msg, msgNilDeref):
		return ""
	default:
		return idOpFailure
	}
}

// agreesWith reports whether both dumps of r equal the first dump of the many-transaction run.
func (r shapeResult) agreesWith(many shapeResult) bool {
	return r.dump[0] == many.dump[0] && r.dump[1] == many.dump[0] && many.dump[1] == many.dump[0]
}

// intended and known are the two checked-in lists. A bucket id on neither is new.
var (
	intended = map[string]bool{idForeignWrite: true}
	known    = map[string]int{idUnrealOneOp: issueUnrealObject}
)

// titles says in one line what each bucket id means.
var titles = map[string]string{
	idDeployError:  "The generated realm failed to deploy",
	idForeignWrite: "A realm may not write directly to an object owned by another realm",
	idOpFailure:    "An operation failed on its own with an error that is on neither list",
	idUnrealOneOp:  "Unexpected unreal object when one operation passes a fresh aliased object to another realm",
	idUnrealBatch:  "Unexpected unreal object only when the operations run inside one crossing call",
	idUnrealOneTx:  "Unexpected unreal object when the operations run as one transaction",
	idShapeFailure: "The operations failed as one transaction or one crossing call with an error that is on neither list",
	idSilentDiffer: "The final state differs between one transaction, many transactions and one crossing call",
	idTimeout:      "The case did not finish in time",
}
