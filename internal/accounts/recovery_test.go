package accounts

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRecoveryAccount(t *testing.T) {
	for _, providerID := range []string{"claude", "codex"} {
		for _, mode := range []string{"isolated", "shared", "explicit", "missing"} {
			t.Run(providerID+"/"+mode, func(t *testing.T) {
				s := sandbox(t)
				a, _ := lookup(providerID)
				old, err := Add(providerID, "old", "", "")
				if err != nil {
					t.Fatal(err)
				}
				active, err := Add(providerID, "active", "", "")
				if err != nil {
					t.Fatal(err)
				}
				if err := Change("use", providerID, []string{"active"}); err != nil {
					t.Fatal(err)
				}
				sub := "sessions"
				if providerID == "claude" {
					sub = "projects"
				}
				if err := os.Mkdir(filepath.Join(old, sub), 0700); err != nil {
					t.Fatal(err)
				}
				selected, origin, wantID, wantDir := "", "old", "old", old
				switch mode {
				case "shared", "explicit":
					if err := os.Symlink(filepath.Join(old, sub), filepath.Join(active, sub)); err != nil {
						t.Skip(err)
					}
					if mode == "shared" {
						wantID, wantDir = "active", active
					} else {
						selected, origin = "old", ""
					}
				case "missing":
					origin = "removed"
				default:
					if err := os.Mkdir(filepath.Join(active, sub), 0700); err != nil {
						t.Fatal(err)
					}
				}
				id, err := ApplyLaunchProfile([]string{providerID}, selected, origin)
				if mode == "missing" {
					if err == nil {
						t.Fatal("silently used another account")
					}
					return
				}
				if err != nil || id != wantID || os.Getenv(a.env) != wantDir {
					t.Fatalf("got %s, %s, %v", id, os.Getenv(a.env), err)
				}
				r, err := s.load(a)
				if err != nil || r.Active != "active" {
					t.Fatal("changed the default", err)
				}
			})
		}
	}
}

func TestRecoveryOmarchySharedClaudeProjects(t *testing.T) {
	s := sandbox(t)
	const pin = "OMARCHY_AGENT_CLAUDE_HOME"
	t.Setenv(pin, "")
	os.Unsetenv(pin)
	dir := filepath.Join(s.state, "accounts", "claude")
	primary := filepath.Join(dir, ".primary")
	work := filepath.Join(s.home, ".claude", "projects")
	for _, path := range []string{primary, work} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(work, filepath.Join(primary, "projects")); err != nil {
		t.Skip(err)
	}
	if err := write(dir+".json", map[string]any{"active": "work", "seated": "work", "accounts": []map[string]any{
		{"id": "main", "primary": true}, {"id": "work", "home": filepath.Join(dir, "work")},
	}}); err != nil {
		t.Fatal(err)
	}
	id, err := ApplyLaunchProfile([]string{"claude"}, "", "main")
	if err != nil || id != "work" || os.Getenv("CLAUDE_CONFIG_DIR") != "" {
		t.Fatal(id, err)
	}
}
