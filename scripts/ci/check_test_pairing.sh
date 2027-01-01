#!/usr/bin/env bash
# Test-pairing ratchet: every non-test Go file should have a sibling `same_name_test.go`, and no file
# that does not may be introduced.
#
# The 28 existing exceptions are listed in .ci/unpaired_go_baseline.txt rather than waved away,
# because "every file has its own test file" as a retroactive rule would mostly buy *renames*: all 28
# already live in packages that have tests (`internal/pipeline/profile.go` is exercised by
# pipeline_test.go, `pkg/learninggame/validator.go` by that package's tests), so splitting those files
# into ceremony-shaped test files adds no executed line and no assertion. What genuinely prevents
# drift is that a *new* file cannot join the list.
#
# Shrinking the list is allowed and encouraged: a baseline entry that has acquired a real sibling is
# reported so the next commit can delete it. That asymmetry is deliberate - adding is blocked,
# removing is rewarded.
set -euo pipefail

BASELINE=".ci/unpaired_go_baseline.txt"

if [ ! -f "$BASELINE" ]; then
  echo "pairing: missing $BASELINE" >&2
  exit 2
fi

current=$(mktemp)
trap 'rm -f "$current"' EXIT

git ls-files '*.go' | grep -v '_test\.go$' | while read -r file; do
  dir=$(dirname "$file")
  base=$(basename "$file" .go)
  git ls-files --error-unmatch "$dir/${base}_test.go" >/dev/null 2>&1 || echo "$file"
done > "$current" || true

# The baseline carries a header; only non-comment, non-blank lines are entries.
entries() {
  grep -v '^[[:space:]]*#' "$1" | grep -v '^[[:space:]]*$' | sort || true
}

new=$(comm -13 <(entries "$BASELINE") <(sort "$current"))
fixed=$(comm -23 <(entries "$BASELINE") <(sort "$current"))

count_now=$(wc -l < "$current" | tr -d ' ')
count_base=$(entries "$BASELINE" | wc -l | tr -d ' ')

echo "pairing: ${count_now} unpaired files, baseline ${count_base}"

if [ -n "$fixed" ]; then
  echo ""
  echo "these now have a sibling test file - delete them from $BASELINE:"
  echo "$fixed" | sed 's/^/  /'
fi

if [ -n "$new" ]; then
  echo ""
  echo "pairing: FAIL - new files without a sibling test file:" >&2
  echo "$new" | sed 's/^/  /' >&2
  echo "" >&2
  echo "Give each one a sibling <name>_test.go, or state in the PR why the file holds no logic." >&2
  exit 1
fi
