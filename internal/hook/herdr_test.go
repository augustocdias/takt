package hook

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
)

func TestHerdrResume(t *testing.T) {
	const id = "00000000-1234-5678-abcd-000000000001"
	for agent, tail := range map[string]string{"Codex": "codex --no-daemon resume ", "Claude Code": "claude --resume "} {
		got := resumeReport("/bin/takt", agent, 42, id, "/a b", "test", 123, "", "")
		args := strings.Fields("/bin/takt agent -- " + tail + id)
		for i, a := range args {
			args[i] = base64.StdEncoding.EncodeToString([]byte(a))
		}
		body := "pid=42:time=123:argv=" + strings.Join(args, ",") + ":cwd=L2EgYg=="
		want := fmt.Sprintf("\033]7577;%s:mac=%x\033\\", body, sha256.Sum256([]byte(body+":test")))
		if got != want {
			t.Errorf("%s resume report mismatch", agent)
		}
	}
	for _, bad := range []string{"", "--last", id + ";sh", id + "\n"} {
		if resumeReport("/bin/takt", "Codex", 42, bad, "/a", "test", 123, "", "") != "" {
			t.Error("accepted invalid ID")
		}
	}
	if resumeReport("/bin/takt", "other", 42, id, "/a", "test", 123, "", "") != "" || resumeReport("/bin/takt", "Codex", 42, id, "/a", "", 123, "", "") != "" {
		t.Error("unexpected report")
	}
}

func TestResumeProfile(t *testing.T) {
	const id = "00000000-1234-5678-abcd-000000000001"
	report := resumeReport("/bin/takt", "Codex", 42, id, "/a", "test", 123, "Work", "Auto")
	if !strings.Contains(report, base64.StdEncoding.EncodeToString([]byte("--account"))+","+base64.StdEncoding.EncodeToString([]byte("Work"))) {
		t.Fatal("missing account pin")
	}
	if resumeReport("/bin/takt", "Codex", 42, id, "/a", "test", 123, "--invalid", "") != "" {
		t.Fatal("invalid account")
	}
}

func TestResumeAutomaticAccount(t *testing.T) {
	const id = "00000000-1234-5678-abcd-000000000001"
	report := resumeReport("/bin/takt", "Claude Code", 42, id, "/a", "test", 123, "", "Work")
	if !strings.Contains(report, base64.StdEncoding.EncodeToString([]byte("--resume-account"))+","+base64.StdEncoding.EncodeToString([]byte("Work"))) {
		t.Fatal("missing automatic account")
	}
	if resumeReport("/bin/takt", "Claude Code", 42, id, "/a", "test", 123, "", "--bad") != "" {
		t.Fatal("invalid automatic account")
	}
}
