//go:build !windows

package coord

import (
	"os"
	"syscall"
)

// rootOwned reports whether root owns fi. The store's builds are root's, and
// they are the only files the module links into the coordinator's builds
// folder (nix/nixos.nix); openBuild follows nothing else.
func rootOwned(fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && st.Uid == 0
}
