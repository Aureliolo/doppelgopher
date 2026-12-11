package report

import "unicode/utf8"

// MaxExample is the longest example text, in bytes, that the scoreboard realm accepts.
// It must equal maxExample in realm/validate.gno.
const MaxExample = 4000

const cutMarker = "\n[cut]"

// Cap returns s unchanged when it fits MaxExample, else its head cut at a rune boundary with a marker
// that says so, so the result is at most MaxExample bytes.
func Cap(s string) string {
	if len(s) <= MaxExample {
		return s
	}

	n := MaxExample - len(cutMarker)
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}

	return s[:n] + cutMarker
}

// Capped returns e with each of its three texts passed through Cap.
func (e Example) Capped() Example {
	return Example{Program: Cap(e.Program), Left: Cap(e.Left), Right: Cap(e.Right)}
}
