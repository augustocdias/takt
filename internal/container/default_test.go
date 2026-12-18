package container

import (
	"path/filepath"
	"strings"
	"testing"
)

func useDefaults(t *testing.T, paths ...string) {
	t.Helper()
	old := defaultDevcontainerPaths
	defaultDevcontainerPaths = func() []string { return paths }
	t.Cleanup(func() { defaultDevcontainerPaths = old })
}

func TestTestsReadNoMachineDefault(t *testing.T) {
	if p := defaultDevcontainerPaths(); p != nil {
		t.Fatalf("a test binary read the machine's defaults: %v", p)
	}
}

func TestDefaultDevcontainerForProjectWithoutImage(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "devcontainer.json", `{"image": "nixos/nix", "containerEnv": {"NIX_CONFIG": "experimental-features = nix-command flakes"}}`)
	useDefaults(t, filepath.Join(dir, "missing.json"), filepath.Join(dir, "devcontainer.json"))
	c, err := Detect(t.TempDir(), "", "")
	if err != nil || c == nil || c.Image != "nixos/nix" || c.Env["NIX_CONFIG"] == "" || c.Source != filepath.ToSlash(filepath.Join(dir, "devcontainer.json")) {
		t.Fatalf("got %+v %v", c, err)
	}
}

func TestProjectImageWinsOverDefault(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "devcontainer.json", `{"image": "nixos/nix"}`)
	useDefaults(t, filepath.Join(dir, "devcontainer.json"))
	root := t.TempDir()
	write(t, root, "Dockerfile", "FROM alpine\n")
	c, err := Detect(root, "", "")
	if err != nil || c == nil || c.Dockerfile != "Dockerfile" {
		t.Fatalf("got %+v %v", c, err)
	}
}

func TestDefaultDevcontainerNeedsImage(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "devcontainer.json", `{"build": {"dockerfile": "Dockerfile"}}`)
	write(t, dir, "Dockerfile", "FROM alpine\n")
	useDefaults(t, filepath.Join(dir, "devcontainer.json"))
	if _, err := Detect(t.TempDir(), "", ""); err == nil || !strings.Contains(err.Error(), "names an image") {
		t.Fatalf("want an error naming the image rule, got %v", err)
	}
}
