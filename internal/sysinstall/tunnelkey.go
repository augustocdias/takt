package sysinstall

import (
	"os"
	"os/user"
	"path/filepath"
	"strings"

	"takt.now/takt/internal/paths"
)

// TunnelKeyComment ends the authorized_keys line takt join --tunnel adds
// for the coordinator's SSH tunnel.
const TunnelKeyComment = " takt-tunnel"

// RemoveTunnelKey takes the coordinator's tunnel key line out of
// home/.ssh/authorized_keys, and only it, and says whether it was there.
// The file is written in place, so it keeps its owner and mode.
func RemoveTunnelKey(home string) bool {
	p := filepath.Join(home, ".ssh", "authorized_keys")
	b, err := os.ReadFile(p)
	if err != nil {
		return false
	}
	var kept []string
	changed := false
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasSuffix(strings.TrimSpace(l), TunnelKeyComment) {
			changed = true
			continue
		}
		kept = append(kept, l)
	}
	if !changed {
		return false
	}
	return os.WriteFile(p, []byte(strings.Join(kept, "\n")), 0o600) == nil
}

// homeOf is a user's home folder, "" when there is no such user; tests
// replace it.
var homeOf = func(name string) string {
	u, err := user.Lookup(name)
	if err != nil {
		return ""
	}
	return u.HomeDir
}

// removeTunnelKeys takes the coordinator's tunnel key out of the
// authorized_keys of everyone it may have been added for, as root: takt
// join --tunnel adds it for the login it reached the machine with, which
// is one of Takt's people here, or root.
func removeTunnelKeys(sys paths.System, out func(string)) {
	for _, name := range append([]string{"root"}, sys.Users...) {
		home := homeOf(name)
		if home == "" {
			continue
		}
		if RemoveTunnelKey(home) {
			out("removed the coordinator's tunnel key from " + filepath.Join(home, ".ssh", "authorized_keys"))
		}
	}
}

// LeftFleetMarker is the file a whole-machine install's worker leaves in
// its state folder when its coordinator removed the machine: the account
// can't write the homes the tunnel key is in, so the root step that runs
// before the service's next start (takt system repair) takes the key out.
func LeftFleetMarker(sys paths.System) string { return filepath.Join(sys.State, "left-fleet") }

// FinishLeaving is finishLeaving for a service manager that runs it alone
// (takt system finish-leaving).
func FinishLeaving(sys paths.System, out func(string)) { finishLeaving(sys, out) }

// finishLeaving does what a worker removed from its fleet left for root:
// it takes the coordinator's tunnel key out, once.
func finishLeaving(sys paths.System, out func(string)) {
	marker := LeftFleetMarker(sys)
	if _, err := os.Stat(marker); err != nil {
		return
	}
	removeTunnelKeys(sys, out)
	_ = os.Remove(marker)
}
