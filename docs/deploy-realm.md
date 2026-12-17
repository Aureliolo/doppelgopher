# Deploying the realm

How to put up a copy of the [scoreboard realm](scoreboard.md), fill its bucket catalogue and test it on a local chain.

Onyx requires the package name to equal the last element of the path, so the realm is the package `doppelgopher` at `gno.land/r/<address>/doppelgopher`. The deployer is the key's address. Deployed code cannot change, so a redeploy needs a new path, such as a new folder name: `gno.land/r/<address>/board2/doppelgopher`. `realm/gnomod.toml` names `gno.land/r/doppelgopher/doppelgopher`, so rewrite its module line to your path in a copy before you deploy:

```
tmp="$(mktemp -d)"
cp -r realm/. "$tmp"
sed -i.bak 's|^module = .*|module = "gno.land/r/<address>/doppelgopher"|' "$tmp/gnomod.toml"
rm "$tmp/gnomod.toml.bak"
gnokey maketx addpkg -pkgpath gno.land/r/<address>/doppelgopher -pkgdir "$tmp" \
  -gas-fee 1000000ugnot -gas-wanted 300000000 -broadcast -chainid onyx-1 \
  -remote https://rpc.onyx.testnets.gno.land:443 <key name>
gnokey maketx call -pkgpath gno.land/r/<address>/doppelgopher -func SetOfficial -args <runner address> \
  -gas-fee 1000000ugnot -gas-wanted 10000000 -broadcast -chainid onyx-1 \
  -remote https://rpc.onyx.testnets.gno.land:443 <key name>
./doppelgopher catalogue -realm gno.land/r/<address>/doppelgopher -remote https://rpc.onyx.testnets.gno.land:443 -chainid onyx-1 -key <key name>
```

The `addpkg` needs a little over 200,000,000 gas on a local chain, so it asks for 300000000.

`SetOfficial` names the one official runner, once, and only the deployer may call it. Then `catalogue` fills the bucket titles. For the nightly submit job, set the secrets `GNO_KEY_ARMOR` and `GNO_KEY_PASSWORD` and the variable `GNO_REALM` (the realm path you deployed to, such as `gno.land/r/<address>/doppelgopher`).

## The bucket catalogue

The realm's deployer fills the catalogue with the same flags:

```
./doppelgopher catalogue -realm <pkgpath> -remote <rpc> -chainid <id> -key <name> [-report run.json]
```

It sends `SetBucket` for every bucket in the intended and known lists (`-intended` and `-known`, defaulting to the lists under `internal/lang/data`), and for every bucket of the report with its title and minimal example. The example carries the release of the report it came from, which the example view shows. A bucket in both takes the report's example. `-dry` prints the commands.

## Testing against a local chain

`bash scripts/chain.sh` builds Gno v1.8.1's `gnoland` and `gnokey` on demand, starts a throwaway node, deploys the realm, runs `submit` and `catalogue`, reads the runner and bucket pages back, and removes the node. The gate runs it. Nothing is sent to a public chain.
