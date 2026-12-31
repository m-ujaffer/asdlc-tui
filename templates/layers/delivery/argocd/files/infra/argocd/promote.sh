#!/bin/sh
# Writes an image digest into the settings of one environment. Commit the
# change and open a pull request. Argo CD deploys it after the merge.
# Usage: infra/argocd/promote.sh dev|staging|prod sha256:<digest>
set -eu

environment=${1:-}
digest=${2:-}
case "$environment" in
dev | staging | prod) ;;
*) echo "The environment must be dev, staging or prod" >&2; exit 1 ;;
esac
if ! printf '%s' "$digest" | grep -Eq '^sha256:[0-9a-f]{64}$'; then
	echo "The digest must be sha256: and 64 hexadecimal digits" >&2
	exit 1
fi

file="$(dirname "$0")/../helm/env/$environment/values.yaml"
updated=$(mktemp)
trap 'rm -f "$updated"' EXIT
sed "s/^  digest: .*/  digest: \"$digest\"/" "$file" >"$updated"
cat "$updated" >"$file"
echo "$environment uses $digest after the merge"
