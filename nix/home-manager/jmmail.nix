# Home Manager module: binary, config file and env.
{ self }:
{ config, lib, pkgs, ... }:
let
  inherit (lib) mkEnableOption mkIf mkOption optionalAttrs types;

  cfg = config.programs.jmmail;

  # The store is world-readable, so a password in the config would leak to every user.
  configLooksSecret = cfg.settings.config != null && builtins.match ".*(?i)password[ \t]*=.*" cfg.settings.config != null;
in
{
  options.programs.jmmail = {
    enable = mkEnableOption "jmmail read-only mail CLI";

    package = mkOption {
      type = types.package;
      default = self.packages.${pkgs.stdenv.hostPlatform.system}.jmmail;
      defaultText = lib.literalExpression "jmmail from this flake";
      description = "The jmmail package to install.";
    };

    settings.config = mkOption {
      type = types.nullOr types.lines;
      default = null;
      example = ''
        default_account = "work"

        [accounts.work]
        protocol = "imap"
        email = "user@example.com"
        folders = [ "Inbox" ]

        [accounts.work.imap]
        host = "imap.example.com"
        port = 993
        tls = "implicit"
        username = "user@example.com"
      '';
      description = ''
        Verbatim TOML written to `~/.config/jmmail/config.toml`. Keep passwords
        out of it: this value lands in the world-readable Nix store. Use the
        macOS keychain (`security add-generic-password -s jmmail -a <email> -w`)
        or `JMMMAIL_<ACCOUNT>_PASSWORD` instead.
      '';
    };

    settings.budget = mkOption {
      type = types.nullOr types.int;
      default = null;
      example = 20000;
      description = "Output budget in bytes exported as `JMMMAIL_BUDGET` (-1 = unlimited).";
    };
  };

  config = mkIf cfg.enable {
    warnings = lib.optional configLooksSecret
      "programs.jmmail.settings.config contains a password and will be readable in the Nix store.";

    home.packages = [ cfg.package ];

    home.sessionVariables = optionalAttrs (cfg.settings.budget != null) {
      JMMMAIL_BUDGET = toString cfg.settings.budget;
    };

    home.file = optionalAttrs (cfg.settings.config != null) {
      ".config/jmmail/config.toml".text = cfg.settings.config;
    };
  };
}
