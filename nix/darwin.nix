# Takt on a Mac, as `takt setup` installs it there by default: per-user LaunchAgents that start at login,
# because macOS VMs (Tart) run only from a logged-in session. State and cache stay in the user's
# Library unless `settings` moves them.
self: {
  config,
  lib,
  pkgs,
  ...
}: let
  inherit (lib) mkEnableOption mkIf mkOption types;
  cfg = config.services.takt;
  program = lib.getExe cfg.package;
  env =
    lib.optionalAttrs (cfg.settings.state != null) {TAKT_STATE_DIR = cfg.settings.state;}
    // lib.optionalAttrs (cfg.settings.cache != null) {TAKT_CACHE_DIR = cfg.settings.cache;};
  agent = name: args: path: {
    # The worker runs macOS tools (ps, sysctl, launchctl) and native jobs use the system's PATH.
    path = path ++ [config.environment.systemPath];
    environment = env;
    serviceConfig = {
      ProgramArguments = [program] ++ args;
      RunAtLoad = true;
      # takt exits 0 when it must stay stopped: a removed or unjoined worker, a second coordinator.
      KeepAlive.SuccessfulExit = false;
      ProcessType = "Background";
      StandardOutPath = "/tmp/takt-${name}.log";
      StandardErrorPath = "/tmp/takt-${name}.log";
    };
  };
in {
  options.services.takt = {
    enable = mkEnableOption "the takt CLI";
    package = mkOption {
      type = types.package;
      default = self.packages.${pkgs.stdenv.hostPlatform.system}.takt;
      defaultText = lib.literalExpression "takt.packages.\${system}.takt";
      description = "The takt package.";
    };
    settings = mkOption {
      description = "Where the per-user install keeps its files, passed to the agents as TAKT_STATE_DIR and TAKT_CACHE_DIR. Null keeps takt's own default in ~/Library. Set the same variables in your shell when you change them, so the CLI finds the coordinator.";
      default = {};
      type = types.submodule {
        options = {
          state = mkOption {
            type = types.nullOr types.str;
            default = null;
            description = "State directory: the coordinator's database, job logs, socket and the worker's key.";
          };
          cache = mkOption {
            type = types.nullOr types.str;
            default = null;
            description = "Cache directory: images, build caches, job checkouts and VM images.";
          };
        };
      };
    };
    devcontainer = mkOption {
      type = types.nullOr (pkgs.formats.json {}).type;
      default = null;
      example = lib.literalExpression ''
        {
          image = "nixos/nix:2.36.1";
          containerEnv.NIX_CONFIG = "experimental-features = nix-command flakes";
        }
      '';
      description = "Written to /etc/takt/devcontainer.json: the image jobs run in when their project has no takt.yml image, devcontainer or Dockerfile. It must name an image; a build context outside the project never ships with the job.";
    };
    coordinator = {
      enable = mkEnableOption "the Takt coordinator (`takt serve`) as a LaunchAgent";
      web = mkOption {
        type = types.str;
        default = "127.0.0.1:7742";
        description = "Dashboard address. Empty turns it off; 0.0.0.0:7742 shares it.";
      };
      link = mkOption {
        type = types.str;
        default = ":7743";
        description = "Address workers dial in to and fetch the installer from. Empty turns it off.";
      };
    };
    worker = {
      enable = mkEnableOption "the Takt worker (`takt worker serve`) as a LaunchAgent. Join it once with `takt worker join --url ... --token ... --pin ...` from the line `takt join-command` prints";
      path = mkOption {
        type = types.listOf types.package;
        default = with pkgs; [git tart];
        defaultText = lib.literalExpression "with pkgs; [git tart]";
        description = "Programs on the worker's PATH. Tart (unfree) runs the Linux VM for container jobs and macOS VMs.";
      };
    };
  };

  config = mkIf cfg.enable {
    environment.systemPackages = [cfg.package];
    environment.etc."takt/devcontainer.json" = mkIf (cfg.devcontainer != null) {
      source = (pkgs.formats.json {}).generate "takt-devcontainer.json" cfg.devcontainer;
    };
    launchd.user.agents = lib.mkMerge [
      (mkIf cfg.coordinator.enable {
        takt-coordinator = agent "coordinator" ["serve" "--web=${cfg.coordinator.web}" "--link=${cfg.coordinator.link}"] [pkgs.git];
      })
      (mkIf cfg.worker.enable {
        takt-worker = agent "worker" ["worker" "serve"] cfg.worker.path;
      })
    ];
  };
}
