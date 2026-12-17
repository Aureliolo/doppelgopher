package releases

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestBuildTagsFollowTheReplayMarker(t *testing.T) {
	t.Parallel()

	args := []string{"-o", "out", "./cmd"}

	for name, tc := range map[string]struct {
		ante string
		want []string
	}{
		"marker":    {"type GenesisReplayKey struct{}", append([]string{"-tags", "gno_replay"}, args...)},
		"no marker": {"package auth", args},
	} {
		root := t.TempDir()
		dir := filepath.Join(root, "tm2", "pkg", "sdk", "auth")

		err := os.MkdirAll(dir, dirMode)
		if err != nil {
			t.Fatal(err)
		}

		err = os.WriteFile(filepath.Join(dir, "ante.go"), []byte(tc.ante), fileMode)
		if err != nil {
			t.Fatal(err)
		}

		if got := buildTags(root, args...); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", name, got, tc.want)
		}
	}

	if got := buildTags(t.TempDir(), args...); !slices.Equal(got, args) {
		t.Errorf("no source: got %v, want %v", got, args)
	}
}
