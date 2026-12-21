package agentcli

import (
	"regexp"
	"slices"
)

var (
	uuid       = regexp.MustCompile(`^[a-fA-F0-9]{8}(-[a-fA-F0-9]{4}){3}-[a-fA-F0-9]{12}$`)
	openCodeID = regexp.MustCompile(`^ses_[a-zA-Z0-9]{12,64}$`)
)

// Resume accepts only provider session IDs. Never replay a command, prompt
// or permission override supplied by a hook. Pi reports to Core itself.
func (a Agent) Resume(id string) []string {
	switch a.ID {
	case "opencode":
		if openCodeID.MatchString(id) {
			return []string{"--session", id}
		}
	case "amp":
		if len(id) > 2 && id[:2] == "T-" && uuid.MatchString(id[2:]) {
			return []string{"threads", "continue", id}
		}
	default:
		if !uuid.MatchString(id) {
			return nil
		}
		switch a.ID {
		case "claude", "copilot", "cursor":
			return []string{"--resume", id}
		case "codex":
			return []string{"resume", id}
		case "agy":
			return []string{"--conversation", id}
		}
	}
	return nil
}

func (a Agent) IsResume(args []string) bool {
	return len(args) > 0 && slices.Equal(args, a.Resume(args[len(args)-1]))
}
