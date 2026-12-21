//go:build linux

package coord

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// entryAt returns the entry name in dir: its FileInfo, and the target of the
// link it is, or "" for a file. Both come from a descriptor on the entry
// itself, so a group member replacing it cannot have the ownership describe
// root's link while the target is one of theirs. The descriptor is O_PATH on
// the entry, which opens the link without following it, and readlinkat reads
// the text of the link that descriptor holds, not of the entry at the name.
func entryAt(dir, name string) (os.FileInfo, string, error) {
	p := filepath.Join(dir, name)
	d, err := os.Open(dir)
	if err != nil {
		return nil, "", err
	}
	defer d.Close()
	fd, err := unix.Openat(int(d.Fd()), name, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, "", &os.PathError{Op: "open", Path: p, Err: err}
	}
	e := os.NewFile(uintptr(fd), p)
	fi, err := e.Stat()
	if err != nil {
		e.Close()
		return nil, "", err
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		if err := e.Close(); err != nil {
			return nil, "", err
		}
		return fi, "", nil
	}
	buf := make([]byte, unix.PathMax)
	n, rerr := unix.Readlinkat(fd, "", buf)
	if cerr := e.Close(); rerr == nil {
		rerr = cerr
	}
	if rerr != nil {
		return nil, "", &os.PathError{Op: "readlink", Path: p, Err: rerr}
	}
	return fi, string(buf[:n]), nil
}
