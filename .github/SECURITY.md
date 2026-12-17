# Security

## Reporting

Report a vulnerability through GitHub's
[private vulnerability reporting](https://github.com/Aureliolo/doppelgopher/security/advisories/new),
not in a public issue. You will get an answer within a week.

Anything that could leak a signing key or its password, or make the tool send a transaction you did
not ask for, is in scope.

## Supported versions

Only the latest release gets fixes.

## What Doppelgopher handles

### The key password

The `submit` command reads the key password from `DOPPELGOPHER_KEY_PASSWORD` and gives it to
gnokey on its standard input. It has no flag or file for it, so it never appears in a command line
that other users of the machine can list. It is not logged. Only the key name is a flag.

In the nightly workflow the armored key and its password are repository secrets. The submit step
writes the key to a temporary folder and passes the password to gnokey on its input.

### Reports and the board

A report holds the Gno ref and commit, the Go version, the seed, case counts and, for each bucket,
a title and one minimal example program with its two outputs. It holds no key, address or
environment variable. The scoreboard realm is public chain data, so anything sent to it is public.
A forecast reads realms already public on the chain, and sends its result to the board only with `-submit`.

### What the Action can do

The Action runs with the workflow's token. Its setup-go step uses the token, read only, to download Go. The examples and
this repository's workflows ask only for `contents: read`. It builds Doppelgopher from the
Action's own source and clones Gno from github.com/gnolang/gno at the refs you name. It sends
nothing to a chain.

### The workflows

Every workflow action is pinned to a full commit, and every workflow sets its permissions
explicitly. actionlint and zizmor check them on each change.
