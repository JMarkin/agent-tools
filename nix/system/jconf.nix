# NixOS / nix-darwin module: the binary only, no config of its own.
{ self }:
{ config, lib, pkgs, ... }:
let
  cfg = config.programs.jconf;
in
{
  options.programs.jconf = {
    enable = lib.mkEnableOption "jconf, a Confluence CLI";
    package = lib.mkOption {
      type = lib.types.package;
      default = self.packages.${pkgs.stdenv.hostPlatform.system}.jconf;
      defaultText = lib.literalExpression "jconf from this flake";
      description = "The jconf package to install";
    };
  };
  config = lib.mkIf cfg.enable {
    environment.systemPackages = [ cfg.package ];
  };
}
