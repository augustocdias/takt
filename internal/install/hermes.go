package install

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Hermes keeps its shell hooks in the hooks: block of ~/.hermes/config.yaml,
// one list of entries per event, each a command with an optional matcher:
//
//	hooks:
//	  pre_tool_call:
//	    - matcher: terminal|write_file
//	      command: /usr/bin/takt hook pre-tool
//	      timeout: 10
//
// Takt's pre-tool hook runs before its shell and file-writing tools. Hermes
// takes context for the model only from a pre_llm_call hook, which runs on
// every turn, so the session hook goes there and answers the first turn
// only. Hermes runs a hook once the person approves it, and keeps that in
// shell-hooks-allowlist.json beside the config, by event and exact command.

// hermesHook is where one of Takt's hooks goes in Hermes.
type hermesHook struct{ event, matcher string }

var hermesHooks = map[taktHook]hermesHook{
	preToolHook:      {"pre_tool_call", "terminal|write_file"},
	sessionStartHook: {"pre_llm_call", ""},
}

// HermesTrustHow is what the person does for Hermes to run Takt's hooks.
const HermesTrustHow = "start hermes chat and approve them when it asks (hermes hooks list shows them)"

// isHermesConfig says whether path is Hermes's config, whose hooks are YAML.
func isHermesConfig(path string) bool { return filepath.Base(path) == "config.yaml" }

func yamlGet(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func yamlSet(m *yaml.Node, key string, v *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content[i+1] = v
			return
		}
	}
	m.Content = append(m.Content, yamlString(key), v)
}

func yamlDelete(m *yaml.Node, key string) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
			return
		}
	}
}

func yamlString(s string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s}
}

// readHermes reads Hermes's config as a document and its top-level mapping
// (both nil for a file that isn't there or is empty).
func readHermes(path string) (doc, root *yaml.Node, mode os.FileMode, err error) {
	mode = 0o644
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil, mode, nil
	} else if err != nil {
		return nil, nil, mode, err
	}
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return nil, nil, mode, nil
	}
	doc = &yaml.Node{}
	if err := yaml.Unmarshal(b, doc); err == nil && doc.Kind == 0 {
		// Only comments: keep them above what Takt writes.
		root = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", HeadComment: strings.TrimRight(string(b), "\n")}
		return &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{root}}, root, mode, nil
	} else if err != nil || doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 {
		return nil, nil, mode, errors.New(path + " isn't YAML Takt can read; add the hook there yourself: " + hookArgs)
	}
	root = doc.Content[0]
	if root.Kind != yaml.MappingNode {
		if root.Kind == yaml.ScalarNode && root.Tag == "!!null" {
			return nil, nil, mode, nil // only comments
		}
		return nil, nil, mode, errors.New(path + " isn't a YAML mapping Takt can read; add the hook there yourself: " + hookArgs)
	}
	return doc, root, mode, nil
}

// hermesEntries is the list of hook entries for event under hooks, or an
// error when it is something Takt can't read.
func hermesEntries(path string, hooks *yaml.Node, event string) (*yaml.Node, error) {
	list := yamlGet(hooks, event)
	if list != nil && list.Kind != yaml.SequenceNode {
		return nil, errors.New(path + ": hooks." + event + " isn't a list Takt can read; add the hook there yourself")
	}
	return list, nil
}

// editHermes changes the hooks: block of Hermes's config, writing the file
// only when change says so; comments and everything else in it stay.
func editHermes(path string, change func(hooks *yaml.Node) (bool, error)) (bool, error) {
	doc, root, mode, err := readHermes(path)
	if err != nil {
		return false, err
	}
	if root == nil {
		root = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		doc = &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{root}}
	}
	hooks := yamlGet(root, "hooks")
	had := hooks != nil
	if had && hooks.Kind != yaml.MappingNode {
		if hooks.Kind != yaml.ScalarNode || hooks.Tag != "!!null" {
			return false, errors.New(path + ": hooks isn't a mapping Takt can read; add the hook there yourself")
		}
		hooks = nil
	}
	if hooks == nil {
		hooks = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	}
	changed, err := change(hooks)
	if err != nil || !changed {
		return false, err
	}
	if len(hooks.Content) == 0 {
		yamlDelete(root, "hooks")
	} else {
		yamlSet(root, "hooks", hooks)
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := errors.Join(enc.Encode(doc), enc.Close()); err != nil {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".takt-config-*")
	if err != nil {
		return false, err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(buf.Bytes()); err != nil {
		tmp.Close()
		return false, err
	}
	if err := errors.Join(tmp.Close(), os.Chmod(tmp.Name(), mode)); err != nil {
		return false, err
	}
	return true, os.Rename(tmp.Name(), path)
}

// addHermesHooks registers Takt's hooks in Hermes's config at path: it
// points an entry of Takt's at takt when there is one, else adds it.
func addHermesHooks(path, takt string) (bool, error) {
	return editHermes(path, func(hooks *yaml.Node) (bool, error) {
		changed := false
		for _, th := range taktHooks {
			hh, cmd := hermesHooks[th], hookCommand(takt, th.args)
			list, err := hermesEntries(path, hooks, hh.event)
			if err != nil {
				return false, err
			}
			found := false
			if list != nil {
				for _, e := range list.Content {
					if c := yamlGet(e, "command"); c != nil && hookProgram(c.Value, th.args) != "" {
						found = true
						if c.Value != cmd {
							c.SetString(cmd)
							changed = true
						}
					}
				}
			}
			if found {
				continue
			}
			entry := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			if hh.matcher != "" {
				entry.Content = append(entry.Content, yamlString("matcher"), yamlString(hh.matcher))
			}
			entry.Content = append(entry.Content, yamlString("command"), yamlString(cmd),
				yamlString("timeout"), &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: "10"})
			if list == nil {
				list = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
				yamlSet(hooks, hh.event, list)
			}
			list.Content = append(list.Content, entry)
			changed = true
		}
		return changed, nil
	})
}

// removeHermesHooks takes Takt's hooks out of Hermes's config at path, and
// the lists they leave empty; the person's hooks stay.
func removeHermesHooks(path string) (bool, error) {
	if _, err := os.Stat(path); err != nil {
		return false, nil
	}
	return editHermes(path, func(hooks *yaml.Node) (bool, error) {
		removed := false
		for _, th := range taktHooks {
			event := hermesHooks[th].event
			list := yamlGet(hooks, event)
			if list == nil || list.Kind != yaml.SequenceNode {
				continue
			}
			var kept []*yaml.Node
			for _, e := range list.Content {
				if c := yamlGet(e, "command"); c != nil && hookProgram(c.Value, th.args) != "" {
					removed = true
					continue
				}
				kept = append(kept, e)
			}
			if len(kept) == 0 {
				yamlDelete(hooks, event)
			} else {
				list.Content = kept
			}
		}
		return removed, nil
	})
}

// hermesHookCommands is, for each of Takt's hooks in Hermes's config at
// path, the command Hermes runs for it (missing: not there).
func hermesHookCommands(path string) (map[taktHook]string, error) {
	_, root, _, err := readHermes(path)
	if err != nil {
		return nil, err
	}
	out := map[taktHook]string{}
	hooks := yamlGet(root, "hooks")
	for _, th := range taktHooks {
		list := yamlGet(hooks, hermesHooks[th].event)
		if list == nil || list.Kind != yaml.SequenceNode {
			continue
		}
		for _, e := range list.Content {
			if c := yamlGet(e, "command"); c != nil && hookProgram(c.Value, th.args) != "" && out[th] == "" {
				out[th] = c.Value
			}
		}
	}
	return out, nil
}

// hermesTrusted says whether Hermes runs Takt's hooks in the config at
// path: it accepts every hook (hooks_auto_accept), or the person approved
// each of Takt's, which Hermes records by event and exact command.
func hermesTrusted(path string) bool {
	_, root, _, err := readHermes(path)
	if err != nil {
		return false
	}
	if v := yamlGet(root, "hooks_auto_accept"); v != nil && v.Value == "true" {
		return true
	}
	cmds, err := hermesHookCommands(path)
	if err != nil || len(cmds) == 0 {
		return false
	}
	var allow struct {
		Approvals []struct {
			Event   string `json:"event"`
			Command string `json:"command"`
		} `json:"approvals"`
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(path), "shell-hooks-allowlist.json"))
	if err != nil || json.Unmarshal(b, &allow) != nil {
		return false
	}
	for th, cmd := range cmds {
		ok := false
		for _, a := range allow.Approvals {
			ok = ok || (a.Event == hermesHooks[th].event && a.Command == cmd)
		}
		if !ok {
			return false
		}
	}
	return true
}
