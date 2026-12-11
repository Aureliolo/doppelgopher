package persist

import (
	"fmt"
	"strconv"
	"strings"
)

// The three ways the same operations run, each on its own copy of the realm.
const (
	shapeOne   = "ta" // one MsgRun transaction calling every operation
	shapeMany  = "tb" // one transaction per operation
	shapeBatch = "tc" // one MsgRun transaction with a single crossing Batch call
)

// shapeResult is what one way of running the operations left behind.
type shapeResult struct {
	err  string
	dump [2]string // the realm's Dump read inside the last transaction, then by a fresh query
}

// opFailure is an operation that failed as a transaction of its own.
type opFailure struct {
	op  int
	msg string
}

// caseResult is everything one program produced under the three shapes.
type caseResult struct {
	deployErr string
	failures  []opFailure
	one       shapeResult
	many      shapeResult
	batch     shapeResult
}

func realmPath(pkg string) string { return "gno.land/r/" + pkg }

// execute deploys three copies of the program and runs its operations the three ways.
// Operations that fail on their own are left out of the other two shapes, so all three do the same work.
func execute(c *chain, p program) *caseResult {
	for _, pkg := range []string{shapeOne, shapeMany, shapeBatch} {
		err := c.deployRealm(realmPath("s"+pkg), sinkSource(pkg))
		if err == nil {
			err = c.deployRealm(realmPath(pkg), p.source(pkg))
		}

		if err != nil {
			return &caseResult{deployErr: firstLine(err)}
		}
	}

	res := &caseResult{}
	res.many, res.failures = executeMany(c, p)
	res.one = executeOne(c, p.sequence, res.failures)
	res.batch = executeBatch(c, p.sequence, res.failures)

	return res
}

func executeMany(c *chain, p program) (shapeResult, []opFailure) {
	var failures []opFailure

	for i, op := range p.sequence {
		_, err := c.call(realmPath(shapeMany), "Op"+strconv.Itoa(op))
		if err != nil {
			failures = append(
				failures,
				opFailure{op: i, msg: "Op" + strconv.Itoa(op) + ": " + firstLine(err)},
			)
		}
	}

	dump, err := c.call(realmPath(shapeMany), "DumpC")

	return finish(c, shapeMany, dump, err), failures
}

// scriptFrame is the head, dump, closing brace and final newline around the op calls.
const scriptFrame = 4

func executeOne(c *chain, sequence []int, failures []opFailure) shapeResult {
	ops := survivors(sequence, failures)
	lines := make([]string, 1, len(ops)+scriptFrame)
	lines[0] = "package main\n\nimport pkg \"" + realmPath(
		shapeOne,
	) + "\"\n\nfunc main(cur realm) {"

	for _, op := range ops {
		lines = append(lines, "\tpkg.Op"+strconv.Itoa(op)+"(cross(cur))")
	}

	lines = append(lines, "\tprintln(pkg.DumpC(cross(cur)))", "}", "")

	dump, err := c.run(strings.Join(lines, "\n"))

	return finish(c, shapeOne, dump, err)
}

func executeBatch(c *chain, sequence []int, failures []opFailure) shapeResult {
	ops := survivors(sequence, failures)
	names := make([]string, len(ops))

	for i, op := range ops {
		names[i] = strconv.Itoa(op)
	}

	script := "package main\n\nimport pkg \"" + realmPath(
		shapeBatch,
	) + "\"\n\nfunc main(cur realm) {\n" +
		"\tpkg.Batch(cross(cur), \"" + strings.Join(
		names,
		",",
	) + "\")\n\tprintln(pkg.DumpC(cross(cur)))\n}\n"
	dump, err := c.run(script)

	return finish(c, shapeBatch, dump, err)
}

// survivors is the sequence without the positions whose operation failed on its own.
func survivors(sequence []int, failures []opFailure) []int {
	failed := make(map[int]bool, len(failures))
	for _, f := range failures {
		failed[f.op] = true
	}

	var kept []int

	for i, op := range sequence {
		if !failed[i] {
			kept = append(kept, op)
		}
	}

	return kept
}

// finish records the in-transaction dump, then reads the state back with a fresh query.
func finish(c *chain, pkg, dump string, err error) shapeResult {
	var res shapeResult

	if err != nil {
		res.err = firstLine(err)

		return res
	}

	res.dump[0] = unquote(dump)

	queried, err := c.query(realmPath(pkg), "Dump()")
	if err != nil {
		res.dump[1] = "query failed: " + firstLine(err)
	} else {
		res.dump[1] = unquote(queried)
	}

	return res
}

// unquote turns a call or query result of the form ("text" string) into text, and trims whitespace.
func unquote(s string) string {
	s = strings.TrimSpace(s)

	quoted, ok := strings.CutPrefix(s, "(")
	if !ok {
		return s
	}

	quoted, ok = strings.CutSuffix(quoted, " string)")
	if !ok {
		return s
	}

	text, err := strconv.Unquote(quoted)
	if err != nil {
		return s
	}

	return strings.TrimSpace(text)
}

func (r shapeResult) String() string {
	if r.err != "" {
		return "error: " + r.err
	}

	return fmt.Sprintf("in transaction:\n%s\nafter commit:\n%s", r.dump[0], r.dump[1])
}
