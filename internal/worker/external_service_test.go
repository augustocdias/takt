package worker

import (
	"errors"
	"os"
	"testing"

	"takt.now/takt/internal/link"
)

// A join under a service manager Takt doesn't own keeps the credential and
// restarts that manager's service, so a rejoin reaches a running worker.
func TestJoinRestartsTheExternalService(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("APPDATA", home) // os.UserConfigDir on Windows
	t.Setenv(ExternalServiceEnv, "org.nixos.takt-worker")
	var restarted []string
	old := restartExternalService
	restartExternalService = func(s string) error { restarted = append(restarted, s); return nil }
	t.Cleanup(func() { restartExternalService = old })

	if err := Join(link.WorkerConfig{URL: "https://coordinator:7743", Token: "token", Pin: "sha256//pin", Name: "mac"}); err != nil {
		t.Fatal(err)
	}
	if len(restarted) != 1 || restarted[0] != "org.nixos.takt-worker" {
		t.Fatalf("restarted %v", restarted)
	}
	if _, err := os.Stat(linkConfigPath()); err != nil {
		t.Fatalf("no credential: %v", err)
	}

	// A failed restart fails the join, but the credential stays for a manual restart.
	restartExternalService = func(string) error { return errors.New("not loaded") }
	if err := Join(link.WorkerConfig{URL: "https://coordinator:7743", Token: "token", Pin: "sha256//pin", Name: "mac"}); err == nil {
		t.Fatal("join succeeded although the restart failed")
	}
	if _, err := os.Stat(linkConfigPath()); err != nil {
		t.Fatalf("no credential after a failed restart: %v", err)
	}
}
