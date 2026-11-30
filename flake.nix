{
  description = "Two-way Google Drive sync built on embedded rclone bisync";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    home-manager = {
      url = "github:nix-community/home-manager";
      inputs.nixpkgs.follows = "nixpkgs";
    };
  };

  outputs =
    {
      self,
      nixpkgs,
      home-manager,
    }:
    let
      systems = [
        "x86_64-linux"
        "aarch64-linux"
      ];
      forAllSystems = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
    in
    {
      packages = forAllSystems (pkgs: {
        mrdrive = pkgs.buildGoModule (finalAttrs: {
          pname = "mrdrive";
          version = "0.1.0";
          src = self;
          vendorHash = "sha256-yrwnmLkh3Qp8j1iUyu6+ELvubvHGo2gsmesaxSB5EOU=";
          subPackages = [
            "cmd/mrdrive"
            "cmd/mrdrived"
          ];
          ldflags = [
            "-s"
            "-w"
            "-X github.com/mrrubinos/mrdrive/internal/version.Release=v${finalAttrs.version}"
          ];
          meta = {
            description = "Two-way Google Drive sync built on embedded rclone bisync";
            mainProgram = "mrdrive";
            license = pkgs.lib.licenses.asl20;
            platforms = pkgs.lib.platforms.linux;
          };
        });
        default = self.packages.${pkgs.stdenv.hostPlatform.system}.mrdrive;
      });

      homeModules.default = import ./nix/home-manager.nix { inherit self; };

      checks = forAllSystems (pkgs: {
        home-manager-module = import ./nix/home-manager-check.nix {
          inherit pkgs home-manager;
          module = self.homeModules.default;
        };
      });

      formatter = forAllSystems (pkgs: pkgs.nixfmt-tree);
    };
}
