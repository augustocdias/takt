//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// The user's cleanup command runs as them, from their home, only while a
// disk Takt uses is short of free space, and a dry run only names it.
func TestCleanupCommandRunsUnderPressure(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	mark := filepath.Join(home, "ran")
	command := `[ "$PWD" = "$HOME" ] && touch ran && echo freed`
	for _, tt := range []struct {
		command string
		free    uint64
		dry     bool
		want    string
		ran     bool
	}{
		{"", 1, false, "", false},
		{command, 15, false, "", false},
		{command, 14, true, "takt: would run your cleanup command: " + command, false},
		{command, 4, false, "freed", true},
	} {
		os.Remove(mark)
		got, err := cleanupCommand(tt.command, []string{"/far", "/near"}, tt.dry, func(dir string) (uint64, uint64, bool) {
			if dir == "/far" {
				return 90, 100, true
			}
			return tt.free, 100, true
		})
		_, statErr := os.Stat(mark)
		if err != nil || got != tt.want || (statErr == nil) != tt.ran {
			t.Errorf("%+v: %q, %v, ran %v", tt, got, err, statErr == nil)
		}
	}
	if _, err := cleanupCommand("exit 3", []string{"/near"}, false, func(string) (uint64, uint64, bool) { return 1, 100, true }); err == nil {
		t.Fatal("a failing command reported nothing")
	}
}
