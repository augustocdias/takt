{
  lib,
  buildGoModule,
  src,
  rev,
}:
buildGoModule {
  pname = "takt";
  version = "0-unstable-${rev}";
  src = lib.cleanSource src;
  vendorHash = "sha256-7tgkPS5l0KxuKTlWhn2InFD7uCOADbHO9/W44yhSBMA=";
  subPackages = ["cmd/takt"];
  env.CGO_ENABLED = "0";
  # A version starting with "dev" turns off the worker's self-update (internal/selfupdate), which would
  # try to replace this read-only store path with the coordinator's build. Nix owns updates.
  ldflags = ["-s" "-w" "-X takt.now/takt/internal/model.BuildVersion=dev-${rev}"];
  # limit: the test suite needs Docker, systemd and network access; run script/check in the devshell instead.
  doCheck = false;
  meta = {
    description = "The job scheduler for your coding agents";
    homepage = "https://takt.now";
    license = lib.licenses.agpl3Only;
    mainProgram = "takt";
  };
}
