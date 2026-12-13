package lang

import (
	"testing"

	"github.com/Aureliolo/doppelgopher/internal/report"
)

// maxListTitle is what the scoreboard realm's list rows show whole (its listTitleMax).
const maxListTitle = 40

func TestEveryTitleFitsAScoreboardListRow(t *testing.T) {
	t.Parallel()

	for _, list := range []map[string]report.ListEntry{intended, known, titled} {
		for id, e := range list {
			if n := len([]rune(e.Title)); n > maxListTitle {
				t.Errorf("%s: title is %d characters, at most %d", id, n, maxListTitle)
			}
		}
	}
}
