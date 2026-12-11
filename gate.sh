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

echo "== golangci-lint"
go tool golangci-lint run ./...

echo "== gno cli"
gno_env="$(bash scripts/gno.sh)"
eval "$gno_env"
: "${DOPPELGOPHER_GNO:?gno cli did not build}"

echo "== go test"
go test ./...

echo "== jscpd"
npx --yes jscpd@5.4.3 --config .jscpd.json

# echo "== realm tests"
# gno test ./realm/...   # filled in by the realm builder
echo "gate passed"
