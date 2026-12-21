package hook

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"takt.now/takt/internal/agentcli"
)

// HerdrEvent handles providers with a recovery-only hook. Ignore messages,
// nested conversations and events that do not belong to an agent terminal.
func HerdrEvent(r io.Reader, getenv func(string) string, agent string, pid int) {
	if getenv("TAKT_JOB_ID") != "" || getenv("HC_TERMINAL_ID") == "" {
		return
	}
	var event struct {
		Cwd, SessionID, ConversationID, RootConversationID, AgentID, ParentAgentID string
		Session                                                                    string   `json:"session_id"`
		Conversation                                                               string   `json:"conversation_id"`
		Roots                                                                      []string `json:"workspace_roots"`
	}
	if json.NewDecoder(io.LimitReader(r, 4<<20)).Decode(&event) != nil || event.AgentID != "" || event.ParentAgentID != "" {
		return
	}
	id := event.SessionID
	switch agent {
	case "Antigravity":
		id = event.ConversationID
		if event.RootConversationID != "" && event.RootConversationID != id {
			return
		}
	case "Cursor":
		id = event.Session
		if id == "" {
			id = event.Conversation
		}
		if event.Cwd == "" && len(event.Roots) == 1 {
			event.Cwd = event.Roots[0]
		}
	case "Copilot", "OpenCode", "Amp":
	default:
		return
	}
	herdrResume(getenv, agent, pid, input{HookEventName: "SessionStart", SessionID: id, Cwd: event.Cwd})
}

// A kept Herdr terminal needs an authenticated OSC 7577 report from the
// long-lived agent. Its icon and working directory don't identify a conversation.
// Never replay a prompt, shell command, or permission override from the event.
func herdrResume(getenv func(string) string, agent string, pid int, in input) {
	if runtime.GOOS != "linux" || getenv("HC_TERMINAL_ID") == "" || getenv("TAKT_AGENTS") == "off" || getenv("TAKT_HERDR_RESUME") == "off" {
		return
	}
	token := getenv("OSC7577_TOKEN")
	if token == "" || in.HookEventName != "SessionStart" {
		return
	}
	if parent := getenv("CODEX_THREAD_ID"); parent != "" && parent != in.SessionID {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	report := resumeReport(exe, agent, pid, in.SessionID, in.Cwd, token, time.Now().Unix(), getenv("TAKT_HERDR_PROFILE"), getenv("TAKT_HERDR_ORIGIN"))
	if report == "" {
		return
	}
	// stdout is the hook JSON channel. Only write to the controlling terminal.
	tty, err := resumeTTY(pid)
	if err != nil {
		return
	}
	defer tty.Close()
	_, _ = tty.WriteString(report)
}

var accountID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,47}$`)

func resumeReport(exe, agent string, pid int, id, cwd, token string, now int64, profile, origin string) string {
	if pid <= 1 || !strings.HasPrefix(cwd, "/") || strings.ContainsRune(cwd, 0) || token == "" {
		return ""
	}
	argv := []string{exe, "agent"}
	if profile != "" {
		if !accountID.MatchString(profile) {
			return ""
		}
		argv = append(argv, "--account", profile)
	} else if origin != "" {
		if !accountID.MatchString(origin) {
			return ""
		}
		argv = append(argv, "--resume-account", origin)
	}
	argv = append(argv, "--")
	i := slices.IndexFunc(agentcli.All, func(a agentcli.Agent) bool { return a.Name == agent })
	if i < 0 {
		return ""
	}
	a := agentcli.All[i]
	args := a.Resume(id)
	if len(args) == 0 {
		return ""
	}
	argv = append(argv, a.Commands[0])
	if a.ID == "codex" {
		argv = append(argv, "--no-daemon")
	}
	argv = append(argv, args...)
	enc := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	for i, s := range argv {
		argv[i] = enc(s)
	}
	body := fmt.Sprintf("pid=%d:time=%d:argv=%s:cwd=%s", pid, now, strings.Join(argv, ","), enc(cwd))
	mac := sha256.Sum256([]byte(body + ":" + token))
	return fmt.Sprintf("\033]7577;%s:mac=%x\033\\", body, mac)
}
