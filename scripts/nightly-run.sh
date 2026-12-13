#!/usr/bin/env bash
# One nightly check of one Gno ref. Builds what the ref needs, runs the check and writes its report.
# For lang, a ref whose Gno does not build is noted as unsupported in the job summary and is not a failure.
# Every other failure fails the step, including a persist build, since that is this repository's own code.
# Usage: nightly-run.sh lang|persist
# Environment: REF, COMMIT, SEED, CASES, GNO_SRC (a checkout of COMMIT), REPORT_DIR
set -euo pipefail
mode="${1:?usage: nightly-run.sh lang|persist}"
root="$(cd "$(dirname "$0")/.." && pwd)"
summary="${GITHUB_STEP_SUMMARY:-/dev/stdout}"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
mkdir -p "$REPORT_DIR"
out="$REPORT_DIR/$mode-$REF.json"

unsupported() {
	echo "- $mode on $REF: unsupported, $1" >>"$summary"
	exit 0
}

case "$mode" in
lang)
	# Modules are fetched apart from the build, so a network failure cannot pass as a build failure.
	(cd "$GNO_SRC" && go mod download)
	(cd "$GNO_SRC" && go build -o "$work/gno" ./gnovm/cmd/gno) || unsupported "gno does not build"
	(cd "$root" && go build -o "$work/dg" ./cmd/doppelgopher)
	flags=(-gno "$work/gno" -gnoroot "$GNO_SRC" -gno-ref "$REF")
	;;
persist)
	# persist links Gno as a Go module, so each ref needs a binary built against it.
	git clone --quiet "$root" "$work/src"
	(cd "$work/src" && go get "github.com/gnolang/gno@$COMMIT" && go mod download)
	(cd "$work/src" && go build -o "$work/dg" ./cmd/doppelgopher) || {
		echo "- persist on $REF: failed, the persist check does not build against it" >>"$summary"
		exit 1
	}
	flags=()
	;;
*)
	echo "unknown mode $mode" >&2
	exit 2
	;;
esac

if ! timeout 9m "$work/dg" "$mode" "${flags[@]}" -cases "$CASES" -seed "$SEED" -out "$out"; then
	echo "- $mode on $REF: failed" >>"$summary"
	exit 1
fi

# A branch has no release name, and persist would report the module's pseudo-version.
sed -i "s/\"ref\": \"[^\"]*\"/\"ref\": \"$REF\"/" "$out"
echo "- $mode on $REF: ok, $(grep -c '"id":' "$out") buckets" >>"$summary"
