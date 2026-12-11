package reduce_test

import (
	"slices"
	"testing"

	"github.com/Aureliolo/doppelgopher/internal/reduce"
)

func containsAll(want ...int) func([]int) bool {
	return func(items []int) bool {
		for _, w := range want {
			if !slices.Contains(items, w) {
				return false
			}
		}

		return true
	}
}

func TestSliceKeepsOnlyWhatTheCheckNeeds(t *testing.T) {
	t.Parallel()

	items := make([]int, 40)
	for i := range items {
		items[i] = i
	}

	got := reduce.Slice(items, containsAll(3, 17, 31))
	if want := []int{3, 17, 31}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestSliceReachesOneElement(t *testing.T) {
	t.Parallel()

	got := reduce.Slice([]int{5, 6, 7, 8, 9}, containsAll(8))
	if want := []int{8}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestSliceReturnsInputWhenCheckFailsOnIt(t *testing.T) {
	t.Parallel()

	in := []int{1, 2, 3}

	got := reduce.Slice(in, containsAll(9))
	if !slices.Equal(got, in) {
		t.Fatalf("got %v, want the input %v", got, in)
	}
}

func TestSliceNeedsAdjacentPair(t *testing.T) {
	t.Parallel()

	adjacent := func(items []int) bool {
		for i := 1; i < len(items); i++ {
			if items[i-1] == 4 && items[i] == 5 {
				return true
			}
		}

		return false
	}

	got := reduce.Slice([]int{1, 4, 2, 4, 5, 9, 4}, adjacent)
	if want := []int{4, 5}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestSliceDoesNotChangeItsInput(t *testing.T) {
	t.Parallel()

	in := []int{1, 2, 3, 4}
	_ = reduce.Slice(in, containsAll(2))

	if want := []int{1, 2, 3, 4}; !slices.Equal(in, want) {
		t.Fatalf("input changed to %v", in)
	}
}
