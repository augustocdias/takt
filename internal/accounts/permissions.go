package accounts

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"takt.now/takt/internal/agentcli"
)

var conversationID = regexp.MustCompile(`^[a-fA-F0-9]{8}(-[a-fA-F0-9]{4}){3}-[a-fA-F0-9]{12}$`)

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
	if a.ID == "codex" && len(argv) > 1 && argv[1] == "--no-daemon" {
		at++
	}
	rest := argv[at:]
	if len(rest) > 0 {
		resume := a.ID == "codex" && rest[0] == "resume" || a.ID == "claude" && (rest[0] == "--resume" || rest[0] == "--session-id")
		if !resume || len(rest) != 2 || !conversationID.MatchString(rest[1]) {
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
