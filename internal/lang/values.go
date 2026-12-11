package lang

import (
	"math/rand/v2"
	"strconv"
	"strings"
)

// smallRange bounds the random signed literals, which fit every integer type.
const (
	smallRange = 100
	smallSpan  = 2 * smallRange
)

// intEdges are the boundary values of each integer type, as source literals.
var intEdges = map[string]string{
	"int8":   "0 1 2 3 7 -1 -2 127 126 -128 -127",
	"int16":  "0 1 2 3 7 -1 -2 32767 32766 -32768 -32767",
	"int32":  "0 1 2 3 7 -1 -2 2147483647 2147483646 -2147483648 -2147483647",
	"int64":  "0 1 2 3 7 -1 -2 9223372036854775807 9223372036854775806 -9223372036854775808 -9223372036854775807",
	"int":    "0 1 2 3 7 -1 -2 9223372036854775807 9223372036854775806 -9223372036854775808 -9223372036854775807",
	"uint8":  "0 1 2 3 7 255 254 127 128",
	"uint16": "0 1 2 3 7 65535 65534 32767 32768",
	"uint32": "0 1 2 3 7 4294967295 4294967294 2147483647 2147483648",
	"uint64": "0 1 2 3 7 18446744073709551615 18446744073709551614 9223372036854775807 9223372036854775808",
	"uint":   "0 1 2 3 7 18446744073709551615 18446744073709551614 9223372036854775807 9223372036854775808",
}

// intTypes lists the integer types in a fixed order, so a seed picks the same type on every run.
var intTypes = strings.Fields("int8 int16 int32 int64 int uint8 uint16 uint32 uint64 uint")

// words are the value lists for placeholders that do not depend on another placeholder.
var words = map[string][]string{
	"F": strings.Fields(
		"0.0 1.5 -1.5 2.9 -2.9 0.5 -0.5 1e9 123456.789 0.1 0.2 16777217.0 255.9 3e-5 1e30 " +
			"4503599627370497.5 0.30000000000000004 math.Inf(1) math.Inf(-1) math.NaN() math.Copysign(0,-1) " +
			"5e-324 2.2250738585072014e-308 1.7976931348623157e308",
	),
	"R": strings.Fields(
		"0.0 1.5 -1.5 2.9 -2.9 0.5 -0.5 1e9 123456.789 255.9 -128.9 4503599627370497.5",
	),
	"S": quoted(
		"hello",
		"h\u00e9llo, \u4e16\u754c",
		"",
		"a\xffb",
		"\xe4\xb8",
		"\u65e5\u672c\u8a9e",
		"x\x00y",
		"\U0001F600z",
		"ab",
		"lol",
	),
	"Q": quoted("1.5", "1e400", "-0", "0x1p-2", "abc", "1_0", "inf", "NaN", "1e-400", "0.1"),
	"X": quoted(
		"123",
		"-129",
		"9223372036854775808",
		"0x10",
		"1_0",
		"",
		"+5",
		"zz",
		"-9223372036854775808",
	),
	"I": strings.Fields("-1 0 1 2 3 5 8"),
	"K": strings.Fields("0 1 2 3 4 5 6"),
	"H": strings.Fields("8 16 32 64"),
	"N": strings.Fields("0 1 7 8 9 15 16 31 32 33 63 64 65 100 127"),
	"C": strings.Fields("uint8 uint int int8 uint64 int64 uint32 int16"),
	"E": strings.Fields("0 1 55 100 127 128 200 255"),
	"Y": strings.Fields("10 100 1000"),
	"V": strings.Fields("1 \"s\" 2.5 int8(3) nil []int{1} true 'a' error(nil)"),
	"P": strings.Fields("\"boom\" 42 3.5 []int{1} strconv.ErrRange"),
	"D": strings.Fields("7 300 (1<<40) (1<<70) 123456789012345678901234567890 (-5)"),
	"O": strings.Fields("+ - * / % & | ^ &^ << >>"),
	"M": strings.Fields(
		"Floor Ceil Trunc Abs Sqrt Round Exp Log Sin Cos Tan Atan Cbrt Log2 Log10 Expm1 Log1p Sinh",
	),
	"W":  strings.Fields("Mod Max Min Pow Hypot Atan2 Copysign Remainder Dim"),
	"O2": strings.Fields("+ - * & | ^ &^"),
}

// aliases map a placeholder to the list it draws from, so {J} and {I} are separate draws.
var aliases = map[string]string{
	"G": "F", "J": "I", "L": "K", "Z": "S", "D2": "D", "D3": "D", "O3": "O2",
}

func quoted(items ...string) []string {
	out := make([]string, len(items))
	for i, s := range items {
		out[i] = strconv.Quote(s)
	}

	return out
}

// value draws a placeholder's value. Names that follow another placeholder record it in memo.
func value(r *rand.Rand, name string, memo map[string]string) (string, bool) {
	switch name {
	case "T", "U":
		return intTypes[r.IntN(len(intTypes))], true
	case "A", "B":
		return intValue(r, memoised(r, "T", memo)), true
	case "m", "w":
		return strings.ToLower(memoised(r, strings.ToUpper(name), memo)), true
	}

	if alias, ok := aliases[name]; ok {
		name = alias
	}

	list, ok := words[name]
	if !ok {
		return "", false
	}

	return list[r.IntN(len(list))], true
}

// memoised returns the value of a placeholder, drawing it once.
func memoised(r *rand.Rand, name string, memo map[string]string) string {
	v, ok := memo[name]
	if !ok {
		v, _ = value(r, name, memo)
		memo[name] = v
	}

	return v
}

// intValue returns a boundary or small literal that fits type t.
func intValue(r *rand.Rand, t string) string {
	edges := strings.Fields(intEdges[t])
	if t[0] == 'i' && r.IntN(len(edges)) == 0 {
		return strconv.Itoa(r.IntN(smallSpan) - smallRange)
	}

	return edges[r.IntN(len(edges))]
}
