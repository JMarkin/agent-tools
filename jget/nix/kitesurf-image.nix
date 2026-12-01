# The one place that names the engine version (FR-025). The builder script packs
# `ref` and nix/package.nix stamps the digest into the binary, so both agree.
# Keep the digest: the tag moves, the digest does not.
rec {
  imageName = "ghcr.io/cloudflare/kitesurf";
  imageDigest = "sha256:ea0f4459d6e268c3cdd4d511423cf3f413d803e7edb0a63a62e2fae2f5223244";

  # KITESURF_VERSION of that digest, read from the image config, not from a tag.
  version = "2026.11.11";

  # Single-file pack of a multi-arch index; smolvm picks the host platform.
  ref = "${imageName}@${imageDigest}";
}
