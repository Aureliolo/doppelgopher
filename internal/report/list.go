package report

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// ListEntry is one line of the intended or known verdict list. Link is the compatibility doc section,
// Issue the gnolang/gno number. Found marks a known issue that was filed from Doppelgopher's own findings.
type ListEntry struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Link  string `json:"link"`
	Issue int    `json:"issue"`
	Found bool   `json:"found"`
}

// ParseList reads a verdict list, refusing unknown fields.
func ParseList(data []byte) ([]ListEntry, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()

	var list []ListEntry

	err := dec.Decode(&list)
	if err != nil {
		return nil, fmt.Errorf("parse list: %w", err)
	}

	return list, nil
}
