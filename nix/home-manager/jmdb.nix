# Home Manager module: binary and env. The config file belongs to the tool.
{ self }:
{ config, lib, pkgs, ... }:
let
  inherit (lib) mkEnableOption mkIf mkOption optionalAttrs types;

  cfg = config.programs.jmdb;

  # The env var is world-readable, so a password in the URL would leak to every user.
  urlLooksSecret =
    cfg.settings.url != null
    && builtins.match ".*://[^/]*:[^@/]*@.*" cfg.settings.url != null;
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
        this value lands in the world-readable Nix store. Store connections with
        `jmdb config init` or `jmdb connect` instead, and keep the password in
        `.env` or the keychain.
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
    warnings = lib.optional urlLooksSecret
      "programs.jmdb.settings.url contains a password and will be readable in the Nix store.";

    home.packages = [ cfg.package ];

    home.sessionVariables = optionalAttrs (cfg.settings.url != null)
      {
        JMDB_URL = cfg.settings.url;
      } // optionalAttrs (cfg.settings.budget != null) {
      JMDB_BUDGET = toString cfg.settings.budget;
    };
  };
}
