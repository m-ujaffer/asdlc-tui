#!/bin/sh
# Enforces Conventional Commits. Set ASDLC_TICKET_REGEX to also require a
# ticket id, for example ASDLC_TICKET_REGEX='RISK-[0-9]+'.
set -eu

subject=$(grep -v '^#' "$1" | sed -n '1p')

case "$subject" in
"Merge "* | "Revert "* | "fixup! "* | "squash! "*) exit 0 ;;
esac

if ! printf '%s\n' "$subject" | grep -Eq '^(feat|fix|chore|docs|refactor|test|ci|sec)(\([a-z0-9._/-]+\))?!?: [^ ].{0,99}$'; then
	echo "The commit subject is not a Conventional Commit: $subject" >&2
	echo "Use: type(scope): summary" >&2
	echo "Types: feat, fix, chore, docs, refactor, test, ci, sec. At most 100 characters." >&2
	exit 1
fi

if [ -n "${ASDLC_TICKET_REGEX:-}" ] && ! grep -v '^#' "$1" | grep -Eq "$ASDLC_TICKET_REGEX"; then
	echo "The commit message needs a ticket id that matches $ASDLC_TICKET_REGEX" >&2
	exit 1
fi
