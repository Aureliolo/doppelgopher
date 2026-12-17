# Checking your realm

The commands for realm authors. The [README](../README.md) has the quick start and the GitHub Action.

## Across Gno releases

Run this from the clone, and point `releases` at the directory of your realm:

```
./doppelgopher releases -pkg ../myrealm [-src .] [-refs v1.8.1,v1.9.0,master] [-dep ../mypackage] [-summary summary.md]
```

For each ref it builds that Gno ref, deploys the realm through that ref's VM keeper, the code a gno.land node uses to accept a package, and runs the realm's `gno test` with that ref. The keeper applies its own checks: type check, imports and package rules.

- Without `-refs` it asks GitHub for the refs that `scripts/gno-refs.sh` lists: `master` and every release from v1.7.0. Pass `-refs` for the releases you support.
- `-src` is the clone's directory, `.` by default, so pass it when you run from another directory.
- `-summary` writes the same table as Markdown, for a GitHub job summary.
- `-dep` takes the directory of a package the realm imports and may repeat. Each is deployed before the realm at every ref, in the order given, so a dep that imports another dep comes after it.
- The first run builds each ref from source and takes a few minutes for each. Later runs reuse the build of every ref, found by its commit, so a rerun with cached builds takes about a minute.
- The builds are kept in a `doppelgopher` folder under your user cache directory, such as `~/.cache` on Linux. Delete that folder to clear them, or pass `-no-cache` to build every ref afresh and keep nothing. The Gno modules it downloads stay in your Go module cache.
- `releases` builds Gno from each ref and runs its code natively as you, with your whole environment, and `master` is code nobody has reviewed.
- Progress goes to stderr, one line as each ref starts and one as its row finishes, or one saying why it failed. The table goes to stdout. Under a failing test's row, stderr shows the first lines of its message.
- When a deploy is refused for an import the ref's examples lack, stderr says to pass `-dep` for it. The table and the exit code do not change.

The exit code of `releases` is 0 when no ref breaks the realm, 1 when a ref breaks it, and 2 when the tool itself fails. Exit 0 with no tests means the realm deploys at every ref, and its behaviour was not checked. The tests column says `pass` or `fail` with the first failing test. It says `none` when the realm has no tests, and `not run` after a refused deploy.

`./doppelgopher deploy -pkg DIR [-dep DIR]` deploys one package on the Gno version in `go.mod`, without running its tests. It checks against v1.9.0, the release mainnet runs, and so does `shapes`. It exits 0 when the deploy is accepted. `deploy -pkg examples/cur` exits 1 and prints "`cur` is a contextual keyword: it may only be declared as the first parameter of a crossing function", the first line of the reason. It exits 1 in that case, when the deploy is refused. It exits 2 on any other error. `-dep` may repeat.

## Your calls as separate transactions or one: `shapes`

`shapes` is separate from the release check. It runs on one Gno release only, the version in this repository's `go.mod`. `doppelgopher shapes -pkg DIR -calls FILE [-dep DIR]` deploys the realm in DIR on one fresh in-process keeper and runs the calls as one transaction each. It then deploys the realm on a second fresh keeper and sends all the calls as the messages of one transaction. The same user sends both, so `IsUserCall` checks behave as on a chain. It prints each call whose result or panic differs, and any difference in `Render("")` after the last call. Exit 0 means the shapes agree, 1 a difference, and 2 a refused deploy or any other error, such as a bad calls file.

FILE has one call per line: the function name, then its arguments separated by spaces, each as one `-args` value of `gnokey maketx call`. An argument with spaces goes in double quotes. A `#` at the start of a word starts a comment.

```
# function  arguments
Add
AddThenFail
Add
```

`examples/tally` has `Add`, which adds 1 to a counter, and `AddThenFail`, which adds 10 and then panics. Run against it with `./doppelgopher shapes -pkg examples/tally -calls examples/tally/calls.txt`, the file above prints the lines below and exits 1.

```
call 3 (Add) diverged
  one transaction each: ok: (2 int)
  one transaction:      panic: not run: an earlier call aborted the transaction
call 2 (AddThenFail) aborted the one transaction, which undid the 1 call(s) before it
  panic: boom
Render after the last call diverged
  one transaction each: 2
  one transaction:      0
```

As on a real chain, the first failing call aborts the one transaction and undoes the calls before it, so the first `Add` is lost and the last one is not run. Sent one by one, the first `Add` and the last `Add` both count. The tool names the aborting call and how many earlier calls it undid, but only when earlier calls ran.

The realm is deployed at `gno.land/r/<package name>`, whatever the module line of its `gnomod.toml` says. It can import the standard library and any `gno.land/p` or `gno.land/r` package in the examples folder of the Gno version in `go.mod`, which are deployed first. An import the examples lack is named in the error. `-dep` takes the directory of a package the realm imports, may repeat, and works as it does for `releases`.

## Running it on 15 realms

We ran `releases` on 15 public Gno realm repositories, at v1.8.1, v1.9.0 and `master`. We do not name them. They hold 17 realm packages, and five of the 15 repos import their own `p/` packages, which we passed with `-dep`. All 17 deployed and passed their tests at v1.8.1. At v1.9.0 and at `master`, 12 of the 17 deployed and passed, and 5 were refused. Those five packages are in four of the 15 repos, each refused for a local variable named `cur`. So v1.9.0 breaks four of 15 public realm repositories. The other 11 deployed and passed at all three refs. `examples/cur` reproduces the pattern, and `examples/shadow` shows a test that fails on v1.8.1 and passes from v1.9.0. This is the output for one of the four, with the owner address and name replaced:

```
gnomod.toml gno: 0.9

ref     deploy                                                                                                                                                               tests
v1.8.1  ok                                                                                                                                                                   pass
v1.9.0  refused: gno.land/r/g1exampleowner/myrealm/v2/realm.gno:232:2: `cur` is a contextual keyword: it may only be declared as the first parameter of a crossing function  not run
master  refused: gno.land/r/g1exampleowner/myrealm/v2/realm.gno:232:2: `cur` is a contextual keyword: it may only be declared as the first parameter of a crossing function  not run

First break: v1.9.0
```

The exit code was 1.

`releases` deploys a realm's own `p/` packages first when you pass each one with `-dep`. Without it, three of the four realms that break would show as refused at every ref. It would name v1.9.0 correctly for the fourth.

## What a pass does not cover

A pass means every ref you named deployed the realm and passed its tests. It does not prove the realm works on a live chain.

- The keeper runs in process. There are no fees, gas limits, signatures or chain parameters, so a deploy that passes here can still fail on a node.
- Your own `p/` packages are deployed only when you pass them with `-dep`. Without it a realm that imports one shows as refused at every ref.
- Releases you leave out of `-refs` are not checked.
