#!/bin/sh
# Fails when total coverage is below the gate. Usage: coverage.sh <profile> <percent>
set -eu
total=$(go tool cover -func="$1" | awk '/^total:/ {sub("%", "", $3); print $3}')
echo "Coverage: $total%, gate: $2%"
awk -v total="$total" -v gate="$2" 'BEGIN {exit !(total + 0 >= gate + 0)}'
