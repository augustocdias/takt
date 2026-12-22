package hook

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
)

// lookThrough is TAKT_HOOK_WRAPPERS as a set: the programs another hook
// puts in front of a command to run it, such as rtk, which turns
// cargo test into rtk cargo test before Takt's hook sees it.
func lookThrough(names string) map[string]bool {
	set := map[string]bool{}
	for _, n := range strings.FieldsFunc(names, func(r rune) bool { return r == ',' || r == ' ' }) {
		set[n] = true
	}
	return set
}

// shimLine is a looked-through wrapper's line as typed, with a folder first
// on its PATH that holds a program named after the one the wrapper runs.
// That program runs it as a Takt job, with the arguments the wrapper
// gives it, so the wrapper still runs here, on the job's output: rtk's
// cargo filter reads the job's cargo output. It takes its folder off PATH
// first, so a job that takt run runs here finds the real program.
func shimLine(command string, f *Finding, project string) (string, bool) {
	exe, err := taktExe()
	if err != nil {
		return "", false
	}
	g := *f
	g.Run = f.Shim
	script := "#!/bin/sh\n" +
		"# Takt's hook: " + f.Shim + ", run by a wrapper on an agent's line, as a Takt job.\n" +
		// Anything may have put folders in front of it, so take it out wherever it is.
		`set -f; d=${0%/*} p=; IFS=:; for e in $PATH; do [ "$e" = "$d" ] || p=${p:+$p:}$e; done; unset IFS; PATH=$p; set +f` + "\n" +
		"exec " + shellWord(exe) + strings.TrimPrefix(takeLine(&g, project, true, "command"), "takt") + ` "$@"` + "\n"
	dir, err := writeShim(f.Shim, script)
	if err != nil {
		return "", false
	}
	return command[:f.Start] + "PATH=" + shellWord(dir) + `:"$PATH" ` + command[f.Start:], true
}

var taktExe = os.Executable

// writeShim writes script as name in a folder of the user's cache named
// after both, and returns the folder. The same command reuses it.
var writeShim = func(name, script string) (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(name + "\x00" + script))
	dir := filepath.Join(cache, "takt", "shims", hex.EncodeToString(sum[:8]))
	path := filepath.Join(dir, name)
	if b, err := os.ReadFile(path); err == nil && string(b) == script {
		return dir, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, ".shim-*")
	if err != nil {
		return "", err
	}
	_, werr := tmp.WriteString(script)
	cerr := tmp.Close()
	if err := firstErr(werr, cerr, os.Chmod(tmp.Name(), 0o755)); err != nil {
		_ = os.Remove(tmp.Name())
		return "", err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		_ = os.Remove(tmp.Name())
		return "", err
	}
	return dir, nil
}

func firstErr(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}
