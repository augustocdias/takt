//go:build !windows

package worker

import (
	"archive/tar"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"takt.now/takt/internal/gitship"
	"takt.now/takt/internal/model"
)

func TestCheckoutJobPutsWithReposWhereTheySatBesideIt(t *testing.T) {
	for _, clone := range []bool{true, false} {
		req, remote := withJob(t)
		cache := t.TempDir()
		root, repoRoot, objects, err := checkoutJob(cache, req, remote, clone, nil)
		if err != nil {
			t.Fatal(err)
		}
		if root != gitship.JobRoot(cache, req.RepoID, req.JobID) || repoRoot != filepath.Join(root, "apps", "app") {
			t.Fatalf("root %s checkout %s", root, repoRoot)
		}
		if jobRootOf(repoRoot, req) != root {
			t.Fatalf("root of %s is %s", repoRoot, jobRootOf(repoRoot, req))
		}
		// The app's relative path reaches the library's uncommitted change.
		data, err := os.ReadFile(filepath.Join(repoRoot, "..", "..", "lib", "version"))
		if err != nil || string(data) != "uncommitted\n" {
			t.Fatalf("clone=%v: ../../lib/version from the app: %q %v", clone, data, err)
		}
		if clone && len(objects) != 2 {
			t.Fatalf("objects %v", objects)
		}
		env := withEnv(req, root, hostJoin)
		if len(env) != 1 || env[0] != "TAKT_WITH_LIB="+filepath.Join(root, "lib") {
			t.Fatalf("env %v", env)
		}
	}
}

func TestCheckoutJobWithoutWithReposIsTheRoot(t *testing.T) {
	req, remote := withJob(t)
	req.With, req.RepoPath = nil, ""
	cache := t.TempDir()
	root, repoRoot, _, err := checkoutJob(cache, req, remote, true, nil)
	if err != nil || root != repoRoot || jobRootOf(repoRoot, req) != root {
		t.Fatalf("root %s checkout %s: %v", root, repoRoot, err)
	}
	if _, err := os.Stat(filepath.Join(root, "run.sh")); err != nil {
		t.Fatal(err)
	}
}

func TestWindowsVMGetsEachCheckoutInItsPlace(t *testing.T) {
	app, lib := t.TempDir(), t.TempDir()
	_ = os.WriteFile(filepath.Join(app, "run.cmd"), []byte("type ..\\lib\\version"), 0o644)
	_ = os.WriteFile(filepath.Join(lib, "version"), []byte("1"), 0o644)
	var buf bytes.Buffer
	if err := writeJobTar(&buf, []jobTarPart{{dir: app, prefix: "w/app"}, {dir: lib, prefix: "w/lib"}}, "exit 0\n"); err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	tr := tar.NewReader(&buf)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		names[h.Name] = true
	}
	for _, want := range []string{"w/app/run.cmd", "w/lib/version", "takt/job.ps1"} {
		if !names[want] {
			t.Errorf("no %s in %v", want, names)
		}
	}
	s := winJobScript([]string{"TAKT_WITH_LIB=" + winJoin(`C:\w`, "lib")}, []string{"app", "lib"}, "app/crates/cli", "", "cargo build")
	for _, want := range []string{
		"$env:TAKT_WITH_LIB = 'C:\\w\\lib'\n",
		"Set-Location -LiteralPath 'C:\\w\\app'\nif (Test-Path -LiteralPath '.git') { git reset -q }\n",
		"Set-Location -LiteralPath 'C:\\w\\lib'\nif (Test-Path -LiteralPath '.git') { git reset -q }\n",
		"Set-Location -LiteralPath 'C:\\w\\app\\crates\\cli'\n",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q in\n%s", want, s)
		}
	}
}

// TAKT_DOCKER_TEST=1: the container sees the job's root, so the app's
// relative path reaches the library, and TAKT_WITH_LIB says where it is.
func TestContainerMountsTheWithRepos(t *testing.T) {
	dockerTest(t)
	req, remote := withJob(t)
	cache := t.TempDir()
	root, repoRoot, objects, err := checkoutJob(cache, req, remote, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.objectsDir, req.withObjects = objects[0], objects[1:]
	req.WorkDir = repoRoot
	req.Command = `sh run.sh && echo "with=$TAKT_WITH_LIB" && git -C "$TAKT_WITH_LIB" status --short`
	req.Container = &model.Container{Image: "alpine/git:latest"}
	var out bytes.Buffer
	res := runInContainer(t.Context(), req, repoRoot, &out)
	if res.ExitCode != 0 || !strings.Contains(out.String(), "uncommitted") || !strings.Contains(out.String(), "with="+filepath.Join(root, "lib")) {
		t.Fatalf("exit %d infra=%q: %s", res.ExitCode, res.InfraError, out.String())
	}
}

func TestCheckoutJobPutsSubmodulesInsideTheCheckout(t *testing.T) {
	req, remote := withJob(t)
	req.RepoPath = ""
	req.With[0].Path, req.With[0].Submodule = "plugins/lib", true
	cache := t.TempDir()
	root, repoRoot, _, err := checkoutJob(cache, req, remote, true, nil)
	if err != nil || root != repoRoot {
		t.Fatalf("root %s checkout %s: %v", root, repoRoot, err)
	}
	data, err := os.ReadFile(filepath.Join(repoRoot, "plugins", "lib", "version"))
	if err != nil || string(data) != "uncommitted\n" {
		t.Fatalf("plugins/lib/version: %q %v", data, err)
	}
	if env := withEnv(req, root, hostJoin); len(env) != 0 {
		t.Fatalf("env %v", env)
	}
}

func TestRefuseSubmoduleSymlinkAndOccupiedPath(t *testing.T) {
	root := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "outside")); err != nil {
		t.Fatal(err)
	}
	if emptyPlace(root, "outside/plugin") || emptyPlace(filepath.Dir(root), filepath.Base(root)) {
		t.Fatal("unsafe checkout location")
	}
}

func TestWindowsTarGivesSubmodulesIndependentGitDirectories(t *testing.T) {
	root := t.TempDir()
	nested := filepath.Join(root, "plugins", "lib")
	if err := os.MkdirAll(filepath.Join(nested, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"version", ".git/private"} {
		if err := os.WriteFile(filepath.Join(nested, name), []byte("synthetic"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	if err := writeJobTar(&buf, []jobTarPart{{dir: root, prefix: "w"}, {dir: nested, prefix: "w/plugins/lib"}}, ""); err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(&buf)
	seen := map[string]int{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		seen[h.Name]++
	}
	if seen["w/plugins/lib/version"] != 1 || seen["w/plugins/lib/.git/private"] != 0 {
		t.Fatal(seen)
	}
	script := winJobScript(nil, []string{"", "plugins/lib"}, "", "", "echo ok")
	if strings.LastIndex(script, `Set-Location -LiteralPath 'C:\w'`) < strings.Index(script, `Set-Location -LiteralPath 'C:\w\plugins\lib'`) {
		t.Fatal("did not return to job root")
	}
}
