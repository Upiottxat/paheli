#!/usr/bin/env bash
# Diff coverage: at least MIN percent of the *statement lines this change touches* must be executed by
# a test.
#
# This is the gate that actually protects the codebase. A whole-repo floor says nothing about a new
# 400-line validator nobody tests, because it is diluted by 25,000 existing lines; the changed lines
# are where a regression is ever introduced. It also means this check is green on day one, so it can
# never be silenced by a red build - which is what happens to a coverage gate that starts out failing.
#
# Line-level by design. A changed file with no executable line (a comment fix, a struct field, a new
# test) contributes nothing and cannot fail, so docs and renames pass without a fight.
set -euo pipefail

BASE="${1:-origin/develop}"
MIN="${2:-80.0}"
PROFILE="${COVERAGE_PROFILE:-coverage.out}"
MODULE=$(go list -m)

if [ ! -s "$PROFILE" ]; then
  echo "diff coverage: no profile at $PROFILE" >&2
  exit 2
fi

if ! git rev-parse --verify "$BASE" >/dev/null 2>&1; then
  echo "diff coverage: cannot resolve base ref $BASE" >&2
  exit 2
fi

merge_base=$(git merge-base "$BASE" HEAD)
echo "diff coverage: measuring added lines since $merge_base against $MIN%"

# Added line numbers per file, excluding test files: the check constrains production code, and a
# reviewer must not be able to lift coverage by adding untested tests.
git diff -U0 --no-color "$merge_base" HEAD -- '*.go' \
  | awk -v module="$MODULE" '
      /^\+\+\+ b\// { file = substr($0, 7); next }
      file ~ /_test\.go$/ { next }
      /^@@/ {
        match($0, /\+[0-9]+(,[0-9]+)?/)
        spec = substr($0, RSTART + 1, RLENGTH - 1)
        split(spec, part, ",")
        start = part[1] + 0
        count = (part[2] == "") ? 1 : part[2] + 0
        for (i = 0; i < count; i++) print file "\t" start + i
      }
    ' > /tmp/changed_lines.tsv

# Coverage blocks, flattened to the line ranges they cover.
#
# Split on ':' by hand rather than with a character class: a profile line is
#   github.com/upiottxat/mentor-engine/internal/generator/id_policy.go:60.42,63.19 2 1
# and field-splitting on [.:, ] shreds the module path at its dots, which silently yields no matching
# file and therefore "nothing to measure" - a gate that passes because it parsed nothing.
awk -v module="$MODULE" '
  NR > 1 {
    pos = index($0, ":")
    if (pos == 0) next
    file = substr($0, 1, pos - 1)
    rest = substr($0, pos + 1)
    m = split(rest, parts, /[ ,]+/)
    if (m < 4) next
    split(parts[1], s, ".")
    split(parts[2], e, ".")
    sub(module "/", "", file)
    print file "\t" s[1] + 0 "\t" e[1] + 0 "\t" parts[3] + 0 "\t" parts[4] + 0
  }
' "$PROFILE" > /tmp/coverage_blocks.tsv

if [ ! -s /tmp/changed_lines.tsv ]; then
  echo "diff coverage: no non-test Go lines added - nothing to measure"
  exit 0
fi

awk -F'\t' -v min="$MIN" '
  NR == FNR {
    file = $1; start = $2 + 0; end = $3 + 0; stmts = $4 + 0; hits = $5 + 0
    if (stmts <= 0) next
    n = ++blocks[file]
    bs[file, n] = start; be[file, n] = end; bc[file, n] = hits
    next
  }
  {
    file = $1; line = $2 + 0
    if (!(file in blocks)) next
    coverable = 0; covered = 0
    for (i = 1; i <= blocks[file]; i++) {
      if (line >= bs[file, i] && line <= be[file, i]) {
        coverable = 1
        if (bc[file, i] > 0) { covered = 1; break }
      }
    }
    if (coverable) {
      total++
      if (covered) hit++
      else miss[file]++
    }
  }
  END {
    if (total == 0) {
      print "diff coverage: no executable statement lines changed - passing without a claim"
      exit 0
    }
    pct = hit * 100.0 / total
    printf "diff coverage: %d of %d changed statement lines executed (%.1f%%, floor %.1f%%)\n", hit, total, pct, min
    if (length(miss) > 0) {
      print ""
      print "uncovered changed lines by file:"
      for (f in miss) printf "  %-58s %d\n", f, miss[f]
    }
    if (pct < min + 0) {
      printf "\ndiff coverage: FAIL %.1f%% is below the %.1f%% floor\n", pct, min > "/dev/stderr"
      exit 1
    }
  }
' /tmp/coverage_blocks.tsv /tmp/changed_lines.tsv
