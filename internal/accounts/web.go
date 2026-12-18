package accounts

import (
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

// The coordinator may run as a service user. Keep profiles and login
// terminals in a separate, authenticated process owned by the desktop user.
const webAddr = "127.0.0.1:7745"

//go:embed web.html
var accountPage []byte

func ServeWeb() error {
	s, err := open()
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp4", webAddr)
	if err != nil {
		return err
	}
	defer ln.Close()
	if err = os.MkdirAll(s.root, 0700); err != nil {
		return err
	}
	key := rand.Text()
	path := filepath.Join(s.root, "web.html")
	f, err := os.CreateTemp(s.root, ".web-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = fmt.Fprintf(f, `<!doctype html><meta name="referrer" content="no-referrer"><script>location.replace("http://%s/#%s")</script>`, webAddr, key)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return err
	}
	defer os.Remove(path)
	fmt.Println("Open this private file in your browser:", path)
	srv := http.Server{Handler: webHandler(key), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second}
	return srv.Serve(ln)
}

func webHandler(key string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.Host != webAddr {
			http.Error(w, "invalid host", 403)
			return
		}
		if r.URL.Path == "/" && r.Method == "GET" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(accountPage)
			return
		}
		if r.Method != "POST" || r.Header.Get("Origin") != "http://"+webAddr || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Takt-Accounts")), []byte(key)) != 1 {
			http.Error(w, "Open the private web.html file created by takt accounts web.", 403)
			return
		}
		if r.URL.Path == "/list" {
			snapshot, err := List(r.Context(), false)
			if err != nil {
				http.Error(w, "Check takt accounts on this computer.", 503)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(snapshot)
			return
		}
		var q struct{ Action, Provider, ID string }
		if r.URL.Path != "/change" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&q) != nil {
			http.Error(w, "Invalid request", 400)
			return
		}
		if err := webAction(q.Action, q.Provider, q.ID); err != nil {
			http.Error(w, "Could not start this action. Check the profile and terminal on this computer.", 409)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func webAction(action, providerID, id string) error {
	if action == "skip-permissions" {
		return SetSkip(providerID, id)
	}
	a, ok := lookup(providerID)
	if !ok || a.id != providerID || !validID.MatchString(id) {
		return errors.New("invalid account")
	}
	switch action {
	case "use", "auto":
		return Change(action, providerID, []string{id})
	case "add", "login", "remove":
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		args := []string{exe, "accounts", "manage", action, a.id}
		if action != "add" {
			args = append(args, id)
		}
		cmd := managementTerminal(runtime.GOOS, args)
		if err = cmd.Start(); err != nil {
			return err
		}
		go cmd.Wait()
		return nil
	}
	return errors.New("invalid action")
}

// Pass only the executable and validated account arguments. Terminal.app
// accepts a shell command, so quote every item inside the fixed script.
func managementTerminal(platform string, argv []string) *exec.Cmd {
	switch platform {
	case "darwin":
		const script = `on run argv
set lineText to ""
repeat with arg in argv
set lineText to lineText & quoted form of (contents of arg) & " "
end repeat
tell application "Terminal"
activate
do script lineText
end tell
end run`
		return exec.Command("/usr/bin/osascript", append([]string{"-e", script, "--"}, argv...)...)
	case "windows":
		return exec.Command("wt.exe", append([]string{"new-tab"}, argv...)...)
	default:
		return exec.Command("xdg-terminal-exec", append([]string{"-e"}, argv...)...)
	}
}
