# Doppelgopher

**Will your realm still deploy and work on the next Gno release?**

Doppelgopher deploys your realm through the keeper of each Gno release and of `master`, runs its tests with that release, and tells you the first ref that refuses it. A second check, `shapes`, runs your calls as separate transactions and as one transaction on the Gno version linked in `go.mod`, and shows any difference.

```
./doppelgopher releases -pkg DIR
```

The Quick start below shows the output for `examples/cur`, a small realm with a local variable named `cur`.

The name `cur` is now reserved, and `gno test` and a deploy on `master` check it. The realm deploys on every release and is refused by `master`.

Evidence: a separate pass over 15 public realm repositories checked v1.7.0, v1.8.1 and `master`. 4 deployed at v1.7.0 and v1.8.1 and were refused by `master`, because of a local variable named `cur`. The other 11 passed at all three refs. The mechanism is checkable here: `examples/cur` is a small realm with a local variable named `cur`, and the Quick start below runs it. The 15 repository pass deployed each repository's own `p/` packages first. `releases` does not, so a realm that imports its own `p/` package shows as refused at every ref.

## Gno bugs found

Doppelgopher found these in Gno:

- [gnolang/gno#6612](https://github.com/gnolang/gno/issues/6612): Gno cannot recover a nil pointer dereference through a pointer to an unnamed struct.
- [gnolang/gno#6613](https://github.com/gnolang/gno/issues/6613): `io.ReadAll` calls `Read` once per byte, and `append` loops cost quadratic gas, because `append` grows to cap == len.
- [gnolang/gno#6614](https://github.com/gnolang/gno/issues/6614): a valid `[...]T` array literal with out of order keys is refused.
- [Comment on gnolang/gno#5694](https://github.com/gnolang/gno/issues/5694#issuecomment-7636894117): a global resliced from itself and passed to another realm panics with "unexpected unreal object".

## Quick start

You need Linux or macOS, `git`, `bash`, and Go 1.27 or newer. The first run needs network access, to fetch Go modules, which include each Gno ref. Allow a few minutes, mostly for building Gno.

```
git clone https://github.com/Aureliolo/doppelgopher.git
cd doppelgopher
go build -o doppelgopher ./cmd/doppelgopher
./doppelgopher releases -pkg examples/cur -refs v1.7.0,v1.8.1,master
```

`examples/cur` is a realm with a local variable named `cur`. This is the real output, and the exit code is 1:

```
gnomod.toml gno: 0.9

ref     deploy                                                                                                                                          tests
v1.7.0  ok                                                                                                                                              pass
v1.8.1  ok                                                                                                                                              pass
master  refused: gno.land/r/demo/cur/cur.gno:4:2: `cur` is a contextual keyword: it may only be declared as the first parameter of a crossing function  not run

First break: master
```

Point `-pkg` at your own realm to check it the same way. Nothing is installed globally. Without `-refs`, every ref that `scripts/gno-refs.sh` lists is checked.

## Across Gno releases

From a clone of this repository, point `releases` at the directory of your package:

```
./doppelgopher releases -pkg ../myrealm [-refs v1.7.0,v1.8.1,master] [-summary summary.md]
```

For each ref it builds that Gno release, deploys the package through the release's keeper (the deploy gate, as a deploy transaction does) and runs the package's `gno test` with that release. Without `-refs` it checks every ref that `scripts/gno-refs.sh` lists. It also shows the `gno` field of your `gnomod.toml`. Progress goes to stderr, one line as each ref starts and one as its row finishes, and the table goes to stdout. Allow a few minutes: each ref is built from source with a private Go cache, which is deleted afterwards. `-summary` writes the same table as Markdown, for a GitHub job summary.

The output looks like the example at the top, with one row for each ref.

The exit code is 0 when the package works at every ref, 1 when one breaks, and 2 when the tool itself fails. The tests column says `pass`, `fail` with the first failing test, `none` when the package has no tests, or `not run` when the deploy was refused, since the tests are then not run at that ref.

## Separate transactions against one transaction

`doppelgopher shapes -pkg DIR -calls FILE` deploys the realm in DIR on one fresh local chain and runs the calls as one transaction each. It then does the same on another fresh chain with all the calls as the messages of one transaction, called by the same user, so `IsUserCall` and origin gates behave as in real use. It prints each call whose result or panic differs, and any difference in `Render("")` after the last call. Exit 0 means the shapes agree, 1 a difference, 2 a tool error.

FILE has one call per line: the function name, then its arguments as `gnokey maketx call` takes them. An argument with spaces goes in double quotes. A `#` at the start of a word starts a comment.

```
# function  arguments
Register "Alice Smith" 7
Bump
```

As on a real chain, the first failing call aborts the one transaction, so later calls show as not run. The tool also says which call aborted it and how many earlier calls that undid, even when `Render` hides the change.

The realm is deployed at `gno.land/r/<package name>`. It can import the standard library and any `gno.land/p` or `gno.land/r` package in the examples of the linked Gno version, which are deployed first. An import the examples lack is named in the error.

## Engine checks: Go against Gno, and persist

These two checks run behind the scoreboard. They test Gno itself, not your realm.

To run them, build the `doppelgopher` binary as in the Quick start, then:

```
eval "$(bash scripts/gno.sh)"
./doppelgopher lang -gno "$DOPPELGOPHER_GNO" -gnoroot "$DOPPELGOPHER_GNOROOT" \
  -gno-ref "$DOPPELGOPHER_GNO_REF" -cases 40 -seed 1 -out lang.json
./doppelgopher persist -cases 12 -seed 2 -out persist.json
./doppelgopher validate lang.json
./doppelgopher validate persist.json
```

`scripts/gno.sh` clones Gno v1.8.1 into `.cache` in the repo, checks its commit and builds the `gno` binary. It prints the three `export` lines that the `eval` runs. A git warning that the tag "is not a commit" is harmless.

Each check prints `wrote lang.json` (`persist` prints nothing), and `validate` prints `ok` for each report. With these seeds you get 9 buckets from `lang.json` and 1 from `persist.json`. The output depends on the Go version too, so a different Go release can change the `lang` buckets.

**lang** (Go against Gno) generates random Go programs that are valid in both languages. It builds and runs each one with real Go and with `gno run`, and compares the output, the panic text and the exit status. Cases 0 to 5 are six fixed hand-written probes, one construct each, and they count in `cases` like any other.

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

Go grows the capacity to 6 and Gno to 4. The verdict is `known`, because the id is on `known.json` with gnolang/gno issue 6613.

**persist** (does state survive) generates a random realm with tangled state: maps, slices, pointers and values shared between objects. It runs a list of operations three ways: as one transaction, as one transaction per operation, and as one crossing call. The final state, the panics and the errors must agree. The Gno version is the one in `go.mod`, linked as a Go module.

Example: `-cases 12 -seed 2` found the bucket `foreign-object-direct-write` in 1 of 12 cases. The realm `tb` hands its map to a second realm with `sink.PutMap(cross(cur), mo)` in operation 0. Operation 1 then calls `sink.MutMap(cross(cur))`, which writes to that map. The report's `left` and `right` texts are:

```
left:  not run: the operation fails as a transaction of its own
right: Op1: cannot directly modify readonly tainted object (use a method or crossing function): m<VPBlock(2,0)>[(const ("sink" string))]
```

The verdict is `intended`, because Gno forbids a realm to write directly into an object that another realm owns.

Flags that both checks share: `-cases`, `-seed`, `-workers` (default 4) and `-out`. `persist` runs on the Gno version linked in `go.mod`. `lang` can test any Gno build that you give it with `-gno`, and `-gno-commit` names its commit if the binary cannot say. The same seed, case count and Gno commit give the same buckets and counts. A case that times out goes into its own bucket, `timeout`.

## Scoreboard and the nightly run

`realm/` is a Gno realm that stores run reports and shows them on gnoweb pages: a home page with the latest run for each check and release, a page for each release, a page for each bucket with a chart of its count across releases, and a page for each runner. Anyone can submit a run, and the caller's address is the runner. Runs cannot be edited or deleted. The realm checks the shape of every run and refuses a bad one whole. Only the deployer can set a bucket's title, verdict, issue and example. Results from the official runner are charted. Results from other runners show under their own address.

Live scoreboard: https://onyx.testnets.gno.land/r/g1kdhy7jlnxp7fu5smkp82aytm78w0kgqdwr8k3y/live/doppelgopher

A GitHub Actions workflow runs both checks every night against Gno's `master` and every release from v1.7.0, and sends the reports to the realm. [docs/nightly.md](docs/nightly.md) has the setup, the `submit` and `catalogue` commands and the local chain test.

## Use it in CI

A GitHub Actions job that checks a realm on each push. The realm sits at the root of the repository that runs the job. Allow a few minutes: each ref is built from source.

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
      - uses: actions/setup-go@v6
        with:
          go-version: stable
      - name: Build doppelgopher
        run: |
          git clone --depth 1 https://github.com/Aureliolo/doppelgopher.git "$RUNNER_TEMP/dg"
          cd "$RUNNER_TEMP/dg"
          go build -o doppelgopher ./cmd/doppelgopher
      - name: Check the realm on each Gno release
        working-directory: ${{ runner.temp }}/dg
        run: ./doppelgopher releases -pkg "$GITHUB_WORKSPACE" -summary "$GITHUB_STEP_SUMMARY"
```

The step fails when a ref refuses the package (exit code 1). The table appears in the job summary.

## Neighbours

Other projects cover nearby ground. Doppelgopher differs in what it points at.

| Project | What it does | How Doppelgopher differs |
|---|---|---|
| gnodiff (gnolang/gno PR 6539) | Differential testing of Go against Gno | The `lang` check also compares Go and Gno. Doppelgopher runs it against every release and charts the buckets over time. |
| Go test corpus as Gno conformance ledger (gnolang/gno issue 6344) | Runs Go's own tests as filetests to check Gno's type checker | `releases` tests your own package against each release and names the first ref that refuses it. |
| gnoreplay (gnoverse) | Replays recorded chain transactions against a Gno build | Doppelgopher does not replay chain history. It deploys your package and runs its tests, and `shapes` runs generated or listed calls in two shapes. |

## Buckets and verdicts

A bucket is a group of cases with one cause. Its id names the cause, never a seed, so the same cause keeps its id across runs and releases. The report stores the count and one minimal example for each bucket. The file format is in [docs/report-format.md](docs/report-format.md).

Each bucket gets one verdict:

- `intended`: Gno differs from Go on purpose. The entry links to Gno's compatibility notes.
- `known`: a Gno issue is open for it. The entry holds the issue number.
- `new`: the id is on neither list. This is what a developer should look at.

The scoreboard uses the same three words. It adds one more, `uncatalogued`, for a bucket that has no catalogue entry yet. The nightly run catalogues the buckets of each report, so a bucket shows as `uncatalogued` only until the first nightly run after it first appears.

## Adding a known or intended difference

For `lang`, edit one of two files and add one entry with the bucket id and a title.

- `internal/lang/data/intended.json`: `{"id": "...", "title": "...", "link": "..."}`, with a link to Gno's compatibility documentation.
- `internal/lang/data/known.json`: `{"id": "...", "title": "...", "issue": 1234}`, with the number of the issue in gnolang/gno.

The lists are embedded in the binary, so rebuild after a change. Both `lang` and `persist` read them. A `persist` bucket also needs a line in `titles` in `internal/persist/classify.go`.

## The gate

`bash gate.sh` is the one check before a change. It runs gofmt, `go vet`, golangci-lint, the Go tests, a copy check (jscpd, through `npx`, so it needs Node), the realm tests and a throwaway local Gno chain that deploys the realm and submits a report to it. It builds Gno v1.8.1 on the first run. Nothing is sent to a public chain.

## Licence

MIT. See [LICENSE](LICENSE).
