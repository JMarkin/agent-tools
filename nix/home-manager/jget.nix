# Home-manager module: installs jget and points the archive at XDG data.
{ self }:
{ config, lib, pkgs, ... }:
let
  cfg = config.programs.jget;
in
{
  options.programs.jget = {
    enable = lib.mkEnableOption "jget, a URL to markdown fetcher";
    package = lib.mkOption {
      type = lib.types.package;
      default = self.packages.${pkgs.stdenv.hostPlatform.system}.jget;
      description = "The jget package to install";
    };
    archiveDir = lib.mkOption {
      type = lib.types.nullOr lib.types.str;
      default = null;
      description = "Archive root; null keeps the built-in default";
    };
  };

  config = lib.mkIf cfg.enable {
    home.packages = [ cfg.package ];
    home.sessionVariables = lib.mkIf (cfg.archiveDir != null) {
      JGET_ARCHIVE_DIR = cfg.archiveDir;
    };
  };
}
