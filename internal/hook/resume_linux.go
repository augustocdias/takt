package hook

import (
	"fmt"
	"os"
	"strings"
	"syscall"
)

// resumeTTY opens the terminal the agent runs in. Agents start their hooks in
// a session of their own, with no controlling terminal, so /dev/tty fails
// there: use the terminal the agent itself holds open.
func resumeTTY(pid int) (*os.File, error) {
	const flags = os.O_WRONLY | syscall.O_NONBLOCK | syscall.O_NOCTTY
	if tty, err := os.OpenFile("/dev/tty", flags, 0); err == nil {
		return tty, nil
	}
	path := agentTerminal(fmt.Sprintf("/proc/%d/fd", pid), os.Readlink)
	if path == "" {
		return nil, os.ErrNotExist
	}
	return os.OpenFile(path, flags, 0)
}

// agentTerminal names the pseudoterminal behind a process's standard streams.
func agentTerminal(fds string, readlink func(string) (string, error)) string {
	for _, fd := range []string{"0", "1", "2"} {
		if path, err := readlink(fds + "/" + fd); err == nil && strings.HasPrefix(path, "/dev/pts/") {
			return path
		}
	}
	return ""
}
