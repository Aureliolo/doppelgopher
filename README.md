<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo-wide-dark.svg">
    <img src="docs/assets/logo-wide.svg" alt="Doppelgopher" width="560">
  </picture>
</p>

# Doppelgopher

Doppelgopher checks your Gno realm against every Gno release, and checks every Gno release against Go. It names the first release where your realm stops deploying or its tests fail. It also finds bugs in Gno itself.

Gno v1.9.0 breaks real code. It refuses four of the 15 public realm repositories we tried, which all deploy on v1.8.1. Each uses a local variable named `cur`. See [the 15 realms](docs/realm-authors.md#running-it-on-15-realms).

## See it live

The scoreboard realm runs on Gno mainnet. It shows each Gno release, each difference found and the forecast for mainnet realms.

- [Doppelgopher on gno.land](https://gno.land/r/g1kdhy7jlnxp7fu5smkp82aytm78w0kgqdwr8k3y/doppelgopher)
- To see the tool run without installing it, open [this GitHub Actions run](https://github.com/Aureliolo/doppelgopher/actions/runs/49794900722) on the two example realms.

![The scoreboard home page: what Doppelgopher is, the forecast headline and the Gno bugs found](docs/assets/readme-home.png)

![The forecast page: mainnet realms that break on the newest Gno release](docs/assets/readme-forecast.png)

## What it found

Three issues filed on gnolang/gno and one new trigger for an open issue. Each names the check that found it.

- [gnolang/gno#6612](https://github.com/gnolang/gno/issues/6612): Gno cannot recover a nil pointer dereference through a pointer to an unnamed struct. Found by `lang`.
- [gnolang/gno#6613](https://github.com/gnolang/gno/issues/6613): `append` grows capacity only to the new length, so `append` loops cost quadratic gas and `io.ReadAll` calls `Read` once per byte. Found by `lang`.
- [gnolang/gno#6614](https://github.com/gnolang/gno/issues/6614): a valid `[...]T` array literal with out-of-order keys is refused. Found by `lang`.
- [gnolang/gno#5694](https://github.com/gnolang/gno/issues/5694#issuecomment-7636894117): a new trigger for this open issue. One operation passes a fresh aliased object to another realm, and Gno panics with "unexpected unreal object". Found by `persist`.

A fix for the second is open: [gnolang/gno#6643](https://github.com/gnolang/gno/pull/6643) ports Go's chunked `io.ReadAll`.

## Use it on your realm

You need Linux, macOS or Windows with Git Bash, `git`, `bash`, Go 1.27 or newer, and network access. A ref is a Gno release tag such as v1.8.1, or `master`, the development branch.

```
git clone https://github.com/Aureliolo/doppelgopher.git
cd doppelgopher
go build -o doppelgopher ./cmd/doppelgopher
./doppelgopher releases -pkg examples/cur -refs v1.8.1,v1.9.0,master
```

`examples/cur` is a small realm with a local variable named `cur`. From v1.9.0, `cur` is a contextual keyword, so the deploy is refused and the tests are not run. The command exits with code 1 and prints this table. Progress lines go to stderr.

```
gnomod.toml gno: 0.9

ref     deploy                                                                                                                                          tests
v1.8.1  ok                                                                                                                                              pass
v1.9.0  refused: gno.land/r/demo/cur/cur.gno:4:2: `cur` is a contextual keyword: it may only be declared as the first parameter of a crossing function  not run
master  refused: gno.land/r/demo/cur/cur.gno:4:2: `cur` is a contextual keyword: it may only be declared as the first parameter of a crossing function  not run

First break: v1.9.0
```

The first run builds each Gno ref from source and takes several minutes on a cold cache. It prints one `building` line per ref, then nothing until that ref is done. Later runs reuse the builds.

For your own realm, point `-pkg` at its directory. [docs/realm-authors.md](docs/realm-authors.md) has every flag, the exit codes, `deploy`, the `shapes` check for calls as separate transactions or one, and what a pass does not cover.

### In GitHub Actions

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

The inputs are `pkg` (the realm's directory, the workspace by default), `refs` (`v1.8.1,v1.9.0,master` by default) and `deps` (an optional comma list of directories of packages the realm imports). The action caches each Gno build by the ref's commit.

The step fails when a ref breaks the realm. The table appears in the job summary. The outputs `exit-code` (0 works, 1 a ref breaks the realm, 2 a tool error) and `summary` (the table file) let a later step tell them apart.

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

The headline counts for each ref are on the [board](https://gno.land/r/g1kdhy7jlnxp7fu5smkp82aytm78w0kgqdwr8k3y/doppelgopher).

## How it works

```mermaid
flowchart LR
  A[Gno ref: release tag or master] --> B[Build it from source]
  B --> C[Deploy and test on a local in-process chain]
  B --> D[Run random programs under Go and under Gno]
  C --> E[Table of first break per realm]
  D --> F[Report: buckets of differences]
  F --> G[Board realm on gno.land]
```

- `releases` and `forecast` build each ref, deploy your realm through that ref's VM keeper (the code a node uses to accept a package) and run its tests. Nothing is sent to a chain.
- `lang` runs random Go programs that are valid in both languages under Go and under Gno, and compares output, panics and exit status.
- `persist` runs random realms with tangled state as one transaction, as one transaction per operation and as one crossing call, and compares the final state.
- Each difference goes into a bucket named for its cause, with a verdict of `new`, `known` or `intended`. The [report format](docs/report-format.md) is documented.
- A nightly job sends the reports to the [scoreboard realm](docs/scoreboard.md). Anyone can submit a run, and runs cannot be edited or deleted.

| Project | What it does | How Doppelgopher differs |
|---|---|---|
| gnodiff ([gnolang/gno PR 6539](https://github.com/gnolang/gno/pull/6539)) | Differential fuzzer of Go against Gno, built inside the gno repository and run on its one Gno version | The `lang` check also compares Go and Gno. Doppelgopher runs it at every ref and charts the buckets across releases. |
| Go test corpus as Gno conformance ledger ([gnolang/gno issue 6344](https://github.com/gnolang/gno/issues/6344)) | Proposes running Go's own test suite against Gno to track conformance, with the type checker built on it | `releases` tests your own realm at each ref and names the first ref that breaks it. |
| gnoreplay ([gnoverse/gnoreplay](https://github.com/gnoverse/gnoreplay)) | Replays recorded chain transactions against a Gno build | Doppelgopher does not replay chain history. It deploys your realm and runs its tests, and `shapes` runs the calls you list in two shapes. |

## More

- [docs/realm-authors.md](docs/realm-authors.md): `releases`, `deploy` and `shapes` in full
- [docs/maintainers.md](docs/maintainers.md): running `lang` and `persist`, reading buckets, cataloguing a difference, the gate
- [docs/scoreboard.md](docs/scoreboard.md): the board realm and its rules
- [docs/nightly.md](docs/nightly.md): the nightly job and mainnet runs
- [docs/deploy-realm.md](docs/deploy-realm.md): deploying your own copy of the board
- [docs/report-format.md](docs/report-format.md): the run report

## Licence and credits

MIT. See [LICENSE](LICENSE).

The gopher is derived from the Go gopher, designed by [Renee French](https://go.dev/blog/gopher), under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). The gnome is an original illustration and is not an official Gno.land mark.
