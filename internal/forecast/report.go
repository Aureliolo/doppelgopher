package forecast

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// MaxBreakLines is how many break lines the scoreboard takes for one ref.
const MaxBreakLines = 300

// JSON is the forecast as the file written to disk.
func (f *Forecast) JSON() ([]byte, error) {
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode forecast: %w", err)
	}

	return append(data, '\n'), nil
}

func cell(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "|", "\\|"), "`", "'")
}

// Markdown is the summary: a headline for each ref, each break, the skipped realms by reason.
func (f *Forecast) Markdown() string {
	lines := []string{"# Mainnet forecast", "", f.Headline()}

	if breaks := f.Breaks(""); len(breaks) > 0 {
		lines = append(lines, "", "## Breaks", "",
			"| realm | ref | kind | reason |", "| --- | --- | --- | --- |")

		for _, b := range breaks {
			lines = append(
				lines,
				fmt.Sprintf(
					"| %s | %s | %s | %s |",
					cell(b.Path),
					cell(b.Ref),
					b.Kind,
					cell(b.Reason),
				),
			)
		}
	}

	lines = appendTable(lines, "Tests partly run", f.PartlyRun())
	lines = appendTable(lines, "Gas golden differs only", f.GasOnly())
	lines = appendTable(lines, "Could not check", f.Unchecked())

	return strings.Join(lines, "\n") + "\n"
}

// appendTable adds a section of rows, none when there are none. A row without a ref holds for all of them.
func appendTable(lines []string, title string, rows []Unchecked) []string {
	if len(rows) == 0 {
		return lines
	}

	lines = append(lines, "", "## "+title, "", "| realm | ref | reason |", "| --- | --- | --- |")

	for _, u := range rows {
		lines = append(
			lines,
			fmt.Sprintf(
				"| %s | %s | %s |",
				cell(u.Path),
				cell(cmp.Or(u.Ref, "all")),
				cell(u.Reason),
			),
		)
	}

	return lines
}

// Headline says per ref how many realms were checked, how many of those are broken and how many could not be checked,
// then what the board's total means.
func (f *Forecast) Headline() string {
	lines := make([]string, 0, len(f.Refs)+1)

	for _, ref := range f.Refs {
		lines = append(
			lines,
			fmt.Sprintf(
				"- %s: checked %d, broken %d, could not check %d",
				ref, f.Checked(ref), len(f.Breaks(ref)), f.Errors(ref)+f.Skipped(),
			),
		)
	}

	if n := len(f.PartlyRun()); n > 0 {
		lines = append(
			lines,
			fmt.Sprintf("- tests partly run %d (realm, ref) checks, listed below.", n),
		)
	}

	if n := len(f.GasOnly()); n > 0 {
		lines = append(
			lines,
			fmt.Sprintf(
				"- gas golden differs only, counted as passing: %d (realm, ref) checks, listed below.",
				n,
			),
		)
	}

	lines = append(
		lines,
		"- The board's total is the realms checked (ok plus broken) at that ref, never the ones that could not be checked.",
	)

	return strings.Join(lines, "\n")
}

// BreakLines are the breaks at ref as the scoreboard's SubmitForecast takes them: one "path<TAB>kind<TAB>reason"
// line each, at most MaxBreakLines.
func (f *Forecast) BreakLines(ref string) string {
	breaks := f.Breaks(ref)
	kept := breaks[:min(len(breaks), MaxBreakLines)]

	rows := make([]string, len(kept))
	for i, b := range kept {
		rows[i] = b.Path + "\t" + b.Kind + "\t" + b.Reason
	}

	return strings.Join(rows, "\n")
}

// OverLimit is how many breaks at ref do not fit in BreakLines.
func (f *Forecast) OverLimit(ref string) int { return max(len(f.Breaks(ref))-MaxBreakLines, 0) }

// Total is the number SubmitForecast takes for ref, as text.
func (f *Forecast) Total(ref string) string { return strconv.Itoa(f.Checked(ref)) }
