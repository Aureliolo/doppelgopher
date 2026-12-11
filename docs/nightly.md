# Run it nightly

## What the workflow does

`.github/workflows/nightly.yml` runs every night and by hand. It lists Gno's `master` branch and every release tag from v1.7.0 on with `git ls-remote` (`scripts/gno-refs.sh`). For each ref it runs `lang` (200 cases) and `persist` (100 cases) with the date as the seed, as `YYYYMMDD`. A check job stops after 40 minutes, and each step has a limit of its own that fits inside it. Each check's report is uploaded as soon as the check ends, as the artifacts `reports-<ref>-lang` and `reports-<ref>-persist`, even when a later step fails or times out.

A ref whose Gno does not build is written to the job summary as unsupported. Any other failure, such as the network, a clone or a module download, fails the step. The other refs carry on. A check that builds and then fails fails its job, and still does not stop the others. The `persist` report names the ref, not the module version it was built with.

## Sending the reports to the chain

The `submit` job runs only when the secret `GNO_KEY_ARMOR` (an armored private key) and the variable `GNO_REALM` (the realm's package path) are set. The secret `GNO_KEY_PASSWORD` is the key's passphrase. The job imports the key into a temporary keybase and sends each report to Onyx (chain id `onyx-1`, RPC `https://rpc.onyx.testnets.gno.land:443`).

By hand:

```
export DOPPELGOPHER_KEY_PASSWORD=...
doppelgopher submit -report run.json -realm <pkgpath> -remote <rpc> -chainid <id> -key <name> [-home <gnokey home>]
```

It sends one `Submit` call and prints the transaction hash. `-dry` prints the gnokey command and sends nothing. The key password is read from `DOPPELGOPHER_KEY_PASSWORD` and given to gnokey on stdin. Only the key name is a flag. Gnokey must be on the path, or named with `-gnokey`.

## The bucket catalogue

The realm's deployer fills the catalogue with the same flags:

```
doppelgopher catalogue -realm <pkgpath> -remote <rpc> -chainid <id> -key <name> [-report run.json]
```

It sends `SetBucket` for every bucket in the intended and known lists (`-intended` and `-known`, defaulting to the lists under `internal/lang/data`), and for every bucket of the report with its title and minimal example. A bucket in both takes the report's example. `-dry` prints the commands.

## Testing against a local chain

`bash scripts/chain.sh` builds Gno v1.8.1's `gnoland` and `gnokey` on demand, starts a throwaway node, deploys the realm, runs `submit` and `catalogue`, reads the runner and bucket pages back, and removes the node. The gate runs it. Nothing is sent to a public chain.
