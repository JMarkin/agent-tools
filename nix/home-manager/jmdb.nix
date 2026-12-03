# Home Manager module: binary, env and declarative connections.
{ self }:
{ config, lib, pkgs, ... }:
let
  inherit (lib) mkEnableOption mkIf mkOption optionalAttrs types;

  cfg = config.programs.jmdb;

  # TOML has no null, so one always-null key has to join the body conditionally.
  storeBody =
    {
      connections = builtins.mapAttrs (_: c: { inherit (c) url driver; }) cfg.connections;
    }
    // lib.optionalAttrs (cfg.active != null) { active = cfg.active; };

  # The store is world-readable, so a password in the URL would leak to every user.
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
        this value lands in the world-readable Nix store. Use `jmdb connect` or
        `.env` for credentials.
      '';
    };

    settings.budget = mkOption {
      type = types.nullOr types.int;
      default = null;
      example = 20000;
      description = "Output budget in bytes exported as `JMDB_BUDGET` (-1 = unlimited).";
    };

    connections = mkOption {
      type = types.attrsOf (types.submodule {
        options = {
          url = mkOption {
            type = types.str;
            example = "postgresql://user@host:5432/shop";
            description = "Connection URL.";
          };
          driver = mkOption {
            type = types.str;
            default = "";
            example = "pg";
            description = "Informational driver name shown by `jmdb status`; detection uses the URL.";
          };
        };
      });
      default = { };
      description = ''
        Connections written to `~/.jmdb/config.toml` (TOML). The file is a
        store symlink into the read-only Nix store, so `jmdb connect` and
        `jmdb use` fail with "read-only file system" while this option is set.
        Use a local `./.jmdb` or drop the option when you need to save
        connections from the CLI.
      '';
    };

    active = mkOption {
      type = types.nullOr types.str;
      default = null;
      example = "shop";
      description = "Alias activated on start; must be a key of `connections`.";
    };
  };

  config = mkIf cfg.enable {
    assertions = [
      {
        assertion = cfg.active == null || cfg.connections ? ${cfg.active};
        message = "programs.jmdb.active must name a key of programs.jmdb.connections.";
      }
    ];

    warnings = lib.optional urlLooksSecret
      "programs.jmdb.settings.url contains a password and will be readable in the Nix store.";

    home.packages = [ cfg.package ];

    home.sessionVariables = optionalAttrs (cfg.settings.url != null)
      {
        JMDB_URL = cfg.settings.url;
      } // optionalAttrs (cfg.settings.budget != null) {
      JMDB_BUDGET = toString cfg.settings.budget;
    };

    home.file = optionalAttrs (cfg.connections != { }) {
      ".jmdb/config.toml".source = (pkgs.formats.toml { }).generate "config.toml" storeBody;
    };
  };
}
