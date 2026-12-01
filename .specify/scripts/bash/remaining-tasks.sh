#!/usr/bin/env bash
set -euo pipefail
# Count unfinished tasks in the feature's tasks.md and the current loop
# iteration. Emits JSON consumed by the do-while condition:
# {remaining_tasks, iterations}.
# ponytail: file-based iteration counter; drop the reset step and this
# file once the engine exposes a first-class loop counter.

feat_dir="$(python3 -c "import json;print(json.load(open('.specify/feature.json')).get('feature_directory',''))")"
tasks="$feat_dir/tasks.md"
counter=".specify/.loop-iter"

n=0
[[ -f "$counter" ]] && n="$(cat "$counter")"
n=$((n + 1))
echo "$n" >"$counter"

if [[ ! -f "$tasks" ]]; then
	remaining=0
else
	remaining="$(grep -c '^- \[ \]' "$tasks" || true)"
fi

# Normal completion: drop the counter so the next run starts at 1.
if ((remaining == 0)); then
	rm -f "$counter"
fi

echo "{\"remaining_tasks\": $remaining, \"iterations\": $n}"
