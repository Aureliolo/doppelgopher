package report_test

import (
	"bytes"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Aureliolo/doppelgopher/internal/report"
)

func valid(t *testing.T) *report.Report {
	t.Helper()

	r, err := report.ReadFile("testdata/valid.json")
	if err != nil {
		t.Fatal(err)
	}

	return r
}

func TestValidReportRoundTripsByteForByte(t *testing.T) {
	t.Parallel()

	want, err := os.ReadFile("testdata/valid.json")
	if err != nil {
		t.Fatal(err)
	}

	r := valid(t)
	if p := r.Validate(); p != nil {
		t.Fatalf("valid report has problems: %v", p)
	}

	got, err := r.Marshal()
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(got, want) {
		t.Fatalf("round trip differs:\n%s\nwant:\n%s", got, want)
	}
}

func TestValidateRejects(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		mutate func(*report.Report)
		want   string
	}{
		{"tool", func(r *report.Report) { r.Tool = "other" }, "tool must be"},
		{"format", func(r *report.Report) { r.Format = 2 }, "format must be"},
		{"mode", func(r *report.Report) { r.Mode = "fuzz" }, "mode must be"},
		{"ref", func(r *report.Report) { r.Gno.Ref = "" }, "gno.ref"},
		{"sha short", func(r *report.Report) { r.Gno.Commit = "abc123" }, "gno.commit"},
		{
			"sha upper",
			func(r *report.Report) { r.Gno.Commit = strings.ToUpper(r.Gno.Commit) },
			"gno.commit",
		},
		{"lang without go", func(r *report.Report) { r.Go = "" }, "go must be set"},
		{"persist with go", func(r *report.Report) { r.Mode = "persist" }, "empty in persist"},
		{"cases zero", func(r *report.Report) { r.Cases, r.Buckets = 0, nil }, "cases must be"},
		{"count zero", func(r *report.Report) { r.Buckets[0].Count = 0 }, "count 0"},
		{
			"count above cases",
			func(r *report.Report) { r.Buckets[0].Count = r.Cases + 1 },
			"outside 1..",
		},
		{"id not kebab", func(r *report.Report) { r.Buckets[0].ID = "Seed_42" }, "kebab-case"},
		{
			"ids unsorted",
			func(r *report.Report) { r.Buckets[0], r.Buckets[1] = r.Buckets[1], r.Buckets[0] },
			"not sorted",
		},
		{
			"ids duplicate",
			func(r *report.Report) { r.Buckets[1].ID = r.Buckets[0].ID },
			"not sorted",
		},
		{"verdict", func(r *report.Report) { r.Buckets[0].Verdict = "maybe" }, "verdict must be"},
		{"issue negative", func(r *report.Report) { r.Buckets[0].Issue = -1 }, "issue must not"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := valid(t)
			tc.mutate(r)

			p := r.Validate()
			if len(p) != 1 || !strings.Contains(p[0], tc.want) {
				t.Fatalf("want one problem containing %q, got %v", tc.want, p)
			}
		})
	}
}

func TestReadRejectsMalformedShape(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile("testdata/valid.json")
	if err != nil {
		t.Fatal(err)
	}

	good := string(raw)

	tests := []struct{ name, in string }{
		{"missing seed", strings.Replace(good, "\"seed\": 42,", "", 1)},
		{"missing bucket title", strings.Replace(good, "\"title\": \"Case timed out\",", "", 1)},
		{"missing buckets", "{\"tool\":\"doppelgopher\",\"format\":1,\"mode\":\"persist\"}"},
		{"null buckets", regexpBuckets(good, "null")},
		{"trailing garbage", good + "garbage {"},
		{"two documents", good + good},
		{"upper-case key", strings.Replace(good, "\"tool\"", "\"TOOL\"", 1)},
		{"duplicate key", strings.Replace(good, "\"seed\": 42,", "\"seed\": 42, \"seed\": 43,", 1)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := report.Read([]byte(tc.in))
			if err == nil {
				t.Fatal("want error")
			}
		})
	}
}

func regexpBuckets(good, repl string) string {
	head, _, _ := strings.Cut(good, "\"buckets\":")

	return head + "\"buckets\": " + repl + "\n}\n"
}

func TestMarshalEmptyBucketsIsList(t *testing.T) {
	t.Parallel()

	r := valid(t)
	r.Buckets = nil

	got, err := r.Marshal()
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(got), "\"buckets\": []") {
		t.Fatalf("want an empty list, got %s", got)
	}

	back, err := report.Read(got)
	if err != nil {
		t.Fatal(err)
	}

	if p := back.Validate(); p != nil {
		t.Fatalf("empty run should validate: %v", p)
	}
}

func TestMarshalKeepsProgramTextReadable(t *testing.T) {
	t.Parallel()

	r := valid(t)
	r.Buckets[0].Example.Program = "x := <-ch && a > b"

	got, err := r.Marshal()
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(got), "x := <-ch && a > b") {
		t.Fatalf("program text was escaped: %s", got)
	}
}

func TestReadRejectsUnknownField(t *testing.T) {
	t.Parallel()

	_, err := report.Read([]byte(`{"tool":"doppelgopher","extra":1}`))
	if err == nil {
		t.Fatal("want error for unknown field")
	}
}

func TestCapCutsLongTextAtARuneBoundaryWithMarker(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("é", 6500)
	if len(long) < 13000 {
		t.Fatal("fixture is too short")
	}

	got := report.Cap(long)
	if len(got) > report.MaxExample || !utf8.ValidString(got) || !strings.HasSuffix(got, "[cut]") {
		t.Fatalf("got %d bytes, valid %v", len(got), utf8.ValidString(got))
	}

	short := strings.Repeat("a", report.MaxExample)
	if report.Cap(short) != short {
		t.Fatal("a text at the cap was changed")
	}
}

func TestCappedExampleValidates(t *testing.T) {
	t.Parallel()

	r := valid(t)
	big := strings.Repeat("x", 13000)
	r.Buckets[0].Example = report.Example{Program: big, Left: big, Right: big}

	if len(r.Validate()) == 0 {
		t.Fatal("an over-long example validated")
	}

	r.Buckets[0].Example = r.Buckets[0].Example.Capped()
	if p := r.Validate(); p != nil {
		t.Fatalf("capped example has problems: %v", p)
	}
}

// TestLimitsMatchRealm reads every limit constant of the realm and requires the report package to
// carry the same value, so a limit added to the realm without a client check fails here.
func TestLimitsMatchRealm(t *testing.T) {
	t.Parallel()

	src, err := os.ReadFile("../../realm/validate.gno")
	if err != nil {
		t.Fatal(err)
	}

	mirrored := map[string]int{
		"maxRef":       report.MaxRef,
		"maxGoVersion": report.MaxGoVersion,
		"maxBucketID":  report.MaxBucketID,
		"maxBuckets":   report.MaxBuckets,
		"maxTitle":     report.MaxTitle,
		"maxExample":   report.MaxExample,
	}

	// maxBucketsStr bounds the encoded bucket list, which the bucket count and id caps keep under it.
	const derived = "maxBucketsStr"

	for _, m := range regexp.MustCompile(`(?m)^\s*(max\w+)\s*=\s*(\d+)`).FindAllSubmatch(src, -1) {
		name, value := string(m[1]), string(m[2])
		if name == derived {
			continue
		}

		want, ok := mirrored[name]
		if !ok {
			t.Errorf("realm limit %s has no client check", name)

			continue
		}

		if value != strconv.Itoa(want) {
			t.Errorf("realm %s is %s, report has %d", name, value, want)
		}

		delete(mirrored, name)
	}

	for name := range mirrored {
		t.Errorf("report mirrors %s, which the realm does not define", name)
	}
}

func TestValidateMirrorsRealmChecks(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		mutate func(*report.Report)
	}{
		{"title newline", func(r *report.Report) { r.Buckets[0].Title = "a\nb" }},
		{
			"title too long",
			func(r *report.Report) { r.Buckets[0].Title = strings.Repeat("t", report.MaxTitle+1) },
		},
		{"title control", func(r *report.Report) { r.Buckets[0].Title = "a\x00b" }},
		{"example NUL", func(r *report.Report) { r.Buckets[0].Example.Left = "a\x00b" }},
		{"example CR", func(r *report.Report) { r.Buckets[0].Example.Right = "a\rb" }},
		{"example DEL", func(r *report.Report) { r.Buckets[0].Example.Program = "a\x7fb" }},
		{"ref charset", func(r *report.Report) { r.Gno.Ref = "release/v1 x" }},
		{
			"ref too long",
			func(r *report.Report) { r.Gno.Ref = strings.Repeat("r", report.MaxRef+1) },
		},
		{"go charset", func(r *report.Report) { r.Go = "go 1.27" }},
		{
			"go too long",
			func(r *report.Report) { r.Go = strings.Repeat("g", report.MaxGoVersion+1) },
		},
		{
			"id too long",
			func(r *report.Report) { r.Buckets[0].ID = strings.Repeat("a", report.MaxBucketID+1) },
		},
		{"too many buckets", func(r *report.Report) {
			r.Cases = 1
			r.Buckets = nil

			for i := range report.MaxBuckets + 1 {
				id := "b" + strconv.Itoa(1000+i)
				r.Buckets = append(r.Buckets, report.Bucket{ID: id, Count: 1, Verdict: "new"})
			}
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := valid(t)
			tc.mutate(r)

			if len(r.Validate()) == 0 {
				t.Fatal("a report the realm would refuse passed client validation")
			}
		})
	}
}

func TestCapRemovesControlCharacters(t *testing.T) {
	t.Parallel()

	r := valid(t)
	r.Buckets[0].Example = report.Example{
		Program: "a\x00b\r\n",
		Left:    "\x7f",
		Right:   "x\ty\n",
	}.Capped()

	if p := r.Validate(); p != nil {
		t.Fatalf("capped example has problems: %v", p)
	}
}
