package accounts

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"takt.now/takt/internal/agentcli"
)

type Permission struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Supported bool   `json:"supported"`
	Skip      bool   `json:"skip"`
}

func (s store) skips(id string) bool {
	b, err := os.ReadFile(filepath.Join(s.root, id, "skip-permissions.json"))
	return err == nil && string(b) == "true\n"
}

func (s store) permissions() []Permission {
	var out []Permission
	for _, a := range agentcli.All {
		for _, cmd := range a.Commands {
			if _, err := exec.LookPath(cmd); err == nil {
				out = append(out, Permission{a.ID, a.Name, a.CanSkip(), a.CanSkip() && s.skips(a.ID)})
				break
			}
		}
	}
	return out
}

func SetSkip(id, mode string) error {
	if (mode != "on" && mode != "off") || !slices.ContainsFunc(agentcli.All, func(a agentcli.Agent) bool { return a.ID == id && a.CanSkip() }) {
		return errors.New("choose a supported agent and on or off")
	}
	s, err := open()
	if err != nil {
		return err
	}
	dir := filepath.Join(s.root, id)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	return write(filepath.Join(dir, "skip-permissions.json"), mode == "on")
}

// Only default interactive launches and exact conversation resumes qualify.
// Explicit flags, prompts, tools, jobs and probes keep their original policy.
func ApplyPermissions(argv []string) []string {
	if len(argv) == 0 || os.Getenv("TAKT_JOB_ID") != "" || os.Getenv("TAKT_ACCOUNT_PROBE") != "" || os.Getenv("TAKT_AGENTS") == "off" {
		return argv
	}
	a, ok := agentcli.Command(strings.TrimSuffix(filepath.Base(argv[0]), ".exe"))
	if !ok || !a.CanSkip() {
		return argv
	}
	at := 1
	if len(argv) > 1 && (a.ID == "codex" && argv[1] == "--no-daemon" || a.ID == "agy" && argv[1] == "--no-server") {
		at++
	}
	rest := argv[at:]
	if len(rest) > 0 && !a.IsResume(rest) {
		if a.ID != "claude" || len(rest) != 2 || rest[0] != "--session-id" || a.Resume(rest[1]) == nil {
			return argv
		}
	}
	s, err := open()
	if err != nil || !s.skips(a.ID) {
		return argv
	}
	if key, value := a.SkipEnv(); key != "" {
		if _, explicit := os.LookupEnv(key); !explicit {
			_ = os.Setenv(key, value)
		}
		return argv
	}
	return slices.Insert(slices.Clone(argv), at, a.Skip...)
}
