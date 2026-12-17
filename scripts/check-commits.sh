#!/usr/bin/env bash
# Fails when a commit subject in a git range is not a Conventional Commits 1.0.0 subject.
# Usage: check-commits.sh <git-range>
#        check-commits.sh --title <text>
set -euo pipefail
if [ "$#" -eq 2 ] && [ "$1" = "--title" ]; then
	subjects="$2"
elif [ "$#" -eq 1 ]; then
	subjects="$(git log --no-merges --format=%s "$1")"
else
	echo "usage: check-commits.sh <git-range> | --title <text>" >&2
	exit 2
fi

pattern='^(feat|fix|docs|style|refactor|perf|test|build|ci|chore|revert)(\([a-z0-9._/-]+\))?!?: .+'
bad=0
while IFS= read -r subject; do
	if ! [[ "$subject" =~ $pattern ]]; then
		echo "bad commit subject: $subject" >&2
		bad=1
	elif [ "${#subject}" -gt 72 ]; then
		echo "commit subject over 72 characters: $subject" >&2
		bad=1
	fi
done <<<"$subjects"

if [ "$bad" -ne 0 ]; then
	echo "Subjects must read type(scope)!: description, see https://www.conventionalcommits.org/en/v1.0.0/" >&2
	exit 1
fi
