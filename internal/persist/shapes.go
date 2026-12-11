package persist

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/gnolang/gno/gno.land/pkg/sdk/vm"
	"github.com/gnolang/gno/gnovm/pkg/gnolang"
	"github.com/gnolang/gno/tm2/pkg/sdk"
	"github.com/gnolang/gno/tm2/pkg/std"
)

const ownPath = "gno.land/r/own"

var errCalls = errors.New("bad calls file")

// Call is one MsgCall: a function of the realm and its arguments.
type Call struct {
	Fn   string
	Args []string
}

func (c Call) String() string {
	parts := make([]string, 1, 1+len(c.Args))

	parts[0] = c.Fn
	for _, a := range c.Args {
		parts = append(parts, strconv.Quote(a))
	}

	return strings.Join(parts, " ")
}

// ParseCalls reads one call per line: the function name, then its arguments split on spaces.
// An argument with spaces is in double quotes. A # outside quotes starts a comment.
func ParseCalls(r io.Reader) ([]Call, error) {
	var calls []Call

	sc := bufio.NewScanner(r)
	for n := 1; sc.Scan(); n++ {
		fields, err := splitLine(sc.Text())
		if err != nil {
			return nil, fmt.Errorf("%w: line %d: %w", errCalls, n, err)
		}

		if len(fields) == 0 {
			continue
		}

		if !isIdent(fields[0]) {
			return nil, fmt.Errorf("%w: line %d: %q is not a function name", errCalls, n, fields[0])
		}

		calls = append(calls, Call{Fn: fields[0], Args: fields[1:]})
	}

	err := sc.Err()
	if err != nil {
		return nil, fmt.Errorf("read calls: %w", err)
	}

	if len(calls) == 0 {
		return nil, fmt.Errorf("%w: no calls", errCalls)
	}

	return calls, nil
}

func splitLine(line string) ([]string, error) {
	var fields []string

	for {
		line = strings.TrimLeftFunc(line, unicode.IsSpace)
		if line == "" || line[0] == '#' {
			return fields, nil
		}

		if line[0] == '"' {
			quoted, err := strconv.QuotedPrefix(line)
			if err != nil {
				return nil, fmt.Errorf("bad quoted argument: %w", err)
			}

			text, err := strconv.Unquote(quoted)
			if err != nil {
				return nil, fmt.Errorf("bad quoted argument: %w", err)
			}

			fields = append(fields, text)
			line = line[len(quoted):]

			continue
		}

		end := strings.IndexFunc(line, unicode.IsSpace)
		if end < 0 {
			end = len(line)
		}

		fields = append(fields, line[:end])
		line = line[end:]
	}
}

func isIdent(s string) bool {
	for i, r := range s {
		if r != '_' && !unicode.IsLetter(r) && (i == 0 || !unicode.IsDigit(r)) {
			return false
		}
	}

	return s != ""
}

// callResult is what one call returned, or the first line of its panic or error.
type callResult struct {
	out string
	err string
}

func (r callResult) String() string {
	if r.err != "" {
		return "panic: " + r.err
	}

	return "ok: " + r.out
}

// shapeOutcome is what one way of running the calls left behind.
type shapeOutcome struct {
	calls  []callResult
	render string
}

// CheckShapes deploys the realm in dir on two fresh chains and runs the calls once as a transaction each, and once as
// the MsgCall messages of a single transaction. It returns one line per difference, none when the shapes agree.
func CheckShapes(dir string, calls []Call) ([]string, error) {
	tc, err := loadToolchain()
	if err != nil {
		return nil, err
	}

	files, err := ownFiles(dir)
	if err != nil {
		return nil, err
	}

	many, err := runShape(tc, files, calls, runMany)
	if err != nil {
		return nil, err
	}

	one, err := runShape(tc, files, calls, runOne)
	if err != nil {
		return nil, err
	}

	return diffShapes(calls, many, one), nil
}

func ownFiles(dir string) ([]*std.MemFile, error) {
	_, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("realm directory: %w", err)
	}

	pkg, err := gnolang.ReadMemPackage(dir, ownPath, gnolang.MPUserProd)
	if err != nil {
		return nil, fmt.Errorf("read realm: %w", err)
	}

	files := pkg.Files
	if !slices.ContainsFunc(files, func(f *std.MemFile) bool { return f.Name == modFile }) {
		files = append(files, &std.MemFile{Name: modFile, Body: gnolang.GenGnoModLatest(ownPath)})
	}

	// The keeper refuses a package whose files are not sorted by name.
	slices.SortFunc(files, func(a, b *std.MemFile) int { return strings.Compare(a.Name, b.Name) })

	return files, nil
}

func runShape(
	tc *toolchain,
	files []*std.MemFile,
	calls []Call,
	run func(*chain, []Call) []callResult,
) (*shapeOutcome, error) {
	c, err := newChain(tc)
	if err != nil {
		return nil, err
	}

	err = c.deploy(ownPath, files)
	if err != nil {
		return nil, fmt.Errorf("deploy realm: %w", err)
	}

	out := &shapeOutcome{calls: run(c, calls)}

	render, err := c.query(ownPath, `Render("")`)
	if err != nil {
		out.render = "query failed: " + firstLine(err)
	} else {
		out.render = unquote(render)
	}

	return out, nil
}

func runMany(c *chain, calls []Call) []callResult {
	results := make([]callResult, len(calls))

	for i, call := range calls {
		out, err := c.call(ownPath, call.Fn, call.Args...)
		results[i] = resultOf(out, err)
	}

	return results
}

// runOne runs every call as a message of one transaction. As on a real chain, the first failure aborts the
// transaction and undoes the whole of it, so the calls after it do not run.
func runOne(c *chain, calls []Call) []callResult {
	var results []callResult

	_, err := c.tx(func(ctx sdk.Context) (string, error) {
		for _, call := range calls {
			out, err := c.keeper.Call(
				ctx,
				vm.NewMsgCall(c.caller, nil, ownPath, call.Fn, call.Args),
			)
			if err != nil {
				results = append(results, resultOf("", err))

				return "", fmt.Errorf("call %s: %w", call.Fn, err)
			}

			results = append(results, resultOf(out, nil))
		}

		return "", nil
	})
	if err != nil && len(results) < len(calls) && results[len(results)-1].err == "" {
		results = append(results, resultOf("", err))
	}

	for len(results) < len(calls) {
		results = append(
			results,
			callResult{err: "not run: an earlier call aborted the transaction"},
		)
	}

	return results
}

func resultOf(out string, err error) callResult {
	if err != nil {
		return callResult{err: firstLine(err)}
	}

	return callResult{out: unquote(out)}
}

func diffShapes(calls []Call, many, one *shapeOutcome) []string {
	var diffs []string

	for i, call := range calls {
		if many.calls[i] != one.calls[i] {
			diffs = append(diffs, fmt.Sprintf(
				"call %d (%s) diverged\n  one transaction each: %s\n  one transaction:      %s",
				i+1, call, many.calls[i], one.calls[i],
			))
		}
	}

	if many.render != one.render {
		diffs = append(diffs, fmt.Sprintf(
			"Render after the last call diverged\n  one transaction each: %s\n  one transaction:      %s",
			many.render,
			one.render,
		))
	}

	return diffs
}
