package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"takt.now/takt/internal/paths"
)

// cleanupCommand runs the user's own cleanup command (TAKT_CLEANUP_COMMAND)
// when one of dirs sits on a disk short of free space, and returns what it
// printed. A worker often runs as a dedicated service account, which can't
// reach a cache the user's tools keep; this runs as the user, from their
// home so no checkout's settings apply. A dry run only says what would run.
func cleanupCommand(command string, dirs []string, dry bool, diskSpace func(string) (uint64, uint64, bool)) (string, error) {
	command = strings.TrimSpace(command)
	if command == "" {
		return "", nil
	}
	short := false
	for _, dir := range dirs {
		if free, size, ok := diskSpace(dir); ok && size > 0 && free*100 < paths.KeepFreePercent*size {
			short = true
		}
	}
	if !short {
		return "", nil
	}
	if dry {
		return "takt: would run your cleanup command: " + command, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "cmd", "/C", command)
	}
	cmd.Dir = home
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("your cleanup command (%s): %w", command, err)
	}
	return strings.TrimSpace(string(out)), nil
}
