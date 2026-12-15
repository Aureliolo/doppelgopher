#!/usr/bin/env bash
# Imports the nightly key into a temporary keybase and submits every report in reports/ to Onyx or mainnet.
# Environment: GNO_KEY_ARMOR (armored private key), DOPPELGOPHER_KEY_PASSWORD (its passphrase),
# GNO_REALM (package path), NETWORK (onyx by default, or mainnet), REALM_INPUT (the realm given by hand, required on mainnet). A report that is refused does not stop the others.
set -euo pipefail
if [ "${NETWORK:-onyx}" = mainnet ] && [ -z "${REALM_INPUT:-}" ]; then
	echo "a mainnet run needs the realm path given by hand" >&2
	exit 2
fi
root="$(cd "$(dirname "$0")/.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

GOBIN="$work/bin" go install github.com/gnolang/gno/gno.land/cmd/gnokey@v1.8.1
(cd "$root" && go build -o "$work/bin/doppelgopher" ./cmd/doppelgopher)

printf '%s\n' "$GNO_KEY_ARMOR" >"$work/armor.asc"
printf '%s\n%s\n%s\n' "$DOPPELGOPHER_KEY_PASSWORD" "$DOPPELGOPHER_KEY_PASSWORD" "$DOPPELGOPHER_KEY_PASSWORD" |
	"$work/bin/gnokey" import -home "$work/keys" -insecure-password-stdin -armor-path "$work/armor.asc" -name nightly >/dev/null

case "${NETWORK:-onyx}" in
onyx)
	chain=(-remote https://rpc.onyx.testnets.gno.land:443 -chainid onyx-1)
	;;
mainnet)
	# The fee is twice the live minimum. Runs are append-only and deposits are not refunded, so a report
	# the board already holds is skipped. The deposit cap is per call.
	chain=(-remote https://rpc.gno.land:443 -chainid gnoland-1
		-gas-wanted 100000000 -max-deposit 5000000ugnot -skip-stored)
	;;
*)
	echo "NETWORK must be onyx or mainnet" >&2
	exit 2
	;;
esac

# One balance check, on the first send: 3.2 GNOT of deposit a report, 6 GNOT for a fresh catalogue, 1 GNOT of fees.
check=()
if [ "${NETWORK:-onyx}" = mainnet ]; then
	files=("$root"/reports/*.json)
	check=(-min-balance $((${#files[@]} * 3200000 + 7000000)))
fi

status=0
for report in "$root"/reports/*.json; do
	basename "$report"
	"$work/bin/doppelgopher" submit -report "$report" -realm "$GNO_REALM" \
		"${chain[@]}" "${check[@]}" -key nightly \
		-home "$work/keys" -gnokey "$work/bin/gnokey" || {
		# 3 is a balance below the run's cost: nothing was sent, so nothing else may be.
		[ $? -eq 3 ] && exit 3
		status=1
	}
	check=()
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
		"${chain[@]}" -key nightly \
		-home "$work/keys" -gnokey "$work/bin/gnokey" || status=1
fi
exit "$status"
