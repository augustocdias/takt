package coord

import (
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"takt.now/takt/internal/link"
	"takt.now/takt/internal/worker"
)

func TestJoinTokensBindRejoinAndRevoke(t *testing.T) {
	ts := &tokenStore{path: filepath.Join(t.TempDir(), "tokens.json")}
	first, _ := ts.mint()
	if name, err := ts.auth(first, link.Hello{Machine: "Build-Mac.local"}); err != nil || name != "build-mac" {
		t.Fatalf("first join: %q %v", name, err)
	}
	// Bound: the same token keeps its name whatever the worker says later.
	if name, _ := ts.auth(first, link.Hello{Machine: "other"}); name != "build-mac" {
		t.Fatalf("token moved to %q", name)
	}
	if _, err := ts.auth("tkj_nope", link.Hello{Machine: "x"}); err == nil || !strings.Contains(err.Error(), "unknown token") {
		t.Fatalf("unknown token: %v", err)
	}
	// Another machine with a join line of its own can't take the name: the
	// machine that has it stays in the fleet, and keeps its token.
	other, _ := ts.mint()
	if _, err := ts.auth(other, link.Hello{Machine: "build-mac"}); err == nil || !strings.Contains(err.Error(), "in the fleet already") || !strings.Contains(err.Error(), "--replace build-mac") {
		t.Fatalf("a new token took a name in use: %v", err)
	}
	if name, err := ts.auth(first, link.Hello{Machine: "build-mac"}); err != nil || name != "build-mac" {
		t.Fatalf("the machine lost its name to a token that was refused: %q %v", name, err)
	}
	// The refused token is still unused: it joins under another name.
	if name, err := ts.auth(other, link.Hello{Machine: "build-mac-2"}); err != nil || name != "build-mac-2" {
		t.Fatalf("under another name: %q %v", name, err)
	}
	// The same machine, joining again with a new line, shows the credential
	// it has: it keeps its name, and the old one stops.
	second, _ := ts.mint()
	if name, err := ts.auth(second, link.Hello{Machine: "build-mac", Previous: first}); err != nil || name != "build-mac" {
		t.Fatalf("rejoin: %q %v", name, err)
	}
	if _, err := ts.auth(first, link.Hello{Machine: "build-mac"}); !errors.Is(err, link.ErrRevoked) {
		t.Fatalf("old token after rejoin: %v", err)
	}
	// A credential of another machine proves nothing about this name.
	third, _ := ts.mint()
	if _, err := ts.auth(third, link.Hello{Machine: "build-mac", Previous: other}); err == nil {
		t.Fatal("another machine's credential took the name")
	}
	// The wiped Mac: the person on the coordinator prints a line that
	// replaces it (takt join-command --replace), good for that name only.
	x, err := JoinOptions{Name: "build-mac", Replace: true}.token()
	if err != nil {
		t.Fatal(err)
	}
	wiped, _ := ts.mintToken(x)
	if _, err := ts.auth(wiped, link.Hello{Machine: "tower"}); err == nil || !strings.Contains(err.Error(), "joins build-mac") {
		t.Fatalf("a line made for one machine joined as another: %v", err)
	}
	if name, err := ts.auth(wiped, link.Hello{Machine: "build-mac"}); err != nil || name != "build-mac" {
		t.Fatalf("replace: %q %v", name, err)
	}
	if _, err := ts.auth(second, link.Hello{Machine: "build-mac"}); !errors.Is(err, link.ErrRevoked) {
		t.Fatalf("the replaced machine's token: %v", err)
	}
	second = wiped
	if _, err := (JoinOptions{Replace: true}).token(); err == nil {
		t.Fatal("a line that replaces no machine in particular")
	}
	if !ts.revoke("build-mac") {
		t.Fatal("nothing revoked")
	}
	if _, err := ts.auth(second, link.Hello{Machine: "build-mac"}); !errors.Is(err, link.ErrRevoked) {
		t.Fatalf("after takt remove: %v", err)
	}
	// Removed, its name is free: the machine joins again as itself.
	again, _ := ts.mint()
	if name, err := ts.auth(again, link.Hello{Machine: "build-mac"}); err != nil || name != "build-mac" {
		t.Fatalf("joining again after takt remove: %q %v", name, err)
	}
	if _, err := ts.auth(func() string { s, _ := ts.mint(); return s }(), link.Hello{Machine: "local"}); err == nil {
		t.Fatal("a worker took the name local")
	}
}

// An approved request's token joins as the name that was approved, and the
// coordinator's own machine joins itself again under its name.
func TestTokensAreBoundToTheNameTheyWereMadeFor(t *testing.T) {
	c, err := New(Config{StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.linkPin, c.linkPort = "sha256//k=", "7743"
	tower, _ := c.tokens.mint()
	if _, err := c.tokens.auth(tower, link.Hello{Machine: "tower"}); err != nil {
		t.Fatal(err)
	}
	r, err := c.askPair(PairRequest{Machine: "laptop"}, "10.0.0.9")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.DecidePair(r.Code, true); err != nil {
		t.Fatal(err)
	}
	tok := c.pollPair(r.ID).Token
	if _, err := c.tokens.auth(tok, link.Hello{Machine: "tower"}); err == nil {
		t.Fatal("a machine approved as laptop joined as tower")
	}
	if name, err := c.tokens.auth(tower, link.Hello{Machine: "tower"}); err != nil || name != "tower" {
		t.Fatalf("tower lost its place: %q %v", name, err)
	}
	if name, err := c.tokens.auth(tok, link.Hello{Machine: "laptop"}); err != nil || name != "laptop" {
		t.Fatalf("the approved machine: %q %v", name, err)
	}
	for i := 0; i < 2; i++ { // takt setup again on the coordinator's machine
		cfg, err := c.joinSelf("desk")
		if err != nil {
			t.Fatal(err)
		}
		if name, err := c.tokens.auth(cfg.Token, link.Hello{Machine: "desk"}); err != nil || name != "desk" {
			t.Fatalf("the coordinator's own machine, join %d: %q %v", i+1, name, err)
		}
	}
	// takt join --name Build-Box: the name as the worker's is read.
	x, err := JoinOptions{Name: "VPS-1"}.token()
	if err != nil || x.For != "vps-1" {
		t.Fatalf("a name in capitals: %+v %v", x, err)
	}
	tok, _ = c.tokens.mintToken(x)
	if _, err := c.tokens.auth(tok, link.Hello{Machine: "tower"}); err == nil {
		t.Fatal("takt join's token for vps-1 joined as tower")
	}
}

func TestUnusedJoinTokensExpireAndFailedSetupsForgetTheirs(t *testing.T) {
	ts := &tokenStore{path: filepath.Join(t.TempDir(), "tokens.json")}
	tok, _ := ts.mint()
	ts.forget(tok)
	if _, err := ts.auth(tok, link.Hello{Machine: "vm"}); err == nil {
		t.Fatal("a forgotten token still joined")
	}
	old, _ := ts.mint()
	toks := ts.load()
	toks[len(toks)-1].Created = time.Now().Add(-2 * UnusedTokenTTL)
	_ = ts.save(toks)
	if _, err := ts.auth(old, link.Hello{Machine: "vm"}); err == nil {
		t.Fatal("an expired unused token still joined")
	}
}

func TestOnlyAJoinedTokenCanSayGoodbye(t *testing.T) {
	ts := &tokenStore{path: filepath.Join(t.TempDir(), "tokens.json")}
	unused, _ := ts.mint()
	if ts.machineFor(unused) != "" {
		t.Fatal("an unused token named a machine")
	}
	joined, _ := ts.mint()
	_, _ = ts.auth(joined, link.Hello{Machine: "build-mac"})
	if ts.machineFor(joined) != "build-mac" {
		t.Fatal("a joined token didn't name its machine")
	}
	if _, err := ts.auth(unused, link.Hello{Machine: "x"}); err != nil {
		t.Fatalf("machineFor bound the unused token: %v", err)
	}
}

func TestCanaryBuildsAreServedWithTheirVersion(t *testing.T) {
	setHome(t, t.TempDir())
	c, err := New(Config{StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/bin/canary/takt-linux-amd64", nil)
	req.SetPathValue("file", "takt-linux-amd64")
	c.serveCanaryBinary(rec, req)
	if rec.Code != 404 {
		t.Fatalf("served a canary with nothing staged: %d", rec.Code)
	}
	dir := worker.CanaryStagingDir()
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "VERSION"), []byte("0.1.0+abc1234\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "takt-linux-amd64"), []byte("bin"), 0o755)
	rec = httptest.NewRecorder()
	c.serveCanaryBinary(rec, req)
	if rec.Code != 200 || rec.Header().Get("X-Takt-Canary-Version") != "0.1.0+abc1234" || rec.Body.String() != "bin" {
		t.Fatalf("got %d %q %q", rec.Code, rec.Header().Get("X-Takt-Canary-Version"), rec.Body.String())
	}
}

func TestAFreshCoordinatorServesItsOwnBinaryToMachinesLikeIt(t *testing.T) {
	setHome(t, t.TempDir())
	c, err := New(Config{StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	get := func(file string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/bin/"+file, nil)
		req.SetPathValue("file", file)
		c.serveBinary(rec, req)
		return rec
	}
	own := "takt-" + runtime.GOOS + "-" + runtime.GOARCH + exeSuffix()
	self, _ := os.Executable()
	want, _ := os.ReadFile(self)
	if rec := get(own); rec.Code != 200 || rec.Body.Len() != len(want) {
		t.Fatalf("nothing in BinDir: own binary got %d, %d bytes, want %d", rec.Code, rec.Body.Len(), len(want))
	}
	other := "takt-linux-arm64"
	if own == other {
		other = "takt-linux-amd64"
	}
	if rec := get(other); rec.Code != 404 || !strings.Contains(rec.Body.String(), BinDir()) {
		t.Fatalf("another platform with nothing in BinDir: %d %q", rec.Code, rec.Body.String())
	}
	_ = os.MkdirAll(BinDir(), 0o755)
	_ = os.WriteFile(filepath.Join(BinDir(), own), []byte("published"), 0o755)
	if rec := get(own); rec.Body.String() != "published" {
		t.Fatalf("a published build lost to the coordinator's own: %q", rec.Body.String()[:min(20, rec.Body.Len())])
	}
}

func TestUpgradeHintRequiresJoinedWorker(t *testing.T) {
	c := &Coordinator{tokens: &tokenStore{path: filepath.Join(t.TempDir(), "tokens.json")}}
	tok, _ := c.tokens.mint()
	req := httptest.NewRequest("POST", "/worker/upgrading", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	c.workerUpgrading(rec, req)
	if rec.Code != 401 {
		t.Fatalf("unjoined worker got %d", rec.Code)
	}
	if _, err := c.tokens.auth(tok, link.Hello{Machine: "box"}); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	c.workerUpgrading(rec, req)
	deadline, ok := c.upgrading.Load("box")
	if rec.Code != 204 || !ok || !deadline.(time.Time).After(time.Now()) {
		t.Fatalf("status %d, deadline %v", rec.Code, deadline)
	}
}
