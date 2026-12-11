package lang_test

import (
	"path/filepath"
	"testing"

	"github.com/Aureliolo/doppelgopher/internal/lang"
)

func TestRunStopsBeforeAnyCaseWhenGnoIsBroken(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		change func(*lang.Config, string)
	}{
		{"missing GNOROOT directory", func(c *lang.Config, dir string) {
			c.GnoRoot = filepath.Join(dir, "none")
		}},
		{"broken gno path", func(c *lang.Config, dir string) {
			c.Gno = filepath.Join(dir, "no-gno")
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			cfg := gnoConfig(t)
			tc.change(&cfg, t.TempDir())

			rep, err := lang.Run(t.Context(), &cfg)
			if err == nil || rep != nil {
				t.Fatalf("got report %v and error %v, want a warm-up error", rep, err)
			}
		})
	}
}
