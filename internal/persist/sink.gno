package s@PKG@

import (
	"sort"
	"strconv"
)

type Shape interface {
	Area() int
	Bump(k int)
}

type ider interface{ GetID() int }

var (
	held   []any
	shapes []Shape
	ptrs   []*int
	slices [][]int
	maps   []map[string]int
	fns    []func() int
	lg     []string
)

func PutAny(cur realm, v any)           { held = append(held, v) }
func PutShape(cur realm, s Shape)       { shapes = append(shapes, s); s.Bump(1) }
func PutIntPtr(cur realm, p *int)       { ptrs = append(ptrs, p) }
func PutSlice(cur realm, s []int)       { slices = append(slices, s) }
func PutMap(cur realm, m map[string]int) { maps = append(maps, m) }
func PutFn(cur realm, f func() int)     { fns = append(fns, f) }
func BumpAll(cur realm, k int) {
	for _, s := range shapes {
		s.Bump(k)
	}
}
func MutSlice(cur realm) {
	for _, s := range slices {
		if len(s) > 0 {
			s[0]++
		}
	}
}
func MutMap(cur realm) {
	for _, m := range maps {
		if m != nil {
			m["sink"]++
		}
	}
}
func MutPtr(cur realm) {
	for _, p := range ptrs {
		*p += 2
	}
}
func CallFns(cur realm) {
	for _, f := range fns {
		lg = append(lg, strconv.Itoa(f()))
	}
}

func desc(a any) string {
	if i, ok := a.(ider); ok {
		return "id" + strconv.Itoa(i.GetID())
	}
	if s, ok := a.(Shape); ok {
		return "area" + strconv.Itoa(s.Area())
	}
	return "other"
}

func fints(a []int) string {
	s := "["
	for i, v := range a {
		if i > 0 {
			s += ","
		}
		s += strconv.Itoa(v)
	}
	return s + "]"
}

func Dump() string {
	s := "held=" + strconv.Itoa(len(held))
	for _, h := range held {
		s += ";" + desc(h)
	}
	for _, sh := range shapes {
		s += ";sh" + strconv.Itoa(sh.Area())
	}
	for _, p := range ptrs {
		s += ";p" + strconv.Itoa(*p)
	}
	for _, sl := range slices {
		s += ";sl" + fints(sl)
	}
	for _, m := range maps {
		ks := []string{}
		for k := range m {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		s += ";m"
		for _, k := range ks {
			s += k + ":" + strconv.Itoa(m[k]) + ","
		}
	}
	s += ";fns=" + strconv.Itoa(len(fns))
	for _, l := range lg {
		s += ";" + l
	}
	return s
}
