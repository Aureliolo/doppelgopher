#!/usr/bin/env bash
# Imports the nightly key into a temporary keybase and submits every report in reports/ to Onyx.
# Environment: GNO_KEY_ARMOR (armored private key), DOPPELGOPHER_KEY_PASSWORD (its passphrase),
# GNO_REALM (package path). A report that is refused does not stop the others.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

GOBIN="$work/bin" go install github.com/gnolang/gno/gno.land/cmd/gnokey@v1.8.1
(cd "$root" && go build -o "$work/bin/doppelgopher" ./cmd/doppelgopher)

printf '%s\n' "$GNO_KEY_ARMOR" >"$work/armor.asc"
printf '%s\n%s\n%s\n' "$DOPPELGOPHER_KEY_PASSWORD" "$DOPPELGOPHER_KEY_PASSWORD" "$DOPPELGOPHER_KEY_PASSWORD" |
	"$work/bin/gnokey" import -home "$work/keys" -insecure-password-stdin -armor-path "$work/armor.asc" -name nightly >/dev/null

status=0
for report in "$root"/reports/*.json; do
	basename "$report"
	"$work/bin/doppelgopher" submit -report "$report" -realm "$GNO_REALM" \
		-remote https://rpc.onyx.testnets.gno.land:443 -chainid onyx-1 -key nightly \
		-home "$work/keys" -gnokey "$work/bin/gnokey" || status=1
done
# One run a night over every report: each catalogue call re-sends every list entry, so one per
# report would cost about thirteen times the fee of the submits.
reports=()
for report in "$root"/reports/*.json; do
	reports+=(-report "$report")
done
if [ "${#reports[@]}" -gt 0 ]; then
	"$work/bin/doppelgopher" catalogue "${reports[@]}" -realm "$GNO_REALM" \
		-intended "$root/internal/lang/data/intended.json" -known "$root/internal/lang/data/known.json" \
		-remote https://rpc.onyx.testnets.gno.land:443 -chainid onyx-1 -key nightly \
		-home "$work/keys" -gnokey "$work/bin/gnokey" || status=1
fi
exit "$status"
