package hook

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// hermesEvent is what Hermes sends a pre_tool_call shell hook.
func hermesEvent(tool string, args map[string]any, cwd string) string {
	return `{"hook_event_name": "pre_tool_call", "tool_name": ` + mustJSON(tool) + `, "tool_input": ` + mustJSON(args) +
		`, "session_id": "sess_1", "cwd": ` + mustJSON(cwd) + `, "profile": "default", "extra": {"task_id": "t", "tool_call_id": "c"}}`
}

func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

// Hermes reads its own answer: a block with a message, or the arguments to
// merge over the tool's, and nothing for a command that just runs.
func TestPreToolAnswersHermesInItsDialect(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "webapp")
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	terminal := func(cmd string) string {
		return hermesEvent("terminal", map[string]any{"command": cmd, "timeout": 60}, dir)
	}

	var block struct{ Action, Message string }
	out := runHook(t, terminal("cargo test"), nil)
	if err := json.Unmarshal([]byte(out), &block); err != nil {
		t.Fatalf("%v: %q", err, out)
	}
	if block.Action != "block" || !strings.Contains(block.Message, "takt run") {
		t.Fatalf("deny: %q", out)
	}
	if strings.Contains(out, "hookSpecificOutput") {
		t.Fatalf("Hermes got Claude Code's answer: %q", out)
	}

	var modify struct {
		Action string
		Args   map[string]any
	}
	out = runHook(t, terminal("cargo test"), map[string]string{"TAKT_HOOK": ""})
	if err := json.Unmarshal([]byte(out), &modify); err != nil {
		t.Fatalf("%v: %q", err, out)
	}
	cmd, _ := modify.Args["command"].(string)
	if modify.Action != "modify" || len(modify.Args) != 1 || !strings.Contains(cmd, "takt run") || !strings.Contains(cmd, "cargo test") {
		t.Fatalf("rewrite: %q", out)
	}

	// An older Hermes sends no profile and reads no rewrite: it gets the
	// block, with the line to run.
	old := strings.Replace(terminal("cargo test"), `"profile": "default", `, "", 1)
	if out := runHook(t, old, map[string]string{"TAKT_HOOK": ""}); !strings.Contains(out, `"action":"block"`) || !strings.Contains(out, "takt run") {
		t.Fatalf("an older Hermes: %q", out)
	}

	if out := runHook(t, terminal("ls -la"), nil); out != "" {
		t.Errorf("a light command: %q", out)
	}
	// Another of Hermes's events is none of the pre-tool hook's business.
	if out := runHook(t, strings.Replace(terminal("cargo test"), "pre_tool_call", "post_tool_call", 1), nil); out != "" {
		t.Errorf("post_tool_call: %q", out)
	}
}

// Hermes's write_file names its file in path.
func TestPreToolSeesHermesWriteAFileOutsideItsScratch(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, ".cache", "takt", "scratch")
	env := map[string]string{"HOME": home, "TAKT_SCRATCH_ROOT": root, "XDG_CACHE_HOME": filepath.Join(home, ".cache")}
	stray := filepath.Join(home, ".cache", "my-clone", "notes.txt")
	claude, _ := json.Marshal(map[string]any{"session_id": "sess_1", "hook_event_name": "PreToolUse", "tool_name": "Write", "cwd": home,
		"tool_input": map[string]any{"file_path": stray, "content": "x"}})
	want := runHook(t, string(claude), env)
	got := runHook(t, hermesEvent("write_file", map[string]any{"path": stray, "content": "x"}, home), env)
	if (want == "") != (got == "") {
		t.Fatalf("Claude Code's Write answered %q, Hermes's write_file %q", want, got)
	}
	if got != "" && !strings.Contains(got, `"action":"block"`) {
		t.Fatalf("write_file: %q", got)
	}
}

// Hermes runs the session hook before every turn: only the first is the
// session's start, and its context goes back as {"context": ...}.
func TestSessionStartAnswersHermesOnTheFirstTurnOnly(t *testing.T) {
	calls := 0
	s := Session{
		Protect: func() (bool, bool, string) { calls++; return true, true, "" },
		Fleet:   func() (Fleet, error) { return Fleet{Ready: 2, Total: 2}, nil },
	}
	turn := func(first bool, history string) string {
		return `{"hook_event_name": "pre_llm_call", "tool_name": null, "tool_input": null, "session_id": "sess_1", "cwd": ` + mustJSON(t.TempDir()) +
			`, "profile": "default", "extra": {"user_message": "hi", "conversation_history": [` + history + `], "is_first_turn": ` + mustJSON(first) + `}}`
	}
	run := func(in string) string {
		var out bytes.Buffer
		SessionStart(strings.NewReader(in), &out, func(k string) string {
			if k == "TAKT_SCRATCH" {
				return "off"
			}
			return ""
		}, s)
		return out.String()
	}

	var got map[string]string
	out := run(turn(true, ""))
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v: %q", err, out)
	}
	if len(got) != 1 || !strings.HasPrefix(got["context"], "Takt: this session is protected") {
		t.Fatalf("first turn: %q", out)
	}
	if out := run(turn(false, `{"role": "user", "content": "hi"}`)); out != "" || calls != 1 {
		t.Fatalf("a later turn: %q, protected %d times", out, calls)
	}
	// A conversation too long to read whole is a later turn too.
	long := turn(false, `{"role": "user", "content": "`+strings.Repeat("x", 5<<20)+`"}`)
	if out := run(long); out != "" || calls != 1 {
		t.Fatalf("a cut-off turn: %d bytes out, protected %d times", len(out), calls)
	}
}
