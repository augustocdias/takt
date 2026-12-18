# Takt's release build, the one every other package installs: the archive from the GitHub release,
# checked against the checksum in release.json. native-packages writes that file from
# packaging/nix/release.json.in when a release is published (native-packages.yaml), so nothing here
# changes by hand from one release to the next.
{
  lib,
  stdenvNoCC,
  fetchurl,
}: let
  release = lib.importJSON ./release.json;
  inherit (stdenvNoCC.hostPlatform) system;
  asset = release.${system} or (throw "Takt has no release build for ${system}");
in
  stdenvNoCC.mkDerivation {
    pname = "takt";
    inherit (release) version;
    src = fetchurl {inherit (asset) url sha256;};
    # The archive holds its files at its root.
    sourceRoot = ".";
    dontConfigure = true;
    dontBuild = true;
    # A static program, signed and notarized for macOS: stripping or patching it would break that.
    dontFixup = true;
    installPhase = ''
      runHook preInstall
      install -Dm755 takt $out/bin/takt
      install -Dm644 LICENSE $out/share/licenses/takt/LICENSE
      runHook postInstall
    '';
    meta = {
      description = "The job scheduler for your coding agents";
      homepage = "https://takt.now";
      changelog = "https://github.com/crmne/takt/releases/tag/v${release.version}";
      license = lib.licenses.agpl3Only;
      sourceProvenance = [lib.sourceTypes.binaryNativeCode];
      platforms = ["x86_64-linux" "aarch64-linux" "x86_64-darwin" "aarch64-darwin"];
      mainProgram = "takt";
    };
  }
