package persist

import "testing"

// maxListTitle is what the scoreboard realm's list rows show whole (its listTitleMax).
const maxListTitle = 40

func TestEveryTitleFitsAScoreboardListRow(t *testing.T) {
	t.Parallel()

	for id, title := range titles {
		if n := len([]rune(title)); n > maxListTitle {
			t.Errorf("%s: title is %d characters, at most %d", id, n, maxListTitle)
		}
	}
}
