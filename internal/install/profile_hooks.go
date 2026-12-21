package install

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"takt.now/takt/internal/accounts"
)

type profileHook struct{ id, path string }

// Include profiles registered on this host without changing the environment
// of the installer. A missing profile must never be recreated by setup.
func (a codingAgent) profileHooks(home string) ([]profileHook, error) {
	if !samePath(home, mustHome()) || a.key != "codex" && a.key != "claude" {
		return nil, nil
	}
	homes, err := accounts.ProfileHomes(a.key)
	if err != nil {
		return nil, err
	}
	var out []profileHook
	var issues []error
	for _, h := range homes {
		path := filepath.Join(h.Dir, filepath.Base(a.hooks))
		if samePath(path, agentPath(home, a.hooks)) {
			continue
		}
		if fi, err := os.Stat(h.Dir); err != nil || !fi.IsDir() {
			if h.ID == "primary" && os.IsNotExist(err) {
				continue
			}
			issues = append(issues, fmt.Errorf("cannot open profile %s", h.ID))
			continue
		}
		out = append(out, profileHook{h.ID, path})
	}
	return out, errors.Join(issues...)
}
