package hook

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A wrapper listed in TAKT_HOOK_WRAPPERS is looked through: rtk cargo test
// is cargo test, and only a plain program name can be shimmed.
func TestLookThroughWrappers(t *testing.T) {
	dir := t.TempDir()
	rtk := lookThrough("rtk")
	cases := []struct{ cmd, run, shim string }{
		{"rtk cargo test", "cargo test", "cargo"},
		{"FOO=1 rtk go test -run X ./...", "go test -run X ./...", "go"},
		{"cd sub && rtk pytest -q", "pytest -q", "pytest"},
		{"rtk ./bin/cargo test", "./bin/cargo test", ""},
	}
	for _, c := range cases {
		f, _, _, _ := deniedCommand(c.cmd, dir, rtk)
		if f == nil || f.Run != c.run || f.Shim != c.shim {
			t.Errorf("%q: %+v", c.cmd, f)
		}
	}
	for _, cmd := range []string{"rtk git status", "rtk ls -la", "rtk grep cargo test"} {
		if f, _, _, _ := deniedCommand(cmd, dir, rtk); f != nil {
			t.Errorf("%q is light: %+v", cmd, f)
		}
	}
	if f, _, _, _ := deniedCommand("rtk cargo test", dir, nil); f != nil {
		t.Errorf("rtk unlisted: %+v", f)
	}
	if got := lookThrough("rtk, other"); !got["rtk"] || !got["other"] || len(got) != 2 {
		t.Errorf("lookThrough: %v", got)
	}
}

// The list comes from TAKT_HOOK_WRAPPERS and the hook-wrappers files, one
// name a line, as the Nix modules' hookWrappers option writes it.
func TestHookWrappersFromTheEnvironmentAndFiles(t *testing.T) {
	file := filepath.Join(t.TempDir(), "hook-wrappers")
	_ = os.WriteFile(file, []byte("rtk\nother\n"), 0o644)
	old := wrapperFiles
	wrapperFiles = func() []string { return []string{file, filepath.Join(t.TempDir(), "missing")} }
	t.Cleanup(func() { wrapperFiles = old })
	got := hookWrappers(func(k string) string {
		if k == "TAKT_HOOK_WRAPPERS" {
			return "third"
		}
		return ""
	})
	if !got["rtk"] || !got["other"] || !got["third"] || len(got) != 3 {
		t.Errorf("hookWrappers: %v", got)
	}
}

// The rewrite keeps the line, the wrapper included, and puts the shim's
// folder first on its PATH. The shim, which the wrapper runs by name, drops
// that folder from PATH and runs takt run with the wrapper's arguments.
func TestShimRunsTheWrappedProgramAsAJob(t *testing.T) {
	cache, bin := t.TempDir(), t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("HOME", cache)
	// A takt that prints how it was run, and a wrapper that runs its
	// program from PATH with an argument of its own, as rtk go test -json
	// does, after putting a folder in front of PATH, as rtk does too.
	takt := filepath.Join(bin, "takt")
	_ = os.WriteFile(takt, []byte("#!/bin/sh\nprintf '%s|' \"$@\"; echo; echo \"PATH=$PATH\"\n"), 0o755)
	_ = os.WriteFile(filepath.Join(bin, "rtk"), []byte("#!/bin/sh\nPATH=/front:$PATH; prog=$1; shift; exec \"$prog\" -json \"$@\"\n"), 0o755)
	old := taktExe
	taktExe = func() (string, error) { return takt, nil }
	t.Cleanup(func() { taktExe = old })

	dir := t.TempDir()
	cmd := "rtk go test ./... | tail -5"
	f, project, _, _ := deniedCommand(cmd, dir, lookThrough("rtk"))
	if f == nil {
		t.Fatal("no finding")
	}
	line, ok := Rewrite(cmd, f, project)
	if !ok || !strings.HasPrefix(line, "PATH=") || !strings.HasSuffix(line, `:"$PATH" rtk go test ./... | tail -5`) {
		t.Fatalf("line: %q", line)
	}
	sh := exec.Command("sh", "-c", line)
	sh.Dir, sh.Env = dir, append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
	out, err := sh.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	got := string(out)
	if !strings.Contains(got, "run|--name|") || !strings.Contains(got, "|--from-hook|command|--|go|-json|test|./...|") {
		t.Errorf("takt ran as: %s", got)
	}
	if !strings.Contains(got, "PATH=/front:"+bin+":") || strings.Contains(got, cache) {
		t.Errorf("the shim's folder stays on PATH: %s", got)
	}
}
