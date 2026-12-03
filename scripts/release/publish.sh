#!/usr/bin/env bash
# Publishes a release for one tag: expected-set check, checksums, draft upload,
# server-side verification, then a single PATCH that makes it public.
# Usage: publish.sh --dist DIR --version TAG
# Env: GH_TOKEN (or a logged-in gh), GITHUB_REPOSITORY (owner/name)
set -euo pipefail

root=$(CDPATH="" cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
cd "$root"

dist=""
version=""
while [ $# -gt 0 ]; do
	case "$1" in
	--dist) dist=$2; shift 2 ;;
	--version) version=$2; shift 2 ;;
	*) echo "unknown argument: $1" >&2; exit 1 ;;
	esac
done
[ -n "$dist" ] || { echo "publish.sh: --dist is required" >&2; exit 1; }
[ -n "$version" ] || { echo "publish.sh: --version is required" >&2; exit 1; }
repo=${GITHUB_REPOSITORY:?GITHUB_REPOSITORY is required}
dist=$(CDPATH="" cd "$dist" && pwd)

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
helper="$work/release"
go build -o "$helper" ./scripts/release

fail() { echo "publish: $*" >&2; exit 1; }

sha256_file() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | cut -d' ' -f1
	else
		shasum -a 256 "$1" | cut -d' ' -f1
	fi
}

write_body() {
	local path=$1 tag=$2 dir=$3
	shift 3
	{
		echo "# $tag"
		echo
		echo "jmdb, jget, jmmail and jconf for Linux (amd64, arm64), macOS (amd64, arm64) and Windows (amd64)."
		echo
		echo "Signature engine: YARA-X, statically linked on Linux and macOS; shipped as"
		echo '`yara_x_capi.dll` beside `jget.exe` on Windows.'
		echo
		echo "## Install"
		echo
		echo '```'
		echo "tar xzf <tool>-$tag-<os>-<arch>.tar.gz"
		echo "./<tool>/bin/<tool> --version        # jget: ./<tool>/bin/jget version"
		echo "# macOS may need: xattr -d com.apple.quarantine <tool>/bin/<tool>"
		echo '```'
		echo
		echo "Windows:"
		echo
		echo '```powershell'
		echo "Expand-Archive <tool>-$tag-windows-amd64.zip -DestinationPath ."
		echo '.\\<tool>\\bin\\<tool>.exe --version     # jget: .\\jget\\bin\\jget.exe version'
		echo '```'
		echo
		echo "## Verify"
		echo
		echo '```'
		echo "sha256sum -c checksums-sha256.txt --ignore-missing"
		echo '```'
		echo
		echo "## Assets"
		echo
		echo "| Asset | Size |"
		echo "| --- | --- |"
		local p
		for p in "$@"; do
			echo "| $(basename "$p") | $(wc -c <"$p" | tr -d ' ') B |"
		done
	} >"$path"
}

# 1. The archive set must be exactly the expected twenty, before anything ships.
checksums=$("$helper" checksums --dir "$dist" --version "$version")
mapfile -t expected < <("$helper" names --version "$version" | sed "s|^|$dist/|")
expected+=("$checksums")

# 2. Find a release for this tag, or open a draft.
release_id=$(gh api "repos/$repo/releases?per_page=100" \
	--jq "[.[] | select(.tag_name == \"$version\")][0].id // \"\"")
if [ -z "$release_id" ]; then
	release_id=$(gh api -X POST "repos/$repo/releases" \
		-f tag_name="$version" -f name="$version" \
		-F draft=true -F prerelease=false --jq .id)
	echo "publish: opened draft release $release_id for $version"
fi

release=$(gh api "repos/$repo/releases/$release_id")
is_draft=$(printf '%s' "$release" | jq -r .draft)
if [ "$is_draft" != "true" ]; then
	echo "publish: release $release_id is already public; nothing to upload"
	exit 0
fi

# 3. Upload what is missing. Only a draft may replace an asset; a public release
# never does, which is why publishing is the last step.
declare -A state
while IFS=$'\t' read -r name st; do
	state["$name"]=$st
done < <(printf '%s' "$release" | jq -r '.assets[] | [.name, .state] | @tsv')

for path in "${expected[@]}"; do
	name=$(basename "$path")
	if [ "${state[$name]:-}" = "uploaded" ]; then
		echo "publish: keeping existing $name"
		continue
	fi
	if [ -n "${state[$name]:-}" ]; then
		echo "publish: replacing incomplete $name (${state[$name]})"
		asset_id=$(printf '%s' "$release" | jq -r --arg n "$name" '.assets[] | select(.name == $n) | .id')
		gh api -X DELETE "repos/$repo/releases/assets/$asset_id"
	fi
	gh api -X POST \
		-H "Content-Type: application/octet-stream" \
		--input "$path" \
		"https://uploads.github.com/repos/$repo/releases/$release_id/assets?name=$name" \
		--jq .name >/dev/null
	echo "publish: uploaded $name"
done

# 4. Re-read from the server and prove the whole set landed intact.
release=$(gh api "repos/$repo/releases/$release_id")
count=$(printf '%s' "$release" | jq '.assets | length')
[ "$count" -eq "${#expected[@]}" ] ||
	fail "server holds $count assets, expected ${#expected[@]}"

for path in "${expected[@]}"; do
	name=$(basename "$path")
	line=$(printf '%s' "$release" | jq -r --arg n "$name" \
		'.assets[] | select(.name == $n) | [.id, .state, (.digest // "")] | @tsv')
	[ -n "$line" ] || fail "$name is missing from the release"
	id=${line%%$'\t'*}
	rest=${line#*$'\t'}
	st=${rest%%$'\t'*}
	remote_digest=${rest#*$'\t'}
	[ "$st" = "uploaded" ] || fail "$name is in state $st"
	sum="sha256:$(sha256_file "$path")"
	if [ -n "$remote_digest" ]; then
		[ "$remote_digest" = "$sum" ] || fail "$name digest $remote_digest != $sum"
	else
		# The API omitted a digest: hash the bytes the server actually holds.
		mkdir -p "$work/download"
		remote="$work/download/$name"
		gh api "repos/$repo/releases/assets/$id" \
			-H "Accept: application/octet-stream" >"$remote"
		[ "sha256:$(sha256_file "$remote")" = "$sum" ] ||
			fail "$name does not survive the round trip"
	fi
done

# 5. Publish in one call, with the body prepared offline.
body="$work/body.md"
write_body "$body" "$version" "$dist" "${expected[@]}"
gh api -X PATCH "repos/$repo/releases/$release_id" \
	-F draft=false -f "body=$(cat "$body")" --jq .html_url

echo "publish: done"
