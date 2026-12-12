package shadow

import "testing"

func TestPick(t *testing.T) {
	if got := Pick(1); got != 1 {
		t.Fatalf("Pick(1) = %d, want 1", got)
	}
}
