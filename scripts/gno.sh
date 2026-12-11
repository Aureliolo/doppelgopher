#!/usr/bin/env bash
# Builds the pinned Gno CLI into a cache and prints shell exports for the tests.
# Usage: eval "$(bash scripts/gno.sh)"
# The cache is DOPPELGOPHER_CACHE, else .cache in the repo. Nothing is installed globally.
set -euo pipefail

tag=v1.8.1
commit=296f29ac3a70e2110bdc84c0975aa43625b31132

repo="$(cd "$(dirname "$0")/.." && (pwd -W 2>/dev/null || pwd))"
cache="${DOPPELGOPHER_CACHE:-$repo/.cache}"
src="$cache/gno-$tag"
bin="$src/bin/gno$(go env GOEXE)"

if [ ! -x "$bin" ]; then
	rm -rf "$src"
	git clone --quiet -c advice.detachedHead=false --depth 1 --branch "$tag" https://github.com/gnolang/gno "$src" >&2
	got="$(git -C "$src" rev-parse HEAD)"
	if [ "$got" != "$commit" ]; then
		echo "gno $tag is $got, expected $commit" >&2
		rm -rf "$src"
		exit 1
	fi
	(cd "$src" && go build -o "$bin" ./gnovm/cmd/gno) >&2
fi

echo "export DOPPELGOPHER_GNO='$bin' DOPPELGOPHER_GNOROOT='$src' DOPPELGOPHER_GNO_REF='$tag'"
