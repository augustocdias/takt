//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMBXOwnerOptInUnderPressure(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", home)
	script := `#!/bin/sh
[ "$PWD" = "$HOME" ] || exit 1
case "$*" in
 "cache dir") echo "$HOME/actions" ;;
 *) echo "$*" ;;
esac
`
	if err := os.WriteFile(filepath.Join(home, "mbx"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		limit string
		free  uint64
		dry   bool
		want  string
	}{
		{"", 1, false, ""},
		{"40GiB", 15, false, ""},
		{"40GiB", 14, true, "gc --max-size 40GiB --dry-run"},
		{"40GiB", 4, false, "gc --max-size 40GiB"},
	} {
		got, err := collectMBX(tt.limit, tt.dry, func(dir string) (uint64, uint64, bool) {
			if dir != filepath.Join(home, "actions") || tt.limit == "" {
				t.Fatal(dir)
			}
			return tt.free, 100, true
		})
		if err != nil || got != tt.want {
			t.Errorf("%+v: %q, %v", tt, got, err)
		}
	}
	if _, err := collectMBX("--help", false, nil); err == nil {
		t.Fatal("accepted a flag as a size")
	}
}
