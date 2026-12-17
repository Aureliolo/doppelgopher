# Forecasting mainnet realms

`forecast` checks the realms deployed on Gno mainnet against the release mainnet runs and the next release. It reads them from the chain with `vm/qfile`, fetches their imports in dependency order and runs each realm through the same deploy and test pass as `releases`. Nothing is sent to the chain unless you pass `-submit`. The [README](../README.md) has the build step.

```
./doppelgopher forecast -out forecast-out -summary forecast.md
./doppelgopher forecast -prefix gno.land/r/demo/ -refs v1.9.0,master
./doppelgopher forecast -paths realms.txt -j 4 -fetch-j 6
```

## Flags

- `-refs`: the Gno refs to check. The default is v1.9.0, the release mainnet runs, and `master`, the next release.
- `-prefix`: the path prefixes to check. The default is every `gno.land/r/` path.
- `-paths FILE`: realm paths, one per line, instead of a prefix.
- `-rpc`: the node whose realms are checked.
- `-out`: where `forecast.json` and the fetched sources go. Sources are kept in `-out/src`, so a second run fetches nothing again.
- `-summary`: also write the summary as Markdown.
- `-j` and `-fetch-j`: realms checked at once, and chain queries at once.
- `-merge FILES`: comma-separated `forecast.json` files of runs that checked different realms with the same refs and commits. They are joined into `-out/forecast.json`, and `-summary` still applies. Use it after running parts of the realm list with `-paths`.
- `-from FILE`: use the `forecast.json` of an earlier run instead of running. The run flags are not used, and nothing is written except `-summary`.

## Result

`forecast.json` holds every realm and its result per ref: `ok`, `refused`, `fail` or `error`, with the first line of the reason. The exit code is 0 whatever the result.

The Markdown summary and the console give, per ref, "checked T, broken B, could not check E".

- T is the realms whose check ran, ok or broken.
- B is the realms refused or failing a test.
- E is the skipped realms plus the errors at that ref.

Realms are deployed with the height and time of the node's latest block, so a realm that reads the clock in `init` sees the chain's time.

Dependencies are loaded the way the chain holds them. A package already on the chain is not checked again when another package imports it, so each dependency is deployed in the sandbox without the rules that only gate a new deploy, such as the one against shadowing a builtin. A dependency whose source a newer release would refuse to deploy again therefore never makes the realm that imports it break. A realm is refused only for its own source, or for a dependency that fails for another reason. This applies at releases whose VM has the waiver, which is v1.9.0 and later, and only to packages fetched from the chain. A package passed with `-dep` is the author's own, so it must meet every deploy rule.

A realm that cannot be fetched is skipped, with its reason. A realm that v1.9.0 refuses because of a language rule in its own source counts as a break, with that rule as the reason, since mainnet runs v1.9.0 and would refuse the code if it were deployed again. A realm that v1.9.0 refuses because the sandbox cannot start it, such as a VM panic for missing chain state or a dependency that fails this way, counts as could not check, with that reason. It is left out at every ref. A realm whose check could not run is `error`, with its reason. None is dropped. Each realm that could not be checked is listed with its reason, then each break with its path, ref, kind and reason.

A filetest whose only difference is its Gas golden counts as a pass. The summary counts these and lists them. A failing test's reason is its first assertion, panic or diff line.

When a test file needs a test-only import that is not on the chain, only that file is dropped. The other tests run, and the realm is marked "tests partly run". Realms are deployed as the creator their `gnomod.toml` names, or the address in their path.

## Sending it to the board

`-submit` sends the result to the scoreboard realm named by `-realm`, on the chain named by `-remote` and `-chainid`, signed with `-key` as `submit` is. Here `-remote` is the chain the board is on, and `-rpc` is the chain whose realms are checked. These flags are needed only with `-submit`.

It sends the counts (the total is T, never the realms that could not be checked), the full number of breaking realms and the first 300 breaks. It always includes v1.9.0, the release mainnet runs, as the baseline. To check the result before sending it, run once with `-out forecast-out`, read it, then send that same result with `-from forecast-out/forecast.json -submit`. A full mainnet forecast is large. A full mainnet run is large: the numbers for the last one were TBD gas and TBD GNOT of deposit. Pass `-gas-wanted` and `-max-deposit` with room above them. The mainnet board is linked from the [README](../README.md#see-it-live). The [scoreboard](scoreboard.md) doc says how the board shows the forecast.
