# label :: closure body :: top-level declarations. One program per probe, run first.
interface-method-expression :: g := Sh.Area; return pI(int64(g(Sq{5}))) :: type Sh interface{ Area() int }; type Sq struct{ s int }; func (q Sq) Area() int { return q.s * q.s }
out-of-order-array-literal :: a := [...]int{5: 1, 2, 1: 7}; return pI(int64(len(a))) + pSl(a[:])
slice-to-array-pointer :: a := []int{1, 2, 3}; p := (*[3]int)(a); p[0] = 9; return pI(int64(a[0])) + pI(int64(len(p)))
zero-size-pointer-equality :: a, b := new(struct{}), new(struct{}); return pB(a == b)
builtin-min-max :: return pI(int64(min(3, 1, 2))) + pI(int64(max(3, 1, 2)))
shadowed-builtin-name :: rune := rune('a'); return pI(int64(rune))
