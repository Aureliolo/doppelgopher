package lang

import (
	_ "embed" // the verdict lists are data files
	"strings"

	"github.com/Aureliolo/doppelgopher/internal/report"
)

//go:embed data/intended.json
var intendedJSON []byte

//go:embed data/known.json
var knownJSON []byte

//go:embed data/new.json
var newJSON []byte

var intended, known, titled = mustList(intendedJSON), mustList(knownJSON), mustList(newJSON)

func mustList(data []byte) map[string]report.ListEntry {
	entries, err := report.ParseList(data)
	if err != nil {
		panic("verdict list: " + err.Error())
	}

	byID := make(map[string]report.ListEntry, len(entries))
	for _, e := range entries {
		byID[e.ID] = e
	}

	return byID
}

// Judgement is the verdict on a bucket id, with the gnolang/gno issue number for known ones.
type Judgement struct {
	Verdict string
	Issue   int
	Title   string
}

// Judge looks a bucket id up in the verdict lists. Ids on neither list are new, and the new list may title them.
func Judge(id string) Judgement {
	if e, ok := intended[id]; ok {
		return Judgement{Verdict: "intended", Title: e.Title}
	}

	if e, ok := known[id]; ok {
		return Judgement{Verdict: "known", Issue: e.Issue, Title: e.Title}
	}

	if e, ok := titled[id]; ok {
		return Judgement{Verdict: "new", Title: e.Title}
	}

	return Judgement{Verdict: "new", Title: strings.ReplaceAll(id, "-", " ")}
}
