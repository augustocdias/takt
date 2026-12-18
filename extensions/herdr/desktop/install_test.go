package desktop

import (
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

// A newer Takt's mod can have files the installed one lacks, such as icons.
func TestUpgradeAddsFilesToAnInstalledMod(t *testing.T) {
	path := filepath.Join(t.TempDir(), "takt")
	old := fstest.MapFS{"main.js": {Data: []byte("old")}, "mod.json": {Data: []byte("{}")}}
	next := fstest.MapFS{"icon-add.svg": {Data: []byte("<svg/>")}, "main.js": {Data: []byte("new")}, "mod.json": {Data: []byte("{}")}}
	for _, bundle := range []fstest.MapFS{old, next} {
		if err := SyncBundle(path, bundle, true, nil); err != nil {
			t.Fatal(err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(path, "main.js")); string(b) != "new" {
		t.Fatalf("main.js is %q", b)
	}
	if _, err := os.Stat(filepath.Join(path, "icon-add.svg")); err != nil {
		t.Fatal(err)
	}
	// An edited file still stops a later install, and removal takes the
	// added files too.
	if err := os.WriteFile(filepath.Join(path, "main.js"), []byte("mine"), 0600); err != nil {
		t.Fatal(err)
	}
	if SyncBundle(path, old, true, nil) == nil {
		t.Fatal("replaced an edited mod")
	}
	if err := os.WriteFile(filepath.Join(path, "main.js"), []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := SyncBundle(path, next, false, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("left the mod behind")
	}
}

func TestLocalDesktopLifecycle(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HERDR_APP_HOME", "")
	base := appHome(home)
	ensure := func() {
		t.Helper()
		if err := Ensure(home); err != nil {
			t.Fatal(err)
		}
	}
	ensure()
	if _, err := os.Stat(base); !os.IsNotExist(err) {
		t.Fatal("created a Herdr profile")
	}
	if err := os.MkdirAll(base, 0700); err != nil {
		t.Fatal(err)
	}
	ensure()
	path := filepath.Join(base, "mods", "takt", "main.js")
	first, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	ensure()
	if next, err := os.Stat(path); err != nil || !os.SameFile(first, next) {
		t.Fatal("rewrote unchanged mod")
	}
	if _, err := Configure(home, false); err != nil {
		t.Fatal(err)
	}
	ensure()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("ignored explicit uninstall")
	}
	if _, err := Configure(home, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(base, "layouts")); !os.IsNotExist(err) {
		t.Fatal("changed layouts")
	}
}
