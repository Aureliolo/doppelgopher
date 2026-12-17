package forecast

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

var errMerge = errors.New("cannot merge forecasts")

// Merge joins forecasts of the same refs and commits. A realm in two parts takes the result of the later part.
func Merge(parts []*Forecast) (*Forecast, error) {
	if len(parts) == 0 {
		return nil, fmt.Errorf("%w: no parts", errMerge)
	}

	first := parts[0]
	out := &Forecast{
		Tool:    first.Tool,
		Format:  first.Format,
		RPC:     first.RPC,
		Refs:    first.Refs,
		Commits: first.Commits,
		Realms:  nil,
	}
	index := map[string]int{}

	for i, part := range parts {
		if part.Tool != first.Tool || part.Format != first.Format || part.RPC != first.RPC ||
			!slices.Equal(part.Refs, first.Refs) || !maps.Equal(part.Commits, first.Commits) {
			return nil, fmt.Errorf(
				"%w: part %d differs in tool, format, rpc, refs or commits",
				errMerge,
				i+1,
			)
		}

		for _, realm := range part.Realms {
			if at, ok := index[realm.Path]; ok {
				out.Realms[at] = realm

				continue
			}

			index[realm.Path] = len(out.Realms)
			out.Realms = append(out.Realms, realm)
		}
	}

	slices.SortFunc(out.Realms, func(a, b Realm) int { return strings.Compare(a.Path, b.Path) })

	return out, nil
}
