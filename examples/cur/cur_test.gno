package cur

import "testing"

func TestTotal(t *testing.T) {
	if got := Total(); got != 1 {
		t.Fatalf("Total() = %d, want 1", got)
	}
}
