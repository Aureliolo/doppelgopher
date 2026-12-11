// PKGPATH: gno.land/r/doppelgopher/main

package main

import (
	"testing"

	"gno.land/r/doppelgopher/doppelgopher"
)

func main(cur realm) {
	// Filetests cannot act as the deployer, so no official runner exists here:
	// every run below comes from an unofficial runner. Official pages are in render_test.gno.
	bob := address("g1u7y667z64x2h7vc6fmpcprgey4ck233jaww9zq")
	testing.SetRealm(testing.NewUserRealm(bob))
	doppelgopher.Submit(cross(cur), "lang", "v1.8.1", "1111111111111111111111111111111111111111", "go1.27.4", 4, 100, "slice-cap:99")
	doppelgopher.Submit(cross(cur), "persist", "v1.8.1", "1111111111111111111111111111111111111111", "", 5, 50, "")

	println(doppelgopher.Render("runner/" + bob.String()))
}

// Output:
// # Runner g1u7y667z64x2h7vc6fmpcprgey4ck233jaww9zq
//
// [Back to the scoreboard](/r/doppelgopher/doppelgopher)
//
// | Run | Check | Release | Commit | Seed | Cases | Buckets |
// |---|---|---|---|---|---|---|
// | 2 | persist | v1.8.1 | 11111111 | 5 | 50 | 0 |
// | 1 | lang | v1.8.1 | 11111111 | 4 | 100 | 1 |
