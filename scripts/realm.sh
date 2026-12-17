#!/usr/bin/env bash
# Format check, lint and tests for realm/ with the pinned gno CLI, no global install.
# gno resolves gno.land imports only inside a workspace, so the realm is copied
# next to the release's own packages in a throwaway directory.
set -euo pipefail
GNO_VERSION=v1.9.0
root="$(cd "$(dirname "$0")/.." && pwd)"
work="$(mktemp -d)"
trap 'chmod -R u+w "$work" 2>/dev/null || true; rm -rf "$work"' EXIT

gnobin="$root/bin/gno-$GNO_VERSION"
gno="$gnobin/gno$(go env GOEXE)"
if [ ! -x "$gno" ]; then
	GOCACHE="$work/gocache" GOBIN="$gnobin" go install "github.com/gnolang/gno/gnovm/cmd/gno@$GNO_VERSION"
fi

GNOROOT="$(cd "$root" && go mod download -json "github.com/gnolang/gno@$GNO_VERSION" | sed -n 's/.*"Dir": "\(.*\)".*/\1/p' | sed 's/\\\\/\//g')"
export GNOROOT GNOHOME="$work/gnohome"

pkg="$work/ws/gno.land/r/doppelgopher/doppelgopher"
mkdir -p "$pkg" "$work/ws/gno.land"
: >"$work/ws/gnowork.toml"
cp -r "$GNOROOT/examples/gno.land/p" "$work/ws/gno.land/p"
cp -r "$root/realm/." "$pkg/"
cd "$pkg"

echo "== gno fmt"
"$gno" fmt -diff .
echo "== gno lint"
"$gno" lint ./...
echo "== gno test"
"$gno" test -p 4 ./...

# The realm derives its links from its deploy path. The same tests at another
# path fail on any link tied to the first one. Filetests import the first path.
echo "== gno test at a second path"
pkg2="$work/ws/gno.land/r/g1probe/doppelgopher"
mkdir -p "$pkg2"
cp -r "$root/realm/." "$pkg2/"
rm -rf "$pkg2/filetests"
# gno takes the package path from gnomod.toml, so without this the copy still tests the first path.
sed -i 's|^module = .*|module = "gno.land/r/g1probe/doppelgopher"|' "$pkg2/gnomod.toml"
cd "$pkg2"
"$gno" test -p 4 .
