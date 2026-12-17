package worker

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStorageReportsRemainingWorkerDirectories(t *testing.T) {
	e := &tidyEnv{root: t.TempDir(), jobs: t.TempDir(), cacheDisk: fakeDisk(30*gb, 100*gb, 0)}
	now := time.Now()
	makeDir := func(name string, age time.Duration) string {
		path := filepath.Join(e.root, name)
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "data"), make([]byte, 8192), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
		return path
	}
	cache := makeDir("cache/project/data", time.Hour)
	checkout := makeDir("worktrees/project/job", time.Minute)
	registry := makeDir("registry", time.Hour)
	gone := makeDir("worktrees/project/old", time.Hour)
	if e.storage(t.Context()) != nil {
		t.Fatal("unmeasured disk published")
	}
	e.measure(t.Context())
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}
	got := e.storage(t.Context())
	if got == nil || got.FreeBytes != 30*gb || got.ReclaimableBytes != dirBytes(cache) || got.ProtectedBytes != dirBytes(checkout) || got.RegistryBytes != dirBytes(registry) || got.At.IsZero() {
		t.Fatalf("unexpected breakdown: %+v", got)
	}
}

func TestProjectBudgetIncludesParentEntries(t *testing.T) {
	e := &tidyEnv{root: t.TempDir(), cacheDisk: fakeDisk(30*gb, 100*gb, 0)}
	root := filepath.Join(e.root, "cache")
	if err := os.MkdirAll(filepath.Join(root, "project", "job"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "index"), make([]byte, 8192), 0600); err != nil {
		t.Fatal(err)
	}
	e.measureProjects()
	if want := dirBytes(root); e.cacheDisk.takt != want {
		t.Fatalf("budget counted %d, want %d", e.cacheDisk.takt, want)
	}
}
