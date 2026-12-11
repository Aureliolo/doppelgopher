package persist

import (
	"errors"
	"fmt"
	"strings"

	"github.com/gnolang/gno/gno.land/pkg/gnoland/ugnot"
	"github.com/gnolang/gno/gno.land/pkg/sdk/vm"
	"github.com/gnolang/gno/gnovm/pkg/gnolang"
	bft "github.com/gnolang/gno/tm2/pkg/bft/types"
	"github.com/gnolang/gno/tm2/pkg/crypto"
	"github.com/gnolang/gno/tm2/pkg/db/memdb"
	"github.com/gnolang/gno/tm2/pkg/log"
	"github.com/gnolang/gno/tm2/pkg/sdk"
	"github.com/gnolang/gno/tm2/pkg/sdk/auth"
	"github.com/gnolang/gno/tm2/pkg/sdk/bank"
	"github.com/gnolang/gno/tm2/pkg/sdk/params"
	"github.com/gnolang/gno/tm2/pkg/std"
	"github.com/gnolang/gno/tm2/pkg/store"
	"github.com/gnolang/gno/tm2/pkg/store/bptree"
	"github.com/gnolang/gno/tm2/pkg/store/dbadapter"
)

const (
	chainID      = "test-chain-id"
	chainHeight  = 42
	callerFunds  = 2_000_000_000_000
	maxErrorLine = 300
)

var errPanic = errors.New("panic")

// chain is an in-process Gno VM keeper on a memory multistore.
type chain struct {
	ctx    sdk.Context
	stores store.MultiStore
	keeper *vm.VMKeeper
	caller crypto.Address
}

// newChain boots a keeper with the stdlib and the avl package loaded, and one funded caller.
func newChain(tc *toolchain) (*chain, error) {
	return protect(func() (*chain, error) { return boot(tc) })
}

// protect runs f and turns a panic in it into an error, since the Gno VM reports some faults by panicking.
//
//nolint:ireturn // the result type is the caller's own
func protect[T any](f func() (T, error)) (T, error) {
	var (
		res T
		err error
	)

	func() {
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("%w: %v", errPanic, r)
			}
		}()

		res, err = f()
	}()

	return res, err
}

func boot(tc *toolchain) (*chain, error) {
	db := memdb.NewMemDB()
	baseKey := store.NewStoreKey("baseCapKey")
	iavlKey := store.NewStoreKey("iavlCapKey")
	stores := store.NewCommitMultiStore(db)
	stores.MountStoreWithDB(baseKey, dbadapter.StoreConstructor, db)
	stores.MountStoreWithDB(iavlKey, bptree.FastStoreConstructor, db)

	err := stores.LoadLatestVersion()
	if err != nil {
		return nil, fmt.Errorf("load stores: %w", err)
	}

	ctx := sdk.NewContext(
		sdk.RunTxModeDeliver,
		stores,
		&bft.Header{ChainID: chainID, Height: chainHeight},
		log.NewNoopLogger(),
	)
	prmk := params.NewParamsKeeper(iavlKey)
	acck := auth.NewAccountKeeper(
		iavlKey,
		prmk.ForModule(auth.ModuleName),
		std.ProtoBaseAccount,
		std.ProtoBaseSessionAccount,
	)
	bankk := bank.NewBankKeeper(acck, prmk.ForModule(bank.ModuleName), iavlKey, []string{"ugnot"})
	keeper := vm.NewVMKeeper(baseKey, iavlKey, acck, bankk, prmk)
	prmk.Register(auth.ModuleName, acck)
	prmk.Register(bank.ModuleName, bankk)
	prmk.Register(vm.ModuleName, keeper)

	err = setParams(ctx, acck, bankk, keeper)
	if err != nil {
		return nil, err
	}

	loadStdlib(ctx, stores, keeper, tc.stdlibDir)

	c := &chain{
		ctx:    ctx,
		stores: stores,
		keeper: keeper,
		caller: crypto.AddressFromPreimage([]byte("caller")),
	}

	err = c.fund(acck, bankk)
	if err != nil {
		return nil, err
	}

	err = c.deploy(avlPath, tc.avl)
	if err != nil {
		return nil, fmt.Errorf("deploy avl: %w", err)
	}

	return c, nil
}

func loadStdlib(ctx sdk.Context, stores store.MultiStore, keeper *vm.VMKeeper, dir string) {
	boot := stores.MultiCacheWrap()
	keeper.Initialize(log.NewNoopLogger(), boot)

	stdlibCtx := keeper.MakeGnoTransactionStore(ctx.WithMultiStore(boot))
	keeper.LoadStdlibCached(stdlibCtx, dir)
	keeper.CommitGnoTransactionStore(stdlibCtx)
	boot.MultiWrite()
	keeper.PopulateStdlibCache()
}

func (c *chain) fund(acck auth.AccountKeeper, bankk bank.BankKeeper) error {
	_, err := c.tx(func(ctx sdk.Context) (string, error) {
		acck.SetAccount(ctx, acck.NewAccountWithAddress(ctx, c.caller))

		return "", bankk.SetCoins(ctx, c.caller, std.MustParseCoins(ugnot.ValueString(callerFunds)))
	})
	if err != nil {
		return fmt.Errorf("fund caller: %w", err)
	}

	return nil
}

func setParams(
	ctx sdk.Context,
	acck auth.AccountKeeper,
	bankk bank.BankKeeper,
	keeper *vm.VMKeeper,
) error {
	err := acck.SetParams(ctx, auth.DefaultParams())
	if err != nil {
		return fmt.Errorf("auth params: %w", err)
	}

	err = bankk.SetParams(ctx, bank.DefaultParams())
	if err != nil {
		return fmt.Errorf("bank params: %w", err)
	}

	err = keeper.SetParams(ctx, vm.DefaultParams())
	if err != nil {
		return fmt.Errorf("vm params: %w", err)
	}

	return nil
}

// tx runs f as one transaction on its own cache-wrapped multistore and a fresh Gno transaction store,
// so every transaction reloads its objects from storage. It commits only when f neither fails nor panics.
func (c *chain) tx(f func(ctx sdk.Context) (string, error)) (string, error) {
	cache := c.stores.MultiCacheWrap()
	ctx := c.keeper.MakeGnoTransactionStore(c.ctx.WithMultiStore(cache))

	return protect(func() (string, error) {
		res, err := f(ctx)
		if err != nil {
			return "", err
		}

		c.keeper.CommitGnoTransactionStore(ctx)
		cache.MultiWrite()

		return res, nil
	})
}

func (c *chain) deploy(path string, files []*std.MemFile) error {
	_, err := c.tx(func(ctx sdk.Context) (string, error) {
		return "", c.keeper.AddPackage(ctx, vm.NewMsgAddPackage(c.caller, path, files))
	})

	return err
}

func (c *chain) deployRealm(path, source string) error {
	return c.deploy(path, []*std.MemFile{
		{Name: "gnomod.toml", Body: gnolang.GenGnoModLatest(path)},
		{Name: "realm.gno", Body: source},
	})
}

func (c *chain) call(path, fn string) (string, error) {
	return c.tx(func(ctx sdk.Context) (string, error) {
		return c.keeper.Call(ctx, vm.NewMsgCall(c.caller, nil, path, fn, nil))
	})
}

func (c *chain) run(source string) (string, error) {
	return c.tx(func(ctx sdk.Context) (string, error) {
		return c.keeper.Run(ctx, vm.NewMsgRun(c.caller, nil, []*std.MemFile{
			{Name: "gnomod.toml", Body: gnolang.GenGnoModLatest("gno.land/r/run")},
			{Name: "script.gno", Body: source},
		}))
	})
}

// query evaluates expr read-only against the committed state, as a fresh query would.
func (c *chain) query(path, expr string) (string, error) {
	return protect(func() (string, error) {
		res, err := c.keeper.QueryEval(c.ctx.WithMultiStore(c.stores.MultiCacheWrap()), path, expr)
		if err != nil {
			return "", fmt.Errorf("query %s: %w", expr, err)
		}

		return res, nil
	})
}

// firstLine is the first line of an error, shortened, which is what a case reports.
func firstLine(err error) string {
	line, _, _ := strings.Cut(err.Error(), "\n")

	return line[:min(len(line), maxErrorLine)]
}
