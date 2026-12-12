// Package lang runs random programs under Go and under Gno and buckets the differences.
package lang

import (
	_ "embed" // the templates are data files
	"fmt"
	"go/format"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
)

//go:embed data/templates.tpl
var templatesText string

//go:embed data/probes.tpl
var probesText string

//go:embed data/prelude.tpl
var preludeText string

const (
	minUnits  = 4
	spanUnits = 6
	finalOdds = 5
	fieldsMax = 3
)

// Unit is one checked statement of main, or the final statement when Final is set.
type Unit struct {
	Label string
	Body  string
	Top   string
	Final bool
}

var (
	placeholder = regexp.MustCompile(`\{([A-Za-z][A-Za-z0-9]*)\}`)
	helperName  = regexp.MustCompile(`^func (\w+)`)
	all         = parseTemplates(templatesText)
	normal      = ofKind(all, false)
	finals      = ofKind(all, true)
	probes      = ofKind(parseTemplates(probesText), false)
)

// parseTemplates splits the data file into checked templates and final statements.
func parseTemplates(text string) []Unit {
	var all []Unit

	for line := range strings.SplitSeq(text, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		fields := strings.SplitN(line, " :: ", fieldsMax)
		u := Unit{Label: fields[0], Body: fields[1]}

		if len(fields) == fieldsMax {
			u.Top = fields[2]
		}

		u.Label, u.Final = strings.CutPrefix(u.Label, "!")
		all = append(all, u)
	}

	return all
}

// ofKind keeps the checked templates, or the final statements.
func ofKind(units []Unit, final bool) []Unit {
	return slices.DeleteFunc(slices.Clone(units), func(u Unit) bool { return u.Final != final })
}

// ProbeCount is the number of single-construct probes that open every run.
func ProbeCount() int { return len(probes) }

// Case returns the units of case i: the probes first, then random programs from seed.
func Case(seed int64, i int) []Unit {
	if i < len(probes) {
		return []Unit{probes[i]}
	}

	//nolint:gosec // the generator needs reproducible numbers, not secret ones
	r := rand.New(rand.NewPCG(uint64(seed), uint64(i)))
	units := make([]Unit, 0, minUnits+spanUnits+1)

	for range minUnits + r.IntN(spanUnits) {
		units = append(units, instantiate(r, normal[r.IntN(len(normal))]))
	}

	if r.IntN(finalOdds) == 0 {
		units = append(units, instantiate(r, finals[r.IntN(len(finals))]))
	}

	return units
}

// instantiate fills the placeholders of a template. A repeated name keeps its value.
func instantiate(r *rand.Rand, t Unit) Unit {
	memo := map[string]string{}
	fill := func(s string) string {
		return placeholder.ReplaceAllStringFunc(s, func(m string) string {
			name := m[1 : len(m)-1]
			if v, ok := memo[name]; ok {
				return v
			}

			v, ok := value(r, name, memo)
			if !ok {
				return m
			}

			memo[name] = v

			return v
		})
	}

	return Unit{Label: fill(t.Label), Body: fill(t.Body), Top: t.Top, Final: t.Final}
}

// mainText is the declarations and main of a program that runs the units.
func mainText(units []Unit) string {
	var tops, calls strings.Builder

	seen := map[string]bool{}

	for _, u := range units {
		if u.Top != "" && !seen[u.Top] {
			seen[u.Top] = true

			fmt.Fprintf(&tops, "%s\n\n", u.Top)
		}

		if u.Final {
			fmt.Fprintf(&calls, "\t%s\n", u.Body)
		} else {
			fmt.Fprintf(&calls, "\ttry(%q, func() string { %s })\n", u.Label, u.Body)
		}
	}

	return tops.String() + "func main() {\n" + calls.String() + "}\n"
}

// Render returns the source of a program that runs the units.
func Render(units []Unit) string {
	body := mainText(units)
	helpers := neededHelpers(body)
	src := imports(
		strings.Join(helpers, "\n\n")+body,
	) + strings.Join(
		helpers,
		"\n\n",
	) + "\n\n" + body

	return gofmt(src)
}

// Show is Render without the imports and the helpers that print results, which hide the statements under test.
func Show(units []Unit) string {
	return gofmt(
		"// Imports and the helpers that print each result (pI, try, ...) are left out.\n\n" + mainText(
			units,
		),
	)
}

func gofmt(src string) string {
	formatted, err := format.Source([]byte(src))
	if err != nil {
		return src
	}

	return string(formatted)
}

// neededHelpers returns the prelude functions that the text calls, directly or through each other.
func neededHelpers(text string) []string {
	blocks := strings.Split(strings.TrimSpace(preludeText), "\n\n")
	used := make([]bool, len(blocks))

	for changed := true; changed; {
		changed = false

		for i, b := range blocks {
			name := helperName.FindStringSubmatch(b)[1]
			if used[i] || !strings.Contains(text, name+"(") {
				continue
			}

			used[i], changed = true, true
			text += "\n" + b
		}
	}

	var out []string

	for i, b := range blocks {
		if used[i] {
			out = append(out, b)
		}
	}

	return out
}

// imports returns the package clause and import block for the packages the text mentions.
func imports(text string) string {
	var pkgs []string

	for _, p := range []string{"math", "strconv", "strings", "unicode/utf8"} {
		if strings.Contains(text, p[strings.LastIndex(p, "/")+1:]+".") {
			pkgs = append(pkgs, fmt.Sprintf("\t%q", p))
		}
	}

	if len(pkgs) == 0 {
		return "package main\n\n"
	}

	return "package main\n\nimport (\n" + strings.Join(pkgs, "\n") + "\n)\n\n"
}
