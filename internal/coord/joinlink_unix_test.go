//go:build !windows

package coord

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"takt.now/takt/internal/worker"
)

// plantedLink puts a link to target at p, as a member of the takt group can
// in the builds folder. A suite running as root makes links root's, which is
// what the module's store links are, so it hands this one to nobody first.
func plantedLink(t *testing.T, target, p string) {
	t.Helper()
	if err := os.Symlink(target, p); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() == 0 {
		if err := os.Lchown(p, 65534, -1); err != nil {
			t.Fatal(err)
		}
	}
}

// The builds folder is the takt group's to write (nix/nixos.nix), and the
// join line's binaries need no token: a link planted there must not read
// another file. The coordinator's state and its link key are this account's,
// mode 0600, and a link served through would hand them to anyone who asks.
func TestTheBinRoutesDoNotServeAPlantedLink(t *testing.T) {
	setHome(t, t.TempDir())
	c, err := New(Config{StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	secret := filepath.Join(t.TempDir(), "link-key")
	if err := os.WriteFile(secret, []byte("OPENSSH PRIVATE KEY"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A name this coordinator is not: it is served from the folder or not at
	// all, so nothing stands in for it.
	name := "takt-linux-amd64"
	if runtime.GOOS == "linux" && runtime.GOARCH == "amd64" {
		name = "takt-darwin-arm64"
	}
	serve := func(handler func(http.ResponseWriter, *http.Request), url string) string {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", url, nil)
		req.SetPathValue("file", name)
		handler(rec, req)
		return rec.Body.String()
	}
	if err := os.MkdirAll(BinDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	plantedLink(t, secret, filepath.Join(BinDir(), name))
	if body := serve(c.serveBinary, "/bin/"+name); strings.Contains(body, "PRIVATE KEY") {
		t.Fatalf("served a file outside the builds folder through a planted link: %q", body)
	}
	// The canary route reads the folder it stages builds in the same way.
	dir := worker.CanaryStagingDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "VERSION"), []byte("0.1.0+abc1234\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	plantedLink(t, secret, filepath.Join(dir, name))
	if body := serve(c.serveCanaryBinary, "/bin/canary/"+name); strings.Contains(body, "PRIVATE KEY") {
		t.Fatalf("served a file outside the canary folder through a planted link: %q", body)
	}
}

// rootOwned is what the store's builds are, and a group member's file is
// not: this machine has only root's side to show.
func TestRootOwnedSeesTheStoresFiles(t *testing.T) {
	for _, p := range []string{"/etc/passwd", "/bin/sh", "/usr/bin/env"} {
		fi, err := os.Stat(p)
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		if !rootOwned(fi) {
			t.Fatalf("%s is not root's, so the store's builds would not be served", p)
		}
		return
	}
	t.Skip("no root-owned file on this machine")
}

// A link root made, to a file root owns, is what the module puts in the
// folder for a joining machine: it is still served. Only a suite running as
// root can make one, and that is what a module host's folder holds.
func TestTheModulesStoreLinkIsServed(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the module that links the store's builds into the folder is NixOS's")
	}
	if os.Geteuid() != 0 {
		t.Skip("only root can make the link the module makes")
	}
	setHome(t, t.TempDir())
	c, err := New(Config{StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	store := filepath.Join(t.TempDir(), "takt-darwin-arm64")
	if err := os.WriteFile(store, []byte("from the store"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(BinDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(store, filepath.Join(BinDir(), "takt-darwin-arm64")); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/bin/takt-darwin-arm64", nil)
	req.SetPathValue("file", "takt-darwin-arm64")
	c.serveBinary(rec, req)
	if rec.Code != 200 || rec.Body.String() != "from the store" {
		t.Fatalf("the module's link: %d %q", rec.Code, rec.Body.String())
	}
}

// The builds folder is the takt group's to write, so a member can replace the
// link the module made in it. servedFile reads the owner of one entry and
// resolves another if it does: a link swapped in between must be refused, not
// followed, or a root-owned file the member named is served as a build.
func TestServedFileDoesNotFollowALinkSwappedInDuringTheResolve(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the module that links the store's builds into the folder is NixOS's")
	}
	if os.Geteuid() != 0 {
		t.Skip("only root can make the link the module makes")
	}
	dir := t.TempDir()
	store := filepath.Join(t.TempDir(), "takt-linux-amd64")
	if err := os.WriteFile(store, []byte("from the store"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Root owns both files, so both pass the check that the target is root's:
	// only the link root made may select what is served.
	disclosed := filepath.Join(t.TempDir(), "link-key")
	if err := os.WriteFile(disclosed, []byte("OPENSSH PRIVATE KEY"), 0o600); err != nil {
		t.Fatal(err)
	}
	disclosedFI, err := os.Stat(disclosed)
	if err != nil {
		t.Fatal(err)
	}
	// Two links to put at the entry, so it never holds one of another owner
	// than it says: root's to the store's build, a member's to the other file.
	roots := filepath.Join(dir, "root.link")
	member := filepath.Join(dir, "member.link")
	if err := os.Symlink(store, roots); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(disclosed, member); err != nil {
		t.Fatal(err)
	}
	if err := os.Lchown(member, 65534, -1); err != nil {
		t.Skipf("no second uid for a group member's link: %v", err)
	}
	name := "takt-linux-amd64"
	entry := filepath.Join(dir, name)
	stop := make(chan struct{})
	var rootsPut atomic.Int64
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
			if os.Link(roots, entry) == nil {
				rootsPut.Add(1)
			}
			_ = os.Remove(entry)
			_ = os.Link(member, entry)
		}
	}()
	served := 0
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		p, _, err := servedFile(dir, name)
		if err != nil {
			continue
		}
		served++
		if fi, err := os.Stat(p); err == nil && os.SameFile(fi, disclosedFI) {
			t.Fatalf("followed a link a group member swapped in: %s", p)
		}
	}
	close(stop)
	swapping.Wait()
	if served == 0 || rootsPut.Load() == 0 {
		t.Fatalf("the link was never swapped: %d served, %d of root's", served, rootsPut.Load())
	}
}

// The host's worker reads the Windows build as this account too, so a link
// planted in the folder must not reach a job's VM as its build.
func TestAPlantedLinkIsNoWindowsVMBuild(t *testing.T) {
	setHome(t, t.TempDir())
	secret := filepath.Join(t.TempDir(), "link-key")
	if err := os.WriteFile(secret, []byte("OPENSSH PRIVATE KEY"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(BinDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	build := filepath.Join(BinDir(), worker.WindowsBinary)
	plantedLink(t, secret, build)
	if p, err := windowsVMBinary(false); err == nil {
		t.Fatalf("a planted link is a Windows build: %q", p)
	}
	// A deployee's copy is.
	if err := os.Remove(build); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(build, []byte("exe"), 0o755); err != nil {
		t.Fatal(err)
	}
	if p, err := windowsVMBinary(false); err != nil || p != build {
		t.Fatalf("a published Windows build: %q %v", p, err)
	}
}
