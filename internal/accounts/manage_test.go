package accounts

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestOmarchySwitchPolicy(t *testing.T) {
	if os.PathSeparator != '/' {
		t.Skip("Omarchy shell helpers")
	}
	s := sandbox(t)
	for _, dir := range []string{"accounts", "usage"} {
		if err := os.MkdirAll(filepath.Join(s.state, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(s.home, "omarchy-agent-account-use"), "#!/bin/sh\necho \"$*\" >> \"$HOME/result\"\n")
	reg := func(second string) {
		write(filepath.Join(s.state, "accounts", "claude.json"), fmt.Sprintf(`{"active":"main","accounts":[{"id":"main","accountId":"first"},{"id":"work","accountId":%q}]}`, second))
	}
	reset := stamp(time.Now().Add(time.Hour))
	now := time.Now().UnixMilli()
	write(filepath.Join(s.state, "usage", "claude.json"), fmt.Sprintf(`{"accounts":[{"id":"main","fetchedAt":%d,"limits":[{"label":"Weekly (7-day)","percent":1,"resetsAt":%q}]},{"id":"work","fetchedAt":%d,"limits":[{"label":"Weekly (7-day)","percent":0,"resetsAt":%q}]}]}`, now, reset, now, reset))
	reg("first")
	if list(t, "claude", false).Auto {
		t.Fatal("enabled by default")
	}
	change(t, "auto", "claude", "on")
	v := list(t, "claude", false)
	if !v.Auto || v.choose() != "main" || v.Accounts[1].Warning == "" {
		t.Fatal("duplicate profile eligible")
	}
	reg("second")
	list(t, "claude", false)
	change(t, "auto", "claude", "off")
	list(t, "claude", false)
	if got, _ := os.ReadFile(filepath.Join(s.home, "result")); string(got) != "claude work\n" {
		t.Fatal("expected exactly one switch")
	}
}

func TestWebAccountAccess(t *testing.T) {
	sandbox(t)
	for _, tc := range []struct {
		host, origin, key string
		status            int
	}{
		{webAddr, "http://" + webAddr, "test", 200},
		{"other", "http://" + webAddr, "test", 403},
		{webAddr, "https://other.invalid", "test", 403},
		{webAddr, "http://" + webAddr, "", 403},
	} {
		r := httptest.NewRequest("POST", "http://"+tc.host+"/list", nil)
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("X-Takt-Accounts", tc.key)
		w := httptest.NewRecorder()
		webHandler("test").ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("status %d", w.Code)
		}
	}
	for _, args := range [][]string{{"add", "--help", "new"}, {"remove", "claude", "--yes"}, {"exec", "claude", "primary"}, {"use", "claude", "a/b"}} {
		if webAction(args[0], args[1], args[2]) == nil {
			t.Fatal(strings.Join(args, " "))
		}
	}
}

func TestManageOmarchyConfirmation(t *testing.T) {
	if os.PathSeparator != '/' {
		t.Skip("Omarchy shell helpers")
	}
	s := sandbox(t)
	root := filepath.Join(s.state, "accounts")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "claude.json"), []byte(`{"active":"main","accounts":[{"id":"main","primary":true},{"id":"work"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"add", "remove"} {
		if err := os.WriteFile(filepath.Join(s.home, "omarchy-agent-account-"+name), []byte("#!/bin/sh\necho \""+name+" $*\" >> \"$HOME/result\"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	old := os.Stdin
	t.Cleanup(func() { os.Stdin = old })
	run := func(id, answer string) error {
		t.Helper()
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		os.Stdin = r
		if _, err := w.WriteString(answer + "\n"); err != nil {
			t.Fatal(err)
		}
		w.Close()
		return Manage("remove", "claude", id)
	}
	if err := Manage("add", "claude", ""); err != nil {
		t.Fatal(err)
	}
	if run("work", "other") == nil || run("missing", "missing") == nil {
		t.Fatal("unconfirmed deletion")
	}
	// The selected profile can go too: Omarchy hands its sessions on.
	for _, id := range []string{"work", "main"} {
		if err := run(id, id); err != nil {
			t.Fatal(err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(s.home, "result")); string(b) != "add claude\nremove --yes --agent claude work\nremove --yes --agent claude main\n" {
		t.Fatalf("wrong helper arguments: %q", b)
	}
}

// Any profile can be removed. A selected added profile hands over to the
// primary one first, and removing the primary signs the agent out.
func TestRemoveTheSelectedAndTheLastProfile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in agent is a shell script")
	}
	s := sandbox(t)
	if err := os.WriteFile(filepath.Join(s.home, "grok"), []byte("#!/bin/sh\necho \"grok $*\" >> \"$HOME/result\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	add(t, "grok", "work")
	change(t, "use", "grok", "work")
	old := os.Stdin
	t.Cleanup(func() { os.Stdin = old })
	remove := func(id string) error {
		t.Helper()
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		os.Stdin = r
		w.WriteString(id + "\n")
		w.Close()
		return Manage("remove", "grok", id)
	}
	if err := remove("work"); err != nil {
		t.Fatal(err)
	}
	if p := list(t, "grok", false); p.Active != "primary" || len(p.Accounts) != 1 {
		t.Fatalf("%+v", p)
	}
	if err := os.WriteFile(s.cachePath(agents[6], "primary"), []byte(`{}`), 0600); err != nil || agents[6].id != "grok" {
		t.Fatal(err, agents[6].id)
	}
	if err := remove("primary"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(s.home, "result")); !strings.HasSuffix(string(b), "grok logout\n") {
		t.Fatalf("did not sign out: %q", b)
	}
	if _, err := os.Stat(s.cachePath(agents[6], "primary")); !os.IsNotExist(err) {
		t.Fatal("kept the signed-out profile's reading")
	}
	// An agent with no sign-out command says where to do it.
	if err := Manage("remove", "pi", "primary"); err == nil || !strings.Contains(err.Error(), "sign out inside Pi") {
		t.Fatal(err)
	}
}

func TestStaleClaudeLabelKeepsIdentityPrivate(t *testing.T) {
	s := sandbox(t)
	dir := filepath.Join(s.state, "accounts")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "claude.json"), []byte(`{"active":"main","accounts":[{"id":"main","label":"old@example.invalid","email":"actual@example.invalid","primary":true},{"id":"work","label":"Work"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	v := list(t, "claude", false)
	b, err := json.Marshal(v)
	if err != nil || strings.Contains(string(b), "@") || !strings.Contains(v.Accounts[0].Warning, "Add account") || v.Accounts[0].Reauth {
		t.Fatal("incorrect mismatch guidance or private data")
	}
}

func TestSingleProfileExpiry(t *testing.T) {
	s := sandbox(t)
	dir := filepath.Join(s.state, "usage")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, provider := range []string{"grok", "cursor", "copilot", "opencode"} {
		for status, want := range map[string]bool{"Sign-in expired": true, "Waiting for auth": false, "Limits paused": false, "": false} {
			data := fmt.Sprintf(`{"fetchedAt":%d,"usageStatusText":%q,"limits":[{"label":"Weekly","percent":0}]}`, time.Now().UnixMilli(), status)
			if err := os.WriteFile(filepath.Join(dir, provider+".json"), []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			if list(t, provider, false).Accounts[0].Reauth != want {
				t.Fatalf("%s %q", provider, status)
			}
		}
	}
}

func TestManagementTerminalArguments(t *testing.T) {
	for _, platform := range []string{"windows", "darwin", "linux"} {
		args := []string{"/test path/it's takt", "accounts", "manage", "login", "codex", "work"}
		cmd := managementTerminal(platform, args)
		for i, arg := range args {
			if cmd.Args[len(cmd.Args)-len(args)+i] != arg {
				t.Fatalf("%s changed argument %d", platform, i)
			}
		}
	}
}

// A sign-in is often driven from another computer, so nothing may open a
// browser on this one: the link is printed for the person to open there.
func TestSignInPrintsItsLinkInsteadOfOpeningABrowser(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("BROWSER is a Unix convention")
	}
	sandbox(t)
	t.Setenv("DISPLAY", ":0")
	t.Setenv("WAYLAND_DISPLAY", "wayland-1")
	t.Setenv("BROWSER", "/usr/bin/firefox")
	out := filepath.Join(t.TempDir(), "out")
	// The stand-in provider opens its link the way xdg-open would.
	// It also tries a link that comes back to this computer, and Omarchy's
	// launcher, which its account helper calls whatever BROWSER says.
	script := `"$BROWSER" https://example.test/login?code=1 > "$OUT"; echo "display=$DISPLAY$WAYLAND_DISPLAY" >> "$OUT"
"$BROWSER" 'https://example.test/authorize?redirect_uri=http%3A%2F%2Flocalhost%3A4000' >> "$OUT"
omarchy-launch-browser --private https://example.test/private >> "$OUT"`
	if err := interactive([]string{"/bin/sh", "-c", script}, "OUT="+out); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(out)
	if got := string(b); !strings.Contains(got, "  https://example.test/login?code=1\n") || !strings.Contains(got, "display=\n") ||
		strings.Contains(got, "localhost") || !strings.Contains(got, "paste the code") || !strings.Contains(got, "  https://example.test/private\n") {
		t.Fatalf("%q", got)
	}
}
