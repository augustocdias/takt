package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"takt.now/takt/internal/paths"
)

var mbxSize = regexp.MustCompile(`^[1-9][0-9]*(MiB|GiB|TiB)$`)

// A worker often runs as a dedicated service account. Only the local
// user's scratch sweep can ask that user's mbx to collect its cache.
func collectMBX(limit string, dry bool, diskSpace func(string) (uint64, uint64, bool)) (string, error) {
	if limit == "" {
		return "", nil
	}
	if !mbxSize.MatchString(limit) {
		return "", fmt.Errorf("TAKT_MBX_MAX_SIZE needs a positive size such as 40GiB")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	run := func(args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, "mbx", args...)
		cmd.Dir = home // never resolve a toolchain or project settings from the checkout
		var out []byte
		var err error
		if args[0] == "gc" {
			out, err = cmd.CombinedOutput()
		} else {
			out, err = cmd.Output()
		}
		if err != nil {
			return "", fmt.Errorf("mbx %s: %w", args[0], err)
		}
		return strings.TrimSpace(string(out)), nil
	}
	store, err := run("cache", "dir")
	if err != nil {
		return "", err
	}
	free, size, ok := diskSpace(store)
	if !filepath.IsAbs(store) || !ok || size == 0 {
		return "", fmt.Errorf("cannot measure the mbx cache disk")
	}
	if free*100 >= paths.KeepFreePercent*size {
		return "", nil
	}
	args := []string{"gc", "--max-size", limit}
	if dry {
		args = append(args, "--dry-run")
	}
	return run(args...)
}
