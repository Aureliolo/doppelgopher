# Forecasting mainnet realms

`forecast` checks the realms deployed on Gno mainnet against the next releases. It reads them from the chain with `vm/qfile`, fetches their imports in dependency order and runs each realm through the same deploy and test pass as `releases`. Nothing is sent to the chain unless you pass `-submit`. The [README](../README.md) has the build step.

```
./doppelgopher forecast -out forecast-out -summary forecast.md
./doppelgopher forecast -prefix gno.land/r/demo/ -refs v1.8.1,master
./doppelgopher forecast -paths realms.txt -j 4 -fetch-j 6
```

## Flags

- `-refs`: the Gno refs to check. The default is v1.8.1, v1.9.0 and `master`.
- `-prefix`: the path prefixes to check. The default is every `gno.land/r/` path.
- `-paths FILE`: realm paths, one per line, instead of a prefix.
- `-rpc`: the node whose realms are checked.
- `-out`: where `forecast.json` and the fetched sources go. Sources are kept in `-out/src`, so a second run fetches nothing again.
- `-summary`: also write the summary as Markdown.
- `-j` and `-fetch-j`: realms checked at once, and chain queries at once.
- `-from FILE`: use the `forecast.json` of an earlier run instead of running. The run flags are not used, and nothing is written except `-summary`.

## Result

`forecast.json` holds every realm and its result per ref: `ok`, `refused`, `fail` or `error`, with the first line of the reason. The exit code is 0 whatever the result.

The Markdown summary and the console give, per ref, "checked T, broken B, could not check E".

- T is the realms whose check ran, ok or broken.
- B is the realms refused or failing a test.
- E is the skipped realms plus the errors at that ref.

A realm that cannot be fetched is skipped, with its reason. A realm whose check could not run is `error`, with its reason. Neither is dropped. Each realm that could not be checked is listed with its reason, then each break with its path, ref, kind and reason.

A realm whose tests could not run, for example because a test-only import is not on the chain, counts as checked and ok. Its reason says the tests were not run. Realms are deployed as the creator their `gnomod.toml` names, or the address in their path.

## Sending it to the board

`-submit` sends the result to the scoreboard realm named by `-realm`, on the chain named by `-remote` and `-chainid`, signed with `-key` as `submit` is. Here `-remote` is the chain the board is on, and `-rpc` is the chain whose realms are checked. These flags are needed only with `-submit`.

It sends the counts (the total is T, never the realms that could not be checked), the full number of breaking realms and the first 300 breaks. It always includes v1.8.1 as the baseline. To check the result before sending it, run once with `-out forecast-out`, read it, then send that same result with `-from forecast-out/forecast.json -submit`. The mainnet board is linked from the [README](../README.md#see-it-live). The [scoreboard](scoreboard.md) doc says how the board shows the forecast.
