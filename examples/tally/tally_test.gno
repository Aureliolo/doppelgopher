package tally

import "testing"

func TestAdd(cur realm, t *testing.T) {
	if got := Add(cross(cur)); got != 1 {
		t.Fatalf("Add() = %d, want 1", got)
	}
}
