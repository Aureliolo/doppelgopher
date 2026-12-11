// Package reduce shrinks a slice to a small one that still passes a check, by delta debugging.
package reduce

import "slices"

// minParts is the coarsest split: two halves.
const minParts = 2

// Slice returns a small sub-slice of items, in the original order, for which keep still reports true.
// It assumes keep(items) is true and returns items unchanged when it is not.
// The result is one-minimal: dropping any single element makes keep fail.
func Slice[T any](items []T, keep func([]T) bool) []T {
	cur := slices.Clone(items)
	if !keep(cur) {
		return cur
	}

	granularity := minParts

	for len(cur) >= 2 {
		parts := split(cur, granularity)

		next, ok := firstKept(parts, keep)
		if ok {
			cur, granularity = next, minParts

			continue
		}

		next, ok = firstKept(complements(parts), keep)
		if ok {
			cur, granularity = next, max(granularity-1, minParts)

			continue
		}

		if granularity >= len(cur) {
			break
		}

		granularity = min(minParts*granularity, len(cur))
	}

	return cur
}

// firstKept returns the first candidate that keep accepts.
func firstKept[T any](candidates [][]T, keep func([]T) bool) ([]T, bool) {
	for _, c := range candidates {
		if keep(c) {
			return c, true
		}
	}

	return nil, false
}

// split cuts items into n consecutive parts of near-equal length.
func split[T any](items []T, n int) [][]T {
	parts := make([][]T, 0, n)
	start := 0

	for i := range n {
		end := start + (len(items)-start)/(n-i)
		parts = append(parts, items[start:end])
		start = end
	}

	return parts
}

// complements returns, for each part, everything except that part.
func complements[T any](parts [][]T) [][]T {
	out := make([][]T, 0, len(parts))

	for i := range parts {
		var rest []T

		for j, p := range parts {
			if j != i {
				rest = append(rest, p...)
			}
		}

		out = append(out, rest)
	}

	return out
}
