#!/usr/bin/env bash
# Builds the four tools for one row and packs the release archives.
# Usage: build.sh --goos GOOS --goarch GOARCH --version TAG --out DIR
set -euo pipefail

root=$(CDPATH="" cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
cd "$root"

goos=""
goarch=""
version=""
out=""
while [ $# -gt 0 ]; do
	case "$1" in
	--goos) goos=$2; shift 2 ;;
	--goarch) goarch=$2; shift 2 ;;
	--version) version=$2; shift 2 ;;
	--out) out=$2; shift 2 ;;
	*) echo "unknown argument: $1" >&2; exit 1 ;;
	esac
done
for v in goos goarch version out; do
	if [ -z "${!v}" ]; then echo "build.sh: --$v is required" >&2; exit 1; fi
done

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$out"
out=$(CDPATH="" cd "$out" && pwd)

helper="$work/release"
go build -o "$helper" ./scripts/release

asset_version=$("$helper" asset-version --version "$version")

kitesurf=$("$helper" kitesurf --file jget/nix/kitesurf-image.nix)
k_digest=$(printf '%s\n' "$kitesurf" | sed -n 's/^image_digest=//p')
k_version=$(printf '%s\n' "$kitesurf" | sed -n 's/^version=//p')
k_ref=$(printf '%s\n' "$kitesurf" | sed -n 's/^ref=//p')
if [ -z "$k_digest" ] || [ -z "$k_version" ] || [ -z "$k_ref" ]; then
	echo "build.sh: could not parse the kitesurf image identity" >&2
	exit 1
fi

ext=""
[ "$goos" = "windows" ] && ext=".exe"

for tool in jmdb jmmail jconf jget; do
	flags=$("$helper" ldflags --tool "$tool" --version "$version" \
		--kitesurf-digest "$k_digest" --kitesurf-version "$k_version" --kitesurf-ref "$k_ref")

	cgo=0
	if [ "$tool" = "jget" ]; then
		cgo=1
	fi

	extra=""
	if [ "$goos" = "windows" ] && [ "$cgo" = "1" ]; then
		# Dynamic mingw runtime means shipping libwinpthread and libgcc DLLs.
		extra=" -linkmode external -extldflags -static"
	fi

	stage="$work/stage/$tool"
	mkdir -p "$stage/bin" "$stage/share/$tool/skills/$tool"
	# CGO_LDFLAGS comes from the engine provisioning step, so tests, lint and
	# this build all link the same way.
	CGO_ENABLED=$cgo GOOS=$goos GOARCH=$goarch \
		go build -trimpath -ldflags "-s -w $flags$extra" -o "$stage/bin/$tool$ext" "./$tool/cmd/$tool"
	cp "skills/$tool/SKILL.md" "$stage/share/$tool/skills/$tool/SKILL.md"
	chmod 0644 "$stage/share/$tool/skills/$tool/SKILL.md"

	if [ "$tool" = "jget" ] && [ "$goos" = "windows" ]; then
		dll=${YARA_PREFIX:?windows jget needs YARA_PREFIX}/bin/yara_x_capi.dll
		cp "$dll" "$stage/bin/yara_x_capi.dll"
		chmod 0644 "$stage/bin/yara_x_capi.dll"
	fi

	asset="$out/$tool-$asset_version-$goos-$goarch"
	case "$goos" in
	windows)
		if command -v zip >/dev/null 2>&1; then
			(cd "$work/stage" && zip -qr "$asset.zip" "$tool")
		else
			(cd "$work/stage" && 7z a -tzip -bso0 -bsp0 "$(cygpath -w "$asset.zip")" "$tool" >/dev/null)
		fi
		;;
	*)
		tar -czf "$asset.tar.gz" -C "$work/stage" "$tool"
		;;
	esac
done

echo "built 4 archives for $goos/$goarch into $out"
