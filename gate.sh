#!/usr/bin/env bash
# The one gate: formatting, vet, lint, tests, copy check. Run from anywhere.
set -euo pipefail
cd "$(dirname "$0")"

echo "== gofmt"
unformatted="$(gofmt -l cmd internal)"
if [ -n "$unformatted" ]; then
	echo "unformatted files:" >&2
	echo "$unformatted" >&2
	exit 1
fi

echo "== go vet"
go vet ./...
go vet -tags gno_replay ./...

echo "== golangci-lint"
go tool golangci-lint run ./...
go tool golangci-lint run --build-tags gno_replay ./...

echo "== actionlint"
go tool actionlint

echo "== zizmor"
if command -v uvx >/dev/null 2>&1; then
	uvx zizmor@1.33.1 --persona pedantic --no-progress .github action.yml
else
	pipx run zizmor==1.33.1 --persona pedantic --no-progress .github action.yml
fi

echo "== gno cli"
gno_env="$(bash scripts/gno.sh)"
eval "$gno_env"
: "${DOPPELGOPHER_GNO:?gno cli did not build}"

echo "== commit subjects"
if [ -n "$(git log --format=%H origin/main..HEAD)" ]; then
	bash scripts/check-commits.sh origin/main..HEAD
else
	echo "no commits ahead of origin/main, skipped"
fi

echo "== go test"
# The tests carry their own 10 minute limits, so the package timeout must sit well above them.
go test -timeout 30m ./...
go test -timeout 30m -tags gno_replay ./internal/persist/...

echo "== jscpd"
npx --yes jscpd@5.4.3 --config .jscpd.json

bash scripts/realm.sh
bash scripts/chain.sh
echo "gate passed"
