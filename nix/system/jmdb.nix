# System module for NixOS and nix-darwin: binary and env vars only.
# Per-user file (connections) stays in the Home Manager module.
{ self }:
{ config, lib, pkgs, ... }:
let
  inherit (lib) mkEnableOption mkIf mkOption optionalAttrs types;

  cfg = config.programs.jmdb;
in
{
  options.programs.jmdb = {
    enable = mkEnableOption "jmdb database CLI";

    package = mkOption {
      type = types.package;
      default = self.packages.${pkgs.stdenv.hostPlatform.system}.jmdb;
      defaultText = lib.literalExpression "jmdb from this flake";
      description = "The jmdb package to install.";
    };

    settings.url = mkOption {
      type = types.nullOr types.str;
      default = null;
      example = "postgresql://user@host:5432/shop";
      description = ''
        Default connection URL exported as `JMDB_URL`. Keep passwords out of it:
        this value lands in the world-readable Nix store.
      '';
    };

    settings.budget = mkOption {
      type = types.nullOr types.int;
      default = null;
      example = 20000;
      description = "Output budget in bytes exported as `JMDB_BUDGET` (-1 = unlimited).";
    };
  };

  config = mkIf cfg.enable {
    environment.systemPackages = [ cfg.package ];

    environment.variables = optionalAttrs (cfg.settings.url != null)
      {
        JMDB_URL = cfg.settings.url;
      } // optionalAttrs (cfg.settings.budget != null) {
      JMDB_BUDGET = toString cfg.settings.budget;
    };
  };
}
