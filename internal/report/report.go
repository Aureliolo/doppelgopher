// Package report defines the run-report JSON that the CLI writes and the realm submitter reads.
package report

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
)

var (
	errTrailing  = errors.New("data after the report")
	errNull      = errors.New("must not be null")
	errUnknown   = errors.New("unknown field")
	errDuplicate = errors.New("duplicate field")
	errMissing   = errors.New("missing field")
)

// Tool and Format identify the report schema.
const (
	Tool   = "doppelgopher"
	Format = 1
)

// Report is one run of one mode.
type Report struct {
	Tool    string   `json:"tool"`
	Format  int      `json:"format"`
	Mode    string   `json:"mode"`
	Gno     Gno      `json:"gno"`
	Go      string   `json:"go"`
	Seed    int64    `json:"seed"`
	Cases   int      `json:"cases"`
	Buckets []Bucket `json:"buckets"`
}

// Gno names the Gno release under test.
type Gno struct {
	Ref    string `json:"ref"`
	Commit string `json:"commit"`
}

// Bucket groups the cases that share one cause.
type Bucket struct {
	ID      string  `json:"id"`
	Count   int     `json:"count"`
	Verdict string  `json:"verdict"`
	Issue   int     `json:"issue"`
	Title   string  `json:"title"`
	Example Example `json:"example"`
}

// Example is a minimal program with the two outputs that differ.
type Example struct {
	Program string `json:"program"`
	Left    string `json:"left"`
	Right   string `json:"right"`
}

var (
	kebab   = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	sha40   = regexp.MustCompile(`^[0-9a-f]{40}$`)
	modes   = []string{"lang", "persist"}
	verdict = []string{"new", "known", "intended"}
)

// Validate returns one message per problem, or nil when the report is valid.
func (r *Report) Validate() []string {
	p := r.validateHeader()
	for i, b := range r.Buckets {
		var prev *Bucket
		if i > 0 {
			prev = &r.Buckets[i-1]
		}

		p = append(p, b.validate(i, prev, r.Cases)...)
	}

	return p
}

// Read parses a report from JSON. Every field must be present exactly once under its exact
// lowercase name, null is refused, and nothing may follow the report.
func Read(data []byte) (*Report, error) {
	err := checkShape(json.NewDecoder(bytes.NewReader(data)), reflect.TypeFor[Report](), "report")
	if err != nil {
		return nil, fmt.Errorf("parse report: %w", err)
	}

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()

	var r Report

	err = dec.Decode(&r)
	if err != nil {
		return nil, fmt.Errorf("parse report: %w", err)
	}

	return &r, nil
}

// checkShape walks one JSON value against typ, then requires end of input. Plain decoding
// would take other-case keys, repeated keys and absent keys silently.
func checkShape(dec *json.Decoder, typ reflect.Type, name string) error {
	err := checkValue(dec, typ, name)
	if err != nil {
		return err
	}

	_, err = dec.Token()
	if !errors.Is(err, io.EOF) {
		return errTrailing
	}

	return nil
}

func checkValue(dec *json.Decoder, typ reflect.Type, name string) error {
	tok, err := dec.Token()
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}

	if tok == nil {
		return fmt.Errorf("%s %w", name, errNull)
	}

	switch typ.Kind() { //nolint:exhaustive // every other kind is a scalar that Decode type-checks
	case reflect.Struct:
		return checkObject(dec, typ, name)
	case reflect.Slice:
		for i := 0; dec.More(); i++ {
			err = checkValue(dec, typ.Elem(), fmt.Sprintf("%s[%d]", name, i))
			if err != nil {
				return err
			}
		}

		_, err = dec.Token()

		return err //nolint:wrapcheck // a syntax error from the decoder reads fine as it is
	default:
		return nil
	}
}

func jsonFields(typ reflect.Type) map[string]reflect.Type {
	fields := make(map[string]reflect.Type, typ.NumField())
	for f := range typ.Fields() {
		fields[strings.Split(f.Tag.Get("json"), ",")[0]] = f.Type
	}

	return fields
}

func checkObject(dec *json.Decoder, typ reflect.Type, name string) error {
	fields := jsonFields(typ)
	seen := make(map[string]bool, len(fields))

	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}

		key, isString := tok.(string)
		if !isString {
			return fmt.Errorf("%s: %w", name, errUnknown)
		}

		ft, ok := fields[key]
		if !ok {
			return fmt.Errorf("%s: %w %q", name, errUnknown, key)
		}

		if seen[key] {
			return fmt.Errorf("%s: %w %q", name, errDuplicate, key)
		}

		seen[key] = true

		err = checkValue(dec, ft, name+"."+key)
		if err != nil {
			return err
		}
	}

	_, err := dec.Token()
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}

	for key := range fields {
		if !seen[key] {
			return fmt.Errorf("%s: %w %q", name, errMissing, key)
		}
	}

	return nil
}

// ReadFile reads and parses the report at path.
func ReadFile(path string) (*Report, error) {
	data, err := os.ReadFile(path) //nolint:gosec // the path is the CLI argument by design
	if err != nil {
		return nil, fmt.Errorf("read report: %w", err)
	}

	return Read(data)
}

// Marshal writes the canonical form: two-space indent and a final newline.
func (r *Report) Marshal() ([]byte, error) {
	out := *r
	if out.Buckets == nil {
		out.Buckets = []Bucket{}
	}

	var buf bytes.Buffer

	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)

	err := enc.Encode(&out)
	if err != nil {
		return nil, fmt.Errorf("marshal report: %w", err)
	}

	return buf.Bytes(), nil
}

func (r *Report) validateHeader() []string {
	var p []string

	add := func(format string, a ...any) { p = append(p, fmt.Sprintf(format, a...)) }

	if r.Tool != Tool {
		add("tool must be %q, got %q", Tool, r.Tool)
	}

	if r.Format != Format {
		add("format must be %d, got %d", Format, r.Format)
	}

	if !slices.Contains(modes, r.Mode) {
		add("mode must be lang or persist, got %q", r.Mode)
	}

	if !sha40.MatchString(r.Gno.Commit) {
		add("gno.commit must be 40 lowercase hex digits, got %q", r.Gno.Commit)
	}

	if (r.Mode == "lang") == (r.Go == "") && slices.Contains(modes, r.Mode) {
		add("go must be set in lang mode and empty in persist mode, got %q", r.Go)
	}

	if r.Cases <= 0 {
		add("cases must be greater than 0, got %d", r.Cases)
	}

	return append(p, r.validateLimits()...)
}

// validateLimits mirrors the realm's size and charset limits on the header.
func (r *Report) validateLimits() []string {
	var p []string

	if !validToken(r.Gno.Ref, MaxRef) {
		p = append(
			p,
			fmt.Sprintf(
				"gno.ref must be 1 to %d of letters, digits and . _ + -, got %q",
				MaxRef,
				r.Gno.Ref,
			),
		)
	}

	if r.Go != "" && !validToken(r.Go, MaxGoVersion) {
		p = append(
			p,
			fmt.Sprintf(
				"go must be at most %d of letters, digits and . _ + -, got %q",
				MaxGoVersion,
				r.Go,
			),
		)
	}

	if len(r.Buckets) > MaxBuckets {
		p = append(p, fmt.Sprintf("%d buckets, over the cap of %d", len(r.Buckets), MaxBuckets))
	}

	return p
}

// validate checks bucket i, given the bucket before it (nil for the first) and the run's case count.
func (b *Bucket) validate(i int, prev *Bucket, cases int) []string {
	var p []string

	add := func(format string, a ...any) { p = append(p, fmt.Sprintf(format, a...)) }

	if !kebab.MatchString(b.ID) || len(b.ID) > MaxBucketID {
		add("bucket %d: id %q is not kebab-case of at most %d bytes", i, b.ID, MaxBucketID)
	}

	if prev != nil && b.ID <= prev.ID {
		add("bucket %d: id %q is not sorted after and distinct from %q", i, b.ID, prev.ID)
	}

	if b.Count < 1 || b.Count > cases {
		add("bucket %q: count %d is outside 1..%d", b.ID, b.Count, cases)
	}

	if !slices.Contains(verdict, b.Verdict) {
		add("bucket %q: verdict must be new, known or intended, got %q", b.ID, b.Verdict)
	}

	if b.Issue < 0 {
		add("bucket %q: issue must not be negative, got %d", b.ID, b.Issue)
	}

	return append(p, b.validateTexts()...)
}

// validateTexts mirrors the realm's title and example checks.
func (b *Bucket) validateTexts() []string {
	var p []string

	if !validText(b.Title, MaxTitle, "") {
		p = append(
			p,
			fmt.Sprintf(
				"bucket %q: title must be one line of at most %d bytes, no control characters",
				b.ID,
				MaxTitle,
			),
		)
	}

	for _, text := range []string{b.Example.Program, b.Example.Left, b.Example.Right} {
		if !validText(text, MaxExample, "\n\t") {
			p = append(
				p,
				fmt.Sprintf(
					"bucket %q: an example text is over %d bytes or has a control character",
					b.ID,
					MaxExample,
				),
			)
		}
	}

	return p
}
