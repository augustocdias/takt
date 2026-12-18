// Package agentcli lists the commands Herdr can start. Keep shell wrappers
// independent of whether an agent exposes usage or permission controls.
package agentcli

import "slices"

type Agent struct {
	ID, Name string
	Commands []string
	Skip     []string
}

// These agents use a process setting instead of a command-line flag.
func (a Agent) SkipEnv() (string, string) {
	switch a.ID {
	case "dsh-tui":
		return "DSH_PERMISSION_MODE", "danger-full-access"
	case "goose":
		return "GOOSE_MODE", "auto"
	}
	return "", ""
}

func (a Agent) CanSkip() bool {
	key, _ := a.SkipEnv()
	return len(a.Skip) > 0 || key != ""
}

var All = []Agent{
	{"claude", "Claude Code", []string{"claude"}, []string{"--dangerously-skip-permissions"}},
	{"codex", "Codex", []string{"codex"}, []string{"--yolo"}},
	{"pi", "Pi", []string{"pi"}, nil},
	{"pig", "PiG", []string{"pig"}, nil},
	{"opencode", "OpenCode", []string{"opencode"}, []string{"--auto"}},
	{"cursor", "Cursor", []string{"agent", "cursor-agent"}, []string{"--force"}},
	{"copilot", "Copilot", []string{"copilot"}, []string{"--allow-all"}},
	{"amp", "Amp", []string{"amp"}, nil},
	{"grok", "Grok", []string{"grok"}, []string{"--always-approve"}},
	{"dsh-tui", "DeepSeek Harness", []string{"dsh-tui"}, nil},
	{"goose", "goose", []string{"goose"}, nil},
	{"agy", "Antigravity", []string{"agy", "antigravity"}, []string{"--dangerously-skip-permissions"}},
	{"kimi", "Kimi", []string{"kimi"}, []string{"--yolo"}},
	{"kiro", "Kiro", []string{"kiro-cli"}, []string{"chat", "--trust-all-tools"}},
	{"hermes", "Hermes", []string{"hermes"}, []string{"--yolo"}},
	{"qoder", "Qoder", []string{"qodercli", "qoder"}, []string{"--yolo"}},
	{"crush", "Crush", []string{"crush"}, []string{"--yolo"}},
	{"gemini", "Gemini", []string{"gemini"}, []string{"--approval-mode=yolo"}},
	{"omp", "oh-my-pi", []string{"omp"}, []string{"--yolo"}},
}

func Commands() []string {
	var names []string
	for _, a := range All {
		names = append(names, a.Commands...)
	}
	return names
}

func Command(name string) (Agent, bool) {
	for _, a := range All {
		if slices.Contains(a.Commands, name) {
			return a, true
		}
	}
	return Agent{}, false
}
