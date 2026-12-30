#!/bin/sh
# Pre-push: blocks direct pushes to main and master. The first push that
# creates the branch in an empty remote is allowed.
set -eu

while read -r _local_ref _local_sha remote_ref remote_sha; do
	case "$remote_ref" in
	refs/heads/main | refs/heads/master)
		case "$remote_sha" in
		*[!0]*)
			echo "Direct pushes to ${remote_ref#refs/heads/} are blocked. Push a branch and open a pull request." >&2
			exit 1
			;;
		esac
		;;
	esac
done
