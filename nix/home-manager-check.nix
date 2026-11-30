{
  pkgs,
  home-manager,
  module,
}:
let
  hm = home-manager.lib.homeManagerConfiguration {
    inherit pkgs;
    modules = [
      module
      (
        { config, ... }:
        {
          home = {
            username = "test";
            homeDirectory = "/home/test";
            stateVersion = config.home.version.release;
            enableNixpkgsReleaseCheck = false;
          };
          services.mrdrive = {
            enable = true;
            target = "mango-session.target";
            rcloneConfigSource = "/run/agenix/rclone.conf";
            debounce = "10s";
            folders.documents = {
              local = "/home/test/Documents";
              remote = "gdrive:Documents";
              exclude = [ "*.swp" ];
            };
          };
        }
      )
    ];
  };

  expectedConfig = pkgs.writeText "expected-config.json" (
    builtins.toJSON {
      rcloneConfig = "/home/test/.config/mrdrive/rclone.conf";
      debounce = "10s";
      folders = [
        {
          name = "documents";
          local = "/home/test/Documents";
          remote = "gdrive:Documents";
          exclude = [ "*.swp" ];
          skipGoogleDocs = true;
        }
      ];
    }
  );
in
pkgs.runCommand "mrdrive-home-manager-module"
  {
    nativeBuildInputs = [
      pkgs.jq
      pkgs.diffutils
    ];
  }
  ''
    files=${hm.activationPackage}/home-files
    unit=$files/.config/systemd/user/mrdrive.service

    diff <(jq -S . ${expectedConfig}) <(jq -S . $files/.config/mrdrive/config.json)

    grep -qx 'PartOf=mango-session.target' $unit
    grep -qx 'WantedBy=mango-session.target' $unit
    grep -qx 'SuccessExitStatus=143' $unit
    grep -qx 'ExecStart=.*/bin/mrdrived -config /home/test/.config/mrdrive/config.json watch' $unit
    pre=$(sed -n 's/^ExecStartPre=//p' $unit)
    grep -q "/run/agenix/rclone.conf" "$pre"
    grep -q "/home/test/.config/mrdrive/rclone.conf" "$pre"

    touch $out
  ''
