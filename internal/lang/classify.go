package lang

import (
	"math"
	"slices"
	"strconv"
	"strings"
)

// Bucket ids that do not come from a unit label.
const (
	idTimeout      = "timeout"
	idPanicText    = "panic-message-text"
	idExitStatus   = "exit-status"
	idGoBuild      = "go-build-failure"
	idLongerOutput = "gno-output-longer"
	idRejected     = "gno-rejects-program"
	panicPrefix    = "panic: "
	panicValue     = "PANIC "
	idMathLog      = "math-log"
	idMathLogNorm  = "math-log-normal-input"
	idMathLog10    = "math-log10"
	idMathPow      = "math-pow"
)

// goLogIDs are the labels whose Go code calls math.Log on the first argument.
var goLogIDs = []string{idMathLog, idMathLog10, idMathPow}

// minNormal is the smallest positive normal float64. Go 1.27's math.Log is wrong below it and
// Gno's is right, so a difference on such an input is not a Gno difference and is not counted.
const minNormal = 2.2250738585072014e-308

// subnormalInput reports whether a unit's first input is a literal subnormal float64.
func subnormalInput(u Unit) bool {
	_, lit, ok := strings.Cut(u.Body, "var a float64 = ")
	if !ok {
		return false
	}

	lit, _, _ = strings.Cut(lit, ";")

	v, err := strconv.ParseFloat(strings.TrimSpace(lit), 64)

	return err == nil && v != 0 && math.Abs(v) < minNormal
}

// differingInputs reports whether units of a label differ on a subnormal and on a normal input.
func differingInputs(label string, units []Unit, differs func(Unit) bool) inputKinds {
	var k inputKinds

	for _, u := range units {
		if u.Label != label || !differs(u) {
			continue
		}

		if subnormalInput(u) {
			k.sub = true
		} else {
			k.norm = true
		}
	}

	return k
}

// inputKinds records whether differing units had subnormal and normal inputs.
type inputKinds struct{ sub, norm bool }

// dropSubnormalLogFaults handles each goLogIDs id the same way. When a unit of that label that differs
// has a normal input, the id stays (math-log becomes idMathLogNorm). When only subnormal inputs differ,
// the id is dropped. differs tells whether a unit alone differs.
func dropSubnormalLogFaults(ids []string, units []Unit, differs func(Unit) bool) []string {
	out := slices.Clone(ids)

	for _, id := range goLogIDs {
		if !slices.Contains(out, id) {
			continue
		}

		k := differingInputs(id, units, differs)

		out = slices.DeleteFunc(out, func(o string) bool { return o == id })

		if !k.norm && k.sub {
			continue
		}

		if id == idMathLog {
			id = idMathLogNorm
		}

		out = append(out, id)
	}

	slices.Sort(out)

	return out
}

// line is one checked statement's output: the label and what it printed.
type line struct{ label, value string }

// checkedLines returns the "@label: value" lines of an output, in order.
func checkedLines(text string) []line {
	var out []line

	for l := range strings.Lines(text) {
		rest, ok := strings.CutPrefix(strings.TrimRight(l, "\r\n"), "@")
		if !ok {
			continue
		}

		label, value, _ := strings.Cut(rest, ": ")
		out = append(out, line{label, value})
	}

	return out
}

// sameLine tells whether two checked lines agree. Float results of the math templates also agree
// when they are one last-bit step apart, since Go's amd64 Exp and Log run on assembly and Gno's
// run on portable code. Pow reaches assembly through them.
func sameLine(a, b line) bool {
	if a == b {
		return true
	}

	if a.label != b.label || !strings.HasPrefix(a.label, "math-") {
		return false
	}

	x, errX := strconv.ParseUint(strings.TrimSpace(a.value), 16, 64)
	y, errY := strconv.ParseUint(strings.TrimSpace(b.value), 16, 64)

	if errX != nil || errY != nil || x>>63 != y>>63 || !finiteBits(x) || !finiteBits(y) {
		return false
	}

	return max(x, y)-min(x, y) <= 1
}

// finiteBits reports whether float64 bits are neither an infinity nor a NaN.
func finiteBits(v uint64) bool { return v&expMask != expMask }

// expMask is the exponent field of a float64, all ones for an infinity or a NaN.
const expMask = 0x7ff << 52

// firstPanic returns the first "panic: " line of an output, or "".
func firstPanic(text string) string {
	for l := range strings.Lines(text) {
		if strings.HasPrefix(l, panicPrefix) {
			return strings.TrimRight(l, "\r\n")
		}
	}

	return ""
}

// Classify returns the sorted, distinct bucket ids for one outcome. No ids means no difference.
func Classify(o Outcome) []string {
	switch {
	case o.Go.TimedOut || o.Gno.TimedOut:
		return []string{idTimeout}
	case o.GoBuildFailed:
		return []string{idGoBuild}
	}

	goLines, gnoLines := checkedLines(o.Go.Text), checkedLines(o.Gno.Text)
	ids := map[string]bool{}

	for i := range min(len(goLines), len(gnoLines)) {
		if !sameLine(goLines[i], gnoLines[i]) {
			ids[lineID(goLines[i], gnoLines[i])] = true
		}
	}

	if id := endingID(o, goLines, gnoLines); id != "" {
		ids[id] = true
	}

	out := make([]string, 0, len(ids))
	for id := range ids {
		out = append(out, id)
	}

	slices.Sort(out)

	return out
}

// endingID names how the two runs ended apart: Gno stopping early is blamed on the statement it stopped at.
func endingID(o Outcome, goLines, gnoLines []line) string {
	switch {
	case len(gnoLines) == 0 && len(goLines) > 0:
		return idRejected
	case len(gnoLines) < len(goLines):
		return goLines[len(gnoLines)].label
	case len(gnoLines) > len(goLines):
		return idLongerOutput
	case o.Go.Failed != o.Gno.Failed:
		return idExitStatus
	case o.Go.Failed && firstPanic(o.Go.Text) != firstPanic(o.Gno.Text):
		return idPanicText
	}

	return ""
}

// lineID names a differing line. Two panics that differ only in text share one id.
func lineID(goLine, gnoLine line) string {
	if strings.HasPrefix(goLine.value, panicValue) && strings.HasPrefix(gnoLine.value, panicValue) {
		return idPanicText
	}

	return goLine.label
}
