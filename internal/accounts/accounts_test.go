package accounts

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Keep the entire test suite away from real sign-ins, installed agents,
// keychains and usage records, even on developer machines.
func sandbox(t *testing.T) store {
	t.Helper()
	home := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "PATH"} {
		t.Setenv(key, home)
	}
	for _, key := range []string{"TAKT_JOB_ID", "TAKT_ACCOUNT_PROBE", "TAKT_TEST_USAGE_MODE", "CLAUDE_CONFIG_DIR", "CODEX_HOME", "GROK_HOME", "COPILOT_HOME", "PI_CODING_AGENT_DIR"} {
		t.Setenv(key, "")
	}
	s, err := open()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(s.root, home) {
		t.Fatal("config did not use private test home")
	}
	return s
}

func apply(t *testing.T, argv []string) string {
	t.Helper()
	id, err := Apply(argv)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func add(t *testing.T, p, id string) string {
	t.Helper()
	home, err := Add(p, id, "", "")
	if err != nil {
		t.Fatal(err)
	}
	return home
}

func change(t *testing.T, action, p string, args ...string) {
	t.Helper()
	if err := Change(action, p, args); err != nil {
		t.Fatal(err)
	}
}

func list(t *testing.T, p string, refresh bool) Provider {
	t.Helper()
	snap, err := List(t.Context(), refresh)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range snap.Providers {
		if v.ID == p {
			return v
		}
	}
	t.Fatalf("%s not found", p)
	return Provider{}
}

func TestProfileLaunchAndRemoval(t *testing.T) {
	sandbox(t)
	if snap, err := List(t.Context(), false); err != nil || len(snap.Providers) != 0 {
		t.Fatal("unexpected providers in empty home")
	}
	for _, p := range []string{"claude", "codex", "grok", "pi", "copilot"} {
		a, _ := lookup(p)
		home := add(t, p, "Work")
		view := list(t, p, false)
		if view.Active != "primary" || view.Auto || !view.Switchable || !view.AutoSupported {
			t.Fatal(view)
		}
		change(t, "use", p, "Work")
		if id := apply(t, []string{p + ".exe"}); id != "Work" || os.Getenv(a.env) != home {
			t.Fatal("account not pinned")
		}
		if Change("remove", p, []string{"Work"}) == nil {
			t.Fatal("active account removed")
		}
		change(t, "use", p, "primary")
		if id := apply(t, []string{p}); id != "Work" {
			t.Fatal("running profile changed after a switch")
		}
		if err := os.WriteFile(filepath.Join(home, "history"), []byte("synthetic"), 0600); err != nil {
			t.Fatal(err)
		}
		change(t, "remove", p, "Work")
		if _, err := os.Stat(filepath.Join(home, "history")); err != nil {
			t.Fatal("removed a user's files")
		}
		t.Setenv(a.env, "")
		if id := apply(t, []string{p}); id != "primary" || os.Getenv(a.env) != "" {
			t.Fatal("primary failed")
		}
	}
}

func TestBadSettingsDoNotOverride(t *testing.T) {
	s := sandbox(t)
	for _, id := range []string{"..", ".", "/tmp", "../work", "--help", "Primary", "main;whoami", "\x1b[0m", ""} {
		if _, err := Add("codex", id, "", ""); err == nil {
			t.Fatalf("accepted %q", id)
		}
	}
	if _, err := Add("agy", "work", "", ""); err == nil {
		t.Fatal("invented a profile directory for Antigravity")
	}
	if _, err := Add("claude", "work", "relative", ""); err == nil {
		t.Fatal("accepted relative path")
	}
	if _, err := Add("agy", "work", "", "foo"); err == nil {
		t.Fatal("accepted relative binary")
	}
	if _, err := Add("../codex", "work", "", ""); err == nil {
		t.Fatal("accepted provider alias")
	}
	home := add(t, "codex", "Work")
	if _, err := Add("codex", "work", "", ""); err == nil {
		t.Fatal("accepted case variant")
	}
	if _, err := Add("codex", "other", home, ""); err == nil {
		t.Fatal("accepted duplicate directory")
	}
	for _, args := range [][]string{{"order", "primary", "primary"}, {"order", "Work"}, {"auto", "yes"}, {"remove", "primary"}, {"use", "unknown"}} {
		if Change(args[0], "codex", args[1:]) == nil {
			t.Fatal("accepted", args)
		}
	}
	change(t, "use", "codex", "Work")
	t.Setenv("TAKT_JOB_ID", "test")
	if apply(t, []string{"codex"}) != "" || os.Getenv("CODEX_HOME") != "" {
		t.Fatal("changed a job's identity")
	}
	t.Setenv("TAKT_JOB_ID", "")
	t.Setenv("CODEX_HOME", s.home)
	if apply(t, []string{"codex"}) != "" || os.Getenv("CODEX_HOME") != s.home {
		t.Fatal("changed explicit profile")
	}
	path := filepath.Join(s.root, "codex", "profiles.json")
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if Change("use", "codex", []string{"primary"}) == nil {
		t.Fatal("accepted corrupt registry")
	}
	if b, _ := os.ReadFile(path); string(b) != "{" {
		t.Fatal("rewrote a broken registry")
	}
}

func TestConcurrentAdds(t *testing.T) {
	sandbox(t)
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			if _, err := Add("pi", fmt.Sprintf("a%d", i), "", ""); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if len(list(t, "pi", false).Accounts) != 13 {
		t.Fatal("lost an edit")
	}
}

func record(t *testing.T, id string, used int, reset time.Time) {
	t.Helper()
	data := fmt.Sprintf(`{"rate_limits":{"five_hour":{"used_percentage":%d,"resets_at":%d},"seven_day":{"used_percentage":0,"resets_at":%d}},"account":"private@example.com","unexpected":"untrusted"}`, used, reset.Unix(), reset.Add(7*24*time.Hour).Unix())
	if _, err := Record("claude", id, []byte(data)); err != nil {
		t.Fatal(err)
	}
}

func TestAutomaticSwitchRequiresFreshExhaustionAndPreference(t *testing.T) {
	s := sandbox(t)
	add(t, "claude", "work")
	add(t, "claude", "other")
	add(t, "pi", "nothing")
	reset := time.Now().Add(time.Hour)
	record(t, "primary", 100, reset)
	record(t, "work", 70, reset)
	record(t, "other", 10, reset)
	if list(t, "claude", false).Active != "primary" {
		t.Fatal("automatic by default")
	}
	change(t, "order", "claude", "other", "work", "primary")
	change(t, "auto", "claude", "on")
	if v := list(t, "claude", false); v.Active != "other" || !v.Auto || v.Accounts[0].Windows[0].Used != 10 {
		t.Fatal(v)
	}
	if list(t, "pi", false).Active != "primary" {
		t.Fatal("switched across providers")
	}
	record(t, "other", 99, reset)
	if list(t, "claude", false).Active != "other" {
		t.Fatal("premature switch")
	}
	record(t, "other", 100, time.Now().Add(-time.Hour))
	if list(t, "claude", false).Active != "other" {
		t.Fatal("switched after reset")
	}
	record(t, "other", 100, reset)
	record(t, "work", 0, time.Now().Add(-time.Minute))
	if list(t, "claude", false).Active != "other" {
		t.Fatal("switched to stale account")
	}
	record(t, "work", 10, reset)
	if apply(t, []string{"claude"}) != "work" {
		t.Fatal("did not apply automatic switch at launch")
	}
	change(t, "auto", "claude", "off")
	record(t, "work", 100, reset)
	record(t, "primary", 0, reset)
	if list(t, "claude", false).Active != "work" {
		t.Fatal("switched after disabling auto")
	}
	a, _ := lookup("claude")
	b, err := os.ReadFile(s.cachePath(a, "primary"))
	if err != nil || strings.Contains(string(b), "private@") || strings.Contains(string(b), "untrusted") {
		t.Fatal("unexpected private data in cache")
	}
}

func TestUsageValidation(t *testing.T) {
	sandbox(t)
	for _, b := range []string{`{"windows":[{"name":"Weekly","used":-1}]}`, `{"windows":[{"name":"Weekly","used":101}]}`, `{"windows":[{"name":"Weekly","used":30,"reset":"invalid"}]}`, `{"windows":[{"name":"\u001b[33m","used":1}]}`, `{"windows":[]}`, `{"windows":[{"name":"Weekly","used":null}]}`, `{"windows":[{"name":"Weekly"}]}`, `{"windows":`} {
		if _, err := Record("pi", "primary", []byte(b)); err == nil {
			t.Fatal("accepted", b)
		}
	}
	if _, err := Record("claude", "primary", []byte(`{"session_id":"ignored"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := Record("pi", "../work", []byte(`{}`)); err == nil {
		t.Fatal("invalid id")
	}
	if _, err := Record("pi", "primary", []byte(`{"plan":"private@example.com","windows":[{"name":"Quota","used":12.3}]}`)); err != nil {
		t.Fatal(err)
	}
	if p := list(t, "pi", false); p.Accounts[0].Plan != "" || p.Accounts[0].Windows[0].Used != 12.3 {
		t.Fatal(p)
	}
}

func TestOmarchyRecords(t *testing.T) {
	s := sandbox(t)
	for _, d := range []string{"accounts", "usage"} {
		if err := os.MkdirAll(filepath.Join(s.state, d), 0700); err != nil {
			t.Fatal(err)
		}
	}
	save := func(d, p, b string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(s.state, d, p+".json"), []byte(b), 0600); err != nil {
			t.Fatal(err)
		}
	}
	save("accounts", "claude", `{"active":"work","accounts":[{"id":"main","label":"Main"},{"id":"work","label":"Work","email":"private@example.com","login":"hidden"}]}`)
	save("usage", "claude", fmt.Sprintf(`{"accounts":[{"id":"work","plan":"Max 5x","fetchedAt":%d,"limits":[{"title":"Session","percent":0.73}]}]}`, time.Now().UnixMilli()))
	save("usage", "copilot", fmt.Sprintf(`{"tierLabel":"Pro","limitsFetchedAt":%d,"limits":[{"label":"Monthly","percent":0.3}]}`, time.Now().UnixMilli()))
	p := list(t, "claude", false)
	if p.Active != "work" || p.Switchable || p.AutoSupported || len(p.Accounts) != 2 || p.Accounts[1].Windows[0].Used != 73 || p.Accounts[1].Stale {
		t.Fatal(p)
	}
	b, _ := json.Marshal(p)
	if strings.Contains(string(b), "private@") || strings.Contains(string(b), "hidden") {
		t.Fatal("returned Omarchy account internals")
	}
	if Change("auto", "claude", []string{"on"}) == nil {
		t.Fatal("changed Omarchy automatically")
	}
	if Change("use", "claude", []string{"next"}) == nil {
		t.Fatal("accepted indirect Omarchy commands")
	}
	if p := list(t, "copilot", false); p.Accounts[0].Plan != "Pro" || p.Accounts[0].Windows[0].Used != 30 {
		t.Fatal(p)
	}
}

func TestCancelledRefresh(t *testing.T) {
	sandbox(t)
	add(t, "codex", "work")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	v, err := List(ctx, true)
	if err != nil || len(v.Providers) != 1 {
		t.Fatal(err)
	}
	for _, a := range v.Providers[0].Accounts {
		if !a.Stale {
			t.Fatal("reported stale data as live")
		}
	}
}

func TestProfileHomesSurviveUninstallAndMissingSelectionFailsClosed(t *testing.T) {
	s := sandbox(t)
	path := add(t, "codex", "personal")
	if strings.HasPrefix(path, s.root) {
		t.Fatal("credential home inside Takt uninstall tree")
	}
	change(t, "remove", "codex", "personal")
	if _, err := Add("codex", "personal", "", ""); err == nil {
		t.Fatal("adopted existing files without --home")
	}
	if _, err := Add("codex", "personal", path, ""); err != nil {
		t.Fatal(err)
	}
	change(t, "use", "codex", "personal")
	if err := os.Rename(path, path+"-moved"); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply([]string{"codex"}); err == nil {
		t.Fatal("fell back to another account")
	}
}

func TestLauncherSafety(t *testing.T) {
	s := sandbox(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Add("agy", "work", "", exe); err != nil {
		t.Fatal(err)
	}
	change(t, "use", "agy", "work")
	pinned := filepath.Join(s.home, "custom", "agy")
	argv := []string{pinned}
	if id := apply(t, argv); id != "" || argv[0] != pinned {
		t.Fatal("replaced explicit binary")
	}
	own := filepath.Join(s.home, ".local", "share", "takt", "launchers", "agy", "agy"+filepath.Ext(exe))
	if err := os.MkdirAll(filepath.Dir(own), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(own, []byte("shim"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := Add("agy", "broken", "", own); err == nil {
		t.Fatal("registered Takt shim")
	}
}

func TestOmarchyLaunchWithoutDispatcher(t *testing.T) {
	for _, tc := range []struct {
		provider, active, seated, pin, explicit, expected, expectedHome string
	}{
		{"codex", "work", "", "-", "", "work", "work"},
		{"codex", "main", "", "-", "", "main", ""},
		{"codex", "work", "", "", "", "main", ""},
		{"codex", "main", "", "-", "work", "work", "work"},
		{"grok", "work", "", "-", "", "work", "work"},
		{"claude", "work", "work", "-", "", "work", ""},
		{"claude", "work", "main", "-", "", "work", "work"},
		{"claude", "main", "work", "-", "", "main", ".primary"},
	} {
		t.Run(tc.provider+"-"+tc.active+"-"+tc.seated, func(t *testing.T) {
			s := sandbox(t)
			a, _ := lookup(tc.provider)
			pin := "OMARCHY_AGENT_" + strings.ToUpper(a.id) + "_HOME"
			t.Setenv(pin, tc.pin)
			if tc.pin == "-" {
				if err := os.Unsetenv(pin); err != nil {
					t.Fatal(err)
				}
			}
			dir := filepath.Join(s.state, "accounts", a.id)
			for _, name := range []string{"work", ".primary"} {
				if err := os.MkdirAll(filepath.Join(dir, name), 0700); err != nil {
					t.Fatal(err)
				}
			}
			if tc.explicit != "" {
				t.Setenv(a.env, filepath.Join(dir, tc.explicit))
			}
			registry := map[string]any{"active": tc.active, "seated": tc.seated, "accounts": []map[string]any{
				{"id": "main", "primary": true}, {"id": "work", "home": filepath.Join(dir, "work")},
			}}
			if err := write(dir+".json", registry); err != nil {
				t.Fatal(err)
			}
			argv := []string{filepath.Join(s.home, "bin", a.id)}
			if got := apply(t, argv); got != tc.expected {
				t.Fatalf("profile %q, want %q", got, tc.expected)
			}
			want := tc.expectedHome
			if want != "" {
				want = filepath.Join(dir, want)
			}
			if got := os.Getenv(a.env); got != want {
				t.Fatalf("profile directory %q, want %q", got, want)
			}
			if got, ok := os.LookupEnv(pin); !ok || got != want {
				t.Fatal("failed to pin dispatcher account")
			}
		})
	}
}

func TestOldReadingDiffersFromStaleSource(t *testing.T) {
	now := time.Now()
	c := cache{Usage: Usage{Updated: stamp(now.Add(-15 * time.Minute)), Windows: []Window{{Name: "Weekly", Used: 12}}}}
	got := c.account("primary", "Primary", now)
	if !got.Stale || got.Warning != "" {
		t.Fatal(got)
	}
	c.Failed = true
	if got := c.account("primary", "Primary", now); !got.Stale || got.Warning != "Latest usage unavailable. Showing saved limits." {
		t.Fatal(got)
	}
	c.Windows[0].Reset = stamp(now.Add(-time.Hour))
	if got := c.account("primary", "Primary", now); !strings.Contains(got.Warning, "Reset passed") {
		t.Fatal(got)
	}
}

func TestOmarchyLoginStatus(t *testing.T) {
	for status, want := range map[string]bool{
		"Sign-in expired": true, "Waiting for auth": false,
		"Limits paused": false, "": false, "Network error": false,
	} {
		var r usageRecord
		if err := json.Unmarshal([]byte(fmt.Sprintf(`{"usageStatusText":%q}`, status)), &r); err != nil {
			t.Fatal(err)
		}
		if r.needsLogin() != want {
			t.Errorf("unexpected login prompt for %q", status)
		}
	}
}

func TestDeviceLogin(t *testing.T) {
	if os.PathSeparator != '/' {
		t.Skip("Omarchy shell helpers")
	}
	s := sandbox(t)
	dir := filepath.Join(s.state, "accounts")
	work := filepath.Join(dir, "codex", "work")
	if err := os.MkdirAll(work, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, "codex.json"), fmt.Sprintf(`{"active":"main","accounts":[{"id":"main","primary":true},{"id":"work","home":%q}]}`, work))
	t.Setenv("CODEX_HOME", "wrong")
	t.Setenv("OMARCHY_AGENT_CODEX_HOME", "wrong")
	t.Setenv("EXPECTED", work)
	write(filepath.Join(s.home, "codex"), `#!/bin/sh
[ "$*" = "login --device-auth" ] && [ "$CODEX_HOME" = "$EXPECTED" ] && [ "$OMARCHY_AGENT_CODEX_HOME" = "$EXPECTED" ] && [ -z "$FAIL" ]`)
	write(filepath.Join(s.home, "omarchy-agent-usage-update"), `#!/bin/sh
[ "$*" = "--force codex" ] && echo refreshed >> "$HOME/result"`)
	t.Setenv("FAIL", "")
	if err := DeviceLogin("codex", "work"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAIL", "1")
	if DeviceLogin("codex", "work") == nil || DeviceLogin("codex", "unknown") == nil || DeviceLogin("claude", "work") == nil {
		t.Fatal("unexpected login success")
	}
	if got, _ := os.ReadFile(filepath.Join(s.home, "result")); string(got) != "refreshed\n" {
		t.Fatal("expected one refresh after successful login")
	}
}
