# Contract: release assets

What a person downloads, what is inside it, and how they check it.

## Naming

```text
<tool>-<version>-<goos>-<goarch>.tar.gz     # goos = linux | darwin
<tool>-<version>-<goos>-<goarch>.zip        # goos = windows
checksums-sha256.txt                        # one per release, no version segment
```

`<version>` is the tag with a filesystem-safe projection applied (`/` → `-`, any character outside `[A-Za-z0-9._-]` → `-`). The version string stamped **inside** the binary is the raw tag, unmodified. Examples:

```text
jmdb-v0.12.0-linux-amd64.tar.gz
jget-v0.12.0-darwin-arm64.tar.gz
jconf-v0.12.0-windows-amd64.zip
jmmail-test-release-1-linux-arm64.tar.gz
```

Exactly 20 archives plus one checksum file per release. Any other count is a failed release (FR-004, SC-005).

## Archive layout

```text
<tool>/                      # one top-level directory = archive name, no version
├── bin/
│   └── <tool>[.exe]
└── share/<tool>/skills/<tool>/SKILL.md

# jget on windows only:
jget/bin/
├── jget.exe
└── yara_x_capi.dll          # beside the executable, loader finds it there (FR-016)
```

Rules:

- Unix archives preserve the executable bit.
- The skill file ships with every archive so an agent-installed binary keeps its instructions (FR-018).
- A missing or an extra file inside the archive fails the build; the layout is asserted, not assumed.
- No wrapper scripts, no installers, no `.app`/`.msi` (FR-014).

## Checksums

```text
<sha256><two spaces><asset name>
```

Sorted with `LC_ALL=C sort -k2`. Covers exactly the 20 archives. Generated after merging the per-platform artifacts and strictly before upload, then self-verified (`sha256sum -c`). Published as `checksums-sha256.txt`.

User verification:

```bash
sha256sum -c checksums-sha256.txt --ignore-missing     # Linux / Windows (git bash)
shasum -a 256 -c checksums-sha256.txt --ignore-missing # macOS
```

## Release body

```markdown
# <raw tag>

<tool> suite — jmdb, jget, jmmail, jconf — for Linux (amd64, arm64),
macOS (amd64, arm64) and Windows (amd64).

Signature engine: YARA-X <yara tag>, statically linked on Linux and macOS,
shipped as `yara_x_capi.dll` beside `jget.exe` on Windows.

## Install

Linux, macOS:
    tar xzf <tool>-<version>-<os>-<arch>.tar.gz
    ./<tool>/bin/<tool> --version      # jget: <tool>/bin/jget version
    # macOS may need: xattr -d com.apple.quarantine <tool>/bin/<tool>

Windows (PowerShell):
    Expand-Archive <tool>-<version>-windows-amd64.zip -DestinationPath .
    .\<tool>\bin\<tool>.exe --version

## Verify

    sha256sum -c checksums-sha256.txt --ignore-missing

## Assets

| Asset | Size |
| --- | --- |
```

Rules: the body never claims a capability the asset lacks (FR-007, FR-015); the Darwin note covers Gatekeeper, since binaries are unsigned (FR-014).

## Version assertion

For every shipped binary, run after unpacking:

| Tool | Command | Expected stdout |
| --- | --- | --- |
| `jmdb` | `jmdb --version` | `jmdb version <raw tag>` |
| `jmmail` | `jmmail --version` | `jmmail version <raw tag>` |
| `jconf` | `jconf --version` | `jconf version <raw tag>` |
| `jget` | `jget version` | `jget <raw tag>` |

The whole line is compared, never a substring: a leftover `dev` or an appended git suffix fails the row (FR-003, SC-003). Exit code must be 0.

## Native dependency allow-list

| Platform | Check | Allowed |
| --- | --- | --- |
| Linux | `readelf -d`, `ldd` | system libc/libpthread class only; no store path, no workspace path, no ICU-style extra |
| macOS | `otool -L` | `/usr/lib/*`, `/System/Library/*` only |
| Windows | `objdump -p` on `jget.exe` and `yara_x_capi.dll` | system DLLs plus the shipped `yara_x_capi.dll` |

`go version -m <binary>` must report the pinned `github.com/VirusTotal/yara-x/go` version and `CGO_ENABLED=1` for `jget` (FR-015, FR-017). On Unix, no `LD_LIBRARY_PATH`/`DYLD_LIBRARY_PATH` may be needed: the engine is static (R2).
