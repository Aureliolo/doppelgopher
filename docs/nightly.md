# Run it nightly

## What the workflow does

`.github/workflows/nightly.yml` runs every night and by hand. It lists Gno's `master` branch and every release tag from v1.7.0 on with `git ls-remote` (`scripts/gno-refs.sh`). For each ref it runs `lang` (200 cases) and `persist` (100 cases) with the date as the seed, as `YYYYMMDD`. A check job stops after 40 minutes, and each step has a limit of its own that fits inside it. Each check's report is uploaded as soon as the check ends, as the artifacts `reports-<ref>-lang` and `reports-<ref>-persist`, even when a later step fails or times out.

In `lang`, a ref whose Gno does not build is written to the job summary as unsupported. Any other failure, such as the network, a clone or a module download, fails the step, and so does a build failure in `persist`. The other refs carry on. A check that builds and then fails fails its job, and still does not stop the others. The `persist` report names the ref, not the module version it was built with.

## Deploying the realm

Onyx requires the package name to equal the last element of the path, so the realm is the package `doppelgopher` at `gno.land/r/<address>/doppelgopher`. The deployer is the key's address. Deployed code cannot change, so a redeploy needs a new path, such as a new folder name (the Onyx live scoreboard uses `board5`, and mainnet is `gno.land/r/g1kdhy7jlnxp7fu5smkp82aytm78w0kgqdwr8k3y/doppelgopher`): `gno.land/r/<address>/board5/doppelgopher`. `realm/gnomod.toml` names `gno.land/r/doppelgopher/doppelgopher`, so rewrite its module line to your path in a copy before you deploy:

```
cp -r realm "$TMPDIR/realm"
sed -i 's|^module = .*|module = "gno.land/r/<address>/doppelgopher"|' "$TMPDIR/realm/gnomod.toml"
gnokey maketx addpkg -pkgpath gno.land/r/<address>/doppelgopher -pkgdir "$TMPDIR/realm" \
  -gas-fee 1000000ugnot -gas-wanted 200000000 -broadcast -chainid onyx-1 \
  -remote https://rpc.onyx.testnets.gno.land:443 <key name>
gnokey maketx call -pkgpath gno.land/r/<address>/doppelgopher -func SetOfficial -args <runner address> \
  -gas-fee 1000000ugnot -gas-wanted 10000000 -broadcast -chainid onyx-1 \
  -remote https://rpc.onyx.testnets.gno.land:443 <key name>
doppelgopher catalogue -realm gno.land/r/<address>/doppelgopher -remote https://rpc.onyx.testnets.gno.land:443 -chainid onyx-1 -key <key name>
```

The `addpkg` at `-gas-wanted 200000000` was accepted on Onyx and used 155,070,008 gas.

`SetOfficial` names the one official runner, once, and only the deployer may call it. Then `catalogue` fills the bucket titles. For the nightly submit job, set the secrets `GNO_KEY_ARMOR` and `GNO_KEY_PASSWORD` and the variable `GNO_REALM` (the realm path you deployed to, such as `gno.land/r/<address>/doppelgopher`).

## Sending the reports to the chain

The `submit` job runs only when the secret `GNO_KEY_ARMOR` (an armored private key) and the variable `GNO_REALM` (the realm's package path) are set. The secret `GNO_KEY_PASSWORD` is the key's passphrase. The job imports the key into a temporary keybase and sends each report by default to Onyx (chain id `onyx-1`, RPC `https://rpc.onyx.testnets.gno.land:443`). A manual run can pick mainnet instead (see below).

By hand:

```
read -rs DOPPELGOPHER_KEY_PASSWORD && export DOPPELGOPHER_KEY_PASSWORD
doppelgopher submit -report run.json -realm <pkgpath> -remote <rpc> -chainid <id> -key <name> [-home <gnokey home>]
```

It sends one `Submit` call and prints the transaction hash. `-dry` prints the gnokey command and sends nothing. The key password is read from `DOPPELGOPHER_KEY_PASSWORD` and given to gnokey on stdin. Only the key name is a flag. Read the password with `read -rs`, as above, so it stays out of your shell history, and `unset DOPPELGOPHER_KEY_PASSWORD` after the call. Gnokey must be on the path, or named with `-gnokey`.

## A mainnet run

Start the workflow by hand and set `network` to `mainnet`. It sends the reports to Gno.land mainnet (chain id `gnoland-1`, RPC `https://rpc.gno.land:443`) with the same key secrets, so the key's account needs GNOT there. The `realm` input is required on mainnet, and the run refuses to start without it. Each call asks for 100,000,000 gas with a fixed fee of 0.2 GNOT (twice the minimum price) and caps its storage deposit at 5 GNOT with `-max-deposit`. Two manual mainnet runs cannot overlap.

A first run on a fresh realm locks about 27 GNOT of storage deposit, which is not refunded, plus about 5 GNOT of fees (0.2 GNOT for each of about 26 calls), so about 32 GNOT in all, and the schedule stays on Onyx. The balance check asks for more than the cost, so the key should hold at least 50 GNOT before a first full run of 12 reports. Before each send the run reads the key's balance and stops when it is below 3.4 GNOT for each report still to send plus 8.8 GNOT for the catalogue. Earlier reports may already have gone out when it stops, and a re-run skips those the board reads as stored. A report the board already holds is skipped and not counted (`submit -skip-stored`, `submit -check-stored`), after the check reads the runner page, which lists only the 50 newest runs, so an older report is not seen. The realm also refuses a run that matches in every field the newest run its caller stored for the same mode and release, and the nightly counts that refusal as already stored. The balance is read again before each call of a catalogue, which stops with exit 3 when it falls below the minimum. By hand, `submit` and `catalogue` take `-max-deposit` and `-min-balance` (in ugnot) too.

Never re-run a mainnet run by hand without checking the board first. Runs are append-only, so a duplicate report stays and its deposit is lost.

## The bucket catalogue

The realm's deployer fills the catalogue with the same flags:

```
doppelgopher catalogue -realm <pkgpath> -remote <rpc> -chainid <id> -key <name> [-report run.json]
```

It sends `SetBucket` for every bucket in the intended and known lists (`-intended` and `-known`, defaulting to the lists under `internal/lang/data`), and for every bucket of the report with its title and minimal example. The example carries the release of the report it came from, which the example view shows. A bucket in both takes the report's example. `-dry` prints the commands.

## Testing against a local chain

`bash scripts/chain.sh` builds Gno v1.8.1's `gnoland` and `gnokey` on demand, starts a throwaway node, deploys the realm, runs `submit` and `catalogue`, reads the runner and bucket pages back, and removes the node. The gate runs it. Nothing is sent to a public chain.
