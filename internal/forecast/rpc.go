// Package forecast checks the realms deployed on a Gno chain against Gno releases.
package forecast

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

var (
	// ErrNotAvailable is the chain's answer for a package it does not hold.
	ErrNotAvailable = errors.New("package is not on the chain")
	errAnswer       = errors.New("bad answer from the chain")
	errQuery        = errors.New("the chain refused the query")
)

const (
	// nodeDefaultLimit is how many paths a node answers when it ignores the limit in the query.
	nodeDefaultLimit = 1000
	pathLimit        = 10_000
	attempts         = 6
	firstWait        = 2 * time.Second
	requestTimeout   = 90 * time.Second
	maxAnswer        = 32 << 20
	maxDepth         = 8
)

// Client reads package sources from a chain's RPC with ABCI queries.
type Client struct {
	URL string
	// Limit is the most paths one qpaths query is asked for.
	Limit int
	// Wait is the pause before the first repeat of a failed request, doubled for each later one.
	Wait time.Duration
	HTTP *http.Client
}

// NewClient is a client for the RPC at url.
func NewClient(url string) *Client {
	return &Client{
		URL: url, Limit: pathLimit, Wait: firstWait,
		HTTP: &http.Client{Timeout: requestTimeout},
	}
}

// The chain's own field names are kept in these tags.
//
//nolint:tagliatelle // the node's JSON, not ours
type abciBase struct {
	Error json.RawMessage `json:"Error"`
	Data  []byte          `json:"Data"`
	Log   string          `json:"Log"`
}

type abciResponse struct {
	ResponseBase abciBase `json:"ResponseBase"` //nolint:tagliatelle // the node's JSON
}

type rpcFault struct {
	Message string `json:"message"`
	Data    string `json:"data"`
}

type abciResult struct {
	Response abciResponse `json:"response"`
}

type abciAnswer struct {
	Result abciResult `json:"result"`
	Error  *rpcFault  `json:"error"`
}

// Query is the data of one abci_query. The data of the request is sent as base64, as the RPC takes it.
func (c *Client) Query(ctx context.Context, path, data string) ([]byte, error) {
	body, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "abci_query",
		"params": map[string]string{
			"path": path,
			"data": base64.StdEncoding.EncodeToString([]byte(data)),
		},
	})
	if err != nil {
		return nil, fmt.Errorf("encode query: %w", err)
	}

	return retry(ctx, c.Wait, path, body, c.post)
}

func retry(
	ctx context.Context,
	wait time.Duration,
	what string,
	body []byte,
	send func(context.Context, []byte) ([]byte, error),
) ([]byte, error) {
	for try := 1; ; try++ {
		out, err := send(ctx, body)
		if err == nil || !errors.As(err, new(*transientError)) || try == attempts {
			return out, err
		}

		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("query %s: %w", what, ctx.Err())
		case <-time.After(wait):
		}

		wait *= 2
	}
}

// statusAnswer is the part of the node's status that names its latest block.
type statusAnswer struct {
	Result statusResult `json:"result"`
}

//nolint:tagliatelle // the node's JSON
type statusResult struct {
	SyncInfo syncInfo `json:"sync_info"`
}

//nolint:tagliatelle // the node's JSON
type syncInfo struct {
	Height string    `json:"latest_block_height"`
	Time   time.Time `json:"latest_block_time"`
}

// LatestBlock is the height and time of the node's latest block, which the realms are read at.
func (c *Client) LatestBlock(ctx context.Context) (int64, time.Time, error) {
	body := []byte(`{"jsonrpc":"2.0","id":1,"method":"status","params":{}}`)

	raw, err := retry(ctx, c.Wait, "status", body, c.send)
	if err != nil {
		return 0, time.Time{}, err
	}

	var ans statusAnswer

	err = json.Unmarshal(raw, &ans)
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("%w: status: %w", errAnswer, err)
	}

	height, err := strconv.ParseInt(ans.Result.SyncInfo.Height, 10, 64)
	if err != nil || height < 1 || ans.Result.SyncInfo.Time.IsZero() {
		return 0, time.Time{}, fmt.Errorf("%w: status has no latest block", errAnswer)
	}

	return height, ans.Result.SyncInfo.Time, nil
}

// Files lists the file names of a package.
func (c *Client) Files(ctx context.Context, pkg string) ([]string, error) {
	out, err := c.Query(ctx, "vm/qfile", pkg)
	if err != nil {
		return nil, err
	}

	return strings.Fields(string(out)), nil
}

// File is the text of one file of a package.
func (c *Client) File(ctx context.Context, pkg, name string) ([]byte, error) {
	return c.Query(ctx, "vm/qfile", pkg+"/"+name)
}

// nextChars are the characters a path can continue with after a prefix.
const nextChars = "/_0123456789abcdefghijklmnopqrstuvwxyz"

// ListPaths is every package path under prefix. A listing the node cut short is asked again for each character that
// can follow the prefix, since qpaths has no cursor.
func (c *Client) ListPaths(ctx context.Context, prefix string) ([]string, error) {
	return c.expand(ctx, prefix, 0)
}

// expand lists the paths under prefix, asking again for each next character when the node cut the list.
func (c *Client) expand(ctx context.Context, prefix string, depth int) ([]string, error) {
	out, err := c.Query(ctx, "vm/qpaths?limit="+strconv.Itoa(c.Limit), prefix)
	if err != nil {
		return nil, err
	}

	paths := strings.Fields(string(out))
	if len(paths) < c.Limit && len(paths) != nodeDefaultLimit || depth == maxDepth {
		return paths, nil
	}

	var all []string
	if slices.Contains(paths, prefix) {
		all = append(all, prefix)
	}

	for _, next := range nextChars {
		more, err := c.expand(ctx, prefix+string(next), depth+1)
		if err != nil {
			return nil, err
		}

		all = append(all, more...)
	}

	slices.Sort(all)

	return slices.Compact(all), nil
}

// post sends one request. A failure that may pass on a repeat is a *transientError.
func (c *Client) post(ctx context.Context, body []byte) ([]byte, error) {
	raw, err := c.send(ctx, body)
	if err != nil {
		return nil, err
	}

	var ans abciAnswer

	err = json.Unmarshal(raw, &ans)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errAnswer, err)
	}

	if ans.Error != nil {
		return nil, &transientError{
			fmt.Errorf("%w: %s %s", errAnswer, ans.Error.Message, ans.Error.Data),
		}
	}

	base := ans.Result.Response.ResponseBase
	if len(base.Error) > 0 && string(base.Error) != "null" {
		return nil, queryError(base.Log)
	}

	return base.Data, nil
}

func (c *Client) send(ctx context.Context, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("make request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, &transientError{fmt.Errorf("send query: %w", err)}
	}

	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	if err != nil {
		return nil, &transientError{fmt.Errorf("read answer: %w", err)}
	}

	if resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("%w: HTTP %d", errAnswer, resp.StatusCode)
		if retryable(resp.StatusCode) {
			return nil, &transientError{err}
		}

		return nil, err
	}

	return raw, nil
}

// queryError is the error for a failed query, from the first useful line of the node's log.
func queryError(log string) error {
	if strings.Contains(log, "is not available") {
		return ErrNotAvailable
	}

	for line := range strings.SplitSeq(log, "\n") {
		_, trace, found := strings.Cut(line, " - ")
		if found {
			return fmt.Errorf("%w: %s", errQuery, trace)
		}
	}

	return errQuery
}

// retryable is a status the node answers while it is busy.
func retryable(code int) bool {
	return code >= http.StatusInternalServerError || code == http.StatusTooManyRequests
}

// transientError is a failure that may pass when the request is sent again.
type transientError struct{ err error }

func (e *transientError) Error() string { return e.err.Error() }

func (e *transientError) Unwrap() error { return e.err }
