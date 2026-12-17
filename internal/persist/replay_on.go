//go:build gno_replay

package persist

import (
	"github.com/gnolang/gno/tm2/pkg/sdk"
	"github.com/gnolang/gno/tm2/pkg/sdk/auth"
)

//nolint:gocritic // ctx is handed on by value, as the keeper takes it
func asOnChain(ctx sdk.Context) sdk.Context {
	return ctx.WithValue(auth.GenesisReplayKey{}, true)
}
