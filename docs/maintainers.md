# Notes for Gno maintainers

Read this to run `lang` and `persist`, to read their buckets, to catalogue a difference, or to run `gate.sh` before a change. The realm-author commands are in [realm-authors.md](realm-authors.md).

## lang and persist

`lang` and `persist` look for bugs in Gno itself. The bugs they found are listed in the README. Run by hand, `lang` tests the `gno` binary you pass it, and `persist` tests the Gno version in `go.mod`.

A bucket is a group of cases with one cause. Its id names the cause, never a seed, so the same cause keeps its id across runs and releases. The report stores the count and one minimal example for each bucket. The file format is in [docs/report-format.md](report-format.md).

Each bucket gets one verdict:

- `intended`: Gno behaves this way on purpose. Its entry in `intended.json` links to the Gno doc that says so. The scoreboard shows the verdict without the link.
- `known`: a gnolang/gno issue covers it, open or closed. The entry holds the issue number, and the scoreboard links it.
- `new`: the id is in neither `internal/lang/data/intended.json` nor `known.json`. Look at these first.

The scoreboard shows the same three verdicts, plus `uncatalogued` for a bucket with no catalogue entry yet.

To run them, build the `doppelgopher` binary as in the README's [Use it on your realm](../README.md#use-it-on-your-realm), then:

```
eval "$(bash scripts/gno.sh)"
./doppelgopher lang -gno "$DOPPELGOPHER_GNO" -gnoroot "$DOPPELGOPHER_GNOROOT" \
  -gno-ref "$DOPPELGOPHER_GNO_REF" -cases 40 -seed 1 -out lang.json
./doppelgopher persist -cases 12 -seed 2 -out persist.json
./doppelgopher validate lang.json
./doppelgopher validate persist.json
```

`scripts/gno.sh` clones Gno v1.9.0 into `.cache` in the repo, checks its commit and builds the `gno` binary. It prints one line of `export` commands that the `eval` runs, which sets three variables. A git warning that the tag "is not a commit" is harmless.

`lang` prints `wrote lang.json`. `persist` prints nothing. `validate` prints `ok` for each report. With these seeds you get 9 buckets from `lang.json` and 1 from `persist.json`. A different Go release can change the `lang` buckets.

`lang` generates random Go programs that are valid in both languages. It builds and runs each one with real Go and with `gno run`, and compares the output, the panic text and the exit status. Cases 0 to 5 are six fixed hand-written probes, one construct each, and they count in `cases` like any other.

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

`persist` generates a random realm with tangled state: maps, slices, pointers and values shared between objects. It runs a list of operations three ways: as one transaction, as one transaction per operation, and as one crossing call. The final state, the panics and the errors must agree.

Example: `-cases 12 -seed 2` found the bucket `foreign-object-direct-write` in 1 of 12 cases. The realm `tb` hands its map to a second realm with `sink.PutMap(cross(cur), mo)` in operation 0. Operation 1 then calls `sink.MutMap(cross(cur))`, which writes to that map. In the report, `right` holds the error the operation gave on its own, and `left` says the other shapes skipped it:

```
left:  not run: the operation fails as a transaction of its own
right: Op1: cannot directly modify readonly tainted object (use a method or crossing function): m<VPBlock(2,0)>[(const ("sink" string))]
```

The verdict is `intended`, because Gno forbids a realm to write directly into an object that another realm owns.

Both take `-cases`, `-seed`, `-workers` (default 4) and `-out`. Without `-out`, `lang` writes `report.json` and `persist` writes to stdout. `lang` also takes `-timeout` for each build or run (default 30s). `lang` can test any Gno binary that you give it with `-gno`, and `-gno-commit` names its commit if the binary cannot say. The same seed, case count, Gno commit and Go release give the same buckets and counts. A case that times out goes into its own bucket, `timeout`.

## Adding a catalogue entry

Edit one of three files and add one entry with the bucket id and a title.

- `internal/lang/data/intended.json`: `{"id": "...", "title": "...", "link": "..."}`, with a link to Gno's compatibility documentation.
- `internal/lang/data/new.json`: `{"id": "...", "title": "..."}`, an optional title for a bucket that is still `new`. It is empty now.
- `internal/lang/data/known.json`: `{"id": "...", "title": "...", "issue": 1234, "found": true}`, with the number of the issue in gnolang/gno. `found` is optional. Set it to `true` when the issue was filed from Doppelgopher's own findings, and the scoreboard then shows `found by Doppelgopher`.

The lists are embedded in the binary, so rebuild after a change. Both `lang` and `persist` read them. A `persist` bucket also needs a line in `titles` in `internal/persist/classify.go`.

## Checks before a change

`bash gate.sh` is the one check before a change. It runs gofmt, `go vet`, golangci-lint, the Go tests, a copy check and the realm tests. `gate.sh` also runs actionlint and zizmor, and zizmor needs uv or pipx. The copy check is jscpd through `npx`, so it needs Node. Last, it starts a throwaway local `gnoland` node, deploys the realm there and submits a report. It builds Gno v1.9.0 on the first run. Nothing is sent to a public chain.
