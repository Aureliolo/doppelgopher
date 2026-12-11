package lang

import (
	"slices"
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
)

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
		if goLines[i] != gnoLines[i] {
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
