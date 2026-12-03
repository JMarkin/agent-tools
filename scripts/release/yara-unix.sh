#!/usr/bin/env bash
# Builds the pinned YARA-X C API from source so `#cgo pkg-config: yara_x_capi`
# resolves. Prints KEY=VALUE lines for $GITHUB_ENV. Usage:
#   yara-unix.sh <workdir> <prefix>
set -euo pipefail

here=$(CDPATH="" cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=yara-x.lock
. "$here/yara-x.lock"

work=${1:?usage: yara-unix.sh <workdir> <prefix>}
prefix=${2:?usage: yara-unix.sh <workdir> <prefix>}
mkdir -p "$work" "$prefix"

# Verification chatter goes to stderr: stdout is the $GITHUB_ENV payload.
sha_check() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum -c - >&2
	else
		shasum -a 256 -c - >&2
	fi
}

if [ ! -f "$prefix/lib/pkgconfig/yara_x_capi.pc" ]; then
	tarball="$work/yara-x-$YARA_TAG.tar.gz"
	curl -fLSs --retry 3 --max-time 600 \
		"https://github.com/VirusTotal/yara-x/archive/refs/tags/${YARA_TAG}.tar.gz" \
		-o "$tarball"
	printf '%s  %s\n' "$SOURCE_SHA256" "$tarball" | sha_check

	rm -rf "$work/src"
	mkdir -p "$work/src"
	tar -xzf "$tarball" -C "$work/src" --strip-components=1

	if ! command -v cargo-cinstall >/dev/null 2>&1; then
		cargo install cargo-c --version 0.10.19 --locked
	fi
	# cargo-c writes the header, the static and dynamic libraries and the
	# yara_x_capi.pc that pkg-config then finds.
	(
		cd "$work/src"
		cargo cinstall --locked --release -p yara-x-capi --prefix "$prefix" --libdir "$prefix/lib"
	)
fi

# Keep only the static library: with a .so on the search path `-lyara_x_capi`
# would link the shared engine and the archive would need to ship it.
rm -f "$prefix"/lib/libyara_x_capi.so* "$prefix"/lib/libyara_x_capi*.dylib

# The archive needs these after it on the link line; Go appends CGO_LDFLAGS last,
# so every consumer (tests, lint, build) inherits the same list from here.
extras="-lm"
if [ "$(uname -s)" != "Darwin" ]; then
	extras="-lm -ldl -lpthread -lrt -lutil"
fi

echo "PKG_CONFIG_LIBDIR=$prefix/lib/pkgconfig"
echo "PKG_CONFIG_PATH="
echo "CGO_LDFLAGS=$extras"
echo "YARA_PREFIX=$prefix"