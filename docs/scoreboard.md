# The scoreboard realm

`realm/` is the scoreboard, a Gno realm that stores run reports and shows them on gnoweb. It has these pages:

- an Overview home page that says what Doppelgopher is, with the forecast headline and the Gno bugs filed
- a Forecast, which has a table of root causes (the package behind each break and how many realms it breaks), then lists the mainnet realms that break on the newest release, as sent by `SubmitForecast(cur, ref, gnoCommit, total, broken, breaks)`. `broken` is the true number of breaking realms. `breaks` lists at most 300 of them, one `path`, `kind` and `reason` per line separated by tabs, so the headline can say more than the page lists. The headline splits the breaks into those that refuse to deploy and those that fail a test, when every break is listed. A page for one owner, `forecast/<ref>/owner/<namespace>`, lists the breaks under `gno.land/r/<namespace>/`, where the namespace is a user name or an address. A bad ref, page or namespace gets a short page that links back to the forecast
- Releases, the latest run for each check and release
- Differences, every bucket on the newest ref
- About, which explains the checks and the verdict words, and names the refs that have a stored forecast
- a page for each ref
- a page for each bucket, with its example, its program and a chart of its presence across releases
- a page for each runner

Anyone can submit a run, and the caller's address is the runner. Runs cannot be edited or deleted. The realm checks the shape of every run and rejects a bad one whole. Only the deployer can set a bucket's title, verdict, issue and example. The deployer names one official runner, the nightly job. Only its runs are charted. A bucket whose issue was filed from Doppelgopher's own findings shows as `found` in the Differences and release lists and as `found by Doppelgopher` on its own page. `known.json` marks it with `"found": true`, as in `{"id": "...", "title": "...", "issue": 1234, "found": true}`. Results from other runners show under their own address.

Live scoreboard on mainnet: https://gno.land/r/g1kdhy7jlnxp7fu5smkp82aytm78w0kgqdwr8k3y/v3/doppelgopher

Testnet scoreboard on Onyx: https://onyx.testnets.gno.land/r/g1kdhy7jlnxp7fu5smkp82aytm78w0kgqdwr8k3y/board5/doppelgopher

The mainnet board holds runs submitted by hand.

`realm/gnomod.toml` names `gno.land/r/doppelgopher/doppelgopher`, which is the local name. The deployed paths are the mainnet and Onyx ones above.

The [nightly run](nightly.md) fills the Onyx board. [Deploying the realm](deploy-realm.md) covers putting up your own copy.
