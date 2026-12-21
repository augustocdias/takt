// Package accounts selects local agent profiles and reports subscription
// usage. Authentication stays with the provider's CLI on the agent machine.
// Nothing in this package uses Takt's coordinator, workers or job secrets.
package accounts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"takt.now/takt/internal/filelock"
)

type Snapshot struct {
	Permissions []Permission `json:"permissions,omitempty"`
	Providers   []Provider   `json:"providers"`
}

type Provider struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Active        string    `json:"active"`
	Auto          bool      `json:"auto"`
	Switchable    bool      `json:"switchable"`
	AutoSupported bool      `json:"auto_supported"`
	Impact        string    `json:"impact"`
	Accounts      []Account `json:"accounts"`
}

// Account is the public view. Never serialize the profile, its paths, raw
// responses, CLI errors, sign-in identity or subprocess environment to clients.
type Account struct {
	identity string
	ID       string `json:"id"`
	Name     string `json:"name"`
	Usage
	Warning string `json:"warning,omitempty"`
	Stale   bool   `json:"stale"`
	Reauth  bool   `json:"reauth,omitempty"`
	// SignedIn: the agent has a sign-in on this machine, measured or not.
	SignedIn bool `json:"signed_in,omitempty"`
}

// signInFile names the file an agent keeps its sign-in in, inside its home.
// Takt only looks at whether it is there, to list an agent that is signed
// in but reports no limits.
var signInFile = map[string]string{"claude": ".credentials.json", "codex": "auth.json", "grok": "auth.json", "pi": "auth.json", "opencode": "auth.json"}

func (s store) signedIn(a agent, p profile) bool {
	if signInFile[a.id] == "" || p.Bin != "" {
		return false
	}
	info, err := os.Stat(filepath.Join(s.homeFor(a, p), signInFile[a.id]))
	return err == nil && info.Mode().IsRegular() && info.Size() > 2
}

type Usage struct {
	Credits *float64 `json:"credits,omitempty"`
	Plan    string   `json:"plan,omitempty"`
	Windows []Window `json:"windows"`
	Updated string   `json:"updated,omitempty"`
}

type Window struct {
	Name  string  `json:"name"`
	Used  float64 `json:"used"`            // percent, 0 to 100
	Reset string  `json:"reset,omitempty"` // RFC3339
}

// Zero is a valid percentage. A missing or null field is unknown and
// cannot make an account eligible for an automatic switch.
func (w *Window) UnmarshalJSON(data []byte) error {
	var fields struct {
		Name, Reset string
		Used        *float64
	}
	if json.Unmarshal(data, &fields) != nil || fields.Used == nil {
		return errors.New("expected a usage percentage")
	}
	*w = Window{fields.Name, *fields.Used, fields.Reset}
	return nil
}

type agent struct {
	id, name, env, dir string
}

var agents = []agent{
	{"claude", "Claude Code", "CLAUDE_CONFIG_DIR", ".claude"},
	{"codex", "Codex", "CODEX_HOME", ".codex"},
	{"agy", "Antigravity", "", ".gemini/antigravity-cli"},
	{"pi", "Pi", "PI_CODING_AGENT_DIR", ".pi/agent"},
	{"opencode", "OpenCode", "", ".local/share/opencode"},
	{"copilot", "Copilot", "COPILOT_HOME", ".copilot"},
	{"grok", "Grok", "GROK_HOME", ".grok"},
	{"cursor", "Cursor", "", ".cursor"},
	{"amp", "Amp", "", ".config/amp"},
}

func lookup(name string) (agent, bool) {
	name = strings.TrimSuffix(strings.ToLower(filepath.Base(name)), ".exe")
	switch name {
	case "agent", "cursor-agent":
		name = "cursor"
	case "antigravity":
		name = "agy"
	}
	for _, a := range agents {
		if a.id == name {
			return a, true
		}
	}
	return agent{}, false
}

// profile points at a native configuration directory or a user-supplied
// launcher. A launcher lets providers tied to an OS keychain use a separate
// identity without Takt handling the keychain or impersonating a login.
type profile struct {
	ID string `json:"id"`
	// Label is the name the panel shows, when the person gave one. Commands
	// and files keep using ID, so a rename never moves a profile.
	Label string `json:"label,omitempty"`
	Home  string `json:"home,omitempty"`
	Bin   string `json:"bin,omitempty"`
}

type registry struct {
	Active      string    `json:"active"`
	Auto        bool      `json:"auto"`
	OmarchyAuto bool      `json:"omarchy_auto,omitempty"`
	Profiles    []profile `json:"profiles"`
}

var validID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,47}$`)

func (r registry) index(id string) int {
	return slices.IndexFunc(r.Profiles, func(p profile) bool { return p.ID == id })
}

func (r registry) validate(a agent) error {
	seen := map[string]bool{}
	for _, p := range r.Profiles {
		key := strings.ToLower(p.ID)
		validHome := p.Home != "" && a.env != "" && filepath.IsAbs(p.Home) && !strings.ContainsRune(p.Home, 0)
		validBin := p.Bin != "" && filepath.IsAbs(p.Bin) && !strings.ContainsRune(p.Bin, 0)
		validSource := validHome && p.Bin == "" || validBin && p.Home == ""
		if p.ID == "primary" {
			validSource = p.Home == "" && p.Bin == ""
		}
		if !validID.MatchString(p.ID) || seen[key] || !validSource {
			return errors.New("invalid or duplicate account profile")
		}
		seen[key] = true
	}
	if r.index("primary") < 0 || r.index(r.Active) < 0 {
		return errors.New("missing primary or active profile")
	}
	return nil
}

// Always use per-user paths, even with a machine-wide install.
type store struct{ root, home, state string }

func open() (store, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return store{}, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return store{}, err
	}
	if !filepath.IsAbs(dir) || !filepath.IsAbs(home) {
		return store{}, errors.New("account settings require an absolute user configuration and home directory")
	}
	state := os.Getenv("XDG_STATE_HOME")
	if !filepath.IsAbs(state) {
		state = filepath.Join(home, ".local", "state")
	}
	return store{filepath.Join(dir, "takt", "accounts"), home, filepath.Join(state, "omarchy", "agents")}, nil
}

func (s store) dir(a agent) string { return filepath.Join(s.root, a.id) }

func read(path string, v any) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 2<<20))
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func write(path string, v any) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".new-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(v)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (s store) load(a agent) (registry, error) {
	var r registry
	path := filepath.Join(s.dir(a), "profiles.json")
	err := read(path, &r)
	if errors.Is(err, os.ErrNotExist) {
		return registry{Active: "primary", Profiles: []profile{{ID: "primary"}}}, nil
	}
	if err != nil || r.validate(a) != nil {
		return registry{}, fmt.Errorf("cannot read account profiles in %s, check the file before retrying", path)
	}
	return r, nil
}

func (s store) edit(a agent, fn func(*registry) error) error {
	dir := s.dir(a)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	unlock, err := filelock.Lock(filepath.Join(dir, ".lock"))
	if err != nil {
		return err
	}
	defer unlock()
	r, err := s.load(a)
	if err != nil {
		return err
	}
	if err = fn(&r); err != nil {
		return err
	}
	if err = r.validate(a); err != nil {
		return err
	}
	return write(filepath.Join(dir, "profiles.json"), r)
}

func provider(id string) (agent, error) {
	a, ok := lookup(id)
	if !ok || a.id != id {
		return agent{}, errors.New("choose claude, codex, agy, pi, opencode, copilot, grok, cursor or amp")
	}
	return a, nil
}

// Add registers an existing profile or prepares an empty private home. It
// never copies sign-ins, transcripts, hooks, project trust or provider keys.
func Add(providerID, id, home, bin string) (string, error) {
	a, err := provider(providerID)
	if err != nil {
		return "", err
	}
	if !validID.MatchString(id) || strings.EqualFold(id, "primary") {
		return "", errors.New("choose an account name of 1 to 48 letters, digits, underscores or dashes, starting with a letter or digit, other than primary")
	}
	s, err := open()
	if err != nil {
		return "", err
	}
	p := profile{ID: id, Home: home, Bin: bin}
	if bin != "" {
		if home != "" || !filepath.IsAbs(bin) {
			return "", errors.New("give one absolute launcher path with --bin, without --home")
		}
		if err := s.checkLauncher(bin); err != nil {
			return "", err
		}
	} else {
		if a.env == "" {
			return "", fmt.Errorf("%s has no isolated profile directory here, use --bin with an account-specific launcher", a.name)
		}
		if home == "" {
			// Uninstall owns Takt's config and cache. Keep sign-ins and
			// conversation history outside both.
			p.Home = filepath.Join(s.home, ".agent-profiles", a.id, id)
		} else if !filepath.IsAbs(home) {
			return "", errors.New("--home requires an absolute path")
		}
	}
	err = s.edit(a, func(r *registry) error {
		if _, found := s.omarchy(a); found {
			return errors.New("manage existing Omarchy accounts with omarchy agent account")
		}
		for _, x := range r.Profiles {
			if strings.EqualFold(x.ID, id) {
				return errors.New("that account already exists")
			}
			if x.Bin == p.Bin && x.Home == p.Home {
				return errors.New("that profile is already registered")
			}
		}
		if p.Home != "" {
			if home == "" {
				if err := os.MkdirAll(filepath.Dir(p.Home), 0700); err != nil {
					return err
				}
				if err := os.Mkdir(p.Home, 0700); err != nil {
					if errors.Is(err, os.ErrExist) {
						return errors.New("that profile directory already exists, use --home to select it explicitly")
					}
					return err
				}
			}
			fi, err := os.Stat(p.Home)
			if err != nil || !fi.IsDir() {
				return errors.New("account home must be an existing directory")
			}
			for _, x := range r.Profiles {
				if x.Bin != "" {
					continue
				}
				if other, err := os.Stat(s.homeFor(a, x)); err == nil && os.SameFile(fi, other) {
					return errors.New("that account home is already registered")
				}
			}
		}
		r.Profiles = append(r.Profiles, p)
		return nil
	})
	return p.Home, err
}

// Don't let an account launcher call Takt's PATH shim recursively. Check
// again at launch in case a symlink was changed after registration.
func (s store) checkLauncher(path string) error {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return errors.New("account launcher missing")
	}
	if _, err := exec.LookPath(resolved); err != nil {
		return errors.New("account launcher is not executable")
	}
	dir := filepath.Join(s.home, ".local", "share", "takt", "launchers")
	if actual, err := filepath.EvalSymlinks(dir); err == nil {
		dir = actual
	}
	if rel, err := filepath.Rel(dir, resolved); err == nil && filepath.IsLocal(rel) {
		return errors.New("account launchers cannot point to Takt's own shims")
	}
	return nil
}

func (s store) homeFor(a agent, p profile) string {
	if p.Home != "" {
		return p.Home
	}
	return filepath.Join(s.home, filepath.FromSlash(a.dir))
}

// name is what a profile is shown as: its label, or its ID without one.
func (p profile) name() string {
	if l := display(p.Label); l != "" {
		return l
	}
	return p.ID
}

// Rename gives an account a new display name and returns the ID it answers
// to afterwards. Takt's own profiles keep their ID. Omarchy names its
// accounts itself, and derives a new ID from the new name.
func Rename(providerID, id, name string) (string, error) {
	a, err := provider(providerID)
	if err != nil {
		return "", err
	}
	name = strings.Join(strings.Fields(name), " ")
	if display(name) == "" {
		return "", errors.New("use 1 to 48 letters, digits, spaces or . _ + ( ) / - for the name")
	}
	s, err := open()
	if err != nil {
		return "", err
	}
	if om, ok := s.omarchy(a); ok {
		return om.rename(s.home, id, name)
	}
	err = s.edit(a, func(r *registry) error {
		i := r.index(id)
		if i < 0 {
			return errors.New("unknown account")
		}
		for k, p := range r.Profiles {
			if k != i && (strings.EqualFold(p.ID, name) || strings.EqualFold(p.Label, name)) {
				return errors.New("another account already has that name")
			}
		}
		r.Profiles[i].Label = name
		if name == id {
			r.Profiles[i].Label = ""
		}
		return nil
	})
	return id, err
}

func Change(action, providerID string, args []string) error {
	a, err := provider(providerID)
	if err != nil {
		return err
	}
	if len(args) == 0 || (action != "order" && len(args) != 1) {
		return errors.New("specify an account or setting")
	}
	s, err := open()
	if err != nil {
		return err
	}
	if om, ok := s.omarchy(a); ok {
		if action == "auto" {
			if !om.AutoSupported || (args[0] != "on" && args[0] != "off") {
				return errors.New("choose on or off for a switchable provider")
			}
			return s.edit(a, func(r *registry) error { r.OmarchyAuto = args[0] == "on"; return nil })
		}
		if action != "use" {
			return errors.New("manage existing Omarchy accounts with omarchy agent account")
		}
		return om.switchTo(s.home, args[0])
	}
	return s.edit(a, func(r *registry) error {
		id := args[0]
		i := r.index(id)
		switch action {
		case "auto":
			if id != "on" && id != "off" {
				return errors.New("choose on or off")
			}
			if id == "on" && len(r.Profiles) < 2 {
				return errors.New("add a second profile first")
			}
			r.Auto = id == "on"
		case "use":
			if i < 0 {
				return errors.New("unknown account")
			}
			r.Active = id
		case "remove":
			if i < 0 || id == "primary" || id == r.Active {
				return errors.New("only inactive, added profiles can be unregistered")
			}
			if err := os.Remove(s.cachePath(a, id)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			r.Profiles = slices.Delete(r.Profiles, i, i+1)
			if len(r.Profiles) == 1 {
				r.Auto = false
			}
		case "order":
			if len(args) != len(r.Profiles) {
				return errors.New("include every account, including primary, exactly once")
			}
			var ordered []profile
			for _, key := range args {
				k := r.index(key)
				if k < 0 {
					return errors.New("unknown account in order")
				}
				ordered = append(ordered, r.Profiles[k])
			}
			r.Profiles = ordered
		default:
			return errors.New("unknown account action")
		}
		return nil
	})
}

// Apply pins a selected profile for this launch only. A CLI launched from a
// running session inherits that session's explicit provider environment.
func Apply(argv []string) (string, error) { return ApplyProfile(argv, "") }

// ApplyProfile overrides selection for this process only. An explicit request
// must never silently launch the default account.
func ApplyProfile(argv []string, selected string) (string, error) {
	if selected != "" && (!validID.MatchString(selected) || len(argv) == 0 || os.Getenv("TAKT_JOB_ID") != "" || os.Getenv("TAKT_ACCOUNT_PROBE") != "") {
		return "", errors.New("invalid account or launch context")
	}
	if len(argv) == 0 || os.Getenv("TAKT_JOB_ID") != "" || os.Getenv("TAKT_ACCOUNT_PROBE") != "" {
		return "", nil
	}
	a, ok := lookup(argv[0])
	if !ok {
		if selected != "" {
			return "", errors.New("unknown account provider")
		}
		return "", nil
	}
	s, err := open()
	if err != nil {
		return "", err
	}
	if selected != "" {
		if a.env != "" {
			os.Unsetenv(a.env)
		}
		os.Unsetenv("OMARCHY_AGENT_" + strings.ToUpper(a.id) + "_HOME")
		switch a.id {
		case "codex":
			os.Unsetenv("CODEX_ACCESS_TOKEN")
			os.Unsetenv("OPENAI_API_KEY")
		case "claude":
			os.Unsetenv("CLAUDE_CODE_OAUTH_TOKEN")
			os.Unsetenv("ANTHROPIC_API_KEY")
			os.Unsetenv("ANTHROPIC_AUTH_TOKEN")
		}
	}
	if om, found := s.omarchyProfiles(a); found {
		if selected != "" {
			om.Active = selected
			id, err := s.applyOmarchy(a, om)
			if err == nil && id != selected {
				return "", errors.New("unknown Omarchy account")
			}
			return id, err
		}
		if _, pinned := os.LookupEnv("OMARCHY_AGENT_" + strings.ToUpper(a.id) + "_HOME"); !pinned && os.Getenv(a.env) == "" {
			if _, err := s.autoOmarchy(a); err != nil {
				return "", err
			}
			var ok bool
			if om, ok = s.omarchyProfiles(a); !ok {
				return "", errors.New("Omarchy profiles changed during launch")
			}
		}
		return s.applyOmarchy(a, om)
	}
	if a.env != "" && os.Getenv(a.env) != "" {
		return s.profileID(a), nil
	}
	r, err := s.load(a)
	if err != nil {
		return "", err
	}
	if selected != "" {
		if r.index(selected) < 0 {
			return "", errors.New("unknown account")
		}
		r.Active = selected
	} else if r.Auto {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := s.inspect(ctx, a, r, false); err != nil {
			return "", err
		}
		previous := r.Active
		r, err = s.load(a)
		if err != nil {
			return "", err
		}
		if r.Active != previous {
			fmt.Fprintf(os.Stderr, "takt: using %s account %s for this launch\n", a.name, r.Active)
		}
	}
	p := r.Profiles[r.index(r.Active)]
	if p.Bin != "" {
		if selected == "" && argv[0] != filepath.Base(argv[0]) {
			return "", nil
		}
		if err := s.checkLauncher(p.Bin); err != nil {
			return "", err
		}
		argv[0] = p.Bin
	}
	if p.Home != "" {
		if fi, err := os.Stat(p.Home); err != nil || !fi.IsDir() {
			return "", fmt.Errorf("missing %s profile %s, restore its directory or select another account", a.name, p.ID)
		}
		if err := os.Setenv(a.env, p.Home); err != nil {
			return "", err
		}
	}
	return p.ID, nil
}

func (s store) profileID(a agent) string {
	dir := os.Getenv(a.env)
	if dir == "" || dir == s.homeFor(a, profile{}) {
		return "primary"
	}
	if r, err := s.load(a); err == nil {
		for _, p := range r.Profiles {
			if p.Home == dir {
				return p.ID
			}
		}
	}
	return ""
}
