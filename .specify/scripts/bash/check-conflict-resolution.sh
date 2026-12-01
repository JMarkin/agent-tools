#!/usr/bin/env bash
# Gate: fail until the user fills conflict-resolution.md.
# In CI this halts the job; locally resume with `specify workflow resume`.
# Usage: check-conflict-resolution.sh <feature-dir>
set -euo pipefail

dir="${1:?feature dir required}"

if [ -f "$dir/conflict-resolution.md" ] \
   && ! grep -q '^> TODO' "$dir/conflict-resolution.md"; then
  echo "conflict-resolution.md filled in $dir"
else
  echo "ERROR: fill in $dir/conflict-resolution.md (remove the" >&2
  echo "  TODO marker line, describe the resolution intent)," >&2
  echo "  then:" >&2
  echo "  specify workflow resume <run_id>" >&2
  exit 1
fi
