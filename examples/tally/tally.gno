package tally

import "strconv"

var n int

func Add(cur realm) int {
	n++
	return n
}

func AddThenFail(cur realm) {
	n += 10
	panic("boom")
}

func Render(path string) string { return strconv.Itoa(n) }
