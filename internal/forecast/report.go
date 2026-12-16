package forecast

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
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

	if reasons := f.skippedReasons(); len(reasons) > 0 {
		lines = append(lines, "", "## Skipped", "", "| realms | reason |", "| --- | --- |")

		for _, reason := range slices.Sorted(maps.Keys(reasons)) {
			lines = append(lines, fmt.Sprintf("| %d | %s |", reasons[reason], cell(reason)))
		}
	}

	return strings.Join(lines, "\n") + "\n"
}

// Headline is the count of breaks for each ref, one line each, and the number of realms skipped.
func (f *Forecast) Headline() string {
	lines := make([]string, 0, len(f.Refs)+1)

	for _, ref := range f.Refs {
		lines = append(
			lines,
			fmt.Sprintf("- %s breaks %d of %d realms", ref, len(f.Breaks(ref)), f.Checked(ref)),
		)
	}

	lines = append(lines, fmt.Sprintf("- %d realms skipped", f.Skipped()))

	return strings.Join(lines, "\n")
}

func (f *Forecast) skippedReasons() map[string]int {
	reasons := map[string]int{}

	for _, r := range f.Realms {
		if r.Skipped != "" {
			reasons[r.Skipped]++
		}
	}

	return reasons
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
