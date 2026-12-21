//go:build !linux

package coord

import (
	"fmt"
	"os"
	"path/filepath"
)

// entryAt returns the entry name in dir. This platform cannot hold an entry
// open while its target is read, so a link's owner and its target could
// describe two entries: a link is refused, not resolved. deploy-local copies
// real files, and the module that links the store's builds into the folder is
// NixOS's.
// limit: a root-made link in a macOS builds folder is refused; revisit if a
// platform that needs links gains O_PATH.
func entryAt(dir, name string) (os.FileInfo, string, error) {
	p := filepath.Join(dir, name)
	fi, err := os.Lstat(p)
	if err != nil {
		return nil, "", err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return nil, "", fmt.Errorf("%s: a link can't be read and resolved as one entry here, so it is not a build", p)
	}
	return fi, "", nil
}
