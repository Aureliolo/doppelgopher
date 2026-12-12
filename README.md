# Doppelgopher

Will your realm still deploy and work on the next Gno release?

Doppelgopher deploys your realm at each ref and runs its tests there. A ref is a Gno release tag such as v1.7.0 or v1.8.1, or `master`. Each deploy goes through that ref's own VM keeper, in process. It is the keeper code a node uses, and it skips what needs a chain, such as fees and signatures. A keeper refuses a deploy when its add-package step fails: the realm does not type check, does not preprocess (a reserved name such as `cur`), or imports a package the keeper lacks. Doppelgopher names the first ref that refuses the deploy or fails the tests, the first break. `master` is where the next release is cut from, so you can fix a break on `master` before the next release reaches a chain.

```
./doppelgopher releases -pkg DIR
```

Evidence: we ran the same deploy and test steps by hand, once, on 15 public realm repositories from this hackathon, with each repository's own `p/` packages deployed first. `releases` does not deploy those itself, as the limit below says. We do not name the repositories. Four deployed at v1.7.0 and v1.8.1 and were refused by `master`, because of a local variable named `cur`. The other 11 passed at v1.7.0, v1.8.1 and `master`. `examples/cur` reproduces the pattern.

## Quick start

You need Linux or macOS, `git`, `bash`, and Go 1.27 or newer. Every run needs network access, because Go fetches Gno at each ref and `master` moves. Without `-refs`, `releases` also asks GitHub for the list of refs. Each ref is built from source.

```
git clone https://github.com/Aureliolo/doppelgopher.git
cd doppelgopher
go build -o doppelgopher ./cmd/doppelgopher
./doppelgopher releases -pkg examples/cur -refs v1.7.0,v1.8.1,master
```

`examples/cur` is a small realm with a local variable named `cur`. `master` reserves that name: the deploy refuses it, and so does `gno test`. This is the real output, and the exit code is 1:

```
gnomod.toml gno: 0.9

ref     deploy                                                                                                                                          tests
v1.7.0  ok                                                                                                                                              pass
v1.8.1  ok                                                                                                                                              pass
master  refused: gno.land/r/demo/cur/cur.gno:4:2: `cur` is a contextual keyword: it may only be declared as the first parameter of a crossing function  not run

First break: master
```

No binary is installed. Each ref's Go modules go into your Go module cache.

## Across Gno releases

From a clone of this repository, point `releases` at the directory of your realm:

```
./doppelgopher releases -pkg ../myrealm [-refs v1.7.0,v1.8.1,master] [-summary summary.md]
```

For each ref it builds Gno at that ref, deploys the realm through the ref's keeper and runs the realm's `gno test` with that ref. The keeper applies its own checks (type check, imports and package rules) without a chain's gas and fee limits. Without `-refs` it checks every ref that `scripts/gno-refs.sh` lists: `master` and every release from v1.7.0. Pass `-refs` for the releases you support. It also shows the `gno` field of your `gnomod.toml`. Each ref is built with a private Go cache, which is deleted afterwards. `-summary` writes the same table as Markdown, for a GitHub job summary. Progress goes to stderr, one line as each ref starts and one as its row finishes, and the table goes to stdout.

The exit code is 0 when no ref breaks the realm, 1 when a ref breaks it, and 2 when the tool itself fails. Exit 0 with no tests means the realm deploys at every ref, and that it works was not checked. The tests column says `pass`, `fail` with the first failing test, `none` when the realm has no tests, or `not run` when the deploy was refused.

Limit: `releases` deploys only the realm you point it at. It does not deploy your own `p/` packages first. A realm that imports its own `p/` package shows as refused at every ref, even when it deploys on a real chain.

## Separate transactions against one transaction

`shapes` is separate from the release check. It runs on the one ref linked in `go.mod`, which is also the ref `persist` uses. `doppelgopher shapes -pkg DIR -calls FILE` deploys the realm in DIR on one fresh in-process keeper and runs the calls as one transaction each. It then does the same on another fresh keeper with all the calls as the messages of one transaction, called by the same user, so `IsUserCall` and origin gates behave as in real use. It prints each call whose result or panic differs, and any difference in `Render("")` after the last call. Exit 0 means the shapes agree, 1 a difference, 2 a tool error.

FILE has one call per line: the function name, then its arguments as `gnokey maketx call` takes them. An argument with spaces goes in double quotes. A `#` at the start of a word starts a comment.

```
# function  arguments
Register "Alice Smith" 7
Bump
```

As on a real chain, the first failing call aborts the one transaction, so later calls show as not run. The tool also says which call aborted it and how many earlier calls that undid, even when `Render` hides the change.

The realm is deployed at `gno.land/r/<package name>`. It can import the standard library and any `gno.land/p` or `gno.land/r` package in the examples of the linked ref, which are deployed first. An import the examples lack is named in the error.

## Use it in CI

A GitHub Actions job that checks a realm on each push. The realm sits at the root of the repository that runs the job.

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
      - name: Check the realm on each ref
        working-directory: ${{ runner.temp }}/dg
        run: ./doppelgopher releases -pkg "$GITHUB_WORKSPACE" -summary "$GITHUB_STEP_SUMMARY"
```

The step fails when a ref breaks the realm (exit code 1). The table appears in the job summary.

## Checking Gno itself: lang and persist

`lang` and `persist` test Gno itself, not your realm. Run by hand, they test the one Gno build you give them. The bugs they found are in the section after this one.

A bucket is a group of cases with one cause. Its id names the cause, never a seed, so the same cause keeps its id across runs and releases. The report stores the count and one minimal example for each bucket. The file format is in [docs/report-format.md](docs/report-format.md).

Each bucket gets one verdict:

- `intended`: Gno behaves this way on purpose. The entry links to Gno's compatibility notes.
- `known`: a Gno issue is open for it. The entry holds the issue number.
- `new`: the id is on neither `intended.json` nor `known.json`. This is what a developer should look at.

The scoreboard uses the same three words. It adds one more, `uncatalogued`, for a bucket that has no catalogue entry yet.

To run them, build the `doppelgopher` binary as in the Quick start, then:

```
eval "$(bash scripts/gno.sh)"
./doppelgopher lang -gno "$DOPPELGOPHER_GNO" -gnoroot "$DOPPELGOPHER_GNOROOT" \
  -gno-ref "$DOPPELGOPHER_GNO_REF" -cases 40 -seed 1 -out lang.json
./doppelgopher persist -cases 12 -seed 2 -out persist.json
./doppelgopher validate lang.json
./doppelgopher validate persist.json
```

`scripts/gno.sh` clones Gno v1.8.1 into `.cache` in the repo, checks its commit and builds the `gno` binary. It prints one line of `export` commands that the `eval` runs, which sets three variables. A git warning that the tag "is not a commit" is harmless.

`lang` prints `wrote lang.json`. `persist` prints nothing. `validate` prints `ok` for each report. With these seeds you get 9 buckets from `lang.json` and 1 from `persist.json`. A different Go release can change the `lang` buckets.

`lang` (Go against Gno) generates random Go programs that are valid in both languages. It builds and runs each one with real Go and with `gno run`, and compares the output, the panic text and the exit status. Cases 0 to 5 are six fixed hand-written probes, one construct each, and they count in `cases` like any other.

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

`persist` (does state survive) generates a random realm with tangled state: maps, slices, pointers and values shared between objects. It runs a list of operations three ways: as one transaction, as one transaction per operation, and as one crossing call. The final state, the panics and the errors must agree. The ref is linked as a Go module.

Example: `-cases 12 -seed 2` found the bucket `foreign-object-direct-write` in 1 of 12 cases. The realm `tb` hands its map to a second realm with `sink.PutMap(cross(cur), mo)` in operation 0. Operation 1 then calls `sink.MutMap(cross(cur))`, which writes to that map. The `right` text is the error that operation gave as a transaction of its own. The `left` text says the operation was then left out of the other shapes:

```
left:  not run: the operation fails as a transaction of its own
right: Op1: cannot directly modify readonly tainted object (use a method or crossing function): m<VPBlock(2,0)>[(const ("sink" string))]
```

The verdict is `intended`, because Gno forbids a realm to write directly into an object that another realm owns.

Flags that both checks share: `-cases`, `-seed`, `-workers` (default 4) and `-out`. `lang` can test any Gno binary that you give it with `-gno`, and `-gno-commit` names its commit if the binary cannot say. The same seed, case count, Gno commit and Go release give the same buckets and counts. A case that times out goes into its own bucket, `timeout`.

## Gno bugs found

Each bug is tagged with the check that found it and its bucket in the catalogue.

- [gnolang/gno#6612](https://github.com/gnolang/gno/issues/6612): Gno cannot recover a nil pointer dereference through a pointer to an unnamed struct. Check `lang`, bucket `nil-dereference`.
- [gnolang/gno#6613](https://github.com/gnolang/gno/issues/6613): `io.ReadAll` calls `Read` once per byte, and `append` loops cost quadratic gas, because `append` grows to cap == len. Check `lang`, bucket `append-capacity-growth`.
- [gnolang/gno#6614](https://github.com/gnolang/gno/issues/6614): a valid `[...]T` array literal with out of order keys is refused. Check `lang`, bucket `out-of-order-array-literal`.
- [Comment on gnolang/gno#5694](https://github.com/gnolang/gno/issues/5694#issuecomment-7636894117): a new trigger for this open issue, where one operation passes a fresh aliased object to another realm and Gno panics with "unexpected unreal object". Check `persist`, bucket `unreal-object-single-op`.

## Scoreboard and the nightly run

`realm/` is a Gno realm, separate from the realm you check, that stores run reports and shows them on gnoweb pages: a home page with the latest run for each check and release, a page for each ref, a page for each bucket with a chart of its count across releases, and a page for each runner. Anyone can submit a run, and the caller's address is the runner. Runs cannot be edited or deleted. The realm checks the shape of every run and rejects a bad one whole. Only the deployer can set a bucket's title, verdict, issue and example. Results from the official runner are charted. Results from other runners show under their own address.

Live scoreboard: https://onyx.testnets.gno.land/r/g1kdhy7jlnxp7fu5smkp82aytm78w0kgqdwr8k3y/live/doppelgopher

The nightly workflow is a GitHub Actions job. Every night it runs `lang` and `persist` against Gno's `master` and every release from v1.7.0, and sends the reports to the realm. It catalogues the buckets of its own reports, so a bucket shows as `uncatalogued` only until the nightly run itself meets that bucket. [docs/nightly.md](docs/nightly.md) has the setup, the `submit` and `catalogue` commands and the local node test.

## Neighbours

| Project | What it does | How Doppelgopher differs |
|---|---|---|
| gnodiff (gnolang/gno PR 6539) | Differential fuzzer of Go against Gno, built inside the gno repository and run on its one Gno version | The `lang` check also compares Go and Gno. Doppelgopher runs it at every ref and charts the buckets across releases. |
| Go test corpus as Gno conformance ledger (gnolang/gno issue 6344) | Proposes Go's test corpus as Gno's conformance ledger, with the type checker built on it | `releases` tests your own realm at each ref and names the first ref that breaks it. |
| gnoreplay (gnoverse) | Replays recorded chain transactions against a Gno build | Doppelgopher does not replay chain history. It deploys your realm and runs its tests, and `shapes` runs the calls you list in two shapes. |

## Adding a known or intended difference

For `lang`, edit one of two files and add one entry with the bucket id and a title.

- `internal/lang/data/intended.json`: `{"id": "...", "title": "...", "link": "..."}`, with a link to Gno's compatibility documentation.
- `internal/lang/data/known.json`: `{"id": "...", "title": "...", "issue": 1234}`, with the number of the issue in gnolang/gno.

The lists are embedded in the binary, so rebuild after a change. Both `lang` and `persist` read them. A `persist` bucket also needs a line in `titles` in `internal/persist/classify.go`.

## Checks before a change

`bash gate.sh` is the one check before a change. It runs gofmt, `go vet`, golangci-lint, the Go tests, a copy check (jscpd, through `npx`, so it needs Node), the realm tests and a throwaway local `gnoland` node that deploys the realm and submits a report to it. It builds Gno v1.8.1 on the first run. Nothing is sent to a public chain.

## Licence

MIT. See [LICENSE](LICENSE).
