#!/usr/bin/env bash
# Unpacks every archive, checks its exact file set, and proves the shipped
# binary runs and reports the tag. Usage:
#   smoke.sh --dist DIR --version TAG --goos GOOS --goarch GOARCH
set -euo pipefail

root=$(CDPATH="" cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
cd "$root"

dist=""
version=""
goos=""
goarch=""
while [ $# -gt 0 ]; do
	case "$1" in
	--dist) dist=$2; shift 2 ;;
	--version) version=$2; shift 2 ;;
	--goos) goos=$2; shift 2 ;;
	--goarch) goarch=$2; shift 2 ;;
	*) echo "unknown argument: $1" >&2; exit 1 ;;
	esac
done
for v in dist version goos goarch; do
	if [ -z "${!v}" ]; then echo "smoke.sh: --$v is required" >&2; exit 1; fi
done
dist=$(CDPATH="" cd "$dist" && pwd)

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
helper="$work/release"
go build -o "$helper" ./scripts/release

asset_version=$("$helper" asset-version --version "$version")
mkdir -p "$work/elsewhere"

fail() { echo "smoke: $*" >&2; exit 1; }

# need_deps prints the native libraries a binary asks for at load time.
native_deps() {
	local bin=$1
	case "$goos" in
	linux) readelf -d "$bin" | sed -n 's/.*NEEDED.*\[\(.*\)\]/\1/p' ;;
	darwin) otool -L "$bin" | tail -n +2 | awk '{print $1}' ;;
	windows) objdump -p "$(cygpath -w "$bin")" | sed -n 's/.*DLL Name: //p' ;;
	esac
}

check_deps() {
	local bin=$1 name=$2
	local deps
	deps=$(native_deps "$bin")
	echo "$deps" | while read -r dep; do
		[ -z "$dep" ] && continue
		case "$goos" in
		linux)
			case "$dep" in
			libc.so*|ld-linux*|libpthread*|libdl*|libm.so*|libresolv*|librt*|libutil*|libgcc_s*|libatomic*) ;;
			*) fail "$name depends on $dep, which the archive does not ship" ;;
			esac
			;;
		darwin)
			case "$dep" in
			/usr/lib/*|/System/Library/*) ;;
			*) fail "$name depends on $dep, which the archive does not ship" ;;
			esac
			;;
		windows)
			# Go's internal linker writes kernel32.dll, mingw-w64 writes KERNEL32.dll.
			case "$(printf '%s' "$dep" | tr '[:upper:]' '[:lower:]')" in
			yara_x_capi.dll) ;;
			kernel32.dll|user32.dll|advapi32.dll|ws2_32.dll|bcrypt.dll|bcryptprimitives.dll|ntdll.dll|shell32.dll|ole32.dll|msvcrt.dll|ucrtbase.dll|api-ms-win-*|rpcrt4.dll|crypt32.dll|secur32.dll|iphlpapi.dll|userenv.dll|winmm.dll) ;;
			*) fail "$name imports unsupported $dep; all imports: $(printf '%s ' $deps)" ;;
			esac
			;;
		esac
	done
}

for tool in jmdb jmmail jconf jget; do
	case "$goos" in
	windows) archive="$tool-$asset_version-windows-amd64.zip" ;;
	*) archive="$tool-$asset_version-$goos-$goarch.tar.gz" ;;
	esac
	[ -f "$dist/$archive" ] || fail "missing $archive"

	unpack="$work/x/$tool"
	rm -rf "$unpack"
	mkdir -p "$unpack"
	case "$goos" in
	windows)
		if command -v unzip >/dev/null 2>&1; then
			unzip -q "$dist/$archive" -d "$unpack"
		else
			7z x -y "$(cygpath -w "$dist/$archive")" "-o$(cygpath -w "$unpack")" >/dev/null
		fi
		;;
	*) tar -xzf "$dist/$archive" -C "$unpack" ;;
	esac

	ext=""
	[ "$goos" = "windows" ] && ext=".exe"
	bin="$unpack/$tool/bin/$tool$ext"
	[ -f "$bin" ] || fail "$archive has no $tool/bin/$tool$ext"

	# Exact file set: anything extra is as wrong as anything missing.
	want="$work/want/$tool"
	rm -rf "$want"
	mkdir -p "$want/$tool/bin" "$want/$tool/share/$tool/skills/$tool"
	: >"$want/$tool/bin/$tool$ext"
	: >"$want/$tool/share/$tool/skills/$tool/SKILL.md"
	if [ "$tool" = "jget" ] && [ "$goos" = "windows" ]; then
		: >"$want/$tool/bin/yara_x_capi.dll"
	fi
	got=$(cd "$unpack" && find . -type f -o -type l | sed 's|^\./||' | LC_ALL=C sort)
	exp=$(cd "$want" && find . -type f | sed 's|^\./||' | LC_ALL=C sort)
	if [ "$got" != "$exp" ]; then
		fail "$archive file set differs:
got:
$got
want:
$exp"
	fi
	if [ "$goos" != "windows" ] && [ ! -x "$bin" ]; then
		fail "$archive lost the executable bit on $tool"
	fi

	expected=$("$helper" expect --tool "$tool" --version "$version")
	case "$tool" in
	jmdb | jmmail | jconf) probe=(--version) ;;
	*) probe=(version) ;;
	esac
	actual=$(cd "$work/elsewhere" && "$bin" "${probe[@]}")
	if [ "$actual" != "$expected" ]; then
		fail "$tool reported \"$actual\", expected \"$expected\""
	fi

	"$bin" upgrade --help >"$work/upgrade.help"
	grep -q 'Update this tool from GitHub Releases' "$work/upgrade.help" ||
		fail "$tool is missing the upgrade command"

	check_deps "$bin" "$tool"
	if [ -f "$unpack/$tool/bin/yara_x_capi.dll" ]; then
		check_deps "$unpack/$tool/bin/yara_x_capi.dll" "yara_x_capi.dll"
	fi

	if [ "$tool" = "jget" ]; then
		modinfo=$(go version -m "$bin")
		echo "$modinfo" | grep -q 'build[[:space:]]*CGO_ENABLED=1' ||
			fail "jget was built without cgo, so the signature guard is degraded"
		echo "$modinfo" | grep -q 'github.com/VirusTotal/yara-x/go' ||
			fail "jget does not record the yara-x binding"
	fi
done

echo "smoke: 4 archives verified for $goos/$goarch at $version"
