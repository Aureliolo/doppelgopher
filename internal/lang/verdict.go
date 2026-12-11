package lang

import (
	_ "embed" // the verdict lists are data files
	"encoding/json"
	"strings"
)

//go:embed data/intended.json
var intendedJSON []byte

//go:embed data/known.json
var knownJSON []byte

// entry is one line of a verdict list. Link is the compatibility doc section, Issue the gnolang/gno number.
type entry struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Link  string `json:"link"`
	Issue int    `json:"issue"`
}

var intended, known = mustList(intendedJSON), mustList(knownJSON)

func mustList(data []byte) map[string]entry {
	var entries []entry

	err := json.Unmarshal(data, &entries)
	if err != nil {
		panic("verdict list: " + err.Error())
	}

	byID := make(map[string]entry, len(entries))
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

// Judge looks a bucket id up in the verdict lists. Ids on neither list are new.
func Judge(id string) Judgement {
	if e, ok := intended[id]; ok {
		return Judgement{Verdict: "intended", Title: e.Title}
	}

	if e, ok := known[id]; ok {
		return Judgement{Verdict: "known", Issue: e.Issue, Title: e.Title}
	}

	return Judgement{Verdict: "new", Title: strings.ReplaceAll(id, "-", " ")}
}
