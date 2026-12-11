#!/usr/bin/env bash
# Prints the nightly job matrix as one line of JSON: Gno's master branch and every release tag
# from v1.7.0 on, each with its commit. Usage: gno-refs.sh [repository-url]
set -euo pipefail
url="${1:-https://github.com/gnolang/gno}"

git ls-remote "$url" refs/heads/master 'refs/tags/v*' | awk '
	{
		name = $2
		if (name == "refs/heads/master") {
			name = "master"
		} else if (name ~ /^refs\/tags\/v[0-9]+\.[0-9]+\.[0-9]+(\^\{\})?$/) {
			sub(/^refs\/tags\//, "", name)
			sub(/\^\{\}$/, "", name)
			split(substr(name, 2), v, ".")
			if (v[1] < 1 || (v[1] == 1 && v[2] < 7)) next
		} else {
			next
		}
		# An annotated tag lists its commit on the following ^{} line, which wins.
		commit[name] = $1
	}
	END { for (n in commit) print n, commit[n] }
' | sort -V | awk '
	BEGIN { printf "{\"include\":[" }
	{ printf "%s{\"ref\":\"%s\",\"commit\":\"%s\"}", (NR > 1 ? "," : ""), $1, $2 }
	END { print "]}" }
'
