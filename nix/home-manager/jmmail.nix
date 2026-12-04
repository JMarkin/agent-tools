# Home Manager module: binary and env. The config file belongs to the tool.
{ self }:
{ config, lib, pkgs, ... }:
let
  inherit (lib) mkEnableOption mkIf mkOption optionalAttrs types;

  cfg = config.programs.jmmail;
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

    settings.budget = mkOption {
      type = types.nullOr types.int;
      default = null;
      example = 20000;
      description = "Output budget in bytes exported as `JMMMAIL_BUDGET` (-1 = unlimited).";
    };
  };

  config = mkIf cfg.enable {
    home.packages = [ cfg.package ];

    home.sessionVariables = optionalAttrs (cfg.settings.budget != null) {
      JMMMAIL_BUDGET = toString cfg.settings.budget;
    };
  };
}
