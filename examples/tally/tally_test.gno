package tally

import "testing"

func TestAdd(t *testing.T) {
	if got := Add(cross); got != 1 {
		t.Fatalf("Add() = %d, want 1", got)
	}
}
