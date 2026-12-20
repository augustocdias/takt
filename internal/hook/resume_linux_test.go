package hook

import (
	"os"
	"testing"
)

// A hook has no controlling terminal: the report goes to the agent's own.
func TestAgentTerminal(t *testing.T) {
	links := map[string]string{"/proc/7/fd/0": "pipe:[1]", "/proc/7/fd/1": "/dev/pts/4", "/proc/7/fd/2": "/dev/pts/9"}
	readlink := func(p string) (string, error) {
		if l, ok := links[p]; ok {
			return l, nil
		}
		return "", os.ErrNotExist
	}
	if got := agentTerminal("/proc/7/fd", readlink); got != "/dev/pts/4" {
		t.Errorf("agent terminal = %q, want /dev/pts/4", got)
	}
	links = map[string]string{"/proc/7/fd/0": "/dev/null", "/proc/7/fd/1": "/tmp/pts/1"}
	if got := agentTerminal("/proc/7/fd", readlink); got != "" {
		t.Errorf("agent terminal = %q for an agent with no terminal", got)
	}
}
