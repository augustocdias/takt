{
  description = "Takt, the job scheduler for coding agents: its release build, NixOS and nix-darwin modules, and a devshell";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs = {
    self,
    nixpkgs,
  }: let
    systems = ["x86_64-linux" "aarch64-linux" "x86_64-darwin" "aarch64-darwin"];
    forAll = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
  in {
    packages = forAll (pkgs: rec {
      takt = pkgs.callPackage ./nix/package.nix {};
      takt-builds = pkgs.callPackage ./nix/builds.nix {};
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
        # script/check runs gofmt, go vet and go test; tests that touch containers need Docker.
        # go.mod names the toolchain, which Go fetches when this one is older.
        packages = with pkgs; [go gopls gotools git docker-client] ++ lib.optional stdenv.hostPlatform.isLinux bubblewrap;
        env.CGO_ENABLED = "0";
      };
    });

    checks = forAll (pkgs: let
      inherit (pkgs) lib;
      devcontainer = import ./nix/devcontainer.nix {inherit lib;};
      # The shapes the assertion has had to learn, one line each, so a later edit cannot
      # quietly accept one again.
      cases = [
        {
          name = "an image with env, run args and host requirements";
          dc = {
            image = "debian:trixie";
            containerEnv.FOO = "bar";
            runArgs = ["--init" null];
            hostRequirements.gpu = true;
          };
          accepted = true;
        }
        {
          name = "an empty image";
          dc.image = "";
          accepted = false;
        }
        {
          name = "an absent dockerFile";
          dc = {
            image = "x";
            dockerFile = "";
          };
          accepted = true;
        }
        {
          name = "a null env entry, which reaches the job as an empty value";
          dc = {
            image = "x";
            containerEnv.FOO = null;
          };
          accepted = false;
        }
        {
          name = "a whole env map of null, which is absent";
          dc = {
            image = "x";
            remoteEnv = null;
          };
          accepted = true;
        }
        {
          name = "a dockerComposeFile";
          dc = {
            image = "x";
            dockerComposeFile = "compose.yaml";
          };
          accepted = false;
        }
        {
          name = "host requirements that are not a set";
          dc = {
            image = "x";
            hostRequirements = "gpu";
          };
          accepted = false;
        }
        {
          name = "an empty set, which the reader refuses";
          dc = {};
          accepted = false;
        }
        {
          name = "a field spelled in another case";
          dc = {
            image = "x";
            dockerfile = "Dockerfile";
          };
          accepted = false;
        }
        {
          name = "a Unicode alias of a field";
          dc = {
            image = "x";
            "runſervices" = [];
          };
          accepted = false;
        }
        {
          name = "a build";
          dc = {
            image = "x";
            build.dockerfile = "Dockerfile";
          };
          accepted = false;
        }
        {
          name = "outPath beside image";
          dc = {
            image = "x";
            outPath = "/y";
          };
          accepted = false;
        }
        {
          name = "a derivation below hostRequirements";
          dc = {
            image = "x";
            hostRequirements.gpu.outPath = "/y";
          };
          accepted = false;
        }
        {
          name = "__toString beside image";
          dc = {
            image = "x";
            __toString = self: "z";
          };
          accepted = false;
        }
        {
          name = "__toString below hostRequirements";
          dc = {
            image = "x";
            hostRequirements.gpu.__toString = self: "z";
          };
          accepted = false;
        }
      ];
      wrong = builtins.filter (c: (devcontainer c.dc).assertion != c.accepted) cases;
    in {
      devcontainer-assertions = pkgs.runCommand "devcontainer-assertions" {} (
        if wrong == []
        then "touch $out"
        else ''
          echo "services.takt.devcontainer accepts or refuses the wrong shapes: ${lib.concatMapStringsSep ", " (c: c.name) wrong}" >&2
          exit 1
        ''
      );
    });

    formatter = forAll (pkgs: pkgs.alejandra);
  };
}
