package persist

import (
	"os"
	"testing"

	"github.com/Aureliolo/doppelgopher/internal/report"
)

func readList(t *testing.T, name string) map[string]report.ListEntry {
	t.Helper()

	data, err := os.ReadFile("../lang/data/" + name) //nolint:gosec // fixed repo path
	if err != nil {
		t.Fatal(err)
	}

	entries, err := report.ParseList(data)
	if err != nil {
		t.Fatal(err)
	}

	byID := map[string]report.ListEntry{}
	for _, e := range entries {
		byID[e.ID] = e
	}

	return byID
}

// The catalogue command fills the realm from the two JSON lists, so every persist bucket that has a
// verdict of its own must be on them, with the same issue and a title.
func TestEveryJudgedBucketIsInTheCatalogueLists(t *testing.T) {
	t.Parallel()

	intendedList, knownList := readList(t, "intended.json"), readList(t, "known.json")

	for id := range intended {
		if e, ok := intendedList[id]; !ok || e.Title == "" || e.Link == "" {
			t.Errorf("intended bucket %q has no complete entry in intended.json", id)
		}
	}

	for id, issue := range known {
		if e, ok := knownList[id]; !ok || e.Title == "" || e.Issue != issue {
			t.Errorf("known bucket %q has no matching entry in known.json", id)
		}
	}
}
