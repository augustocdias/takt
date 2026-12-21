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
			err := SetSkip(a.ID, "on")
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

func TestMenuRecoveryPermissions(t *testing.T) {
	sandbox(t)
	t.Setenv("TAKT_AGENTS", "")
	const uuid = "00000000-0000-0000-0000-000000000001"
	for _, tc := range []struct{ cmd, flag, verb, id string }{
		{"claude", "--dangerously-skip-permissions", "--resume", uuid},
		{"codex", "--yolo", "resume", uuid},
		{"copilot", "--allow-all", "--resume", uuid},
		{"agent", "--force", "--resume", uuid},
		{"agy", "--dangerously-skip-permissions", "--conversation", uuid},
		{"opencode", "--auto", "--session", "ses_1234567890abcdef"},
	} {
		a, _ := agentcli.Command(tc.cmd)
		if err := SetSkip(a.ID, "on"); err != nil {
			t.Fatal(err)
		}
		args := []string{tc.cmd, tc.verb, tc.id}
		if got := ApplyPermissions(args); !slices.Equal(got, []string{tc.cmd, tc.flag, tc.verb, tc.id}) {
			t.Fatal(got)
		}
		for _, explicit := range [][]string{{tc.cmd, tc.verb, "--last"}, {tc.cmd, tc.verb, tc.id, "prompt"}, {tc.cmd, "--sandbox", "read-only"}, {tc.cmd, "prompt"}} {
			if got := ApplyPermissions(explicit); !slices.Equal(got, explicit) {
				t.Fatal(got)
			}
		}
	}
}
