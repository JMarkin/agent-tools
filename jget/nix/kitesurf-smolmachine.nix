# Builder for the engine artifact. It cannot be a Nix build step: packing boots a
# helper VM, so it needs /dev/kvm and network at run time, not in the sandbox.
{
  coreutils,
  util-linux,
  smolvm,
  lib,
  writeShellApplication,
}:
let
  image = import ./kitesurf-image.nix;
in
writeShellApplication {
  name = "create-kitesurf-smolmachine";

  runtimeInputs = [
    coreutils
    util-linux
    smolvm
  ];

  meta = {
    description = "Pack the pinned kitesurf image into kitesurf.smolmachine";
    mainProgram = "create-kitesurf-smolmachine";
    platforms = lib.platforms.unix;
  };

  text = ''
    readonly image_ref=${lib.escapeShellArg image.ref}
    readonly digest=${lib.escapeShellArg image.imageDigest}
    readonly engine_version=${lib.escapeShellArg image.version}
    readonly default_dir="''${HOME}/.cache/jget"

    usage() {
      printf 'usage: create-kitesurf-smolmachine [output-dir]\n' >&2
      printf 'packs %s into <output-dir>/kitesurf.smolmachine\n' "$image_ref" >&2
      printf 'default output dir: %s\n' "$default_dir" >&2
      exit 2
    }

    fail() {
      printf 'create-kitesurf-smolmachine: %s\n' "$1" >&2
      exit 1
    }

    if [ "$#" -gt 1 ]; then
      usage
    fi
    out_dir="''${1:-$default_dir}"
    dest="$out_dir/kitesurf.smolmachine"

    if [ -e "$dest" ] && [ "''${FORCE:-0}" != 1 ]; then
      printf 'create-kitesurf-smolmachine: %s exists; set FORCE=1 to replace it\n' "$dest" >&2
      exit 2
    fi

    mkdir -p "$out_dir"
    tmp_dir=""
    cleanup() {
      if [ -n "$tmp_dir" ]; then
        rm -rf "$tmp_dir"
      fi
    }
    trap cleanup EXIT

    # Staging beside the destination keeps the final move atomic and leaves no
    # half-written artifact anywhere on the failure paths.
    tmp_dir="$(mktemp -d "$out_dir/.kitesurf-pack.XXXXXX")"
    printf 'packing %s\n' "$image_ref"
    printf 'pack boots a helper VM fixed at 8 GiB, so it needs /dev/kvm and ~8 GiB free\n'

    # --output names the executable and rejects a .smolmachine suffix, so pack
    # under a bare stem and rename once the artifact is verified.
    #
    # setid + trap: an interrupted script leaves smolvm's helper VM booted
    # unless the signal reaches the CLI's own process group (measured).
    setsid smolvm pack create --image "$image_ref" --output "$tmp_dir/kitesurf" --single-file &
    pack_pid=$!
    trap 'kill -TERM -- "-$pack_pid" 2>/dev/null' INT TERM
    if ! wait "$pack_pid"; then
      fail "pack failed or was interrupted; $dest was left untouched (after an interrupt, check for an orphaned helper: ps -eo args | grep _boot-vm)"
    fi
    trap - INT TERM
    packed="$tmp_dir/kitesurf"
    if [ ! -f "$packed" ]; then
      fail "pack reported success but $packed is missing"
    fi
    chmod +x "$packed"

    # A pack that lost its rootfs still boots and exits 0, so assert a value from
    # the image's own entrypoint instead of trusting the exit status.
    if ! marker="$( "$packed" run -- /bin/cat /opt/kitesurf/entrypoint.sh 2>&1 )"; then
      fail "verification failed: the artifact did not run /opt/kitesurf/entrypoint.sh"
    fi
    case "$marker" in
      *"workerd serve"*) ;;
      *) fail "verification failed: the artifact's rootfs has no kitesurf entrypoint" ;;
    esac

    mv -f "$packed" "$dest"
    printf 'artifact=%s\n' "$dest"
    printf 'digest=%s\n' "$digest"
    printf 'engine_version=%s\n' "$engine_version"
  '';
}
