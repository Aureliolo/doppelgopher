// Package chain turns a run report into gnokey calls on the scoreboard realm and sends them.
package chain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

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
	// Log, when set, gets one line per retry saying why.
	Log io.Writer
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
func ReadList(path string) ([]report.ListEntry, error) {
	data, err := os.ReadFile(path) //nolint:gosec // the list path is an operator flag
	if err != nil {
		return nil, fmt.Errorf("read list: %w", err)
	}

	list, err := report.ParseList(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	return list, nil
}

var noExample = report.Example{Program: "", Left: "", Right: ""}

// CatalogueCalls are the SetBucket calls for every listed bucket, then for every bucket of the
// reports (nil ones are skipped), sorted by id and one call per id. A bucket of a report replaces the
// list entry of the same id, and a later report replaces an earlier one, so its example is kept.
func CatalogueCalls(intended, known []report.ListEntry, reports ...*report.Report) []Call {
	byID := map[string]Call{}

	for _, e := range intended {
		byID[e.ID] = setBucket(e.ID, e.Title, "intended", 0, noExample)
	}

	for _, e := range known {
		byID[e.ID] = setBucket(e.ID, e.Title, "known", e.Issue, noExample)
	}

	for _, r := range reports {
		if r == nil {
			continue
		}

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
	out, err := run(ctx, password+"\n", t.Argv(c)...)
	if err != nil {
		return "", err
	}

	m := hashLine.FindSubmatch(out)
	if m == nil {
		return "", fmt.Errorf("%w:\n%s", errNoHash, out)
	}

	return string(m[1]), nil
}

var (
	errNoPrice   = errors.New("no gas price in the chain's answer")
	errNoAddress = errors.New("key address not found")
)

var (
	// gnokey prints the answer over several lines (amino.MarshalJSONIndent), so . spans newlines.
	dataLine  = regexp.MustCompile(`(?ms)^data:\s*(\{.*\})\s*$`)
	priceText = regexp.MustCompile(`^(\d+)([a-z][a-z0-9]*)$`)
	transient = regexp.MustCompile(
		`(?i)connection refused|connection reset|\b50[234]\b|bad gateway|service unavailable|` +
			`timeout|timed out|deadline exceeded|signature verification failed`)
	stale = regexp.MustCompile(`(?i)signature verification failed`)
	// notBroadcast marks failures before the transaction reached the mempool.
	notBroadcast = regexp.MustCompile(`(?i)query account|simulate tx|check transaction failed`)
)

const feeMargin = 2

// ResolveFee sets GasFee to twice the chain's minimum for GasWanted, rounded up, unless it is
// already set. When the price cannot be read it uses fallback.
func (t *Target) ResolveFee(ctx context.Context, fallback string) {
	if t.GasFee != "" {
		return
	}

	fee, err := t.minimumFee(ctx)
	if err != nil {
		fee = fallback
	}

	t.GasFee = fee
}

func run(ctx context.Context, stdin string, argv ...string) ([]byte, error) {
	//nolint:gosec // the gnokey path is the operator's own flag
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Stdin = strings.NewReader(stdin)

	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("gnokey %s: %w\n%s", argv[1], err, out)
	}

	return out, nil
}

// Stored says whether the realm already lists a run of this key's address like r. A run of the
// same seed on the same commit is the same report, so it counts.
func (t *Target) Stored(ctx context.Context, r *report.Report) (bool, error) {
	args := []string{t.Gnokey, "list"}
	if t.Home != "" {
		args = append(args, "-home", t.Home)
	}

	list, err := run(ctx, "", args...)
	if err != nil {
		return false, err
	}

	m := regexp.MustCompile(`(?m)^\d+\.\s+` + regexp.QuoteMeta(t.Key) + `\s+\(.*?\)\s+-\s+addr:\s+(g1\w+)`).
		FindSubmatch(list)
	if m == nil {
		return false, fmt.Errorf("%w: %s", errNoAddress, t.Key)
	}

	page, err := run(ctx, "", t.Gnokey, "query", "vm/qrender", "-remote", t.Remote,
		"-data", t.Realm+":runner/"+string(m[1]))
	if err != nil {
		return false, err
	}

	row := fmt.Sprintf("| %s | %s | %s | %d | %d | %d |",
		r.Mode, r.Gno.Ref, r.Gno.Commit[:8], r.Seed, r.Cases, len(r.Buckets))

	return strings.Contains(string(page), row), nil
}

// SendRetrying is Send, repeated after each wait in waits when the failure is a transient RPC
// error. stored, when not nil, is asked before every repeat, since the broadcast may have landed
// despite the error. When it says yes the call is not sent again and the hash is empty. A stale
// sequence after an attempt that may have been broadcast means that attempt is probably pending,
// so from then on the call is never signed again: only stored is asked, and without it the call
// is not repeated. A stale sequence of an attempt rejected before the mempool is safe to sign again.
func (t *Target) SendRetrying(
	ctx context.Context, c Call, password string, waits []time.Duration,
	stored func(context.Context) (bool, error),
) (string, error) {
	var seen sendHistory

	hash, err := t.Send(ctx, c, password)
	seen.note(err)

	for _, wait := range waits {
		if !retryable(err, stored != nil, seen.noSign) {
			break
		}

		t.logRetry(wait, err)

		werr := sleepCtx(ctx, wait)
		if werr != nil {
			return "", werr
		}

		if stored != nil {
			done, qerr := stored(ctx)
			if qerr != nil {
				err = qerr

				continue
			}

			if done {
				return "", nil
			}
		}

		if seen.noSign {
			continue
		}

		hash, err = t.Send(ctx, c, password)
		seen.note(err)
	}

	return hash, err
}

// sendHistory is what the attempts of one call so far allow: whether any may have been
// broadcast, and whether the call must not be signed again.
type sendHistory struct {
	maybeSent, noSign bool
}

func (h *sendHistory) note(err error) {
	if err == nil {
		return
	}

	rejected := notBroadcast.MatchString(err.Error())
	if stale.MatchString(err.Error()) && (h.maybeSent || !rejected) {
		h.noSign = true
	}

	h.maybeSent = h.maybeSent || !rejected
}

func retryable(err error, canAsk, noSign bool) bool {
	if err == nil || !transient.MatchString(err.Error()) {
		return false
	}

	return canAsk || !noSign
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return fmt.Errorf("retry wait: %w", ctx.Err())
	case <-time.After(d):
		return nil
	}
}

func (t *Target) logRetry(wait time.Duration, err error) {
	if t.Log != nil {
		_, _ = fmt.Fprintf(t.Log, "retrying in %s after: %s\n", wait, why(err.Error()))
	}
}

// why is the line of a gnokey error that matched the transient pattern.
func why(s string) string {
	for line := range strings.SplitSeq(s, "\n") {
		if transient.MatchString(line) {
			return line
		}
	}

	return s
}

func (t *Target) minimumFee(ctx context.Context) (string, error) {
	out, err := run(ctx, "", t.Gnokey, "query", "auth/gasprice", "-remote", t.Remote)
	if err != nil {
		return "", err
	}

	m := dataLine.FindSubmatch(out)
	if m == nil {
		return "", fmt.Errorf("%w:\n%s", errNoPrice, out)
	}

	var p struct {
		Gas   string `json:"gas"`
		Price string `json:"price"`
	}

	err = json.Unmarshal(m[1], &p)
	if err != nil {
		return "", fmt.Errorf("gas price: %w", err)
	}

	gas, err := strconv.ParseInt(p.Gas, 10, 64)
	pm := priceText.FindStringSubmatch(p.Price)

	if err != nil || gas <= 0 || pm == nil {
		return "", fmt.Errorf("%w: %s", errNoPrice, m[1])
	}

	amount, err := strconv.ParseInt(pm[1], 10, 64)
	if err != nil {
		return "", fmt.Errorf("gas price: %w", err)
	}

	perTx := (amount*t.GasWanted + gas - 1) / gas

	return strconv.FormatInt(perTx*feeMargin, 10) + pm[2], nil
}
