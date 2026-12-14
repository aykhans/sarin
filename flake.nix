{
  description = "Sarin - high-performance HTTP load testing tool built with Go and fasthttp";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
  };

  outputs =
    { self, nixpkgs }:
    let
      inherit (nixpkgs) lib;

      systems = [
        "x86_64-linux"
        "aarch64-linux"
        "x86_64-darwin"
        "aarch64-darwin"
      ];

      forAllSystems = f: lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});

      rev = self.rev or self.dirtyRev or "unknown";

      # self.lastModifiedDate is "YYYYMMDDHHMMSS"; reshape to RFC 3339 (UTC).
      raw = self.lastModifiedDate or "19700101000000";
      s = i: n: lib.substring i n raw;
      buildDate = "${s 0 4}-${s 4 2}-${s 6 2}T${s 8 2}:${s 10 2}:${s 12 2}Z";
    in
    {
      packages = forAllSystems (
        pkgs:
        let
          sarin = pkgs.callPackage ./nix/package.nix {
            inherit rev buildDate;
          };
        in
        {
          # nix build
          default = sarin;
        }
        // lib.optionalAttrs pkgs.stdenv.hostPlatform.isLinux {
          # nix build .#docker && docker load < result
          docker = pkgs.callPackage ./nix/docker.nix {
            inherit sarin;
            created = buildDate;
          };
        }
      );

      # nix run github:aykhans/sarin/release -- <args>
      apps = forAllSystems (pkgs: {
        default = {
          type = "app";
          program = "${self.packages.${pkgs.stdenv.hostPlatform.system}.default}/bin/sarin";
          meta.description = "High-performance HTTP load testing tool";
        };
      });

      # nix develop
      devShells = forAllSystems (pkgs: {
        default = pkgs.mkShell {
          packages = [
            pkgs.go_1_27
            pkgs.golangci-lint
          ];
        };
      });

      # nix fmt
      formatter = forAllSystems (
        pkgs:
        pkgs.writeShellApplication {
          name = "sarin-fmt";
          runtimeInputs = [
            pkgs.go_1_27
            pkgs.golangci-lint
            pkgs.git
          ];
          # Runs from the repo root, whatever files nix fmt passes.
          text = ''
            cd "$(git rev-parse --show-toplevel)"
            go mod tidy
            go mod vendor
            golangci-lint fmt
            go fix ./...
            golangci-lint run
          '';
        }
      );

      # For downstream flakes: inputs.sarin.overlays.default
      overlays.default = final: _prev: {
        sarin = final.callPackage ./nix/package.nix { };
      };
    };
}
