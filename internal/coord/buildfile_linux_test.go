//go:build linux

package coord

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A group member swapping the builds folder's entry is what servedFile's
// ownership check and its resolve must not see apart. No root is needed to
// see the pair entryAt returns: a link's size is the length of the target, so
// a target of one length and a FileInfo of another are two entries.
func TestEntryAtReadsTheEntryAndItsTargetAsOne(t *testing.T) {
	dir := t.TempDir()
	near := filepath.Join(dir, "near")
	far := filepath.Join(dir, strings.Repeat("f", 64))
	for _, p := range []string{near, far} {
		if err := os.WriteFile(p, []byte("build"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Two links to put at the entry, so it only ever holds one of them.
	short := filepath.Join(dir, "short.link")
	long := filepath.Join(dir, "long.link")
	if err := os.Symlink(near, short); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(far, long); err != nil {
		t.Fatal(err)
	}
	name := "takt-linux-amd64"
	entry := filepath.Join(dir, name)
	stop := make(chan struct{})
	var putting int64
	var swapping sync.WaitGroup
	swapping.Add(1)
	go func() {
		defer swapping.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			_ = os.Remove(entry)
			_ = os.Link(short, entry)
			_ = os.Remove(entry)
			if os.Link(long, entry) == nil {
				atomic.AddInt64(&putting, 1)
			}
		}
	}()
	shortRead, longRead := 0, 0
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		fi, target, err := entryAt(dir, name)
		if err != nil {
			continue
		}
		if fi.Mode()&os.ModeSymlink == 0 || int(fi.Size()) != len(target) {
			t.Fatalf("read %v with target %q, of another entry", fi.Mode(), target)
		}
		if target == near {
			shortRead++
		} else {
			longRead++
		}
	}
	close(stop)
	swapping.Wait()
	if shortRead == 0 || longRead == 0 || atomic.LoadInt64(&putting) == 0 {
		t.Fatalf("the entry was never swapped: %d short, %d long, %d plants", shortRead, longRead, putting)
	}
}
