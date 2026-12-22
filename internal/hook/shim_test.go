package hook

import (
	"encoding/json"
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

// The project's move: and local: rules still see the line as typed, the
// wrapper included, as well as the command after it.
func TestWrapperLinesKeepTheProjectsRules(t *testing.T) {
	rtk := lookThrough("rtk")
	dir := gitRepo(t, "p", map[string]string{"takt.yml": "move: [rtk make test]\nlocal: [rtk cargo test --lib]\n"})
	if f, _, _, _ := deniedCommand("rtk make test", dir, rtk); f == nil || f.Run != "make test" || f.Shim != "make" {
		t.Errorf("move: rtk make test: %+v", f)
	}
	if f, _, _, _ := deniedCommand("rtk cargo test --lib", dir, rtk); f != nil {
		t.Errorf("local: rtk cargo test --lib: %+v", f)
	}
	if f, _, _, _ := deniedCommand("rtk cargo test", dir, rtk); f == nil {
		t.Error("rtk cargo test stays heavy")
	}
	typed := gitRepo(t, "q", map[string]string{"takt.yml": "local: [env FOO=1 rtk cargo test]\n"})
	if f, _, _, _ := deniedCommand("env FOO=1 rtk cargo test", typed, rtk); f != nil {
		t.Errorf("local: env FOO=1 rtk cargo test: %+v", f)
	}
}

// Only a wrapper the line starts with, named as listed, gets the shim. One
// behind another program (env -i, sudo) is denied, since that program may
// change PATH; one named by a path is another program, which isn't looked through.
func TestWhereAWrapperGetsTheShim(t *testing.T) {
	rtk, dir := lookThrough("rtk"), t.TempDir()
	for _, cmd := range []string{"env FOO=1 rtk cargo test", "nice rtk cargo test", "sudo rtk cargo test"} {
		f, _, _, _ := deniedCommand(cmd, dir, rtk)
		if f == nil || f.Shim != "" || f.Run != "cargo test" {
			t.Errorf("%q: %+v", cmd, f)
		}
		if _, ok := Rewrite(cmd, f, "p"); ok {
			t.Errorf("%q: rewritten", cmd)
		}
	}
	if f, _, _, _ := deniedCommand("/tmp/x/rtk cargo test", dir, rtk); f != nil {
		t.Errorf("a path to rtk: %+v", f)
	}
	old := writeShim
	writeShim = func(string, string) (string, error) { return "/shim", nil }
	t.Cleanup(func() { writeShim = old })
	cmd := `FOO=1 PATH=/custom/bin:"$PATH" rtk cargo test`
	f, _, _, _ := deniedCommand(cmd, dir, rtk)
	if line, ok := Rewrite(cmd, f, "p"); !ok || line != `FOO=1 PATH=/custom/bin:"$PATH" PATH=/shim:"$PATH" rtk cargo test` {
		t.Errorf("after the line's assignments: %q", line)
	}
}

// The shim takes its folder off PATH wherever it is, and keeps the empty
// entries, which stand for the current folder.
func TestShimKeepsEmptyPathEntries(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("HOME", cache)
	f := &Finding{Shim: "cargo", Run: "cargo test", What: "cargo test", End: 14}
	line, ok := Rewrite("rtk cargo test", f, "p")
	if !ok {
		t.Fatal("not rewritten")
	}
	dir := strings.Trim(strings.TrimPrefix(line[:strings.Index(line, `:"$PATH"`)], "PATH="), "'")
	script := filepath.Join(dir, "cargo")
	b, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	// The script up to its exec, then what PATH it leaves.
	body := strings.SplitN(string(b), "\nexec ", 2)[0] + "\nprintf %s \"$PATH\""
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	for _, c := range []struct{ path, want string }{
		{dir + ":/usr/bin:/bin:", "/usr/bin:/bin:"},
		{"::" + dir + ":/usr/bin", "::/usr/bin"},
		{"/a:" + dir + "::" + dir, "/a:"},
		{"/a::/b", "/a::/b"},
		{dir + ":/a:/b\n", "/a:/b\n"},
	} {
		// d and p stand for variables the line passes to the job (--env d).
		cmd := exec.Command(sh, "-c", body+`; printf ' %s %s' "$d" "$p"`, script)
		cmd.Env = []string{"PATH=" + c.path, "d=keep-d", "p=keep-p"}
		if out, err := cmd.Output(); err != nil || string(out) != c.want+" keep-d keep-p" {
			t.Errorf("PATH %q: %q, %v (want %q and the variables kept)", c.path, out, err, c.want)
		}
	}
}

// Codex runs a rewritten line only with an allow, which a wrapper's bare
// name can't earn: the hook denies there, with the takt run line.
func TestCodexGetsNoAllowForAWrapperLine(t *testing.T) {
	dir := t.TempDir()
	b, _ := json.Marshal(map[string]any{
		"session_id": "s", "turn_id": "t", "hook_event_name": "PreToolUse", "tool_name": "Bash", "cwd": dir,
		"tool_input": map[string]any{"command": "rtk cargo test"},
	})
	h := rewriteHook(t, string(b), map[string]string{"TAKT_HOOK_WRAPPERS": "rtk"})
	if h == nil || h["permissionDecision"] != "deny" || h["updatedInput"] != nil {
		t.Errorf("codex: %v", h)
	}
}

// A move: rule reached through a wrapper still sends a write-back run to
// the checkout, as the built-in classifier would.
func TestWrapperMoveRuleKeepsWriteBack(t *testing.T) {
	dir := gitRepo(t, "w", map[string]string{"takt.yml": "move: [rtk jest -u]\n"})
	f, _, _, _ := deniedCommand("rtk jest -u", dir, lookThrough("rtk"))
	if f == nil || !f.Writes {
		t.Errorf("rtk jest -u: %+v", f)
	}
}

// Review round three: a rule for the whole wrapper line decides before
// anything inside it, write-back looks past runners, a denied Codex line
// keeps --here, a shim keeps the whole command's features, and a wrapper
// behind another program passes no variables in its suggestion.
func TestWrapperLinesRoundThree(t *testing.T) {
	rtk := lookThrough("rtk wrap")
	dir := gitRepo(t, "r", map[string]string{"takt.yml": "move: [rtk git push, wrap pnpm exec jest -u]\nlocal: [\"rtk bash -c 'cargo test'\"]\n"})
	if f, _, _, _ := deniedCommand("rtk git push", dir, rtk); f == nil || f.Run != "git push" {
		t.Errorf("move: rtk git push: %+v", f)
	}
	if f, _, _, _ := deniedCommand("rtk bash -c 'cargo test'", dir, rtk); f != nil {
		t.Errorf("local: a shell line inside the wrapper: %+v", f)
	}
	if f, _, _, _ := deniedCommand("wrap pnpm exec jest -u", dir, rtk); f == nil || !f.Writes {
		t.Errorf("move: wrap pnpm exec jest -u: %+v", f)
	}

	plain := t.TempDir()
	f, _, _, _ := deniedCommand("rtk jest -u", plain, rtk)
	if f == nil || !f.Writes || f.Shim == "" || !strings.Contains(Suggest(f, "p"), "--here") {
		t.Errorf("denied in Codex, rtk jest -u suggests --here: %+v", f)
	}

	var script string
	old := writeShim
	writeShim = func(_, s string) (string, error) { script = s; return "/shim", nil }
	t.Cleanup(func() { writeShim = old })
	cmd := "rtk env xcodebuild -scheme App test"
	if f, _, _, _ := deniedCommand(cmd, plain, rtk); f == nil {
		t.Fatal("xcodebuild: no finding")
	} else if _, ok := Rewrite(cmd, f, "p"); !ok || !strings.Contains(script, "--feature darwin") || !strings.Contains(script, `-- env "$@"`) {
		t.Errorf("xcodebuild's shim: %q", script)
	}

	if f := CheckIn("export SECRET=1; env -i rtk cargo test", nil, plain); f != nil {
		t.Errorf("without wrappers: %+v", f)
	}
	k := &checker{dir: plain, vars: map[string]string{}, through: rtk}
	if f := k.check("export SECRET=1; FOO=1 env -i rtk cargo test", "", 0); f == nil || len(f.Exported) != 0 || len(f.Env) != 0 {
		t.Errorf("env -i in front: %+v", f)
	}
}

// Review round four: write-back looks past launchers too, a denied wrapper
// line keeps --here whether or not it could be shimmed, and a shell inside
// the line keeps the boundary of a program in front of the wrapper.
func TestWrapperLinesRoundFour(t *testing.T) {
	rtk := lookThrough("rtk wrap")
	dir := gitRepo(t, "s", map[string]string{"takt.yml": "move: [wrap env jest -u, wrap pnpm exec env jest -u]\n"})
	for _, cmd := range []string{"wrap env jest -u", "wrap pnpm exec env jest -u"} {
		if f, _, _, _ := deniedCommand(cmd, dir, rtk); f == nil || !f.Writes {
			t.Errorf("%s: %+v", cmd, f)
		}
	}
	plain := t.TempDir()
	for _, cmd := range []string{`rtk "./node_modules/.bin/jest" -u`, "env rtk jest -u"} {
		f, _, _, _ := deniedCommand(cmd, plain, rtk)
		if f == nil || f.Shim != "" || !strings.Contains(Suggest(f, "p"), "--here") {
			t.Errorf("%s: %+v", cmd, f)
		}
	}
	k := &checker{dir: plain, vars: map[string]string{}, through: rtk}
	f := k.check(`export FLAG=1; env -i PATH="$PATH" rtk bash -c 'export INNER=1; cargo test'`, "", 0)
	if f == nil || strings.Join(f.Exported, " ") != "INNER" {
		t.Errorf("env -i in front of a shell: %+v", f)
	}
}
