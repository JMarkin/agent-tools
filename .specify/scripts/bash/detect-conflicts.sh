#!/usr/bin/env bash
# Detect conflicted files in the current branch.
# Prints JSON to stdout:
#   {"has_conflicts": bool, "branch": str, "conflicts": [str, ...]}
set -euo pipefail

SCRIPT_DIR="$(CDPATH="" cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/common.sh"

branch=$(git branch --show-current 2>/dev/null || echo "")
conflicts=$(git diff --name-only --diff-filter=U 2>/dev/null)

if [ -z "$conflicts" ]; then
  printf '{"has_conflicts":false,"branch":"%s","conflicts":[]}\n' \
    "$(json_escape "$branch")"
else
  list=""
  while IFS= read -r f; do
    [ -n "$list" ] && list="$list,"
    list="$list\"$(json_escape "$f")\""
  done <<< "$conflicts"
  printf '{"has_conflicts":true,"branch":"%s","conflicts":[%s]}\n' \
    "$(json_escape "$branch")" "$list"
fi
