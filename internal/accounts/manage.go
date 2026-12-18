package accounts

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

// Only fixed commands, in an interactive terminal on the selected host.
// Neither the dashboard nor the mod receives any provider output.
var signIns = map[string][]string{
	"claude": {"claude", "auth", "login"}, "codex": {"codex", "login", "--device-auth"},
	"grok": {"grok", "login", "--device-auth"}, "agy": {"agy", "acp", "--login"},
	"copilot": {"copilot", "login"}, "cursor": {"cursor-agent", "login"},
	"opencode": {"opencode", "auth", "login", "opencode", "--method", "device"},
	"amp":      {"amp", "login"}, "pi": {"pi"},
}

// signOuts are the agents' own sign-out commands, for the primary profile.
var signOuts = map[string][]string{
	"claude": {"claude", "auth", "logout"}, "codex": {"codex", "logout"}, "grok": {"grok", "logout"},
	"cursor": {"cursor-agent", "logout"}, "opencode": {"opencode", "auth", "logout"}, "copilot": {"copilot", "-i", "/logout"},
}

func DeviceLogin(providerID, id string) error {
	if providerID != "codex" && providerID != "grok" {
		return errors.New("device login requires Codex or Grok")
	}
	return Manage("login", providerID, id)
}

// interactive runs a sign-in or account command in this terminal. The person
// may be at another computer, looking at this terminal through Herdr or SSH,
// so the command must not open a browser here: they would never see it.
// Takt stands in as the browser and prints the link, which they open where
// they sit, and the provider's own prompt takes the code they paste back.
func interactive(argv []string, env ...string) error {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = append(os.Environ(), env...)
	if runtime.GOOS != "windows" {
		if dir, err := os.MkdirTemp("", "takt-link-"); err == nil {
			defer os.RemoveAll(dir)
			link := filepath.Join(dir, "open-link")
			if os.WriteFile(link, []byte(linkPrinter), 0700) == nil {
				// Without a display, agents that ignore BROWSER fall back to
				// printing their link too.
				cmd.Env = slices.DeleteFunc(cmd.Env, func(kv string) bool {
					key, _, _ := strings.Cut(kv, "=")
					return key == "BROWSER" || key == "DISPLAY" || key == "WAYLAND_DISPLAY"
				})
				cmd.Env = append(cmd.Env, "BROWSER="+link)
				// Omarchy's account helper opens a private window through its
				// own launcher whatever BROWSER says, so that name prints too.
				if os.Symlink(link, filepath.Join(dir, "omarchy-launch-browser")) == nil {
					for i, kv := range cmd.Env {
						if path, ok := strings.CutPrefix(kv, "PATH="); ok {
							cmd.Env[i] = "PATH=" + dir + string(os.PathListSeparator) + path
						}
					}
				}
			}
		}
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

// linkPrinter stands in for the browser. A link that comes back to this
// computer (a localhost callback) cannot finish in a browser elsewhere, so
// for those it points at the link and code prompt the agent prints itself.
const linkPrinter = `#!/bin/sh
for url; do :; done
case "$url" in
*localhost*|*127.0.0.1*)
  printf '\nNo browser opens on this computer. Open the link printed here in your own browser, then paste the code it gives you.\n\n' ;;
*)
  printf '\nOpen this link in the browser on the computer you are sitting at:\n\n  %s\n\n' "$url" ;;
esac
`

func refreshLogin(a agent) error {
	if _, err := exec.LookPath("omarchy-agent-usage-update"); err != nil {
		return nil
	}
	fmt.Println("Refreshing usage…")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if exec.CommandContext(ctx, "omarchy-agent-usage-update", "--force", a.id).Run() != nil {
		return errors.New("signed in, but could not refresh usage yet")
	}
	return nil
}

// Manage runs on the account owner's machine, never in the coordinator.
func Manage(action, providerID, id string) error {
	a, ok := lookup(providerID)
	if !ok || a.id != providerID {
		return errors.New("unknown provider")
	}
	s, err := open()
	if err != nil {
		return err
	}
	reg, managed := s.omarchyProfiles(a)
	multi := a.id == "claude" || a.id == "grok" || a.id == "codex"
	_, helperErr := exec.LookPath("omarchy-agent-account-add")
	input := bufio.NewReader(os.Stdin)
	if action == "add" {
		r, err := s.load(a)
		if err != nil {
			return err
		}
		if managed || (multi && helperErr == nil && len(r.Profiles) == 1) {
			return interactive([]string{"omarchy-agent-account-add", a.id})
		}
		if a.env == "" {
			return errors.New("this provider needs a dedicated launcher for a second profile")
		}
		fmt.Print("New profile name > ")
		line, err := input.ReadString('\n')
		if err != nil {
			return err
		}
		id = strings.TrimSpace(line)
		if _, err := Add(a.id, id, "", ""); err != nil {
			return err
		}
		return Manage("login", a.id, id)
	}
	if !validID.MatchString(id) || id == "next" {
		return errors.New("invalid profile")
	}
	var home string
	if managed {
		found := false
		for _, p := range reg.Accounts {
			if p.ID == id {
				found = true
				if action == "login" && a.id == "claude" && mismatchedLabel(p.Label, p.Email) {
					fmt.Println("This profile’s label differs from its saved Claude login.")
					fmt.Print("Type add for a different login, or renew to keep the saved login > ")
					line, err := input.ReadString('\n')
					if err != nil {
						return err
					}
					switch strings.TrimSpace(line) {
					case "add":
						return Manage("add", a.id, "")
					case "renew":
					default:
						return errors.New("sign-in cancelled")
					}
				}
				home = p.Home
				if p.Primary {
					home = s.homeFor(a, profile{})
				}
				break
			}
		}
		if !found {
			return errors.New("unknown Omarchy profile")
		}
	} else {
		p, err := s.profile(a, id)
		if err != nil {
			return err
		}
		if p.Bin != "" && action == "login" {
			return errors.New("sign in through your custom launcher")
		}
		home = s.homeFor(a, p)
	}
	switch action {
	case "remove":
		// Any profile can go, the selected one and the last one included. An
		// added profile is unregistered and its files stay. The primary one
		// is the agent's own sign-in here, so removing it signs the agent out.
		sole := ""
		if !managed && id == "primary" && helperErr == nil {
			sole = s.omarchySole(a)
		}
		out := signOuts[a.id]
		switch {
		case managed || sole != "":
			fmt.Printf("Remove %s profile %s? Omarchy will delete its saved login. ", a.name, id)
		case id != "primary":
			fmt.Printf("Remove %s profile %s? Its files will stay on disk. ", a.name, id)
		case len(out) == 0:
			return fmt.Errorf("%s has no sign-out command: sign out inside %s", a.name, a.name)
		default:
			fmt.Printf("Sign %s out on this computer? ", a.name)
		}
		fmt.Print("Type the profile ID to confirm > ")
		line, err := input.ReadString('\n')
		if err != nil || strings.TrimSpace(line) != id {
			return errors.New("removal cancelled")
		}
		switch {
		case managed:
			return interactive([]string{"omarchy-agent-account-remove", "--yes", "--agent", a.id, id})
		case sole != "":
			err = interactive([]string{"omarchy-agent-account-remove", "--yes", "--agent", a.id, sole})
		case id != "primary":
			if r, err := s.load(a); err == nil && r.Active == id {
				if err := Change("use", a.id, []string{"primary"}); err != nil {
					return err
				}
			}
			return Change("remove", a.id, []string{id})
		default:
			err = interactive(out)
		}
		if err != nil {
			return err
		}
		if err := os.Remove(s.cachePath(a, id)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	case "login":
		if managed && a.id == "claude" {
			if err := interactive([]string{"omarchy-agent-account-add", "--reauth", id, a.id}); err != nil {
				return err
			}
		} else {
			argv := signIns[a.id]
			if len(argv) == 0 {
				return errors.New("no sign-in command")
			}
			var env []string
			if a.env != "" {
				if managed || id != "primary" {
					if info, err := os.Stat(home); !filepath.IsAbs(home) || err != nil || !info.IsDir() {
						return errors.New("missing profile directory")
					}
				}
				if id == "primary" && !managed && a.id == "claude" {
					// The implicit Claude home also selects ~/.claude.json.
					cmd := exec.Command(argv[0], argv[1:]...)
					for _, kv := range os.Environ() {
						if !strings.HasPrefix(kv, "CLAUDE_CONFIG_DIR=") && !strings.HasPrefix(kv, "OMARCHY_AGENT_CLAUDE_HOME=") {
							cmd.Env = append(cmd.Env, kv)
						}
					}
					cmd.Env = append(cmd.Env, "OMARCHY_AGENT_CLAUDE_HOME=")
					cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
					if err := cmd.Run(); err != nil {
						return err
					}
					return refreshLogin(a)
				}
				env = append(env, a.env+"="+home, "OMARCHY_AGENT_"+strings.ToUpper(a.id)+"_HOME="+home)
			}
			if a.id == "pi" {
				fmt.Println("Use /login in Pi, then exit to refresh usage.")
			}
			if err := interactive(argv, env...); err != nil {
				return err
			}
		}
		return refreshLogin(a)
	}
	return errors.New("unknown account action")
}
