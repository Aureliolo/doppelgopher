# Doppelgopher

A Go tool and GitHub Action that checks a Gno realm against each Gno release you name and names the first release that breaks it. It also runs `lang` and `persist`, two differential checks that find bugs in the Gno VM, and sends results to a scoreboard realm on Gno mainnet.

## Where things are

- `cmd/doppelgopher`: the CLI and its subcommands (`releases`, `forecast`, `lang`, `persist`, `validate`, chain submission).
- `internal`: `releases`, `forecast`, `lang`, `persist`, `reduce`, `report`, `chain`, `testrealm`.
- `realm`: the scoreboard realm source, Gno code.
- `action.yml`: the composite GitHub Action. `examples`: realms the Action test runs.
- `scripts`: Gno build, realm and chain tests, nightly run and submit.
- `docs`: user and maintainer docs. Report format in `docs/report-format.md`.
- `.github`: workflows, `SECURITY.md`, pinned tool versions in `tools.env`.

## Commands

- `bash gate.sh` is the one gate: gofmt, vet, golangci-lint, actionlint, zizmor, Gno build, tests, copy check, realm tests, chain test. Run it before every commit.
- Run only the tests you touched while you work, for example `go test ./internal/report`.

## Hard rules

- Lint runs at its strictest. Do not switch a rule off without one line saying why.
- Code carries almost no comments. Keep one only for a platform workaround, an outside rule or a tool directive.
- A report has one shape. Change it in `internal/report`, `docs/report-format.md` and the realm together. A bucket id names a cause, never a seed.
- The key password reaches gnokey only through `DOPPELGOPHER_KEY_PASSWORD` on standard input. Never add a flag or a log line for it.
- Every workflow sets `permissions` and pins each `uses:` to a full commit SHA with its version in a comment. Tool downloads are pinned in `.github/tools.env` and checked by SHA-256.
- The realm is append-only. No edit, no delete, no admin override of a run.
- The repository is public. Put no local path, private repository name, key or secret in a file.
- Documentation names the Action as `Aureliolo/doppelgopher@v1.0.0`, never a moving tag.
- Never skip git hooks.
