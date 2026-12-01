#!/usr/bin/env bash
# Create specs/conflict-<branch>/ with a conflict-resolution.md template.
# Prints the created feature dir (no trailing newline).
# Usage: create-conflict-resolution.sh <branch>
set -euo pipefail

branch="${1:-current}"

slug=$(printf '%s' "$branch" \
  | sed -E 's#^(feat|fix|bugfix|chore|refactor|hotfix)[/-]##' \
  | sed -E 's#^(feature|docs|test|dev|debug|release)[/-]##' \
  | tr '/. ' '-' \
  | sed -E 's/-+/-/g; s/^-|-$//g')
if [ -z "$slug" ]; then
  slug="current"
fi

dir="specs/conflict-$slug"
mkdir -p "$dir"

if [ ! -f "$dir/conflict-resolution.md" ]; then
  conflicts=$(git diff --name-only --diff-filter=U 2>/dev/null)
  {
    echo "# Conflict Resolution: $branch"
    echo
    echo "**Created**: $(date +%Y-%m-%d)"
    echo "**Branch**: $branch"
    echo
    echo "## Конфликтные файлы"
    echo
    printf '%s\n' "$conflicts" | sed 's/^/- /'
    echo
    echo "## Что делаем"
    echo
    echo "<!-- Опиши намерение: что сохраняем, что отбрасываем,"
    echo "     что решаем вручную. Убери строку TODO ниже. -->"
    echo "> TODO: опиши, как решаем конфликт"
  } > "$dir/conflict-resolution.md"
fi

printf '%s' "$dir"
