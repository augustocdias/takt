package accounts

import (
	"os"
	"slices"
	"testing"

	"takt.now/takt/internal/agentcli"
)

func TestSkipPermissions(t *testing.T) {
	sandbox(t)
	t.Setenv("TAKT_AGENTS", "")
	for _, a := range agentcli.All {
		for _, name := range a.Commands {
			args := []string{name}
			key, value := a.SkipEnv()
			if key != "" {
				t.Setenv(key, "")
				os.Unsetenv(key)
			}
			if !slices.Equal(ApplyPermissions(args), args) {
				t.Fatalf("enabled by default for %s", name)
			}
			err := webAction("skip-permissions", a.ID, "on")
			if !a.CanSkip() {
				if err == nil {
					t.Fatalf("accepted %s", name)
				}
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := ApplyPermissions(args); !slices.Equal(got[1:], a.Skip) {
				t.Fatalf("%s: %v", name, got)
			}
			if key != "" && os.Getenv(key) != value {
				t.Fatal("missing process setting", name)
			}
			if err := SetSkip(a.ID, "off"); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(ApplyPermissions(args), args) {
				t.Fatal("did not disable", name)
			}
		}
	}
	if SetSkip("../claude", "on") == nil || SetSkip("codex", "--unsafe") == nil {
		t.Fatal("invalid setting")
	}
}

func TestOnlyInteractiveDefaultAndResume(t *testing.T) {
	sandbox(t)
	t.Setenv("TAKT_AGENTS", "")
	if err := SetSkip("codex", "on"); err != nil {
		t.Fatal(err)
	}
	const id = "00000000-0000-0000-0000-000000000001"
	args := []string{"codex", "--no-daemon", "resume", id}
	if !slices.Equal(ApplyPermissions(args), []string{"codex", "--no-daemon", "--yolo", "resume", id}) {
		t.Fatal("missing resume flag")
	}
	for _, in := range [][]string{{"codex", "--sandbox", "read-only"}, {"codex", "--yolo"}, {"codex", "exec"}, {"codex", "--help"}, {"codex", "resume", "--last"}, {"codex", "resume", id, "prompt"}, {"claude"}, {"other"}} {
		if !slices.Equal(in, ApplyPermissions(in)) {
			t.Fatal(in)
		}
	}
	for _, key := range []string{"TAKT_JOB_ID", "TAKT_ACCOUNT_PROBE", "TAKT_AGENTS"} {
		t.Setenv(key, "off")
		if !slices.Equal(args, ApplyPermissions(args)) {
			t.Fatal(key)
		}
		t.Setenv(key, "")
	}
}
