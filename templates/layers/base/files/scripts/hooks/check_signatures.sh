#!/bin/sh
# Pre-push: every commit that the remote does not have yet must be signed.
set -eu

unsigned=$(git log --format='%G? %h %s' HEAD --not --remotes | sed -n 's/^N //p')
if [ -n "$unsigned" ]; then
	echo "These commits are not signed:" >&2
	echo "$unsigned" >&2
	echo "Set up signing with: git config commit.gpgsign true" >&2
	exit 1
fi
