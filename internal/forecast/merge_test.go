package forecast_test

import (
	"testing"

	"github.com/Aureliolo/doppelgopher/internal/forecast"
)

func part(commit string, paths ...string) *forecast.Forecast {
	f := &forecast.Forecast{
		Tool: "doppelgopher", Format: 1, RPC: "r", Refs: []string{"v1.9.0"},
		Commits: map[string]string{"v1.9.0": commit},
	}
	for _, p := range paths {
		f.Realms = append(f.Realms, forecast.Realm{Path: p})
	}

	return f
}

func TestMergeJoinsPartsInPathOrder(t *testing.T) {
	t.Parallel()

	parts := []*forecast.Forecast{
		part("a", "gno.land/r/c", "gno.land/r/a"),
		part("a", "gno.land/r/b"),
	}

	got, err := forecast.Merge(parts)
	if err != nil {
		t.Fatal(err)
	}

	if len(got.Realms) != 3 || got.Realms[0].Path != "gno.land/r/a" ||
		got.Realms[2].Path != "gno.land/r/c" {
		t.Fatalf("realms %v", got.Realms)
	}
}

func TestMergeRefusesMismatchedParts(t *testing.T) {
	t.Parallel()

	for name, parts := range map[string][]*forecast.Forecast{
		"none":   nil,
		"commit": {part("a", "x"), part("b", "y")},
	} {
		_, err := forecast.Merge(parts)
		if err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestMergeTakesTheLaterPartForARealmInTwo(t *testing.T) {
	t.Parallel()

	later := part("a", "x")
	later.Realms[0].Skipped = "later"

	got, err := forecast.Merge([]*forecast.Forecast{part("a", "x", "y"), later})
	if err != nil || len(got.Realms) != 2 || got.Realms[0].Skipped != "later" {
		t.Fatalf("realms %v, error %v", got, err)
	}
}
