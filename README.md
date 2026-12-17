<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo-wide-dark.svg">
    <img src="docs/assets/logo-wide.svg" alt="Doppelgopher" width="560">
  </picture>
</p>

# Doppelgopher

[![gate](https://github.com/Aureliolo/doppelgopher/actions/workflows/gate.yml/badge.svg)](https://github.com/Aureliolo/doppelgopher/actions/workflows/gate.yml)
[![action-test](https://github.com/Aureliolo/doppelgopher/actions/workflows/action-test.yml/badge.svg)](https://github.com/Aureliolo/doppelgopher/actions/workflows/action-test.yml)
[![workflows](https://github.com/Aureliolo/doppelgopher/actions/workflows/workflows.yml/badge.svg)](https://github.com/Aureliolo/doppelgopher/actions/workflows/workflows.yml)
[![Release](https://img.shields.io/github/v/release/Aureliolo/doppelgopher)](https://github.com/Aureliolo/doppelgopher/releases/latest)
[![GitHub Marketplace](https://img.shields.io/badge/marketplace-doppelgopher-blue?logo=github)](https://github.com/marketplace/actions/doppelgopher)
[![Live on Gno mainnet](https://img.shields.io/badge/Gno-live%20on%20mainnet-green)](https://gno.land/r/g1kdhy7jlnxp7fu5smkp82aytm78w0kgqdwr8k3y/v4/doppelgopher)
[![Go version](https://img.shields.io/github/go-mod/go-version/Aureliolo/doppelgopher)](go.mod)
[![Licence: MIT](https://img.shields.io/github/license/Aureliolo/doppelgopher)](LICENSE)

Doppelgopher checks your Gno realm against each Gno release you name, from v1.7.0 by default, and checks every Gno release against Go. It names the first release where your realm stops deploying or its tests fail. It also finds bugs in Gno itself.

Gno v1.9.0 is the release mainnet has run since 15 December. We checked every realm on mainnet, 1111 in all. On master, the next release, 30 of the 1108 we could check break: 22 refuse to deploy and 8 fail a test. None of the 30 is new: each fails on v1.9.0 too. A package that is already on the chain is not checked again when another realm imports it, so the forecast loads each dependency the way the chain holds it. A realm that v1.9.0 refuses because of a language rule counts as a break, with the rule as the reason. A realm our sandbox cannot start counts as could not check, with why. 3 realms could not be checked. See [the forecast](docs/forecast.md).

The 22 refusals come from two language rules of v1.9.0. 13 realms use `cur` as a name, which v1.9.0 made a contextual keyword. 9 shadow a builtin: 8 shadow `address` and 1 shadows `cap`. All 22 were deployed before the upgrade. The chain keeps running them, but it would refuse the same code if it were deployed again.

## See it live

The scoreboard realm runs on Gno mainnet. It shows each Gno release, each difference found and the forecast for mainnet realms. The forecast groups the breaks by root cause. To find your own realm, open `:forecast/master/owner/<namespace>` on the board, such as `:forecast/master/owner/akkadia`. The forecast page itself is `:forecast/master`.

- [Doppelgopher on gno.land](https://gno.land/r/g1kdhy7jlnxp7fu5smkp82aytm78w0kgqdwr8k3y/v4/doppelgopher)
- To see the tool run without installing it, open [this GitHub Actions run](https://github.com/Aureliolo/doppelgopher/actions/runs/49794900722) on the two example realms, `examples/cur` and `examples/shadow`.

![The scoreboard home page: what Doppelgopher is, the forecast headline and the Gno bugs found](docs/assets/readme-home.png)

![The forecast page: mainnet realms that break on the newest Gno release](docs/assets/readme-forecast.png)

## What it found

The forecast is a read-only run of every `gno.land/r/` realm on mainnet on 17 December 2026, on v1.9.0 and master. It checked 1108 realms, and 3 could not be checked. Some checks ran with test files dropped, marked "tests partly run". The older catalogue below comes from a separate run of the release-by-release check on 15 public realm repositories. Their 17 packages all deployed on v1.8.1. v1.9.0 refuses five of them, in four repositories. Each uses a local variable named `cur`. See [the 15 realms](docs/realm-authors.md#running-it-on-15-realms).

Doppelgopher also found Gno bugs. Three new issues filed on gnolang/gno and one new trigger for an open issue. The board counts the three filed. Each names the check that found it.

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

`examples/shadow` is a second example. A `switch` case shadows a variable and then falls through. v1.8.1 uses the shadowing value, so its test fails. v1.9.0 and `master` pass. The first break is v1.8.1, and the realm is fine from v1.9.0. Run it the same way: `./doppelgopher releases -pkg examples/shadow -refs v1.8.1,v1.9.0,master`.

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
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
      - uses: Aureliolo/doppelgopher@b82395bde8dc9cd057f6cbcb96687e45649e50e3 # v1.0.1
        with:
          pkg: my-realm
```

Both steps are pinned to a commit, so a moved tag can never change what runs. Renovate and Dependabot keep such pins up to date.

The inputs are `pkg` (the realm's directory, the workspace by default), `refs` (`v1.9.0,master` by default) and `deps` (an optional comma list of directories of packages the realm imports). The action caches each Gno build by the ref's commit.

The step fails when a ref breaks the realm. The table appears in the job summary. The outputs `exit-code` (0 works, 1 a ref breaks the realm, 2 a tool error) and `summary` (the table file) let a later step tell them apart.

## Forecast for mainnet realms

`forecast` answers one question: which realms on Gno mainnet break on the release mainnet runs and on master, the next release. It reads each realm from the chain and runs it through the same deploy and test pass as `releases`. Dependencies already on the chain are deployed without the rules that only gate new deploys, as the chain does when it loads them for an importer. Nothing is sent to the chain.

```
./doppelgopher forecast -out forecast-out -summary forecast.md
```

The [forecast reference](docs/forecast.md) has the flags, the counts and how to send the result to the board. The headline counts for each ref are on the [board](https://gno.land/r/g1kdhy7jlnxp7fu5smkp82aytm78w0kgqdwr8k3y/v4/doppelgopher).

## How it works

```mermaid
flowchart LR
  A[Gno ref: release tag or master] --> B[Build it from source]
  B --> C[Deploy and test on a local in-process chain]
  B --> D[Run random programs under Go and under Gno]
  C --> E[Table of first break per realm]
  C --> H[Forecast of mainnet realms]
  H --> G
  D --> F[Report: buckets of differences]
  F --> G[Board realm on gno.land]
```

- `releases` and `forecast` build each ref, deploy your realm through that ref's VM keeper (the code a node uses to accept a package) and run its tests. Nothing is sent to a chain.
- `lang` runs random Go programs that are valid in both languages under Go and under Gno, and compares output, panics and exit status.
- `persist` runs random realms with tangled state as one transaction, as one transaction per operation and as one crossing call, and compares the final state.
- Each difference goes into a bucket named for its cause, with a verdict. A report holds `new`, `known` or `intended`. The board shows `new` as unreported and adds `found` for issues filed from Doppelgopher's own findings. The [report format](docs/report-format.md) is documented.
- A nightly job sends the reports to the [scoreboard realm](docs/scoreboard.md). Anyone can submit a run, and runs cannot be edited or deleted.

## Related work

The tools below are close to parts of Doppelgopher.

| Project | What it does | How Doppelgopher differs |
|---|---|---|
| gnodiff ([gnolang/gno PR 6539](https://github.com/gnolang/gno/pull/6539)) | Differential fuzzer of Go against Gno, built inside the gno repository and run on its one Gno version | The `lang` check also compares Go and Gno. Doppelgopher runs it at every ref and charts the buckets across releases. |
| Go test corpus as Gno conformance ledger ([gnolang/gno issue 6344](https://github.com/gnolang/gno/issues/6344)) | Proposes running Go's own test suite against Gno to track conformance, with the type checker built on it | `releases` tests your own realm at each ref and names the first ref that breaks it. |
| gnoreplay ([gnoverse/gnoreplay](https://github.com/gnoverse/gnoreplay)) | Replays recorded chain transactions against a Gno build | Doppelgopher does not replay chain history. It deploys your realm and runs its tests, and `shapes` runs the calls you list in two shapes. |

## More

- [docs/realm-authors.md](docs/realm-authors.md): `releases`, `deploy` and `shapes` in full
- [docs/maintainers.md](docs/maintainers.md): running `lang` and `persist`, reading buckets, cataloguing a difference, the gate
- [docs/scoreboard.md](docs/scoreboard.md): the board realm and its rules
- [docs/forecast.md](docs/forecast.md): `forecast` in full
- [docs/nightly.md](docs/nightly.md): the nightly job and mainnet runs
- [docs/deploy-realm.md](docs/deploy-realm.md): deploying your own copy of the board
- [docs/report-format.md](docs/report-format.md): the run report

## Contributing

From v1.0.0 on, every commit subject follows [Conventional Commits 1.0.0](https://www.conventionalcommits.org/en/v1.0.0/): `type(optional scope)!: description`, at most 72 characters. The types are feat, fix, docs, style, refactor, perf, test, build, ci, chore and revert. `bash gate.sh` and CI check it with `scripts/check-commits.sh`.

## Licence and credits

MIT. See [LICENSE](LICENSE).

The gopher is derived from the Go gopher, designed by [Renee French](https://go.dev/blog/gopher), under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). The gnome is an original illustration and is not an official Gno.land mark.
