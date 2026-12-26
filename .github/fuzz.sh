#!/usr/bin/env bash
# Runs every fuzz target of the module, one after the other, for the given
# time each (default 20s): bash .github/fuzz.sh 1m
set -euo pipefail
time=${1:-20s}
ran=0 failed=0
for pkg in $(go list ./...); do
  for target in $(go test -list '^Fuzz' "$pkg" | grep '^Fuzz' || true); do
    echo "== $target ($pkg)"
    ran=$((ran + 1))
    go test -run '^$' -fuzz "^$target\$" -fuzztime "$time" "$pkg" || failed=$((failed + 1))
  done
done
echo "$ran targets, $failed failed"
[ "$ran" -gt 0 ] && [ "$failed" -eq 0 ]
