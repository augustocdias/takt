//go:build !windows

package coord

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"takt.now/takt/internal/model"
)

// The builds folder is the takt group's to write, so a member can put a FIFO
// at VERSION, where a read waits for a writer that never comes. The start
// reads the stamp before it serves anything, and must get past one.
func TestStartupGetsPastAFifoAtTheStamp(t *testing.T) {
	setHome(t, t.TempDir())
	old := model.BuildVersion
	model.BuildVersion = "1.2.3"
	t.Cleanup(func() { model.BuildVersion = old })
	dir := BinDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	stamp := filepath.Join(dir, buildsVersionFile)
	if err := unix.Mkfifo(stamp, 0o644); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	go func() {
		defer close(started)
		dropStaleBuilds()
	}()
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("the start waits on a FIFO at VERSION")
	}
	// The coordinator's own stamp replaces the FIFO.
	if fi, err := os.Lstat(stamp); err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("a FIFO is still at VERSION: %v %v", fi, err)
	}
	if b, err := os.ReadFile(stamp); err != nil || strings.TrimSpace(string(b)) != "1.2.3" {
		t.Fatalf("VERSION: %q %v", b, err)
	}
	c, err := New(Config{StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
}
