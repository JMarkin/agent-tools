# Go stack for every tool. One devShell: the union is small and a tool added later
# costs no nix change.
{ lib, inputs }:
{
  overlays = [
    # `smolvm` is a vendored derivation the jget warm engine machine execs: it belongs
    # on the devShell PATH and in scope for the jget package.
    (final: _prev: { smolvm = final.callPackage ./jget/nix/smolvm.nix { }; })
  ];
  packages =
    pkgs:
    with pkgs;
    [
      go
      gopls
      gofumpt
      gotools
      golangci-lint
      govulncheck
      pkg-config
      yara-x
      smolvm
    ];
}
