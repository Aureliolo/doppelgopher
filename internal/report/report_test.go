package report_test

import (
	"os"
	"strings"
	"testing"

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

	if string(got) != string(want) {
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

func TestReadRejectsUnknownField(t *testing.T) {
	t.Parallel()

	_, err := report.Read([]byte(`{"tool":"doppelgopher","extra":1}`))
	if err == nil {
		t.Fatal("want error for unknown field")
	}
}
