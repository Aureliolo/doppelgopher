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
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Aureliolo/doppelgopher/internal/report"
)

var (
	errNoHash    = errors.New("gnokey printed no transaction hash")
	errNoTx      = errors.New("gnokey printed no transaction")
	errNoAccount = errors.New("no account in the chain's answer")
)

// unsignedLine is the one compact JSON line gnokey maketx prints without -broadcast.
var unsignedLine = regexp.MustCompile(`(?m)^\{.*\}$`)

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
	// MaxDeposit caps the storage deposit of each call, such as 5000000ugnot. Empty leaves gnokey's default.
	MaxDeposit string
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
// A report bucket's call names the release the example came from.
func CatalogueCalls(intended, known []report.ListEntry, reports ...*report.Report) []Call {
	byID := map[string]Call{}

	found := map[string]bool{}

	for _, e := range intended {
		byID[e.ID] = setBucket(e.ID, e.Title, "intended", 0, false, noExample, "")
	}

	for _, e := range known {
		found[e.ID] = e.Found
		byID[e.ID] = setBucket(e.ID, e.Title, "known", e.Issue, e.Found, noExample, "")
	}

	for _, r := range reports {
		if r == nil {
			continue
		}

		for _, b := range r.Buckets {
			byID[b.ID] = setBucket(
				b.ID,
				b.Title,
				b.Verdict,
				b.Issue,
				b.Verdict == "known" && found[b.ID],
				b.Example,
				r.Gno.Ref,
			)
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

func setBucket(
	id, title, verdict string, issue int, found bool, ex report.Example, ref string,
) Call {
	return Call{Func: "SetBucket", Args: []string{
		id,
		title,
		verdict,
		strconv.Itoa(issue),
		strconv.FormatBool(found),
		ex.Program,
		ex.Left,
		ex.Right,
		ref,
	}}
}

// Argv is the one-shot gnokey command line for c, which signs and broadcasts together. It is
// for showing only: sending goes through sign and broadcast, so a retry sends the same bytes.
func (t *Target) Argv(c Call) []string {
	argv := t.callArgv(c)
	argv = append(argv,
		"-broadcast", "-chainid", t.ChainID, "-remote", t.Remote, "-insecure-password-stdin")

	return t.withKey(argv)
}

// Shell quotes argv as one POSIX shell command.
func Shell(argv []string) string {
	words := make([]string, len(argv))
	for i, a := range argv {
		words[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}

	return strings.Join(words, " ")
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
	// checkRejected marks a broadcast the chain refused in CheckTx, so it never reached the mempool.
	checkRejected = regexp.MustCompile(`(?i)check transaction failed|(?:^|\n|: )transaction failed`)
	// alreadyKnown is the mempool's answer to a transaction it holds or has had.
	alreadyKnown = regexp.MustCompile(
		`(?i)already exists in cache|already in cache|duplicate transaction|duplicate tx`)
)

const (
	feeMargin  = 2
	txFileMode = 0o600
)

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

// DuplicateRunMsg starts the realm's refusal of a run its caller already stored.
const DuplicateRunMsg = "run already stored for this runner"

// notFoundPage is the realm's page for a path that lives nowhere, such as a runner page past the last.
var notFoundPage = regexp.MustCompile(`(?m)^# Not found$`)

var runNumber = regexp.MustCompile(`(?m)(?:^|\s)- Run (\d+), `)

// NewestRun is the highest run number on this key's runner page, 0 when it has none. Ask it
// before the first broadcast and pass it to Stored.
func (t *Target) NewestRun(ctx context.Context) (int, error) {
	page, err := t.runnerPage(ctx, 1)
	if err != nil {
		return 0, err
	}

	newest := 0

	for _, m := range runNumber.FindAllSubmatch(page, -1) {
		n, _ := strconv.Atoi(string(m[1]))
		newest = max(newest, n)
	}

	return newest, nil
}

// NewestRunRetrying is NewestRun, asked again after each wait in waits when the read failed on a
// transient RPC error. It never answers 0 for a failed read, since that would let a run that never
// landed count as stored.
func (t *Target) NewestRunRetrying(ctx context.Context, waits []time.Duration) (int, error) {
	return retryRead(ctx, t, waits, t.NewestRun)
}

// StoredRetrying is Stored with the same retries as NewestRunRetrying.
func (t *Target) StoredRetrying(
	ctx context.Context, r *report.Report, after int, waits []time.Duration,
) (bool, error) {
	return retryRead(ctx, t, waits, func(ctx context.Context) (bool, error) {
		return t.Stored(ctx, r, after)
	})
}

// retryRead repeats read after each wait while it fails on a transient RPC error. A failed read
// never answers with a zero value.
//
//nolint:ireturn // a generic helper returns whatever its read returns
func retryRead[T any](
	ctx context.Context, t *Target, waits []time.Duration, read func(context.Context) (T, error),
) (T, error) {
	var zero T

	got, err := read(ctx)

	for _, wait := range waits {
		if err == nil || !transient.MatchString(err.Error()) {
			break
		}

		t.logRetry(wait, err)

		werr := sleepCtx(ctx, wait)
		if werr != nil {
			return zero, werr
		}

		got, err = read(ctx)
	}

	if err != nil {
		return zero, err
	}

	return got, nil
}

// Stored says whether the realm lists a run of this key's address like r with a run number above
// after. The realm's run line has no seed, so an earlier identical run (the same release, commit,
// cases and differences) is told apart only by its lower number.
func (t *Target) Stored(ctx context.Context, r *report.Report, after int) (bool, error) {
	// Mirrors the run line of the realm's runner page (realm/render.gno).
	line := regexp.MustCompile(fmt.Sprintf(
		`(?m)(?:^|\s)- Run (\d+), [^,]+, %s on (?:%s|\[%s\]\(\S+\)) `+
			`\(\[%s\]\(\S+\)\), %d cases?, %d differences?$`,
		regexp.QuoteMeta(r.Mode), regexp.QuoteMeta(r.Gno.Ref), regexp.QuoteMeta(r.Gno.Ref),
		regexp.QuoteMeta(r.Gno.Commit[:8]), r.Cases, len(r.Buckets)))

	for n := 1; ; n++ {
		page, err := t.runnerPage(ctx, n)
		if err != nil {
			return false, err
		}

		if n > 1 && notFoundPage.Match(page) {
			return false, nil
		}

		for _, m := range line.FindAllSubmatch(page, -1) {
			if num, _ := strconv.Atoi(string(m[1])); num > after {
				return true, nil
			}
		}
	}
}

// IsDuplicateRun says the realm refused a run because the same caller already stored it.
func IsDuplicateRun(err error) bool {
	return err != nil && strings.Contains(err.Error(), DuplicateRunMsg)
}

// SendRetrying signs c once and broadcasts that signed transaction, again after each wait in
// waits when the failure is a transient RPC error. The same bytes go out on every repeat, so a
// repeat cannot store the call twice, and a mempool answer that the transaction is already known
// counts as sent. stored, when not nil, is asked before every repeat, since the broadcast may have
// landed despite the error. When it says yes the call is not sent again and the hash is empty.
// The call is signed again only after the chain refused the first broadcast in CheckTx for a stale
// sequence, once, since such a transaction can never land. A stale sequence after a broadcast that
// may have reached the mempool means it is probably pending, so from then on only stored is asked.
func (t *Target) SendRetrying(
	ctx context.Context, c Call, password string, waits []time.Duration,
	stored func(context.Context) (bool, error),
) (string, error) {
	dir, err := os.MkdirTemp("", "doppelgopher-tx-")
	if err != nil {
		return "", fmt.Errorf("tx dir: %w", err)
	}

	defer func() { _ = os.RemoveAll(dir) }()

	s := &sending{t: t, ctx: ctx, call: c, password: password, dir: dir}
	hash, err := s.attempt()

	for _, wait := range waits {
		if landed(err, stored != nil) || !retryable(err, stored, s.seen.noSign) {
			break
		}

		t.logRetry(wait, err)

		werr := sleepCtx(ctx, wait)
		if werr != nil {
			return "", werr
		}

		done, qerr := askStored(ctx, stored)
		if qerr != nil {
			err = qerr

			continue
		}

		if done {
			return "", nil
		}

		if !s.seen.noSign {
			hash, err = s.attempt()
		}
	}

	if landed(err, stored != nil) {
		return "", nil
	}

	return hash, err
}

// Balance is the key's spendable amount of denom, 0 when the account holds none.
func (t *Target) Balance(ctx context.Context, denom string) (int64, error) {
	a, err := t.account(ctx)
	if err != nil {
		return 0, err
	}

	for coin := range strings.SplitSeq(a.Coins, ",") {
		m := priceText.FindStringSubmatch(strings.TrimSpace(coin))
		if len(m) == 3 && m[2] == denom {
			n, err := strconv.ParseInt(m[1], 10, 64)
			if err != nil {
				return 0, fmt.Errorf("balance: %w", err)
			}

			return n, nil
		}
	}

	return 0, nil
}

// runnerPage is page n of this key's runner page, newest runs first.
func (t *Target) runnerPage(ctx context.Context, n int) ([]byte, error) {
	addr, err := t.address(ctx)
	if err != nil {
		return nil, err
	}

	path := "runner/" + addr
	if n > 1 {
		path += "/" + strconv.Itoa(n)
	}

	return run(ctx, "", t.Gnokey, "query", "vm/qrender", "-remote", t.Remote,
		"-data", t.Realm+":"+path)
}

// askStored is stored(ctx), or "not yet" when there is no stored.
func askStored(ctx context.Context, stored func(context.Context) (bool, error)) (bool, error) {
	if stored == nil {
		return false, nil
	}

	return stored(ctx)
}

// landed says the mempool already knows the transaction. A cache hit also covers a transaction
// still pending that may yet fail, so when stored can be asked only its answer counts.
func landed(err error, canAsk bool) bool {
	return !canAsk && err != nil && alreadyKnown.MatchString(err.Error())
}

// sending is one call on its way: signed once into path, then broadcast as often as it takes.
type sending struct {
	t        *Target
	ctx      context.Context //nolint:containedctx // lives for one SendRetrying call
	call     Call
	password string
	dir      string
	path     string
	seen     sendHistory
}

func (s *sending) attempt() (string, error) {
	if s.seen.resign {
		s.path, s.seen.resign = "", false
	}

	if s.path == "" {
		var err error

		s.path, err = s.t.sign(s.ctx, s.call, s.password, s.dir)
		if err != nil {
			s.seen.note(err, false)

			return "", err
		}
	}

	hash, err := s.t.broadcast(s.ctx, s.path)
	s.seen.note(err, true)

	return hash, err
}

// sendHistory is what the attempts of one call so far allow: whether any may have been
// broadcast, whether the call must not be signed again, and whether it should be now.
type sendHistory struct {
	maybeSent, noSign, resign, resigned bool
}

// note records the outcome of an attempt. reached says the attempt got as far as broadcasting.
func (h *sendHistory) note(err error, reached bool) {
	if err == nil {
		return
	}

	text := err.Error()
	if alreadyKnown.MatchString(text) {
		h.noSign = true
	}

	rejected := !reached || checkRejected.MatchString(text)

	switch {
	case !stale.MatchString(text):
	case h.maybeSent || !rejected || h.resigned:
		h.noSign = true
	default:
		h.resign, h.resigned = true, true
	}

	h.maybeSent = h.maybeSent || !rejected
}

func retryable(err error, stored func(context.Context) (bool, error), noSign bool) bool {
	canAsk := stored != nil

	if err == nil {
		return false
	}

	if canAsk && alreadyKnown.MatchString(err.Error()) {
		return true
	}

	if !transient.MatchString(err.Error()) {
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

// callArgv is the start of every maketx call line.
func (t *Target) callArgv(c Call) []string {
	argv := []string{
		t.Gnokey, "maketx", "call",
		"-pkgpath", t.Realm, "-func", c.Func,
	}
	for _, a := range c.Args {
		argv = append(argv, "-args", a)
	}

	argv = append(argv, "-gas-fee", t.GasFee, "-gas-wanted", strconv.FormatInt(t.GasWanted, 10))
	if t.MaxDeposit != "" {
		argv = append(argv, "-max-deposit", t.MaxDeposit)
	}

	return argv
}

func (t *Target) withKey(argv []string) []string {
	if t.Home != "" {
		argv = append(argv, "-home", t.Home)
	}

	return append(argv, t.Key)
}

// sign writes c as a signed transaction file in dir and returns its path. The password goes to
// gnokey sign on stdin. The unsigned transaction and the signing parameters hold no secret.
func (t *Target) sign(ctx context.Context, c Call, password, dir string) (string, error) {
	made, err := run(ctx, "", t.withKey(append(t.callArgv(c), "-broadcast=false"))...)
	if err != nil {
		return "", err
	}

	tx := unsignedLine.Find(made)
	if tx == nil {
		return "", fmt.Errorf("%w:\n%s", errNoTx, made)
	}

	acct, err := t.account(ctx)
	if err != nil {
		return "", err
	}

	path := filepath.Join(dir, "tx.json")

	err = os.WriteFile(path, tx, txFileMode)
	if err != nil {
		return "", fmt.Errorf("write tx: %w", err)
	}

	argv := []string{
		t.Gnokey,
		"sign",
		"-tx-path",
		path,
		"-chainid",
		t.ChainID,
		"-account-number",
		acct.Number.String(),
		"-account-sequence",
		acct.Sequence.String(),
		"-insecure-password-stdin",
	}

	_, err = run(ctx, password+"\n", t.withKey(argv)...)
	if err != nil {
		return "", err
	}

	return path, nil
}

// account is the key's account number and sequence as the chain has them now.
func (t *Target) account(ctx context.Context) (baseAccount, error) {
	addr, err := t.address(ctx)
	if err != nil {
		return baseAccount{}, err
	}

	out, err := run(ctx, "", t.Gnokey, "query", "auth/accounts/"+addr, "-remote", t.Remote)
	if err != nil {
		return baseAccount{}, err
	}

	m := dataLine.FindSubmatch(out)
	if m == nil {
		return baseAccount{}, fmt.Errorf("%w:\n%s", errNoAccount, out)
	}

	var a accountAnswer

	err = json.Unmarshal(m[1], &a)
	if err != nil {
		return baseAccount{}, fmt.Errorf("account: %w", err)
	}

	return a.BaseAccount, nil
}

// accountAnswer is the part of the chain's account answer that signing needs.
type accountAnswer struct {
	BaseAccount baseAccount `json:"BaseAccount"` //nolint:tagliatelle // the chain's own names
}

type baseAccount struct {
	Number   json.Number `json:"account_number"` //nolint:tagliatelle // the chain's own names
	Sequence json.Number `json:"sequence"`
	Coins    string      `json:"coins"`
}

// broadcast sends the signed transaction file and returns its hash.
func (t *Target) broadcast(ctx context.Context, path string) (string, error) {
	out, err := run(ctx, "", t.Gnokey, "broadcast", "-remote", t.Remote, path)
	if err != nil {
		return "", err
	}

	m := hashLine.FindSubmatch(out)
	if m == nil {
		return "", fmt.Errorf("%w:\n%s", errNoHash, out)
	}

	return string(m[1]), nil
}

// address is the key's bech32 address.
func (t *Target) address(ctx context.Context) (string, error) {
	args := []string{t.Gnokey, "list"}
	if t.Home != "" {
		args = append(args, "-home", t.Home)
	}

	list, err := run(ctx, "", args...)
	if err != nil {
		return "", err
	}

	m := regexp.MustCompile(`(?m)^\d+\.\s+` + regexp.QuoteMeta(t.Key) + `\s+\(.*?\)\s+-\s+addr:\s+(g1\w+)`).
		FindSubmatch(list)
	if m == nil {
		return "", fmt.Errorf("%w: %s", errNoAddress, t.Key)
	}

	return string(m[1]), nil
}
