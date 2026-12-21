package install

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"

	"takt.now/takt/internal/accounts"
	"takt.now/takt/internal/agentcli"
)

// These are conversation reports only. They neither authorize tools nor
// install a command hook. Pi sends its own OSC 7577 report.
type resumeFile struct {
	provider, path string
}

func resumeFiles(home string) []resumeFile {
	config := filepath.Join(home, ".config")
	if home == mustHome() {
		if dir, err := os.UserConfigDir(); err == nil {
			config = dir
		}
	}
	files := []resumeFile{
		{"agy", filepath.Join(home, ".gemini/config/hooks.json")},
		{"cursor", filepath.Join(home, ".cursor/hooks.json")},
		{"opencode", filepath.Join(config, "opencode/plugins/takt-herdr.js")},
		{"amp", filepath.Join(config, "amp/plugins/takt-herdr.ts")},
	}
	dirs := []string{filepath.Join(home, ".copilot")}
	if home == mustHome() {
		if dir := os.Getenv("COPILOT_HOME"); filepath.IsAbs(dir) {
			dirs = append(dirs, dir)
		}
		homes, _ := accounts.ProfileHomes("copilot")
		for _, h := range homes {
			if !slices.Contains(dirs, h.Dir) {
				dirs = append(dirs, h.Dir)
			}
		}
	}
	for i, dir := range dirs {
		if i > 0 {
			if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
				continue
			}
		}
		files = append(files, resumeFile{"copilot", filepath.Join(dir, "hooks/takt-herdr.json")})
	}
	return files
}

func (f resumeFile) installed() bool {
	for _, a := range agentcli.All {
		if a.ID == f.provider {
			for _, name := range a.Commands {
				if _, err := exec.LookPath(name); err == nil {
					return true
				}
			}
		}
	}
	return false
}

// HerdrReports adds or removes only our own entries. Empty takt removes them.
func HerdrReports(home, takt string) (paths, notes []string) {
	if runtime.GOOS != "linux" {
		return
	}
	for _, f := range resumeFiles(home) {
		if takt != "" && !f.installed() {
			continue
		}
		changed, err := f.edit(takt)
		if err != nil {
			notes = append(notes, fmt.Sprintf("%s recovery: %v", f.provider, err))
		} else if changed {
			paths = append(paths, f.path)
		}
	}
	return
}

const reportArgs = "hook herdr-resume"

func (f resumeFile) fields() (group, event, field string) {
	switch f.provider {
	case "agy":
		return "takt-herdr", "SessionStart", "command"
	case "copilot":
		return "hooks", "sessionStart", "bash"
	default:
		return "hooks", "sessionStart", "command"
	}
}

// A local check can confirm the installed integration, not the provider’s
// runtime trust policy. Never run an agent while checking its settings.
func (f resumeFile) ready() bool {
	if f.provider == "opencode" || f.provider == "amp" {
		data, err := readRegular(f.path)
		if err != nil || !managed(string(data)) {
			return false
		}
		_, tail, ok := bytes.Cut(data, []byte("spawnSync("))
		var prog string
		return ok && json.NewDecoder(bytes.NewReader(tail)).Decode(&prog) == nil && runnable(prog)
	}
	group, key, field := f.fields()
	var doc map[string]any
	data, err := os.ReadFile(f.path)
	if err != nil || json.Unmarshal(data, &doc) != nil {
		return false
	}
	hooks, _ := doc[group].(map[string]any)
	if enabled, ok := hooks["enabled"].(bool); ok && !enabled {
		return false
	}
	list, _ := eventList(f.path, hooks, key)
	for _, item := range list {
		entry, _ := item.(map[string]any)
		command, _ := entry[field].(string)
		if prog := hookProgram(command, reportArgs); prog != "" && runnable(prog) {
			return true
		}
	}
	return false
}

func (f resumeFile) edit(takt string) (bool, error) {
	if f.provider == "opencode" || f.provider == "amp" {
		return f.plugin(takt)
	}
	return editHookDocument(f.path, func(doc map[string]any) (bool, error) {
		group, key, field := f.fields()
		hooks, _ := doc[group].(map[string]any)
		if hooks == nil && doc[group] != nil {
			return false, fmt.Errorf("%s is not an object", group)
		}
		if hooks == nil {
			hooks = map[string]any{}
		}
		list, err := eventList(f.path, hooks, key)
		if err != nil {
			return false, err
		}
		for i, item := range list {
			entry, _ := item.(map[string]any)
			command, _ := entry[field].(string)
			if hookProgram(command, reportArgs) == "" {
				continue
			}
			if takt != "" {
				next := hookCommand(takt, reportArgs)
				if next == command {
					return false, nil
				}
				entry[field] = next
			} else {
				list = append(list[:i], list[i+1:]...)
				if len(list) > 0 {
					hooks[key] = list
				} else {
					delete(hooks, key)
				}
				if f.provider == "agy" && len(hooks) == 0 {
					delete(doc, group)
				}
			}
			return true, nil
		}
		if takt == "" {
			return false, nil
		}
		entry := map[string]any{field: hookCommand(takt, reportArgs)}
		if f.provider != "cursor" {
			entry["type"] = "command"
		}
		if f.provider == "agy" {
			if doc[group] != nil {
				return false, errors.New("existing takt-herdr entry belongs to another hook")
			}
		} else if doc["version"] == nil {
			doc["version"] = 1
		}
		doc[group] = hooks
		hooks[key] = append(list, entry)
		return true, nil
	})
}

func (f resumeFile) plugin(takt string) (bool, error) {
	old, err := readRegular(f.path)
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	if err == nil {
		if !managed(string(old)) {
			return false, fmt.Errorf("leave edited file %s alone", f.path)
		}
		if takt == "" {
			return true, os.Remove(f.path)
		}
	}
	if takt == "" {
		return false, nil
	}
	command, _ := json.Marshal(takt)
	body := "// " + launcherMark + "\n" + `import { spawnSync } from "node:child_process"

function report(sessionID) {
  if (!sessionID || !process.env.HC_TERMINAL_ID || !process.env.OSC7577_TOKEN) return
  spawnSync(` + string(command) + `, ["hook", "herdr-resume"], {
    input: JSON.stringify({sessionID, cwd: process.cwd()}),
    stdio: ["pipe", "ignore", "ignore"], timeout: 2000
  })
}
`
	if f.provider == "amp" {
		body += `
export default function (amp) {
  amp.on("session.start", event => {
    if (amp.activeThread?.current?.id === event.thread.id) report(event.thread.id)
  })
}
`
	} else {
		body += `
export const TaktHerdr = async ({client}) => ({
  "chat.message": async ({sessionID}) => {
    if (!process.env.HC_TERMINAL_ID || !process.env.OSC7577_TOKEN) return
    try {
      const session = await client.session.get({path: {id: sessionID}})
      if (session.data?.id === sessionID && !session.data.parentID) report(sessionID)
    } catch {}
  }
})
`
	}
	data := []byte(stamped(body + "// "))
	if bytes.Equal(data, old) {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(f.path), 0700); err != nil {
		return false, err
	}
	return true, os.WriteFile(f.path, data, 0600)
}

// Check recovery plugins only where Herdr Core and the agent are installed.
func checkHerdrReports(home string) (lines []string, ok bool) {
	if _, err := exec.LookPath("hc"); runtime.GOOS != "linux" || err != nil {
		return nil, true
	}
	ok = true
	for _, f := range resumeFiles(home) {
		if !f.installed() {
			continue
		}
		if f.ready() {
			lines = append(lines, f.provider+": Herdr recovery installed in "+f.path)
		} else {
			lines = append(lines, f.provider+": check Herdr recovery in "+f.path+" (run takt herdr setup)")
			ok = false
		}
	}
	return lines, ok
}
