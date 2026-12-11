package report

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// The realm's limits. Each must equal its constant in realm/validate.gno, and a test checks that.
const (
	MaxExample   = 4000
	MaxTitle     = 120
	MaxRef       = 64
	MaxGoVersion = 32
	MaxBucketID  = 64
	MaxBuckets   = 200
)

// token is the realm's charset for refs and Go versions.
var token = regexp.MustCompile(`^[A-Za-z0-9._+-]+$`)

// validToken reports whether s is 1 to max characters of the realm's token charset.
func validToken(s string, limit int) bool {
	return len(s) <= limit && token.MatchString(s)
}

// validText mirrors the realm: at most limit bytes and no control characters other than those in allowed.
func validText(s string, limit int, allowed string) bool {
	if len(s) > limit {
		return false
	}

	for i := range len(s) {
		c := s[i]
		if (c < 0x20 || c == 0x7f) && !strings.ContainsRune(allowed, rune(c)) {
			return false
		}
	}

	return true
}

const cutMarker = "\n[cut]"

// Cap makes s fit the realm: control characters other than newline and tab become U+FFFD, and a text
// over MaxExample is cut at a rune boundary with a marker that says so.
func Cap(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 && r != '\n' && r != '\t' || r == 0x7f {
			return utf8.RuneError
		}

		return r
	}, s)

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
