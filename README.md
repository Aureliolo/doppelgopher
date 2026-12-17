<p align="center"><img src="docs/assets/logo-wide.svg" alt="Doppelgopher"></p>

# Doppelgopher

Doppelgopher checks your realm against every Gno release, and checks every Gno release against Go. For your realm, it deploys the realm on each Gno release and on `master`, runs its tests there, and names the first ref where the deploy is refused or a test fails.

Gno v1.9.0 breaks real code. It refuses four of the 15 public realm repositories we tried, which all deploy on v1.8.1. Each uses a local variable named `cur`. See [Running it on 15 realms](#running-it-on-15-realms).

## Quick start

You need Linux, macOS or Windows with Git Bash, `git`, `bash`, Go 1.27 or newer, and network access. A ref is a Gno release tag such as v1.8.1, or `master`, the development branch. `releases` builds each ref from the clone, so run it from the clone's directory, or pass `-src` with the clone's path. On a cold Go cache, building the tool and the first run each take several minutes, about 6 on a slow machine. On a fresh machine the build of the tool prints `go: downloading` lines, then can stay silent for minutes until it is done. The first run prints one `building` line per ref, then nothing until that ref is done. The refs build side by side, so the rows can finish minutes apart. Later runs reuse the builds. To see the output without installing, open [this GitHub Actions run](https://github.com/Aureliolo/doppelgopher/actions/runs/49794900722).

```
git clone https://github.com/Aureliolo/doppelgopher.git
cd doppelgopher
go build -o doppelgopher ./cmd/doppelgopher
./doppelgopher releases -pkg examples/cur -refs v1.8.1,v1.9.0,master
```

`examples/cur` is a small realm with a local variable named `cur`. From v1.9.0, `cur` is a contextual keyword, so the deploy is refused and the tests are not run. The command exits with code 1 and prints this table on stdout. Progress lines go to stderr.

```
gnomod.toml gno: 0.9

ref     deploy                                                                                                                                          tests
v1.8.1  ok                                                                                                                                              pass
v1.9.0  refused: gno.land/r/demo/cur/cur.gno:4:2: `cur` is a contextual keyword: it may only be declared as the first parameter of a crossing function  not run
master  refused: gno.land/r/demo/cur/cur.gno:4:2: `cur` is a contextual keyword: it may only be declared as the first parameter of a crossing function  not run

First break: v1.9.0
```

The first line is the `gno` field of the realm's `gnomod.toml`.

The second example breaks on the older release instead. `examples/shadow` deploys at every ref, but its test fails on v1.8.1 because of a miscompile that v1.9.0 fixes. The fix is [gnolang/gno#6058](https://github.com/gnolang/gno/pull/6058).

```
./doppelgopher releases -pkg examples/shadow -refs v1.8.1,v1.9.0,master
```

The exit code is 1, and the output is:

```
gnomod.toml gno: 0.9

ref     deploy  tests
v1.8.1  ok      fail: TestPick
v1.9.0  ok      pass
master  ok      pass

First break: v1.8.1
```

## Contents

For realm authors:

- [Across Gno releases](#across-gno-releases): the `releases` command
- [Your calls as separate transactions or one](#your-calls-as-separate-transactions-or-one-shapes): the `shapes` command
- [Use it in CI](#use-it-in-ci): a GitHub Actions job
- [Running it on 15 realms](#running-it-on-15-realms)
- [What a pass does not cover](#what-a-pass-does-not-cover)

For Gno maintainers:

- [Checking Gno itself](#checking-gno-itself): the `lang` and `persist` checks
- [Gno bugs found](#gno-bugs-found)
- [Scoreboard and the nightly run](#scoreboard-and-the-nightly-run)
- [Related projects](#related-projects)

## Across Gno releases

Run this from the clone, and point `releases` at the directory of your realm:

```
./doppelgopher releases -pkg ../myrealm [-src .] [-refs v1.8.1,v1.9.0,master] [-dep ../mypackage] [-summary summary.md]
```

For each ref it builds that Gno ref, deploys the realm through that ref's VM keeper, the code a gno.land node uses to accept a package, and runs the realm's `gno test` with that ref. The keeper applies its own checks: type check, imports and package rules. Without `-refs` it asks GitHub for the refs that `scripts/gno-refs.sh` lists: `master` and every release from v1.7.0. Pass `-refs` for the releases you support. `-src` is the clone's directory, `.` by default, so pass it when you run from another directory. `releases` builds Gno from each ref and runs its code natively as you, with your whole environment, and `master` is code nobody has reviewed. The first run builds each ref from source and takes a few minutes for each. Later runs reuse the build of every ref, found by its commit, so a rerun with cached builds takes about a minute. The builds are kept in a `doppelgopher` folder under your user cache directory, such as `~/.cache` on Linux. Delete that folder to clear them, or pass `-no-cache` to build every ref afresh and keep nothing. The Gno modules it downloads stay in your Go module cache. `-summary` writes the same table as Markdown, for a GitHub job summary. `-dep` takes the directory of a package the realm imports and may repeat. Each is deployed before the realm at every ref, in the order given, so a dep that imports another dep comes after it. Progress goes to stderr, one line as each ref starts and one as its row finishes, or one saying why it failed, and the table goes to stdout. Under a failing test's row, stderr shows the first lines of its message. When a deploy is refused for an import the ref's examples lack, stderr says to pass `-dep` for it. The table and the exit code do not change.

The exit code of `releases` is 0 when no ref breaks the realm, 1 when a ref breaks it, and 2 when the tool itself fails. Exit 0 with no tests means the realm deploys at every ref, and its behaviour was not checked. The tests column says `pass` or `fail` with the first failing test. It says `none` when the realm has no tests, and `not run` after a refused deploy.

`./doppelgopher deploy -pkg DIR [-dep DIR]` deploys one package on the Gno version in `go.mod`, without running its tests. It exits 0 when the deploy is accepted, so `deploy -pkg examples/cur` exits 0, because that Gno is v1.8.1, which predates the `cur` keyword rule that v1.9.0 and `master` refuse. It exits 1 and prints the first line of the reason when it is refused. It exits 2 on any other error. `-dep` may repeat.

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

The realm is deployed at `gno.land/r/<package name>`. It can import the standard library and any `gno.land/p` or `gno.land/r` package in the examples folder of the Gno version in `go.mod`, which are deployed first. An import the examples lack is named in the error. `-dep` takes the directory of a package the realm imports, may repeat, and works as it does for `releases`.

## Use it in CI

Add one step to a job that has checked out the realm:

```yaml
name: gno-releases
on: push
permissions:
  contents: read
jobs:
  releases:
    runs-on: ubuntu-latest
    timeout-minutes: 40
    steps:
      - uses: actions/checkout@v6
      - uses: Aureliolo/doppelgopher@v1
        with:
          refs: v1.8.1,v1.9.0,master
```

The inputs are `pkg` (the realm's directory, the workspace by default), `refs` (`v1.8.1,v1.9.0,master` by default) and `deps` (an optional comma list of directories, as `-dep`). The action caches each Gno build by the ref's commit.

The step fails when a ref breaks the realm (exit code 1). The table appears in the job summary. The outputs `exit-code` (0 works, 1 a ref breaks the realm, 2 a tool error) and `summary` (the table file) let a later step tell them apart.

## Forecast for mainnet realms

`forecast` checks every realm deployed on Gno mainnet against the next releases. It reads the realms from the chain with `vm/qfile`, fetches their imports in dependency order and runs each realm through the same deploy and test pass as `releases`. Nothing is sent to the chain.

```
doppelgopher forecast -out forecast-out -summary forecast.md
doppelgopher forecast -prefix gno.land/r/demo/ -refs v1.8.1,master
doppelgopher forecast -paths realms.txt -j 4 -fetch-j 6
```

The default refs are v1.8.1, v1.9.0 and `master`. The default prefix is every `gno.land/r/` path. `-rpc` names the node. `-paths FILE` lists realm paths, one per line, instead of a prefix.

`forecast.json` holds every realm and its result per ref: `ok`, `refused`, `fail` or `error`, with the first line of the reason. A realm that cannot be fetched is skipped, with its reason. A realm whose check could not run is `error`, with its reason. Neither is dropped. The Markdown summary and the console give, per ref, "checked T, broken B, could not check E". T is the realms whose check ran, ok or broken. B is the realms refused or failing a test. E is the skipped realms plus the errors at that ref. Each realm that could not be checked is listed with its reason. A realm whose tests could not run, for example because a test-only import is not on the chain, counts as checked and ok, and its reason says the tests were not run. Realms are deployed as the creator their gnomod.toml names, or the address in their path. Then comes each break with its path, ref, kind and reason. The exit code is 0 whatever the result. Fetched sources are kept in `-out/src`, so a second run fetches nothing again.

`-submit` sends the counts (the total is T, the realms checked at that ref, never the ones that could not be checked), the full number of breaking realms and the first 300 breaks to the nightly board with the same signing as `submit`. It always includes v1.8.1 as the baseline.

## Running it on 15 realms

We ran `releases` on 15 public Gno realm repositories, at v1.8.1, v1.9.0 and `master`. We do not name them. They hold 17 realm packages, and five of the 15 repos import their own `p/` packages, which we passed with `-dep`. All 17 deployed and passed their tests at v1.8.1. At v1.9.0 and at `master`, 12 of the 17 deployed and passed, and 5 were refused. Those five packages are in four of the 15 repos, each refused for a local variable named `cur`. So v1.9.0 breaks four of 15 public realm repositories. The other 11 deployed and passed at all three refs. `examples/cur` reproduces the pattern. This is the output for one of the four, with the owner address and name replaced:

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

## Checking Gno itself

`lang` and `persist` look for bugs in Gno, not in your realm. `lang` compares random Go programs run through Go and Gno, and `persist` runs a random realm in three transaction shapes and compares the final state. Each difference goes into a bucket with a verdict. The commands are below. [docs/maintainers.md](docs/maintainers.md) has the buckets, how to catalogue a difference and the gate to run before a change.

### Running the checks

These two checks run behind the scoreboard.

Build the `doppelgopher` binary as in the Quick start, then:

```
eval "$(bash scripts/gno.sh)"
./doppelgopher lang -gno "$DOPPELGOPHER_GNO" -gnoroot "$DOPPELGOPHER_GNOROOT" \
  -gno-ref "$DOPPELGOPHER_GNO_REF" -cases 40 -seed 1 -out lang.json
./doppelgopher persist -cases 12 -seed 2 -out persist.json
./doppelgopher validate lang.json
./doppelgopher validate persist.json
```

`scripts/gno.sh` clones Gno v1.8.1 into `.cache` in the repo, checks its commit and builds the `gno` binary. It prints one line of `export` commands that the `eval` runs, which sets three variables. A git warning that the tag "is not a commit" is harmless.

Each check prints `wrote lang.json` (`persist` prints nothing), and `validate` prints `ok` for each report. With these seeds you get 9 buckets from `lang.json` and 1 from `persist.json`. The output depends on the Go version too, so a different Go release can change the `lang` buckets.

**lang** (Go against Gno) generates random Go programs that are valid in both languages. It builds and runs each one with real Go and with `gno run`, and compares the output, the panic text and the exit status. Math results one last-bit step apart count as equal, because Go computes some of them in assembly and Gno does not. Cases 0 to 5 are six fixed hand-written probes, one construct each, and they count in `cases` like any other.

Example: `-cases 40 -seed 1` found this in the bucket `append-capacity-growth`, seen in 4 of 40 cases. The program is shown here without its small output helpers.

```go
x := []int{1, 2, 3}
y := append(x, 4)
y[0] = 9
// prints length, capacity and values of x and y
```

```
Go:  @append-capacity-growth: [3/3:1,2,3,][4/6:9,2,3,4,]
Gno: @append-capacity-growth: [3/3:1,2,3,][4/4:9,2,3,4,]
```

Go grows the capacity to 6 and Gno to 4. The report's verdict is `known`, with issue 6613. `known.json` marks the issue as found by this tool, so the scoreboard shows `found by Doppelgopher`.

**persist** (does state survive) generates a random realm with tangled state: maps, slices, pointers and values shared between objects. It runs a list of operations three ways: as one transaction, as one transaction per operation, and as one crossing call. The final state, the panics and the errors must agree.

Example: `-cases 12 -seed 2` found the bucket `foreign-object-direct-write` in 1 of 12 cases. The realm `tb` hands its map to a second realm with `sink.PutMap(cross(cur), mo)` in operation 0. Operation 1 then calls `sink.MutMap(cross(cur))`, which writes to that map. The report's `left` and `right` texts are:

```
left:  not run: the operation fails as a transaction of its own
right: Op1: cannot directly modify readonly tainted object (use a method or crossing function): m<VPBlock(2,0)>[(const ("sink" string))]
```

The verdict is `intended`, because Gno forbids a realm to write directly into an object that another realm owns.

Flags that both checks share: `-cases`, `-seed`, `-workers` (default 4) and `-out`. `persist` runs on the Gno version linked in `go.mod`. `lang` can test any Gno build that you give it with `-gno`, and `-gno-commit` names its commit if the binary cannot say. The same seed, case count, Gno commit and Go release give the same buckets and counts. A case that times out goes into its own bucket, `timeout`.

## Gno bugs found

Three are filed issues awaiting triage. The fourth is a new trigger posted as a comment on an open issue. Each names the check that found it and its bucket in the catalogue.

- [gnolang/gno#6612](https://github.com/gnolang/gno/issues/6612): Gno cannot recover a nil pointer dereference through a pointer to an unnamed struct. Found by `lang`, bucket `nil-dereference`.
- [gnolang/gno#6613](https://github.com/gnolang/gno/issues/6613): `append` grows capacity only to the new length, so `append` loops cost quadratic gas and `io.ReadAll` calls `Read` once per byte. Found by `lang`, bucket `append-capacity-growth`.
- [gnolang/gno#6614](https://github.com/gnolang/gno/issues/6614): a valid `[...]T` array literal with out-of-order keys is refused. Found by `lang`, bucket `out-of-order-array-literal`.
- [Comment on gnolang/gno#5694](https://github.com/gnolang/gno/issues/5694#issuecomment-7636894117): a new trigger for this open issue. One operation passes a fresh aliased object to another realm, and Gno panics with "unexpected unreal object". Found by `persist`, bucket `unreal-object-single-op`.

## Scoreboard and the nightly run

`realm/` is the scoreboard, a Gno realm that stores run reports and shows them on gnoweb. It has these pages:

- an Overview home page that says what Doppelgopher is, with the forecast headline and the Gno bugs found
- a Forecast, which lists the mainnet realms that break on the newest release, as sent by `SubmitForecast(cur, ref, gnoCommit, total, broken, breaks)`. `broken` is the true number of breaking realms. `breaks` lists at most 300 of them, one `path`, `kind` and `reason` per line separated by tabs, so the headline can say more than the page lists
- Releases, the latest run for each check and release
- Differences, every bucket on the newest ref
- About, which explains the checks and the verdict words
- a page for each ref
- a page for each bucket, with its example, its program and a chart of its presence across releases
- a page for each runner

Anyone can submit a run, and the caller's address is the runner. Runs cannot be edited or deleted. The realm checks the shape of every run and rejects a bad one whole. Only the deployer can set a bucket's title, verdict, issue and example. The deployer names one official runner, the nightly job. Only its runs are charted. A bucket whose issue was filed from Doppelgopher's own findings shows as `found` in the Differences and release lists and as `found by Doppelgopher` on its own page. `known.json` marks it with `"found": true`, as in `{"id": "...", "title": "...", "issue": 1234, "found": true}`. Results from other runners show under their own address.

Live scoreboard on mainnet: https://gno.land/r/g1kdhy7jlnxp7fu5smkp82aytm78w0kgqdwr8k3y/doppelgopher

Testnet scoreboard on Onyx: https://onyx.testnets.gno.land/r/g1kdhy7jlnxp7fu5smkp82aytm78w0kgqdwr8k3y/board5/doppelgopher

The mainnet board holds runs submitted by hand, and the nightly job fills the Onyx testnet board.

`realm/gnomod.toml` names `gno.land/r/doppelgopher/doppelgopher`, which is the local name. The deployed paths are the mainnet and Onyx ones above.

The nightly workflow is a GitHub Actions job. Every night it runs `lang` and `persist` against Gno's `master` and every release from v1.7.0, and sends the reports to the scoreboard realm. After each run it adds a catalogue entry for every new bucket. Until then, a new bucket shows as `uncatalogued`, meaning it has no title or verdict yet. [docs/nightly.md](docs/nightly.md) has the setup, the `submit` and `catalogue` commands and the local node test.

## Related projects

| Project | What it does | How Doppelgopher differs |
|---|---|---|
| gnodiff ([gnolang/gno PR 6539](https://github.com/gnolang/gno/pull/6539)) | Differential fuzzer of Go against Gno, built inside the gno repository and run on its one Gno version | The `lang` check also compares Go and Gno. Doppelgopher runs it at every ref and charts the buckets across releases. |
| Go test corpus as Gno conformance ledger ([gnolang/gno issue 6344](https://github.com/gnolang/gno/issues/6344)) | Proposes running Go's own test suite against Gno to track conformance, with the type checker built on it | `releases` tests your own realm at each ref and names the first ref that breaks it. |
| gnoreplay (gnoverse) | Replays recorded chain transactions against a Gno build | Doppelgopher does not replay chain history. It deploys your realm and runs its tests, and `shapes` runs the calls you list in two shapes. |

## Licence

MIT. See [LICENSE](LICENSE).

The gopher is derived from the Go gopher, designed by Renee French (CC BY 4.0). The gnome is an original illustration and is not an official Gno.land mark.
