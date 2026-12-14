package persist

import (
	"bufio"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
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

	if r.out == "" {
		return "ok"
	}

	return "ok: " + r.out
}

// shapeOutcome is what one way of running the calls left behind. abortedAt is the 1-based call that aborted the
// one transaction and undid it, or 0.
type shapeOutcome struct {
	calls     []callResult
	render    string
	abortedAt int
}

// shapesRealm is the realm under test, deployed at a path named after its package.
type shapesRealm struct {
	path  string
	files []*std.MemFile
}

// CheckShapes deploys the realm in dir on two fresh chains and runs the calls once as a transaction each, and once as
// the MsgCall messages of a single transaction. It returns one line per difference, none when the shapes agree.
// Each dep directory is deployed before the realm, as Deploy does.
// When they agree the second result has one line per call with what it returned, and the Render text if any.
//
//nolint:revive,gocritic // the doc tells the two lists apart, and a struct would only wrap them
func CheckShapes(dir string, calls []Call, deps ...string) ([]string, []string, error) {
	tc, err := loadToolchain()
	if err != nil {
		return nil, nil, err
	}

	realm, err := readRealm(dir)
	if err != nil {
		return nil, nil, err
	}

	err = checkDeclared(realm.files, calls)
	if err != nil {
		return nil, nil, err
	}

	many, err := runShape(tc, realm, calls, deps, runMany)
	if err != nil {
		return nil, nil, err
	}

	one, err := runShape(tc, realm, calls, deps, runOne)
	if err != nil {
		return nil, nil, err
	}

	diffs := diffShapes(calls, many, one)
	if len(diffs) > 0 {
		return diffs, nil, nil
	}

	agreed := make([]string, 0, len(calls)+1)
	for i, call := range calls {
		agreed = append(agreed, fmt.Sprintf("call %d (%s): %s", i+1, call, one.calls[i]))
	}

	if one.render != "" {
		agreed = append(agreed, "Render after the last call: "+one.render)
	}

	return nil, agreed, nil
}

// checkDeclared refuses a call to a function the realm does not declare. It checks nothing when a file does not
// parse as Go, since the realm may then use syntax only Gno reads.
func checkDeclared(files []*std.MemFile, calls []Call) error {
	declared, ok := declaredFuncs(files)
	if !ok {
		return nil
	}

	for i, c := range calls {
		if !declared[c.Fn] {
			return fmt.Errorf("%w: call %d: %s is not declared by the realm", errCalls, i+1, c.Fn)
		}
	}

	return nil
}

// declaredFuncs names the plain functions of the realm's files, and is false when a file does not parse as Go.
func declaredFuncs(files []*std.MemFile) (map[string]bool, bool) {
	declared := map[string]bool{}
	fset := token.NewFileSet()

	for _, f := range files {
		if !strings.HasSuffix(f.Name, ".gno") {
			continue
		}

		parsed, err := parser.ParseFile(fset, f.Name, f.Body, parser.SkipObjectResolution)
		if err != nil {
			return nil, false
		}

		for _, d := range parsed.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil {
				declared[fn.Name.Name] = true
			}
		}
	}

	return declared, true
}

// readRealm reads the realm in dir. The keeper requires the last element of the path to be the package name.
func readRealm(dir string) (*shapesRealm, error) {
	_, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("realm directory: %w", err)
	}

	pkg, err := gnolang.ReadMemPackage(dir, "gno.land/r/own", gnolang.MPUserProd)
	if err != nil {
		return nil, fmt.Errorf("read realm: %w", err)
	}

	path := "gno.land/r/" + pkg.Name

	files := pkg.Files
	if !slices.ContainsFunc(files, func(f *std.MemFile) bool { return f.Name == modFile }) {
		files = append(files, &std.MemFile{Name: modFile, Body: gnolang.GenGnoModLatest(path)})
	}

	// The keeper refuses a package whose files are not sorted by name.
	slices.SortFunc(files, func(a, b *std.MemFile) int { return strings.Compare(a.Name, b.Name) })

	return &shapesRealm{path: path, files: files}, nil
}

func runShape(
	tc *toolchain,
	realm *shapesRealm,
	calls []Call,
	deps []string,
	run func(*chain, string, []Call) *shapeOutcome,
) (*shapeOutcome, error) {
	c, err := newChain(tc)
	if err != nil {
		return nil, err
	}

	deployed := map[string]bool{avlPath: true}

	err = c.deployDeps(tc.examplesDir, deps, deployed)
	if err != nil {
		return nil, fmt.Errorf("deploy dep: %w", err)
	}

	missing, err := c.deployImports(tc.examplesDir, realm.files, deployed)
	if err != nil {
		return nil, fmt.Errorf("deploy realm imports: %w", err)
	}

	err = c.deploy(realm.path, realm.files)
	if err != nil {
		if len(missing) > 0 {
			return nil, fmt.Errorf(
				"deploy realm: the linked Gno version's examples lack %s: %w",
				strings.Join(missing, ", "), err,
			)
		}

		return nil, fmt.Errorf("deploy realm: %w", err)
	}

	out := run(c, realm.path, calls)

	// A realm without Render has no text to show, so the query's error is left out.
	render, err := c.query(realm.path, `Render("")`)
	if err == nil {
		out.render = unquote(render)
	}

	return out, nil
}

func runMany(c *chain, path string, calls []Call) *shapeOutcome {
	results := make([]callResult, len(calls))

	for i, call := range calls {
		out, err := c.call(path, call.Fn, call.Args...)
		results[i] = resultOf(out, err)
	}

	return &shapeOutcome{calls: results}
}

// runOne runs every call as a message of one transaction. As on a real chain, the first failure aborts the
// transaction and undoes the whole of it, so the calls after it do not run.
func runOne(c *chain, path string, calls []Call) *shapeOutcome {
	var results []callResult

	_, err := c.tx(func(ctx sdk.Context) (string, error) {
		for _, call := range calls {
			out, err := c.keeper.Call(
				ctx,
				vm.NewMsgCall(c.caller, nil, path, call.Fn, call.Args),
			)
			if err != nil {
				results = append(results, resultOf("", err))

				return "", fmt.Errorf("call %s: %w", call.Fn, err)
			}

			results = append(results, resultOf(out, nil))
		}

		return "", nil
	})
	if err == nil {
		return &shapeOutcome{calls: results}
	}

	// A panic past the keeper, such as running out of gas, leaves no entry for the call that caused it.
	if len(results) < len(calls) && (len(results) == 0 || results[len(results)-1].err == "") {
		results = append(results, resultOf("", err))
	}

	abortedAt := len(results)

	for len(results) < len(calls) {
		results = append(
			results,
			callResult{err: "not run: an earlier call aborted the transaction"},
		)
	}

	return &shapeOutcome{calls: results, abortedAt: abortedAt}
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

	if one.abortedAt > 1 {
		diffs = append(diffs, fmt.Sprintf(
			"call %d (%s) aborted the one transaction, which undid the %d call(s) before it\n  %s",
			one.abortedAt, calls[one.abortedAt-1], one.abortedAt-1, one.calls[one.abortedAt-1],
		))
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
