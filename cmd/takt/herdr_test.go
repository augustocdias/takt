package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"takt.now/takt/internal/install"
)

func TestHerdrDoctor(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a private Unix configuration directory")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "/bin/bash")
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("PATH", home)
	if got := herdrCheck(home); got.Status != checkInfo || got.Fix != "" {
		t.Fatalf("unconfigured: %+v", got)
	}
	if err := os.WriteFile(filepath.Join(home, "hc"), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if got := herdrCheck(home); got.Fix != "takt herdr setup" {
		t.Fatalf("missing launchers: %+v", got)
	}
	if err := install.InstallLaunchers(home, "/usr/bin/takt"); err != nil {
		t.Fatal(err)
	}
	if got := herdrCheck(home); got.Status != checkOK || !strings.Contains(got.Message, "TUI and Core") {
		t.Fatalf("local only: %+v", got)
	}
}

func TestHerdrAgentPreservesArguments(t *testing.T) {
	if runtime.GOOS == "windows" || stdinIsTerminal() && stdoutIsTerminal() {
		t.Skip("uses a noninteractive shell stub")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("RECORD", filepath.Join(dir, "record"))
	if err := os.WriteFile(filepath.Join(dir, "hc"), []byte(`#!/bin/sh
printf '%s\n' "$@" > "$RECORD"
printf '{"address":"t1"}\n'
`), 0700); err != nil {
		t.Fatal(err)
	}
	name, high, max := "editor", "4G", "6G"
	opts := &agentOptions{name: &name, memHigh: &high, memMax: &max}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"codex", "a $ b"}, {"codex", "--no-daemon", "a $ b"}} {
		if err := startHerdrAgent(opts, args); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(os.Getenv("RECORD"))
		want := "run\n--bg\n--keep\n--json\n--\n" + exe + "\nagent\n--name=editor\n--mem-high=4G\n--mem-max=6G\n--\ncodex\n--no-daemon\na $ b\n"
		if err != nil || string(data) != want {
			t.Fatalf("hc args %q, %v", data, err)
		}
	}
}

func TestCodexInteractiveScope(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"codex"}, "codex --no-daemon"},
		{[]string{"codex", "--no-daemon", "resume"}, "codex --no-daemon resume"},
		{[]string{"codex", "resume", "abc"}, "codex --no-daemon resume abc"},
		{[]string{"codex", "exec", "echo"}, "codex exec echo"},
		{[]string{"codex", "mcp", "list"}, "codex mcp list"},
		{[]string{"claude", "hi"}, "claude hi"},
	} {
		if got := strings.Join(interactiveArgs(tc.args), " "); got != tc.want {
			t.Fatalf("%v: %s", tc.args, got)
		}
	}
}

func TestHerdrAntigravity(t *testing.T) {
	const id = "00000000-0000-0000-0000-000000000001"
	for _, tc := range []struct{ in, want string }{
		{"agy", "agy --no-server"},
		{"antigravity --conversation " + id, "antigravity --no-server --conversation " + id},
		{"agy --server", "agy --server"},
		{"agy --no-server", "agy --no-server"},
		{"agy --print hello", "agy --print hello"},
		{"codex", "codex"},
	} {
		if got := strings.Join(herdrArgs(strings.Fields(tc.in)), " "); got != tc.want {
			t.Errorf("%s: got %s", tc.in, got)
		}
	}
}
