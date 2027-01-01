#!/usr/bin/env bash
# Enforce a repo-wide statement-coverage floor, measured with every package instrumented
# (-coverpkg=./...), which is a stricter and more honest denominator than the per-package numbers
# `go test ./...` prints: a test in one package exercising another package counts here.
#
# The floor is set from the number the RUNNER prints, not the laptop. Measured on Linux CI the repo
# total is 78.9%; on Windows the same command reports 80.2%. That gap is not a difference in tests - it
# is a different statement set being measured: internal/generator/process_unix.go contributes zero
# profile entries when compiled on Windows (build tag excludes it) while process_windows.go contributes
# 21, and the mirror happens on Linux. So a floor copied from one platform's number would be a guess
# about the other's, which is exactly how a coverage gate ends up disabled after two false reds.
#
# Why a floor plus a diff gate rather than a per-package floor: cmd/mentor is 23.5% because it is the
# CLI entrypoint (main, runGame, runPrompt report 0.0%), and internal/generator sits at 79.3%. A
# per-package floor would have been red on the day it was added. The floor here is a ratchet that stops
# the total falling; the 80% bar lives in check_diff_coverage.sh, applied to the lines a change adds,
# where a regression can actually enter. Raise this number only when the measured Linux total goes up.
set -euo pipefail

MIN="${1:-78.0}"
PROFILE="${COVERAGE_PROFILE:-coverage.out}"

if [ ! -s "$PROFILE" ]; then
  echo "coverage: no profile at $PROFILE - run the tests with -coverprofile first" >&2
  exit 2
fi

total=$(go tool cover -func="$PROFILE" | awk '/^total:/ { print $NF }' | tr -d '%')

echo "coverage: total ${total}% across all packages (floor ${MIN}%)"

# Context only, never a gate: the functions with the least coverage in the tree. Kept portable
# (sort/head rather than gawk's asorti) because ubuntu-latest's awk is mawk, where gawk-only builtins
# fail silently and a silently no-oping diagnostic is worse than none.
echo ""
echo "the least-covered functions (context, not a gate):"
go tool cover -func="$PROFILE" \
  | awk '{ pct = $NF; sub(/%/, "", pct); if (pct ~ /^[0-9.]+$/ && pct + 0 < 25) print "  " $0 }' \
  | sort -t: -k1,1 | head -12 || true

awk -v total="$total" -v min="$MIN" 'BEGIN {
  if (total + 0 < min + 0) {
    printf "coverage: FAIL total %.1f%% is below the %.1f%% floor\n", total, min > "/dev/stderr"
    exit 1
  }
}'
