package persist

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"time"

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
	modFile      = "gnomod.toml"
	chainID      = "test-chain-id"
	chainHeight  = 42
	callerFunds  = 2_000_000_000_000
	maxErrorLine = 300
	// maxGas stops a runaway case in the VM itself, so a timeout does not depend on the machine's load.
	maxGas = 20_000_000_000
)

var errPanic = errors.New("panic")

// Block is the height and time the keeper's context carries, which a realm reads as the chain's block.
type Block struct {
	Height int64
	Time   time.Time
}

// defaultBlock is the fixed block every run uses unless it is given one, so a realm never sees the zero time.
var defaultBlock = Block{
	Height: chainHeight,
	Time:   time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC),
}

// chain is an in-process Gno VM keeper on a memory multistore.
type chain struct {
	ctx    sdk.Context
	stores store.MultiStore
	keeper *vm.VMKeeper
	acck   auth.AccountKeeper
	bankk  bank.BankKeeper
	caller crypto.Address
	// gasLimit is the gas one transaction may use.
	gasLimit int64
}

// newChain boots a keeper with the stdlib and the avl package loaded, and one funded caller.
func newChain(tc *toolchain) (*chain, error) { return newChainAt(tc, defaultBlock) }

// newChainAt is newChain with the block the context carries.
func newChainAt(tc *toolchain, block Block) (*chain, error) {
	return protect(func() (*chain, error) { return boot(tc, block) })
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

func boot(tc *toolchain, block Block) (*chain, error) {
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
		&bft.Header{ChainID: chainID, Height: block.Height, Time: block.Time},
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

	c := &chain{
		ctx:      ctx,
		stores:   stores,
		keeper:   keeper,
		acck:     acck,
		bankk:    bankk,
		caller:   crypto.AddressFromPreimage([]byte("caller")),
		gasLimit: maxGas,
	}

	err = c.setParams()
	if err != nil {
		return nil, err
	}

	c.loadStdlib(tc.stdlibDir)

	err = c.fund()
	if err != nil {
		return nil, err
	}

	err = c.deploy(avlPath, tc.avl)
	if err != nil {
		return nil, fmt.Errorf("deploy avl: %w", err)
	}

	return c, nil
}

func (c *chain) loadStdlib(dir string) {
	boot := c.stores.MultiCacheWrap()
	c.keeper.Initialize(log.NewNoopLogger(), boot)

	stdlibCtx := c.keeper.MakeGnoTransactionStore(c.ctx.WithMultiStore(boot))
	loadStdlibCached(c.keeper.LoadStdlibCached, stdlibCtx, dir)
	c.keeper.CommitGnoTransactionStore(stdlibCtx)
	boot.MultiWrite()
	c.keeper.PopulateStdlibCache()
}

// loadStdlibCached calls the keeper's LoadStdlibCached, which takes a directory path up to Gno v1.8 and an fs.FS on
// master. The type switch compiles against both, so one source builds at every ref.
//
//nolint:gocritic // ctx is handed on by value, as the keeper takes it
func loadStdlibCached[A any](load func(sdk.Context, A), ctx sdk.Context, dir string) {
	switch f := any(load).(type) {
	case func(sdk.Context, string):
		f(ctx, dir)
	case func(sdk.Context, fs.FS):
		f(ctx, os.DirFS(dir))
	default:
		panic("unsupported LoadStdlibCached signature")
	}
}

func (c *chain) fund() error {
	_, err := c.tx(func(ctx sdk.Context) (string, error) {
		c.acck.SetAccount(ctx, c.acck.NewAccountWithAddress(ctx, c.caller))

		return "", c.bankk.SetCoins(
			ctx,
			c.caller,
			std.MustParseCoins(ugnot.ValueString(callerFunds)),
		)
	})
	if err != nil {
		return fmt.Errorf("fund caller: %w", err)
	}

	return nil
}

func (c *chain) setParams() error {
	ctx := c.ctx

	err := c.acck.SetParams(ctx, auth.DefaultParams())
	if err != nil {
		return fmt.Errorf("auth params: %w", err)
	}

	err = c.bankk.SetParams(ctx, bank.DefaultParams())
	if err != nil {
		return fmt.Errorf("bank params: %w", err)
	}

	err = c.keeper.SetParams(ctx, vm.DefaultParams())
	if err != nil {
		return fmt.Errorf("vm params: %w", err)
	}

	return nil
}

// tx runs f as one transaction on its own cache-wrapped multistore and a fresh Gno transaction store,
// so every transaction reloads its objects from storage. It commits only when f neither fails nor panics.
func (c *chain) tx(f func(ctx sdk.Context) (string, error)) (string, error) {
	cache := c.stores.MultiCacheWrap()

	return protect(func() (string, error) {
		ctx := c.keeper.MakeGnoTransactionStore(
			c.ctx.WithMultiStore(cache).WithGasMeter(store.NewGasMeter(c.gasLimit)),
		)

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

// asNew leaves the context as a new deploy meets it.
//
//nolint:gocritic // ctx is handed on by value, as the keeper takes it
func asNew(ctx sdk.Context) sdk.Context {
	return ctx
}

// deployAs deploys the package with creator as the deployer, which owns what the package's init checks. An account
// that does not exist yet is made and funded. With asOnChain the package is one the chain already holds, so rules that
// only gate new deploys are waived, as they are when mainnet loads it for an importer.
func (c *chain) deployAs(
	creator crypto.Address,
	path string,
	files []*std.MemFile,
	admit func(sdk.Context) sdk.Context,
) error {
	_, err := c.tx(func(ctx sdk.Context) (string, error) {
		ctx = admit(ctx)

		if c.acck.GetAccount(ctx, creator) == nil {
			c.acck.SetAccount(ctx, c.acck.NewAccountWithAddress(ctx, creator))

			err := c.bankk.SetCoins(
				ctx,
				creator,
				std.MustParseCoins(ugnot.ValueString(callerFunds)),
			)
			if err != nil {
				return "", fmt.Errorf("fund creator: %w", err)
			}
		}

		return "", c.keeper.AddPackage(ctx, vm.NewMsgAddPackage(creator, path, files))
	})

	return err
}

func (c *chain) deployRealm(path, source string) error {
	return c.deploy(path, []*std.MemFile{
		{Name: modFile, Body: gnolang.GenGnoModLatest(path)},
		{Name: "realm.gno", Body: source},
	})
}

func (c *chain) call(path, fn string, args ...string) (string, error) {
	return c.tx(func(ctx sdk.Context) (string, error) {
		return c.keeper.Call(ctx, vm.NewMsgCall(c.caller, nil, path, fn, args))
	})
}

func (c *chain) run(source string) (string, error) {
	return c.tx(func(ctx sdk.Context) (string, error) {
		return c.keeper.Run(ctx, vm.NewMsgRun(c.caller, nil, []*std.MemFile{
			{Name: modFile, Body: gnolang.GenGnoModLatest("gno.land/r/run")},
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
