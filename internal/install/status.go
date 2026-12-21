package install

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"

	"takt.now/takt/internal/model"
)

// What Takt set up for the coding agents here, item by item: takt skill
// status prints it, and takt doctor can call CheckAgents for the same
// report. Every check only reads files: it runs no agent and changes
// nothing.

// The states an item can be in.
const (
	StateCurrent     = "current"     // the skill or hooks this Takt installs
	StateRegistered  = "registered"  // Takt's MCP server is registered
	StateOutdated    = "outdated"    // Takt's, from another Takt: takt skill install updates it
	StateBroken      = "broken"      // missing MCP executable that needs a manual fix
	StateMissing     = "missing"     // not there: takt skill install adds it
	StateForeign     = "foreign"     // something that isn't Takt's is in its place; Takt leaves it alone
	StateUntrusted   = "untrusted"   // Codex or Hermes has the hooks but runs them only once the person trusts them
	StateDisabled    = "disabled"    // the person turned Takt's hooks off in Codex
	StateUnknown     = "unknown"     // Takt can't tell whether Codex trusts its hooks
	StateUnreadable  = "unreadable"  // a file Takt can't read or parse
	StateUnsupported = "unsupported" // Takt can't set this up for that agent
)

// StatusItem is one thing Takt sets up for an agent.
type StatusItem struct {
	Kind    string `json:"kind"`              // skill, mcp, hook, or agents-md (a repository's AGENTS.md section)
	State   string `json:"state"`             // one of the State constants
	Path    string `json:"path,omitempty"`    // the file it is in, or would be
	Version string `json:"version,omitempty"` // an installed skill's version
	Detail  string `json:"detail,omitempty"`  // why it is in that state, when it isn't fine
}

// NeedsFix says whether the item keeps Takt from working fully with its
// agent: missing, outdated, untrusted, turned off, or unreadable.
func (i StatusItem) NeedsFix() bool {
	switch i.State {
	case StateMissing, StateOutdated, StateBroken, StateUntrusted, StateDisabled, StateUnreadable:
		return true
	}
	return false
}

// AgentStatus is one coding agent: whether it is installed here, and the
// state of each thing Takt sets up for it (none when it isn't found).
type AgentStatus struct {
	Key   string       `json:"key"` // as takt skill install --agents takes it
	Name  string       `json:"name"`
	Found bool         `json:"found"`
	Items []StatusItem `json:"items,omitempty"`
}

// AgentReport is CheckAgents' answer.
type AgentReport struct {
	Version string        `json:"version"` // this Takt's version, which a current skill carries
	Agents  []AgentStatus `json:"agents"`
	// Project is the repository's own Takt setup (takt init --agents): nil
	// when CheckAgents had no repository, or it carries none of it.
	Project *ProjectStatus `json:"project,omitempty"`
	OK      bool           `json:"ok"`              // nothing needs fixing
	Fixes   []string       `json:"fixes,omitempty"` // what to run or do, in order
}

// ProjectStatus is the Takt setup a repository carries for its agents
// (takt init --agents): a pointer to Takt's skill, and an AGENTS.md
// section.
type ProjectStatus struct {
	Root  string       `json:"root"`
	Items []StatusItem `json:"items"`
}

// CheckAgents reports, for each coding agent Takt knows, whether it is
// installed under home and the state of Takt's skill, MCP server and hooks
// for it. project is a repository root whose own Takt setup to report too
// ("" for none). It reads files only, runs no agent, and is quick enough
// for takt doctor to call every time.
func CheckAgents(home, project string) AgentReport {
	r := AgentReport{Version: model.BuildVersion}
	for _, a := range codingAgents {
		st := AgentStatus{Key: a.key, Name: a.statusName(), Found: a.installed(home)}
		if st.Found {
			st.Items = append(st.Items, skillStatus(filepath.Join(agentPath(home, a.skill), "SKILL.md")))
			if a.key != "agents" {
				st.Items = append(st.Items, a.mcpStatus(home))
				st.Items = append(st.Items, a.hookStatus(home))
			}
		}
		r.Agents = append(r.Agents, st)
	}
	if project != "" {
		r.Project = projectStatus(project)
	}
	r.OK, r.Fixes = fixes(r)
	return r
}

func (a codingAgent) statusName() string {
	if a.key == "agents" {
		return "Agents reading ~/.agents"
	}
	return a.name
}

// skillStatus is the state of the skill file at p.
func skillStatus(p string) StatusItem {
	it := StatusItem{Kind: "skill", Path: p}
	b, err := os.ReadFile(p)
	switch {
	case os.IsNotExist(err):
		it.State = StateMissing
		return it
	case err != nil:
		it.State, it.Detail = StateUnreadable, err.Error()
		return it
	}
	name, version := skillMeta(string(b))
	it.Version = version
	switch {
	case name != "takt":
		it.State, it.Detail = StateForeign, "not Takt's skill; Takt leaves it alone"
	case string(b) == SkillMarkdown():
		it.State = StateCurrent
	default:
		it.State = StateOutdated
		if version != "" && version != model.BuildVersion {
			it.Detail = "from Takt " + version + "; this is Takt " + model.BuildVersion
		} else {
			it.Detail = "differs from the skill this Takt installs"
		}
	}
	return it
}

func (a codingAgent) mcpEntry(home string) (path string, server map[string]any, err error) {
	switch a.key {
	case "claude":
		path = filepath.Join(home, ".claude.json")
		if samePath(home, mustHome()) && os.Getenv("CLAUDE_CONFIG_DIR") != "" {
			path = agentPath(home, ".claude/.claude.json")
		}
		server, err = jsonMCPServer(path)
	case "codex":
		path = agentPath(home, ".codex/config.toml")
		server, err = codexMCPServer(path)
	default:
		if a.mcpJSON != "" {
			path = filepath.Join(home, a.mcpJSON)
			server, err = jsonMCPServer(path)
		}
	}
	return path, server, err
}

// mcpStatus is the state of Takt's MCP server in a's user-wide MCP
// configuration.
func (a codingAgent) mcpStatus(home string) StatusItem {
	path, server, err := a.mcpEntry(home)
	it := StatusItem{Kind: "mcp", Path: path}
	switch {
	case path == "":
		it.State, it.Detail = StateUnsupported, "Takt can't register its MCP server with "+a.name+"; the skill works without it"
	case err != nil:
		it.State, it.Detail = StateUnreadable, err.Error()
	case server == nil:
		it.State = StateMissing
	case missingMCPCommand(server) != "":
		if a.staleMCP(home, server) != "" {
			it.State, it.Detail = StateOutdated, "the executable it runs is gone"
		} else {
			it.State, it.Detail = StateBroken, "executable missing; update the MCP command manually"
		}
	case isTaktMCP(server):
		it.State = StateRegistered
	default:
		cmd, _ := server["command"].(string)
		it.State, it.Detail = StateForeign, "a server named takt runs "+strings.TrimSpace(cmd+" "+strings.Join(stringList(server["args"]), " "))+"; Takt leaves it alone"
	}
	return it
}

// jsonMCPServer is the takt entry of mcpServers in a JSON file (Claude
// Code's ~/.claude.json, Cursor's mcp.json), or nil.
func jsonMCPServer(path string) (map[string]any, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var doc struct {
		MCPServers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, errors.New("isn't JSON Takt can read")
	}
	return doc.MCPServers["takt"], nil
}

// codexMCPServer is [mcp_servers.takt] in Codex's config.toml, or nil.
func codexMCPServer(path string) (map[string]any, error) {
	var conf struct {
		MCPServers map[string]map[string]any `toml:"mcp_servers"`
	}
	if _, err := toml.DecodeFile(path, &conf); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, errors.New("isn't TOML Takt can read")
	}
	return conf.MCPServers["takt"], nil
}

// isTaktMCP says whether an MCP server entry runs takt mcp.
func isTaktMCP(server map[string]any) bool {
	cmd, _ := server["command"].(string)
	base := strings.ToLower(filepath.Base(strings.ReplaceAll(cmd, `\`, "/")))
	args := stringList(server["args"])
	return (base == "takt" || base == "takt.exe") && len(args) > 0 && args[0] == "mcp"
}

func stringList(v any) []string {
	list, _ := v.([]any)
	var out []string
	for _, x := range list {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// hookStatus is the state of Takt's two hooks in a's settings file, and
// for Codex whether Codex runs them.
func (a codingAgent) hookStatus(home string) StatusItem {
	return a.hookStatusAt(agentPath(home, a.hooks))
}

func (a codingAgent) hookStatusAt(path string) StatusItem {
	it := StatusItem{Kind: "hook"}
	if a.hooks == "" {
		it.State, it.Detail = StateUnsupported, a.name+" runs no hook before a shell command"
		return it
	}
	it.Path = path
	progs, err := taktHookPrograms(it.Path)
	switch {
	case err != nil:
		it.State, it.Detail = StateUnreadable, err.Error()
		return it
	case len(progs) == 0:
		it.State = StateMissing
		return it
	case progs[preToolHook] == "":
		it.State, it.Detail = StateOutdated, "has the session hook but not the pre-tool hook"
		return it
	case progs[sessionStartHook] == "":
		it.State, it.Detail = StateOutdated, "has the pre-tool hook but not the session hook"
		return it
	}
	for _, p := range progs {
		if !runnable(p) {
			it.State, it.Detail = StateOutdated, "runs "+p+", which isn't there"
			return it
		}
	}
	it.State = StateCurrent
	if a.key == "codex" {
		switch codexTrustAt(path) {
		case CodexUntrusted:
			it.State, it.Detail = StateUntrusted, "Codex runs them once you trust them in /hooks"
		case CodexDisabled:
			it.State, it.Detail = StateDisabled, "turned off in Codex; turn them on again in /hooks"
		case CodexTrustUnknown:
			it.State, it.Detail = StateUnknown, "Takt can't read Codex's config.toml to tell whether Codex trusts them; see /hooks"
		}
	}
	if a.key == "hermes" && !hermesTrusted(it.Path) {
		it.State, it.Detail = StateUntrusted, "Hermes runs them once you approve them in hermes chat"
	}
	return it
}

// runnable says whether the hook's program is there to run.
func runnable(prog string) bool {
	if !strings.ContainsAny(prog, `/\`) {
		_, err := exec.LookPath(prog)
		return err == nil
	}
	fi, err := os.Stat(prog)
	return err == nil && !fi.IsDir()
}

// fixes says whether anything needs fixing, and what to run.
func fixes(r AgentReport) (ok bool, out []string) {
	ok = true
	install, codexTrust, hermesTrust, codexOn, foundAny := false, false, false, false, false
	for _, a := range r.Agents {
		foundAny = foundAny || a.Found
		for _, it := range a.Items {
			if it.NeedsFix() {
				ok = false
			}
			switch it.State {
			case StateMissing, StateOutdated:
				install = true
			case StateBroken:
				out = append(out, "Set the takt MCP command in "+it.Path+" to a working Takt executable.")
			case StateUntrusted:
				if a.Key == "hermes" {
					hermesTrust = true
				} else {
					codexTrust = true
				}
			case StateDisabled:
				codexOn = true
			}
		}
	}
	if install {
		out = append(out, "Run takt skill install to install or update.")
	}
	if codexTrust {
		out = append(out, "Codex runs Takt's hooks only once you trust them: "+CodexTrustHow+".")
	}
	if hermesTrust {
		out = append(out, "Hermes runs Takt's hooks only once you approve them: "+HermesTrustHow+".")
	}
	if codexOn {
		out = append(out, "Takt's hooks are turned off in Codex: turn them on again in /hooks.")
	}
	if r.Project != nil {
		for _, it := range r.Project.Items {
			if it.NeedsFix() {
				ok = false
				out = append(out, "Run takt init --agents in this repository to set up or update its Takt files.")
				break
			}
		}
	}
	if !foundAny {
		out = append(out, "No coding agent found here. takt skill install --agents claude (or codex, cursor, antigravity) installs for one.")
	}
	return ok, out
}

// Format is the report as takt skill status prints it, with paths under
// home written from ~.
func (r AgentReport) Format(home string) string {
	var b strings.Builder
	short := func(p string) string {
		if home != "" {
			if rel, err := filepath.Rel(home, p); err == nil && !strings.HasPrefix(rel, "..") {
				return "~/" + filepath.ToSlash(rel)
			}
		}
		return p
	}
	item := func(it StatusItem, path string) {
		line := fmt.Sprintf("  %-7s %-12s %s", it.Kind, it.State, path)
		if it.Detail != "" {
			if path != "" {
				line += ": "
			}
			line += it.Detail
		}
		b.WriteString(strings.TrimRight(line, " ") + "\n")
	}
	for _, a := range r.Agents {
		found := "not found"
		if a.Found {
			found = "found"
		}
		fmt.Fprintf(&b, "%s (%s)\n", a.Name, found)
		for _, it := range a.Items {
			item(it, short(it.Path))
		}
	}
	if r.Project != nil {
		fmt.Fprintf(&b, "This repository (%s)\n", short(r.Project.Root))
		for _, it := range r.Project.Items {
			rel, err := filepath.Rel(r.Project.Root, it.Path)
			if err != nil {
				rel = it.Path
			}
			item(it, filepath.ToSlash(rel))
		}
	}
	if len(r.Fixes) == 0 {
		b.WriteString("Takt is set up for every agent found here.\n")
	}
	for _, f := range r.Fixes {
		b.WriteString(f + "\n")
	}
	return b.String()
}

// HookCheck says, for each agent here that runs hooks, whether Takt's
// hooks are in place and run; ok is false when one of them won't run
// them. takt hook check prints it.
func HookCheck(home string) (lines []string, ok bool) {
	ok = true
	for _, a := range codingAgents {
		if a.hooks == "" || !a.installed(home) {
			continue
		}
		paths, err := a.profileHooks(home)
		if err != nil {
			lines = append(lines, a.name+": "+err.Error())
			ok = false
		}
		for _, p := range paths {
			it := a.hookStatusAt(p.path)
			line := a.name + " (" + p.id + "): hooks " + it.State
			if it.Detail != "" {
				line += " (" + it.Detail + ")"
			}
			if it.State == StateMissing || it.State == StateOutdated {
				line += " (run takt herdr setup)"
			}
			lines = append(lines, line)
			if it.NeedsFix() || it.State == StateUnknown {
				ok = false
			}
		}
		it := a.hookStatus(home)
		p := it.Path
		if it.NeedsFix() {
			ok = false
		}
		switch it.State {
		case StateMissing:
			lines = append(lines, a.name+": Takt's hooks aren't in "+p+" (takt skill install --agents "+a.key+" adds them)")
		case StateOutdated:
			lines = append(lines, a.name+": Takt's hooks in "+p+" need updating: "+it.Detail+" (takt skill install --agents "+a.key+" updates them)")
		case StateUnreadable:
			lines = append(lines, a.name+": Takt can't read "+p+": "+it.Detail)
		case StateUntrusted:
			how := CodexTrustHow
			if a.key == "hermes" {
				how = HermesTrustHow
			}
			lines = append(lines, a.name+": Takt's hooks are in "+p+" but "+a.name+" hasn't trusted them, so they don't run: "+how)
		case StateDisabled:
			lines = append(lines, a.name+": Takt's hooks are in "+p+" but turned off in Codex; turn them on again in /hooks")
		case StateUnknown:
			lines = append(lines, a.name+": Takt's hooks are in "+p+"; Takt can't read Codex's config.toml to tell whether Codex trusts them (see /hooks in Codex)")
		case StateCurrent:
			if a.key == "codex" {
				lines = append(lines, a.name+": Takt's hooks are in "+p+" and Codex trusts them (if Codex says they changed, trust them again in /hooks)")
			} else {
				lines = append(lines, a.name+": Takt's hooks are in "+p)
			}
		}
	}
	reports, ready := checkHerdrReports(home)
	return append(lines, reports...), ok && ready
}
