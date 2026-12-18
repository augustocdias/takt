{
  description = "Takt, the job scheduler for coding agents: package, NixOS and nix-darwin modules, and a devshell";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs = {
    self,
    nixpkgs,
  }: let
    systems = ["x86_64-linux" "aarch64-linux" "x86_64-darwin" "aarch64-darwin"];
    forAll = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
  in {
    packages = forAll (pkgs: rec {
      takt = pkgs.callPackage ./nix/package.nix {
        src = self;
        rev = self.shortRev or self.dirtyShortRev or "dirty";
      };
      default = takt;
    });

    nixosModules = rec {
      takt = import ./nix/nixos.nix self;
      default = takt;
    };

    darwinModules = rec {
      takt = import ./nix/darwin.nix self;
      default = takt;
    };

    devShells = forAll (pkgs: {
      default = pkgs.mkShell {
        inputsFrom = [self.packages.${pkgs.stdenv.hostPlatform.system}.takt];
        # script/check runs gofmt, go vet and go test; tests that touch containers need Docker.
        packages = with pkgs; [gopls gotools git docker-client] ++ lib.optional stdenv.hostPlatform.isLinux bubblewrap;
        env.CGO_ENABLED = "0";
      };
    });

    formatter = forAll (pkgs: pkgs.alejandra);
  };
}
