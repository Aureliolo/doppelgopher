#!/usr/bin/env bash
# Runs the submit and catalogue commands against a throwaway local gnoland node, with the pinned
# release's gnoland and gnokey built on demand. Nothing is installed globally, and nothing leaves this machine.
set -euo pipefail
GNO_VERSION=v1.8.1
root="$(cd "$(dirname "$0")/.." && pwd)"
work="$(mktemp -d)"
trap 'chmod -R u+w "$work" 2>/dev/null || true; rm -rf "$work"' EXIT
export GOCACHE="$work/gocache"

bin="$root/bin/gno-$GNO_VERSION"
exe="$(go env GOEXE)"
for tool in gnoland gnokey; do
	if [ ! -x "$bin/$tool$exe" ]; then
		GOBIN="$bin" go install "github.com/gnolang/gno/gno.land/cmd/$tool@$GNO_VERSION"
	fi
done

gnoroot="$(cd "$root" && go mod download -json "github.com/gnolang/gno@$GNO_VERSION" | sed -n 's/.*"Dir": "\(.*\)".*/\1/p' | sed 's/\\\\/\//g')"

: "${gnoroot:?could not find the gno module directory}"

echo "== local chain"
cd "$root"
DOPPELGOPHER_REQUIRE_CHAIN=1 DOPPELGOPHER_GNOLAND="$bin/gnoland$exe" DOPPELGOPHER_GNOKEY="$bin/gnokey$exe" DOPPELGOPHER_GNOROOT="$gnoroot" \
	go test ./cmd/doppelgopher -run TestLocalChain -count=1
