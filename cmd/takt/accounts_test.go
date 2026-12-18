package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInstructionsPath(t *testing.T) {
	home := t.TempDir()
	for _, dir := range []string{".codex", ".agents"} {
		path := filepath.Join(home, dir, "AGENTS.md")
		if err := os.Mkdir(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("existing"), 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := instructionsPath(home); got != path || err != nil {
			t.Fatal(got, err)
		}
	}
}
