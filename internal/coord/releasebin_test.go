package coord

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"takt.now/takt/internal/model"
)

// A coordinator installed from a release fetches the build a machine of
// another kind needs from its own release, checked against its checksums,
// and serves it from BinDir after.
func TestCoordinatorFetchesAnotherOSBuildFromItsRelease(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	old := model.BuildVersion
	model.BuildVersion = "1.2.3"
	t.Cleanup(func() { model.BuildVersion = old })

	var tgz, zbuf bytes.Buffer
	gz := gzip.NewWriter(&tgz)
	tw := tar.NewWriter(gz)
	for _, f := range []struct{ name, body string }{{"./README.md", "readme"}, {"./takt", "darwin takt"}} {
		_ = tw.WriteHeader(&tar.Header{Name: f.name, Mode: 0o755, Size: int64(len(f.body)), Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte(f.body))
	}
	_ = tw.Close()
	_ = gz.Close()
	zw := zip.NewWriter(&zbuf)
	for _, f := range []struct{ name, body string }{{"takt.exe", "windows takt"}, {"takt-worker.exe", "windowless takt"}} {
		w, _ := zw.Create(f.name)
		_, _ = w.Write([]byte(f.body))
	}
	_ = zw.Close()
	sum := func(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
	files := map[string][]byte{
		"takt_1.2.3_darwin_arm64.tar.gz": tgz.Bytes(),
		"takt_1.2.3_windows_amd64.zip":   zbuf.Bytes(),
		"takt_1.2.3_linux_arm64.tar.gz":  []byte("tampered"),
	}
	sums := fmt.Sprintf("%s  takt_1.2.3_darwin_arm64.tar.gz\n%s  takt_1.2.3_windows_amd64.zip\n%s  takt_1.2.3_linux_arm64.tar.gz\n",
		sum(tgz.Bytes()), sum(zbuf.Bytes()), strings.Repeat("0", 64))
	gets := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gets++
		name := strings.TrimPrefix(r.URL.Path, "/v1.2.3/")
		if name == "checksums.txt" {
			_, _ = w.Write([]byte(sums))
			return
		}
		if b, ok := files[name]; ok {
			_, _ = w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	t.Setenv("TAKT_RELEASE_URL", srv.URL+"/v1.2.3")
	// The folder is the takt group's to write: a link planted at the
	// download's name must not be written through.
	var secret string
	if runtime.GOOS != "windows" {
		secret = filepath.Join(t.TempDir(), "link-key")
		if err := os.WriteFile(secret, []byte("OPENSSH PRIVATE KEY"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(BinDir(), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(secret, filepath.Join(BinDir(), "takt-darwin-arm64.download")); err != nil {
			t.Fatal(err)
		}
	}

	ctx := context.Background()
	for file, want := range map[string]string{
		"takt-darwin-arm64":             "darwin takt",
		"takt-windows-amd64.exe":        "windows takt",
		"takt-worker-windows-amd64.exe": "windowless takt",
	} {
		p, err := fetchReleaseBuild(ctx, file)
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		if b, _ := os.ReadFile(p); string(b) != want {
			t.Fatalf("%s: %q", file, b)
		}
	}
	before := gets
	if secret != "" {
		if b, _ := os.ReadFile(secret); string(b) != "OPENSSH PRIVATE KEY" {
			t.Fatalf("wrote through a planted download link: %q", b)
		}
		if fi, err := os.Lstat(filepath.Join(BinDir(), "takt-darwin-arm64")); err != nil || !fi.Mode().IsRegular() {
			t.Fatalf("takt-darwin-arm64: %v %v", fi, err)
		}
	}
	if _, err := fetchReleaseBuild(ctx, "takt-darwin-arm64"); err != nil || gets != before {
		t.Fatalf("fetched again (%d gets): %v", gets-before, err)
	}
	if _, err := fetchReleaseBuild(ctx, "takt-linux-arm64"); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("a build that doesn't match its checksum: %v", err)
	}
	model.BuildVersion = "1.2.3+abcdef0"
	if _, err := fetchReleaseBuild(ctx, "takt-darwin-amd64"); err == nil || !strings.Contains(err.Error(), "development build") {
		t.Fatalf("a development build: %v", err)
	}
}

// Builds a deploy left beside a coordinator that a package later replaced
// are another version's: the coordinator drops them as it starts, and
// keeps builds stamped with its own version.
func TestCoordinatorDropsBuildsOfAnotherVersion(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	old := model.BuildVersion
	model.BuildVersion = "1.2.3"
	t.Cleanup(func() { model.BuildVersion = old })
	dir := BinDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	put := func(version string) {
		for _, f := range []string{"takt-darwin-arm64", "takt-worker-windows-amd64.exe"} {
			_ = os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o755)
		}
		_ = os.WriteFile(filepath.Join(dir, "VERSION"), []byte(version+"\n"), 0o644)
	}
	put("1.2.3+abcdef0")
	if got := dropStaleBuilds(); len(got) != 2 {
		t.Fatalf("dropped %v", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "takt-darwin-arm64")); err == nil {
		t.Fatal("kept another version's build")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "VERSION")); strings.TrimSpace(string(b)) != "1.2.3" {
		t.Fatalf("VERSION: %q", b)
	}
	put("1.2.3")
	if got := dropStaleBuilds(); len(got) != 0 {
		t.Fatalf("dropped its own version's builds: %v", got)
	}
	// No stamp at all (a deploy from before it): another version's too.
	_ = os.Remove(filepath.Join(dir, "VERSION"))
	if got := dropStaleBuilds(); len(got) != 2 {
		t.Fatalf("unstamped: dropped %v", got)
	}
}

// The folder is the takt group's to write, so a member can plant a link at the
// staged stamp's name after a start removed the one there. The write must
// refuse it, or the coordinator writes a file as its own account.
func TestCoordinatorDoesNotWriteThroughALinkPlantedAtTheStamp(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a symlink, which Windows refuses without Developer Mode")
	}
	t.Setenv("HOME", t.TempDir())
	old := model.BuildVersion
	model.BuildVersion = "1.2.3"
	t.Cleanup(func() { model.BuildVersion = old })
	dir := BinDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(t.TempDir(), "link-key")
	if err := os.WriteFile(secret, []byte("OPENSSH PRIVATE KEY"), 0o600); err != nil {
		t.Fatal(err)
	}
	stamp := filepath.Join(dir, buildsVersionFile)
	// Planted as fast as the start clears it, so some run finds the link
	// where it means to write: the window between the remove and the open.
	stop := make(chan struct{})
	var planted sync.WaitGroup
	planted.Add(1)
	go func() {
		defer planted.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			_ = os.Remove(stamp + ".tmp")
			_ = os.Symlink(secret, stamp+".tmp")
		}
	}()
	for i := 0; i < 20000; i++ {
		// Another version's stamp, so every run writes one.
		_ = os.Remove(stamp)
		dropStaleBuilds()
	}
	close(stop)
	planted.Wait()

	if b, _ := os.ReadFile(secret); string(b) != "OPENSSH PRIVATE KEY" {
		t.Fatalf("wrote through a planted VERSION.tmp: %q", b)
	}
}

// The Nix module links VERSION and the builds into the read-only store, so
// the stamp is replaced, not written through: a write through the link
// fails and every start after would drop the builds again.
func TestCoordinatorReplacesAStampLinkedIntoTheStore(t *testing.T) {
	if runtime.GOOS == "windows" {
		// The test is about a link into the store, which os.Symlink refuses
		// without Developer Mode.
		t.Skip("needs a symlink, which Windows refuses without Developer Mode")
	}
	t.Setenv("HOME", t.TempDir())
	old := model.BuildVersion
	model.BuildVersion = "1.2.3"
	t.Cleanup(func() { model.BuildVersion = old })
	store := t.TempDir()
	storeStamp := filepath.Join(store, "VERSION")
	if err := os.WriteFile(storeStamp, []byte("1.2.2\n"), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(store, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(store, 0o755) })
	dir := BinDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	stamp := filepath.Join(dir, "VERSION")
	if err := os.Symlink(storeStamp, stamp); err != nil {
		t.Fatal(err)
	}
	// An interrupted start can leave a staged file this process cannot write.
	if err := os.Symlink(storeStamp, stamp+".tmp"); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "takt-darwin-arm64"), []byte("x"), 0o755)

	if got := dropStaleBuilds(); len(got) != 1 {
		t.Fatalf("dropped %v", got)
	}
	fi, err := os.Lstat(stamp)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode()&os.ModeSymlink != 0 || fi.Mode().Perm()&0o200 == 0 {
		t.Fatalf("VERSION: %v", fi.Mode())
	}
	if _, err := os.Lstat(stamp + ".tmp"); err == nil {
		t.Fatal("left a staged VERSION.tmp behind")
	}
	if b, _ := os.ReadFile(stamp); strings.TrimSpace(string(b)) != "1.2.3" {
		t.Fatalf("VERSION: %q", b)
	}
	if b, _ := os.ReadFile(storeStamp); strings.TrimSpace(string(b)) != "1.2.2" {
		t.Fatalf("the store's VERSION: %q", b)
	}
}
