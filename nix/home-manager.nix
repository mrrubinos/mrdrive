{ self }:
{
  config,
  lib,
  pkgs,
  ...
}:
let
  cfg = config.services.mrdrive;
  json = pkgs.formats.json { };
  configDir = "${config.xdg.configHome}/mrdrive";
  rcloneConfig = "${configDir}/rclone.conf";

  durationOption =
    description:
    lib.mkOption {
      type = lib.types.nullOr lib.types.str;
      default = null;
      example = "1m";
      description = "${description}, as a Go duration. Null keeps the default of mrdrive.";
    };

  folderModule = {
    options = {
      local = lib.mkOption {
        type = lib.types.str;
        example = "/home/me/Documents";
        description = "Local directory, an absolute path.";
      };
      remote = lib.mkOption {
        type = lib.types.str;
        example = "gdrive:Documents";
        description = "rclone remote and path: `<remote>:<path>` or `:<backend>:<path>`.";
      };
      exclude = lib.mkOption {
        type = lib.types.listOf lib.types.str;
        default = [ ];
        example = [
          "*.swp"
          ".git/**"
        ];
        description = "rclone filter patterns to exclude.";
      };
      skipGoogleDocs = lib.mkOption {
        type = lib.types.bool;
        default = true;
        description = "Ignore Google Docs, Sheets and Slides.";
      };
    };
  };

  settings = lib.filterAttrs (_: value: value != null) {
    inherit rcloneConfig;
    inherit (cfg)
      pollInterval
      debounce
      fullSyncInterval
      retryDelay
      ;
    folders = lib.mapAttrsToList (name: folder: { inherit name; } // folder) cfg.folders;
  };

  configFile = json.generate "mrdrive-config.json" settings;

  copyRcloneConfig = pkgs.writeShellScript "mrdrive-copy-rclone-config" ''
    if [ ! -e ${lib.escapeShellArg rcloneConfig} ]; then
      ${pkgs.coreutils}/bin/install -D -m 600 ${lib.escapeShellArg cfg.rcloneConfigSource} ${lib.escapeShellArg rcloneConfig}
    fi
  '';
in
{
  options.services.mrdrive = {
    enable = lib.mkEnableOption "mrdrive, two-way sync between local directories and Google Drive";

    package = lib.mkOption {
      type = lib.types.package;
      default = self.packages.${pkgs.stdenv.hostPlatform.system}.mrdrive;
      defaultText = lib.literalExpression "mrdrive.packages.\${pkgs.stdenv.hostPlatform.system}.mrdrive";
      description = "The mrdrive package.";
    };

    target = lib.mkOption {
      type = lib.types.str;
      default = "default.target";
      example = "graphical-session.target";
      description = "systemd user target that starts and stops the service.";
    };

    rcloneConfigSource = lib.mkOption {
      type = lib.types.nullOr lib.types.str;
      default = null;
      example = "/run/user/1000/agenix/mrdrive-rclone.conf";
      description = ''
        Absolute path of an rclone config file, for example an agenix secret.
        If `rclone.conf` does not exist in the config directory, the service
        copies this file there before it starts. The copy stays writable,
        because rclone writes refreshed OAuth tokens back to it. The path is
        read at run time and does not go into the Nix store.
      '';
    };

    pollInterval = durationOption "Interval between two Drive change polls";
    debounce = durationOption "Quiet period after a change before a sync starts";
    fullSyncInterval = durationOption "Interval between two full syncs without changes";
    retryDelay = durationOption "Delay before mrdrive retries a failed sync";

    folders = lib.mkOption {
      type = lib.types.attrsOf (lib.types.submodule folderModule);
      default = { };
      description = "Folders to sync. The attribute name is the folder name in commands and in the status file.";
    };
  };

  config = lib.mkIf cfg.enable {
    assertions = [
      {
        assertion = cfg.folders != { };
        message = "services.mrdrive.folders must contain at least one folder.";
      }
      {
        assertion = cfg.rcloneConfigSource == null || lib.hasPrefix "/" cfg.rcloneConfigSource;
        message = "services.mrdrive.rcloneConfigSource must be an absolute path.";
      }
    ]
    ++ lib.mapAttrsToList (name: folder: {
      assertion =
        builtins.match "[A-Za-z0-9][A-Za-z0-9._-]*" name != null && lib.hasPrefix "/" folder.local;
      message = "services.mrdrive.folders.${name}: the name must match [A-Za-z0-9][A-Za-z0-9._-]* and local must be an absolute path.";
    }) cfg.folders;

    home.packages = [ cfg.package ];

    xdg.configFile."mrdrive/config.json".source = configFile;

    systemd.user.services.mrdrive = {
      Unit = {
        Description = "Two-way sync between local directories and Google Drive";
        PartOf = [ cfg.target ];
        X-Restart-Triggers = [ configFile ];
      };
      Service = {
        ExecStartPre = lib.optional (cfg.rcloneConfigSource != null) copyRcloneConfig;
        ExecStart = "${cfg.package}/bin/mrdrived -config ${lib.escapeShellArg "${configDir}/config.json"} watch";
        Restart = "on-failure";
        RestartSec = 10;
        SuccessExitStatus = 143;
      };
      Install.WantedBy = [ cfg.target ];
    };
  };
}
