# The builds a coordinator serves to machines of other kinds (a Mac's Linux VM needs takt-linux-arm64),
# from the same release archives as nix/package.nix. A release coordinator would fetch them from
# GitHub on first use (internal/coord/releasebin.go); from the store they need no network and stay
# pinned to the coordinator's version, and the Mac builds keep their signature.
{
  lib,
  stdenvNoCC,
  fetchurl,
}: let
  release = lib.importJSON ./release.json;
  # The names the coordinator serves (servedBuilds in internal/coord/releasebin.go).
  names = {
    x86_64-linux = "takt-linux-amd64";
    aarch64-linux = "takt-linux-arm64";
    x86_64-darwin = "takt-darwin-amd64";
    aarch64-darwin = "takt-darwin-arm64";
  };
  # limit: release.json has no Windows archives, so a Windows worker's build still comes from the release on first use.
  builds = lib.mapAttrs (system: name: fetchurl {inherit (release.${system}) url sha256;}) names;
in
  stdenvNoCC.mkDerivation {
    pname = "takt-builds";
    inherit (release) version;
    dontUnpack = true;
    dontConfigure = true;
    dontBuild = true;
    # Static programs, the Mac ones signed: stripping or patching them would break that.
    dontFixup = true;
    installPhase = ''
      runHook preInstall
      mkdir -p $out
      ${lib.concatStrings (lib.mapAttrsToList (system: archive: ''
          tar -xzf ${archive} -C $TMPDIR ./takt
          install -m755 $TMPDIR/takt $out/${names.${system}}
          rm $TMPDIR/takt
        '')
        builds)}
      # The coordinator keeps builds whose VERSION is its own (dropStaleBuilds).
      echo ${release.version} > $out/VERSION
      runHook postInstall
    '';
    passthru.files = lib.attrValues names ++ ["VERSION"];
    meta = {
      description = "Takt's release builds for every platform, as a coordinator serves them";
      homepage = "https://takt.now";
      license = lib.licenses.agpl3Only;
      sourceProvenance = [lib.sourceTypes.binaryNativeCode];
    };
  }
