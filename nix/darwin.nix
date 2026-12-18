# Takt on a Mac, as `takt setup` installs it there by default: LaunchAgents that start at login,
# because macOS VMs (Tart) run only from a logged-in session. nix-darwin installs user agents for
# system.primaryUser only, so they run for that user, whose Library holds the state and cache
# unless `settings` moves them.
self: {
  config,
  lib,
  pkgs,
  ...
}: let
  inherit (lib) mkEnableOption mkIf mkOption types;
  cfg = config.services.takt;
  user = config.system.primaryUser;
  program = lib.getExe cfg.package;
  env =
    lib.optionalAttrs (cfg.settings.state != null) {TAKT_STATE_DIR = cfg.settings.state;}
    // lib.optionalAttrs (cfg.settings.cache != null) {TAKT_CACHE_DIR = cfg.settings.cache;};
  log = name: "${cfg.home}/Library/Logs/takt-${name}.log";
  agent = name: path: serviceConfig: {
    # The worker runs macOS tools (ps, sysctl, launchctl) and native jobs use the system's PATH.
    path = path ++ [config.environment.systemPath];
    environment = env;
    serviceConfig =
      {
        RunAtLoad = true;
        ProcessType = "Background";
        StandardOutPath = log name;
        StandardErrorPath = log name;
      }
      // serviceConfig;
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
    home = mkOption {
      type = types.str;
      default = let
        h = config.users.users.${user}.home or null;
      in
        if h != null then h else "/Users/${user}";
      defaultText = lib.literalExpression "config.users.users.\${config.system.primaryUser}.home, else \"/Users/\${config.system.primaryUser}\"";
      description = "`system.primaryUser`'s home: its Library holds the worker's credential and the agents' logs.";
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
      enable = mkEnableOption "the Takt worker (`takt worker serve`) as a LaunchAgent. Join it once, as `system.primaryUser`, in a shell started after activation (it needs TAKT_EXTERNAL_SERVICE), with the URL, pin and token from the line `takt join-command` prints: `takt worker join --url URL --pin PIN --token-file FILE`. TAKT_EXTERNAL_SERVICE keeps the join from installing a second agent";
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
    # A join stores the credential and restarts this module's agent (its nix-darwin label) instead of installing its own.
    environment.variables = mkIf cfg.worker.enable {TAKT_EXTERNAL_SERVICE = config.launchd.user.agents.takt-worker.serviceConfig.Label;};
    launchd.user.agents = lib.mkMerge [
      (mkIf cfg.coordinator.enable {
        takt-coordinator = agent "coordinator" [pkgs.git] {
          # Status 78: another coordinator already runs for this fleet. It stays stopped.
          ProgramArguments = ["/bin/sh" "-c" ''"$0" serve "$@"; s=$?; [ "$s" -eq 78 ] && exit 0; exit "$s"'' program "--web=${cfg.coordinator.web}" "--link=${cfg.coordinator.link}"];
          KeepAlive.SuccessfulExit = false;
        };
      })
      (mkIf cfg.worker.enable {
        takt-worker = lib.recursiveUpdate (agent "worker" cfg.worker.path {
          ProgramArguments = [program "worker" "serve"];
          # Runs while the user's credential exists: a join starts it, a removal (which deletes it) stops it.
          KeepAlive.PathState."${cfg.home}/Library/Application Support/takt/worker.json" = true;
        }) {
          # A revocation, which the worker itself runs, then leaves this agent in place.
          environment.TAKT_EXTERNAL_SERVICE = config.launchd.user.agents.takt-worker.serviceConfig.Label;
        };
      })
    ];
  };
}
