// Package chain turns a run report into gnokey calls on the scoreboard realm and sends them.
package chain

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Aureliolo/doppelgopher/internal/report"
)

var errNoHash = errors.New("gnokey printed no transaction hash")

var hashLine = regexp.MustCompile(`(?m)^TX HASH:\s+(\S+)\s*$`)

// Call is one realm function call with its arguments as gnokey takes them.
type Call struct {
	Func string
	Args []string
}

// Target says where and as whom calls go out.
type Target struct {
	Gnokey    string
	Realm     string
	Remote    string
	ChainID   string
	Key       string
	Home      string
	GasFee    string
	GasWanted int64
}

// ListEntry is one line of the intended or known verdict list.
type ListEntry struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Link  string `json:"link"`
	Issue int    `json:"issue"`
}

// SubmitCall is the Submit call that stores report r. Buckets are encoded as "id:count;id:count".
func SubmitCall(r *report.Report) Call {
	parts := make([]string, len(r.Buckets))
	for i, b := range r.Buckets {
		parts[i] = b.ID + ":" + strconv.Itoa(b.Count)
	}

	return Call{Func: "Submit", Args: []string{
		r.Mode, r.Gno.Ref, r.Gno.Commit, r.Go,
		strconv.FormatInt(r.Seed, 10), strconv.Itoa(r.Cases), strings.Join(parts, ";"),
	}}
}

// ReadList reads a verdict list file.
func ReadList(path string) ([]ListEntry, error) {
	data, err := os.ReadFile(path) //nolint:gosec // the list path is an operator flag
	if err != nil {
		return nil, fmt.Errorf("read list: %w", err)
	}

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()

	var list []ListEntry

	err = dec.Decode(&list)
	if err != nil {
		return nil, fmt.Errorf("parse list %s: %w", path, err)
	}

	return list, nil
}

var noExample = report.Example{Program: "", Left: "", Right: ""}

// CatalogueCalls are the SetBucket calls for every listed bucket, then for every bucket of r
// (which may be nil), sorted by id. A bucket of r replaces the list entry of the same id, so
// its example is kept.
func CatalogueCalls(intended, known []ListEntry, r *report.Report) []Call {
	byID := map[string]Call{}

	for _, e := range intended {
		byID[e.ID] = setBucket(e.ID, e.Title, "intended", 0, noExample)
	}

	for _, e := range known {
		byID[e.ID] = setBucket(e.ID, e.Title, "known", e.Issue, noExample)
	}

	if r != nil {
		for _, b := range r.Buckets {
			byID[b.ID] = setBucket(b.ID, b.Title, b.Verdict, b.Issue, b.Example)
		}
	}

	ids := make([]string, 0, len(byID))
	for id := range byID {
		ids = append(ids, id)
	}

	slices.Sort(ids)

	calls := make([]Call, len(ids))
	for i, id := range ids {
		calls[i] = byID[id]
	}

	return calls
}

func setBucket(id, title, verdict string, issue int, ex report.Example) Call {
	return Call{Func: "SetBucket", Args: []string{
		id, title, verdict, strconv.Itoa(issue), ex.Program, ex.Left, ex.Right,
	}}
}

// Argv is the gnokey command line for c. The key password is read from stdin.
func (t *Target) Argv(c Call) []string {
	argv := []string{
		t.Gnokey, "maketx", "call",
		"-pkgpath", t.Realm, "-func", c.Func,
	}
	for _, a := range c.Args {
		argv = append(argv, "-args", a)
	}

	argv = append(argv,
		"-gas-fee", t.GasFee, "-gas-wanted", strconv.FormatInt(t.GasWanted, 10),
		"-broadcast", "-chainid", t.ChainID, "-remote", t.Remote,
		"-insecure-password-stdin",
	)
	if t.Home != "" {
		argv = append(argv, "-home", t.Home)
	}

	return append(argv, t.Key)
}

// Shell quotes argv as one POSIX shell command.
func Shell(argv []string) string {
	words := make([]string, len(argv))
	for i, a := range argv {
		words[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}

	return strings.Join(words, " ")
}

// Send runs c through gnokey, giving it password on stdin, and returns the transaction hash.
func (t *Target) Send(ctx context.Context, c Call, password string) (string, error) {
	argv := t.Argv(c)
	//nolint:gosec // the gnokey path is the operator's own flag
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Stdin = strings.NewReader(password + "\n")

	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("gnokey %s: %w\n%s", c.Func, err, out)
	}

	m := hashLine.FindSubmatch(out)
	if m == nil {
		return "", fmt.Errorf("%w:\n%s", errNoHash, out)
	}

	return string(m[1]), nil
}
