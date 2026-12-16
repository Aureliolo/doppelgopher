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
reports_dir="${REPORTS_DIR:-$root/reports}"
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
	# A fixed fee of twice the minimum price, so an unreadable price cannot raise it. Runs are append-only
	# and deposits are not refunded, so a report the board already holds is skipped.
	chain=(-remote https://rpc.gno.land:443 -chainid gnoland-1
		-gas-fee 200000ugnot -gas-wanted 100000000 -max-deposit 5000000ugnot -skip-stored)
	;;
*)
	echo "NETWORK must be onyx or mainnet" >&2
	exit 2
	;;
esac

# Mainnet only: the reports the board does not hold yet. A failed read counts as not held.
pending=()
stored=()
for report in "$reports_dir"/*.json; do
	if [ "${NETWORK:-onyx}" = mainnet ] &&
		[ "$("$work/bin/doppelgopher" submit -check-stored -report "$report" -realm "$GNO_REALM" \
			"${chain[@]}" -key nightly -home "$work/keys" -gnokey "$work/bin/gnokey" 2>/dev/null)" = stored ]; then
		stored+=("$report")
	else
		pending+=("$report")
	fi
done

# Each send is checked against what is left to send: per report 3.2 GNOT of deposit and 0.2 GNOT of
# fee, then the catalogue's 6 GNOT of deposit and 14 calls of 0.2 GNOT.
submit_need=3400000
catalogue_need=8800000

catalogue_check=()
if [ "${NETWORK:-onyx}" = mainnet ]; then
	catalogue_check=(-min-balance "$catalogue_need")
fi

status=0
left=${#pending[@]}
for report in "${stored[@]}"; do
	basename "$report"
	echo "already stored"
done
for report in "${pending[@]}"; do
	basename "$report"
	check=()
	if [ "${NETWORK:-onyx}" = mainnet ]; then
		check=(-min-balance $((left * submit_need + catalogue_need)))
	fi
	left=$((left - 1))
	"$work/bin/doppelgopher" submit -report "$report" -realm "$GNO_REALM" \
		"${chain[@]}" "${check[@]}" -key nightly \
		-home "$work/keys" -gnokey "$work/bin/gnokey" || {
		# 3 is a balance below the run's cost: nothing was sent for this report and the rest are not tried.
		# Earlier reports may have gone out, and a re-run skips those the board reads as stored.
		[ $? -eq 3 ] && exit 3
		status=1
	}
done
# One run a night over every report: each catalogue call re-sends every list entry, so one per
# report would cost about thirteen times the fee of the submits.
reports=()
for report in "$reports_dir"/*.json; do
	reports+=(-report "$report")
done
if [ "${#reports[@]}" -gt 0 ]; then
	"$work/bin/doppelgopher" catalogue "${reports[@]}" -realm "$GNO_REALM" \
		-intended "$root/internal/lang/data/intended.json" -known "$root/internal/lang/data/known.json" \
		"${chain[@]}" "${catalogue_check[@]}" -key nightly \
		-home "$work/keys" -gnokey "$work/bin/gnokey" || status=1
fi
exit "$status"
