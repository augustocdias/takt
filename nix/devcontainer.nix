# The assertion both modules make about services.takt.devcontainer, so the checks in flake.nix
# can hold it to the shape its comments describe. The runtime reader
# (internal/container/detect.go) unmarshals the generated file and returns that error instead
# of falling back, so only the shape it reads may be written.
{lib}: dc: let
  has = k: builtins.hasAttr k dc;
  absent = k: !(has k) || dc.${k} == null;
  strings = ["context" "service" "remoteUser" "containerUser"];
  stringLists = ["runArgs" "runServices"];
  stringMaps = ["containerEnv" "remoteEnv"];
  # Every top-level field of the reader's struct (internal/container/detect.go). It matches keys
  # case-insensitively, so another spelling fills a field these checks did not see.
  readerKeys = strings ++ stringLists ++ stringMaps ++ ["image" "build" "dockerFile" "dockerComposeFile" "hostRequirements"];
  misCased = k: !(builtins.elem k readerKeys) && builtins.elem (lib.toLower k) (map lib.toLower readerKeys);
  # lib.toLower folds ASCII only, while Go's EqualFold also folds runes such as
  # U+017F and U+212A onto reader fields, so every key stays printable ASCII.
  printable = k: builtins.match "[ -~]*" k != null;
  # The generator Nix serializes the value into writes an attribute set carrying outPath,
  # such as a derivation, or __toString as that string alone at any depth, so a value
  # carrying either would reach the file with the keys beside it dropped.
  noCoercion = v:
    if builtins.isAttrs v
    then !(v ? outPath) && !(v ? __toString) && lib.all noCoercion (builtins.attrValues v)
    else if builtins.isList v
    then lib.all noCoercion v
    else true;
  stringOrNull = v: v == null || builtins.isString v;
in {
  assertion =
    dc
    == null
    || (
      builtins.isAttrs dc
      && noCoercion dc
      && lib.all (k: printable k && !(misCased k)) (builtins.attrNames dc)
      && builtins.isString (dc.image or null)
      && dc.image != ""
      # null is how the reader sees an absent build or dockerFile.
      && (dc.build or null) == null
      && (let v = dc.dockerFile or null; in v == null || v == "")
      && !(has "dockerComposeFile")
      && lib.all (k: absent k || builtins.isString dc.${k}) strings
      && lib.all (k: absent k || (builtins.isList dc.${k} && lib.all stringOrNull dc.${k})) stringLists
      && lib.all (k: absent k || (builtins.isAttrs dc.${k} && lib.all builtins.isString (builtins.attrValues dc.${k}))) stringMaps
      && (let v = dc.hostRequirements or null; in v == null || builtins.isAttrs v)
    );
  message = "services.takt.devcontainer must be null or an attribute set with a non-empty image, no build, dockerFile or dockerComposeFile, top-level keys in printable ASCII spelled as devcontainer.json spells them (the reader matches keys case-insensitively), and only strings, string lists and string maps for its other settings, and no attribute set carrying outPath, which Nix would write as the path alone.";
}
