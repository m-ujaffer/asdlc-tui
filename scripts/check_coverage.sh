#!/bin/sh
# Fails when the wizard is below 100 percent or all packages are below 95.
set -eu

percent() {
	awk -v pkg="$1" 'NR > 1 && index($1, pkg) && !index($1, "/internal/testkit/") { total += $2; if ($3 > 0) hit += $2 }
		END { printf "%.2f", total ? 100 * hit / total : 0 }' "$2"
}

gate() {
	echo "$1: $2% covered, at least $3% needed"
	awk -v have="$2" -v want="$3" 'BEGIN { exit !(have + 0 >= want + 0) }'
}

gate "wizard (internal/tui)" "$(percent /internal/tui/ "$1")" 100
gate "all packages" "$(percent /internal/ "$1")" 95
