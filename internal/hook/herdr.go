package hook

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"strings"
	"time"
)

var conversationID = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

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
	report := resumeReport(exe, agent, pid, in.SessionID, in.Cwd, token, time.Now().Unix(), getenv("TAKT_HERDR_PROFILE"))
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

func resumeReport(exe, agent string, pid int, id, cwd, token string, now int64, profile string) string {
	if pid <= 1 || !conversationID.MatchString(id) || !strings.HasPrefix(cwd, "/") || strings.ContainsRune(cwd, 0) || token == "" {
		return ""
	}
	argv := []string{exe, "agent"}
	if profile != "" {
		if !accountID.MatchString(profile) {
			return ""
		}
		argv = append(argv, "--account", profile)
	}
	argv = append(argv, "--")
	switch agent {
	case "Codex":
		argv = append(argv, "codex", "--no-daemon", "resume", id)
	case "Claude Code":
		argv = append(argv, "claude", "--resume", id)
	default:
		return ""
	}
	enc := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	for i, s := range argv {
		argv[i] = enc(s)
	}
	body := fmt.Sprintf("pid=%d:time=%d:argv=%s:cwd=%s", pid, now, strings.Join(argv, ","), enc(cwd))
	mac := sha256.Sum256([]byte(body + ":" + token))
	return fmt.Sprintf("\033]7577;%s:mac=%x\033\\", body, mac)
}
