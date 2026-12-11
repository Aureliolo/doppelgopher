package @PKG@

import (
	"sort"
	"strconv"
	"strings"

	"gno.land/p/nt/avl/v0"
	sink "gno.land/r/s@PKG@"
)

type Item struct {
	ID   int
	Name string
	Tags []string
	Next *Item
}

type Shape interface {
	Area() int
	Bump(k int)
}

type Sq struct {
	N int
	P *Item
}

func (s *Sq) Area() int  { return s.N }
func (s *Sq) Bump(k int) { s.N += k; if s.P != nil { s.P.ID += k } }

type Circ struct{ R int }

func (c Circ) Area() int { return c.R * 3 }
func (c Circ) Bump(k int) {}

type Box struct {
	V   Shape
	Cnt int
	Arr [3]int
}

func (p *Item) GetID() int {
	if p == nil {
		return -1
	}
	return p.ID
}

func (p *Item) Inc(k int) int { p.ID += k; return p.ID }

type Cnt int

func (c *Cnt) Inc()     { *c++ }
func (c Cnt) Get() int { return int(c) }

type IDs []int

func (s *IDs) Add(k int) { *s = append(*s, k) }

type Emb struct {
	Item
	Extra int
}

type KS struct {
	A int
	B string
}

func mk(k int) func() int {
	c := k
	return func() int { c++; return c }
}

var (
	items  = map[string]*Item{"a": {ID: 1, Name: "a"}, "b": {ID: 2, Name: "b"}}
	vals   = map[string]Item{"a": {ID: 10, Name: "va"}}
	ptrs   = []*Item{{ID: 100, Name: "p0"}, {ID: 101, Name: "p1"}}
	pi     = ptrs[0]
	ppi    = &pi
	base   = []int{1, 2, 3, 4}
	sl1    = base[:3]
	sl2    = base[1:]
	arr    = [4]int{1, 2, 3, 4}
	pa     = &arr[1]
	iface  Shape = &Sq{N: 5, P: items["a"]}
	box    = Box{V: Circ{R: 2}, Cnt: 1}
	pbox   = &box
	pbv    = &box.Cnt
	ctr    int
	fn     = func() int { ctr++; return ctr }
	fn2    = mk(5)
	nested = map[string]map[string]int{"x": {"y": 1}}
	ms     = map[string][]int{"a": {1, 2}}
	tree   = avl.NewTree()
	strct  = Item{ID: 7, Name: "s"}
	pf     = &strct.ID
	grid   = [][]int{{1, 2}, {3, 4}}
	row    = grid[1]
	ap     [3]*Item
	cn     Cnt
	pcn    = &cn
	ids    IDs
	emb    = Emb{Item: Item{ID: 50, Name: "e"}, Extra: 1}
	pemb   = &emb.Item
	mv     func(int) int
	ss     = []Item{{ID: 1, Name: "s0"}, {ID: 2, Name: "s1"}}
	pss    = &ss[0]
	as     [3]Item
	pas    = &as[1]
	bs     = []byte("hello")
	bs2    = bs[1:3]
	pm     = map[*Item]string{}
	mk3    = map[[2]int]string{{1, 2}: "x"}
	mst    = map[KS]int{}
	fm     = map[string]func() int{}
	pc     = &ctr
	pstr   = &str
	anyv   any = pi
	anys   = []any{1, "s", Circ{1}}
	mo     = map[string]int{"z": 1, "a": 2}
	ts     [2][2]int
	pts    = &ts[1]
	pts2   = &ts[1][0]
	strs   = []string{"a", "b"}
	pstrs  = &strs[1]
	big    []int
	nilm   map[string]int
	lg     []string
	str    string
)

func b(v bool) string {
	if v {
		return "T"
	}
	return "F"
}

func fi(p *Item) string {
	if p == nil {
		return "nil"
	}
	s := strconv.Itoa(p.ID) + "/" + p.Name + "/" + strings.Join(p.Tags, ",")
	if p.Next != nil {
		s += "->" + strconv.Itoa(p.Next.ID)
	}
	return s
}

func fints(a []int) string {
	s := "["
	for i, v := range a {
		if i > 0 {
			s += ","
		}
		s += strconv.Itoa(v)
	}
	return s + "] len=" + strconv.Itoa(len(a)) + " cap=" + strconv.Itoa(cap(a))
}

func fs(s Shape) string {
	if s == nil {
		return "nil"
	}
	switch v := s.(type) {
	case *Sq:
		return "Sq{" + strconv.Itoa(v.N) + "," + fi(v.P) + "}"
	case Circ:
		return "Circ{" + strconv.Itoa(v.R) + "}"
	}
	return "?"
}

func fa(a any) string {
	switch v := a.(type) {
	case *Item:
		return "Item:" + fi(v)
	case Box:
		return "Box:" + strconv.Itoa(v.Cnt)
	case Circ:
		return "Circ:" + strconv.Itoa(v.R)
	case [4]int:
		return "arr4:" + fints(v[:])
	case *[4]int:
		return "parr4:" + fints(v[:])
	case Cnt:
		return "Cnt:" + strconv.Itoa(int(v))
	case int:
		return "int:" + strconv.Itoa(v)
	case string:
		return "str:" + v
	case nil:
		return "nil"
	}
	return "?"
}

func skeys(m map[string]*Item) []string {
	ks := []string{}
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func Dump() string {
	out := ""
	for _, k := range skeys(items) {
		out += "items." + k + "=" + fi(items[k]) + "\n"
	}
	vk := []string{}
	for k := range vals {
		vk = append(vk, k)
	}
	sort.Strings(vk)
	for _, k := range vk {
		v := vals[k]
		out += "vals." + k + "=" + fi(&v) + "\n"
	}
	for i, p := range ptrs {
		out += "ptrs." + strconv.Itoa(i) + "=" + fi(p) + "\n"
	}
	out += "pi=" + fi(pi) + "\n"
	out += "base=" + fints(base) + "\nsl1=" + fints(sl1) + "\nsl2=" + fints(sl2) + "\n"
	out += "arr=" + fints(arr[:]) + " pa=" + strconv.Itoa(*pa) + "\n"
	out += "iface=" + fs(iface) + " box.V=" + fs(box.V) + " box.Cnt=" + strconv.Itoa(box.Cnt) + " box.Arr=" + fints(box.Arr[:]) + " pbv=" + strconv.Itoa(*pbv) + "\n"
	out += "ctr=" + strconv.Itoa(ctr) + "\n"
	nk := []string{}
	for k := range nested {
		nk = append(nk, k)
	}
	sort.Strings(nk)
	for _, k := range nk {
		ik := []string{}
		for k2 := range nested[k] {
			ik = append(ik, k2)
		}
		sort.Strings(ik)
		out += "nested." + k + "="
		for _, k2 := range ik {
			out += k2 + ":" + strconv.Itoa(nested[k][k2]) + ","
		}
		out += "\n"
	}
	mk2 := []string{}
	for k := range ms {
		mk2 = append(mk2, k)
	}
	sort.Strings(mk2)
	for _, k := range mk2 {
		out += "ms." + k + "=" + fints(ms[k]) + "\n"
	}
	tree.Iterate("", "", func(k string, v any) bool {
		out += "tree." + k + "=" + fi(v.(*Item)) + "\n"
		return false
	})
	out += "strct=" + fi(&strct) + " pf=" + strconv.Itoa(*pf) + "\n"
	for i, r := range grid {
		out += "grid." + strconv.Itoa(i) + "=" + fints(r) + "\n"
	}
	out += "row=" + fints(row) + "\n"
	for i, p := range ap {
		out += "ap." + strconv.Itoa(i) + "=" + fi(p) + "\n"
	}
	out += "lg=" + strings.Join(lg, ",") + " str=" + str + "\n"
	out += "cn=" + strconv.Itoa(int(cn)) + " pcn=" + strconv.Itoa(int(*pcn)) + " ids=" + fints(ids) + "\n"
	out += "emb=" + fi(&emb.Item) + " extra=" + strconv.Itoa(emb.Extra) + " pemb=" + fi(pemb) + "\n"
	for i := range ss {
		out += "ss." + strconv.Itoa(i) + "=" + fi(&ss[i]) + "\n"
	}
	out += "ss=len" + strconv.Itoa(len(ss)) + " cap" + strconv.Itoa(cap(ss)) + " pss=" + fi(pss) + "\n"
	for i := range as {
		out += "as." + strconv.Itoa(i) + "=" + fi(&as[i]) + "\n"
	}
	out += "pas=" + fi(pas) + "\n"
	out += "bs=" + string(bs) + " len=" + strconv.Itoa(len(bs)) + " cap=" + strconv.Itoa(cap(bs)) + " bs2=" + string(bs2) + " len=" + strconv.Itoa(len(bs2)) + " cap=" + strconv.Itoa(cap(bs2)) + "\n"
	pml := []string{}
	for k, v := range pm {
		pml = append(pml, fi(k)+":"+v)
	}
	sort.Strings(pml)
	out += "pm=" + strings.Join(pml, ";") + "\n"
	m3 := []string{}
	for k, v := range mk3 {
		m3 = append(m3, strconv.Itoa(k[0])+"."+strconv.Itoa(k[1])+":"+v)
	}
	sort.Strings(m3)
	out += "mk3=" + strings.Join(m3, ";") + "\n"
	ms2 := []string{}
	for k, v := range mst {
		ms2 = append(ms2, strconv.Itoa(k.A)+k.B+":"+strconv.Itoa(v))
	}
	sort.Strings(ms2)
	out += "mst=" + strings.Join(ms2, ";") + "\n"
	fk := []string{}
	for k, f := range fm {
		fk = append(fk, k+"="+b(f != nil))
	}
	sort.Strings(fk)
	out += "fm=" + strings.Join(fk, ";") + " mv=" + b(mv != nil) + "\n"
	out += "pc=" + strconv.Itoa(*pc) + " pstr=" + *pstr + "\n"
	out += "anyv=" + fa(anyv) + " anys="
	for _, a := range anys {
		out += fa(a) + ";"
	}
	out += "\n"
	out += "mo="
	for k, v := range mo {
		out += k + ":" + strconv.Itoa(v) + ","
	}
	out += "\n"
	out += "ts=" + fints(ts[0][:]) + fints(ts[1][:]) + " pts=" + fints(pts[:]) + " pts2=" + strconv.Itoa(*pts2) + "\n"
	out += "strs=" + strings.Join(strs, ",") + " pstrs=" + *pstrs + "\n"
	sum := 0
	for _, v := range big {
		sum += v
	}
	out += "big=" + strconv.Itoa(len(big)) + ":" + strconv.Itoa(sum) + " nilm=" + strconv.Itoa(len(nilm)) + ":" + strconv.Itoa(nilm["a"]) + "\n"
	id := ""
	id += b(pss == &ss[0])
	id += b(pas == &as[1])
	id += b(pemb == &emb.Item)
	id += b(pcn == &cn)
	id += b(pc == &ctr)
	id += b(pstr == &str)
	id += b(pts == &ts[1])
	id += b(pts2 == &ts[1][0])
	id += b(pstrs == &strs[1])
	id += b(anyv == any(pi))
	id += b(pss == &ss[len(ss)-1])
	if len(bs2) > 0 && len(bs) > 1 {
		id += b(&bs2[0] == &bs[1])
	}
	for i := range as {
		id += b(pas == &as[i])
	}
	id += b(pi == items["a"])
	id += b(pi == items["b"])
	id += b(items["a"] == items["b"])
	id += b(ppi == &pi)
	id += b(*ppi == pi)
	if len(ptrs) > 0 {
		id += b(pi == ptrs[0])
		id += b(ptrs[0] == &strct)
	}
	if len(ptrs) > 1 {
		id += b(pi == ptrs[1])
		id += b(ptrs[1] == &strct)
	}
	id += b(pf == &strct.ID)
	id += b(pbv == &box.Cnt)
	id += b(pbox == &box)
	id += b(pa == &arr[0])
	id += b(pa == &arr[1])
	id += b(pa == &arr[2])
	id += b(pa == &arr[3])
	if len(sl1) > 0 {
		id += b(&sl1[0] == &base[0])
	}
	if len(sl2) > 0 {
		id += b(&sl2[0] == &base[1])
		id += b(&sl2[0] == &base[2])
	}
	if len(sl1) > 1 && len(sl2) > 0 {
		id += b(&sl1[1] == &sl2[0])
	}
	if len(sl1) > 2 && len(sl2) > 1 {
		id += b(&sl1[2] == &sl2[1])
	}
	if sq, ok := iface.(*Sq); ok {
		id += b(sq.P == pi)
		id += b(sq.P == items["a"])
	}
	if len(grid) > 1 && len(row) > 0 && len(grid[1]) > 0 {
		id += b(&row[0] == &grid[1][0])
	}
	out += "id=" + id + "\n"
	out += "sink:" + sink.Dump() + "\n"
	return out
}

func DumpC(cur realm) string { return Dump() }
