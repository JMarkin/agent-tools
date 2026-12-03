#!/usr/bin/env bash
# Lays out the upstream Windows YARA-X C API and builds a MinGW import library
# from the shipped .def, so Go's mingw gcc can link it. Prints KEY=VALUE lines
# for $GITHUB_ENV. Usage:
#   yara-windows.sh <workdir> <prefix>
set -euo pipefail

here=$(CDPATH="" cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=yara-x.lock
. "$here/yara-x.lock"

work=${1:?usage: yara-windows.sh <workdir> <prefix>}
prefix=${2:?usage: yara-windows.sh <workdir> <prefix>}
mkdir -p "$work" "$prefix/include" "$prefix/lib" "$prefix/bin" "$prefix/lib/pkgconfig"

asset="yara-x-capi-${YARA_TAG}-x86_64-pc-windows-msvc.zip"
curl -fLSs --retry 3 --max-time 600 \
	"https://github.com/VirusTotal/yara-x/releases/download/${YARA_TAG}/${asset}" \
	-o "$work/$asset"
# Verification chatter goes to stderr: stdout is the $GITHUB_ENV payload.
printf '%s  %s\n' "$WINDOWS_SHA256" "$work/$asset" | sha256sum -c - >&2

unpacked="$work/unpacked"
rm -rf "$unpacked"
mkdir -p "$unpacked"
if command -v 7z >/dev/null 2>&1; then
	7z x -y "$(cygpath -w "$work/$asset")" "-o$(cygpath -w "$unpacked")" >/dev/null
else
	unzip -q -o "$work/$asset" -d "$unpacked"
fi

# The layout inside the archive is upstream's business: pick exactly one of each
# file instead of assuming it sits at the root.
pick() {
	local name=$1 dest=$2
	mapfile -t hits < <(find "$unpacked" -name "$name" -type f)
	if [ "${#hits[@]}" -ne 1 ]; then
		echo "expected exactly one $name in $asset, found ${#hits[@]}" >&2
		exit 1
	fi
	cp "${hits[0]}" "$dest"
}

pick yara_x.h "$prefix/include/yara_x.h"
pick yara_x_capi.def "$prefix/lib/yara_x_capi.def"
pick yara_x_capi.dll "$prefix/bin/yara_x_capi.dll"

# Go on Windows links with mingw gcc, which cannot consume the MSVC import
# library; dlltool rebuilds one from the published exports.
mingw=${MINGW_PREFIX:-/c/msys64/ucrt64}
"$mingw/bin/dlltool.exe" -m i386:x86-64 -D yara_x_capi.dll \
	-d "$(cygpath -w "$prefix/lib/yara_x_capi.def")" \
	-l "$(cygpath -w "$prefix/lib/libyara_x_capi.a")"

# pkgconf and gcc are native Windows binaries with no MSYS path translation, so
# the paths they receive must be Windows ones.
win_prefix=$(cygpath -m "$prefix")
version=${YARA_TAG#v}
cat >"$prefix/lib/pkgconfig/yara_x_capi.pc" <<EOF
Name: yara_x_capi
Description: pinned YARA-X C API built for windows-amd64
Version: $version
Cflags: -I$win_prefix/include
Libs: -L$win_prefix/lib -lyara_x_capi
EOF

echo "PKG_CONFIG_LIBDIR=$(cygpath -w "$prefix/lib/pkgconfig")"
echo "PKG_CONFIG_PATH="
echo "CC=$(cygpath -w "$mingw/bin/gcc.exe")"
echo "YARA_PREFIX=$win_prefix"
