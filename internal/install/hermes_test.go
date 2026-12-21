package install

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The person's Hermes config: comments, settings and a hook of their own.
const theirHermes = `# my Hermes
model: anthropic/claude-sonnet-4.6 # the default
hooks:
  pre_tool_call:
    - matcher: "terminal"
      command: "~/.hermes/agent-hooks/guard.sh"
      fail_closed: true
mcp_servers:
  time:
    command: uvx
`

func TestHermesHooksMergeOnceMoveAndRemove(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".hermes", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(theirHermes), 0o600); err != nil {
		t.Fatal(err)
	}
	read := func() string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	if changed, err := AddHook(path, "/usr/bin/takt"); err != nil || !changed {
		t.Fatalf("add: %v %v", changed, err)
	}
	got := read()
	for _, want := range []string{
		"# my Hermes", "# the default", "guard.sh", "fail_closed: true", "command: uvx",
		"matcher: terminal|write_file", "command: /usr/bin/takt hook pre-tool",
		"pre_llm_call:", "command: /usr/bin/takt hook session-start", "timeout: 10",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode().Perm())
	}
	if changed, err := AddHook(path, "/usr/bin/takt"); err != nil || changed {
		t.Fatalf("a second add: %v %v", changed, err)
	}
	progs, err := taktHookPrograms(path)
	if err != nil || progs[preToolHook] != "/usr/bin/takt" || progs[sessionStartHook] != "/usr/bin/takt" {
		t.Fatalf("programs: %v %v", progs, err)
	}

	// takt moved: the same entries point at the new one.
	if changed, err := AddHook(path, "/opt/takt/takt"); err != nil || !changed {
		t.Fatalf("move: %v %v", changed, err)
	}
	if got := read(); strings.Contains(got, "/usr/bin/takt") || strings.Count(got, "hook pre-tool") != 1 || strings.Count(got, "hook session-start") != 1 {
		t.Fatalf("moved:\n%s", got)
	}

	if removed, err := RemoveHook(path); err != nil || !removed {
		t.Fatalf("remove: %v %v", removed, err)
	}
	got = read()
	if strings.Contains(got, "takt") || strings.Contains(got, "pre_llm_call") {
		t.Fatalf("left behind:\n%s", got)
	}
	for _, want := range []string{"# my Hermes", "guard.sh", "command: uvx", "pre_tool_call:"} {
		if !strings.Contains(got, want) {
			t.Fatalf("removed %q:\n%s", want, got)
		}
	}
	if removed, err := RemoveHook(path); err != nil || removed {
		t.Fatalf("a second remove: %v %v", removed, err)
	}
}

func TestHermesHooksFreshEmptyAndUnreadable(t *testing.T) {
	dir := t.TempDir()
	fresh := filepath.Join(dir, "a", "config.yaml")
	if changed, err := AddHook(fresh, "takt"); err != nil || !changed {
		t.Fatalf("fresh: %v %v", changed, err)
	}
	if removed, err := RemoveHook(fresh); err != nil || !removed {
		t.Fatalf("remove: %v %v", removed, err)
	}
	if b, _ := os.ReadFile(fresh); strings.Contains(string(b), "hooks") {
		t.Fatalf("an empty hooks block stays: %q", b)
	}

	comments := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(comments, []byte("# nothing set yet\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if changed, err := AddHook(comments, "takt"); err != nil || !changed {
		t.Fatalf("only comments: %v %v", changed, err)
	}
	if b, _ := os.ReadFile(comments); !strings.HasPrefix(string(b), "# nothing set yet\n") || !strings.Contains(string(b), "takt hook pre-tool") {
		t.Fatalf("only comments: %q", b)
	}

	for name, body := range map[string]string{
		"not YAML":            "hooks: [unclosed\n",
		"a list":              "- one\n- two\n",
		"hooks is a list":     "hooks:\n  - one\n",
		"the event is a word": "hooks:\n  pre_tool_call: nope\n",
	} {
		p := filepath.Join(t.TempDir(), "config.yaml")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if changed, err := AddHook(p, "takt"); err == nil || changed {
			t.Errorf("%s: %v %v", name, changed, err)
		}
		if b, _ := os.ReadFile(p); string(b) != body {
			t.Errorf("%s: the file changed: %q", name, b)
		}
	}
}

// Hermes runs a hook once the person approved its event and exact command,
// or accepts them all.
func TestHermesTrust(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PATH", t.TempDir())
	path := filepath.Join(home, ".hermes", "config.yaml")
	bin := func() string {
		p := filepath.Join(t.TempDir(), "takt")
		if err := os.WriteFile(p, nil, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	takt, moved := bin(), bin()
	if changed, err := AddHook(path, takt); err != nil || !changed {
		t.Fatalf("add: %v %v", changed, err)
	}
	hermes := func() codingAgent {
		for _, a := range codingAgents {
			if a.key == "hermes" {
				return a
			}
		}
		t.Fatal("no hermes")
		return codingAgent{}
	}()

	if it := hermes.hookStatus(home); it.State != StateUntrusted {
		t.Fatalf("not approved yet: %+v", it)
	}
	allow := filepath.Join(home, ".hermes", "shell-hooks-allowlist.json")
	write := func(body string) {
		if err := os.WriteFile(allow, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"approvals": [{"event": "pre_tool_call", "command": "` + takt + ` hook pre-tool"}]}`)
	if it := hermes.hookStatus(home); it.State != StateUntrusted {
		t.Fatalf("one of two approved: %+v", it)
	}
	write(`{"approvals": [{"event": "pre_tool_call", "command": "` + takt + ` hook pre-tool"}, {"event": "pre_llm_call", "command": "` + takt + ` hook session-start"}]}`)
	if it := hermes.hookStatus(home); it.State != StateCurrent {
		t.Fatalf("both approved: %+v", it)
	}
	lines, ok := HookCheck(home)
	if !ok || len(lines) != 1 || !strings.HasPrefix(lines[0], "Hermes: Takt's hooks are in ") {
		t.Fatalf("check: %v %v", lines, ok)
	}

	// A moved takt is another command: Hermes asks again.
	if _, err := AddHook(path, moved); err != nil {
		t.Fatal(err)
	}
	if it := hermes.hookStatus(home); it.State != StateUntrusted {
		t.Fatalf("moved: %+v", it)
	}
	lines, ok = HookCheck(home)
	if ok || len(lines) != 1 || !strings.Contains(lines[0], "Hermes hasn't trusted them") || !strings.Contains(lines[0], "hermes chat") {
		t.Fatalf("check: %v %v", lines, ok)
	}

	b, _ := os.ReadFile(path)
	if err := os.WriteFile(path, append([]byte("hooks_auto_accept: true\n"), b...), 0o644); err != nil {
		t.Fatal(err)
	}
	if it := hermes.hookStatus(home); it.State != StateCurrent {
		t.Fatalf("auto accept: %+v", it)
	}
}
