package worker

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

const gb = uint64(1 << 30)

// fakeDisk is a disk whose free space grows by what each removal frees.
func fakeDisk(free, size, takt uint64) *tidyDisk {
	d := &tidyDisk{name: "the fake disk", free: free, size: size, takt: takt}
	d.stat = func() (uint64, uint64, bool) { return d.free, d.size, true }
	return d
}

func names(items []tidyItem) map[string]bool {
	m := map[string]bool{}
	for _, it := range items {
		m[it.what] = it.expired
	}
	return m
}

// Checkouts piled up on every worker (on a Windows machine, under
// %LOCALAPPDATA%\takt\cache\worktrees): a job's checkout goes a day after
// the job ended and its record a week after, sooner under pressure, and
// never while an attempt of the job runs.
func TestJobCheckoutsGoOnceTheJobEndedAndAged(t *testing.T) {
	root, jobs := t.TempDir(), t.TempDir()
	now := time.Now()
	day := 24 * time.Hour
	at := func(p string, age time.Duration) {
		ts := now.Add(-age)
		_ = os.Chtimes(p, ts, ts)
	}
	// checkout makes a job's checkout, with a read-only file as git leaves
	// its objects, and its attempt's runtime directory, ended age ago (or
	// still running).
	checkout := func(job string, age time.Duration, running bool) (dir, record string) {
		dir = filepath.Join(root, "worktrees", "repo1", job)
		obj := filepath.Join(dir, ".git", "objects", "ab", "cdef")
		if err := os.MkdirAll(filepath.Dir(obj), 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(obj, []byte("blob"), 0o444)
		record = filepath.Join(jobs, job+"-r0")
		_ = os.MkdirAll(record, 0o755)
		if !running {
			res := filepath.Join(record, "result.json")
			_ = os.WriteFile(res, []byte(`{"exit_code":0}`), 0o600)
			at(res, age)
		}
		at(dir, 2*day) // made when the job started
		at(record, age)
		return dir, record
	}
	old, oldRecord := checkout("20261120-100000-aaaaaaaa", 10*day, false)
	yesterday, yesterdayRecord := checkout("20261129-100000-bbbbbbbb", 30*time.Hour, false)
	ended, _ := checkout("20261130-100000-cccccccc", 5*time.Hour, false)
	justEnded, _ := checkout("20261130-140000-dddddddd", 5*time.Minute, false)
	running, runningRecord := checkout("20261128-100000-eeeeeeee", 2*day, true)
	// A checkout with no record (a Windows VM's host copies it into the VM).
	loose := filepath.Join(root, "worktrees", "repo2", "20261125-100000-ffffffff")
	_ = os.MkdirAll(loose, 0o755)
	at(loose, 5*day)

	e := &tidyEnv{now: now, root: root, jobs: jobs}
	got := names(e.checkoutItems(context.Background()))
	what := func(p string) string {
		if strings.HasPrefix(p, jobs) {
			return "the record of job " + strings.TrimSuffix(filepath.Base(p), "-r0") + " (" + filepath.Base(p) + ")"
		}
		return "the checkout of job " + filepath.Base(p)
	}
	want := map[string]bool{
		what(old): true, what(oldRecord): true, // ended 10 days ago
		what(yesterday): true, what(yesterdayRecord): false, // the checkout's day is over, the record's week isn't
		what(ended): false, // within its day: only under pressure
		what(loose): true,
	}
	for p, expired := range want {
		if e, ok := got[p]; !ok || e != expired {
			t.Errorf("%s: listed %v, expired %v; want expired %v", p, ok, e, expired)
		}
	}
	for _, kept := range []string{justEnded, running, runningRecord} {
		if _, ok := got[what(kept)]; ok {
			t.Errorf("listed %s, which must stay", what(kept))
		}
	}

	// A pass with room removes only the expired ones, read-only files and all.
	e.cacheDisk = fakeDisk(50*gb, 100*gb, 0)
	runTidy(context.Background(), []tidyStep{{list: e.checkoutItems}}, &bytes.Buffer{})
	for _, p := range []string{old, oldRecord, yesterday, loose} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s not removed: %v", p, err)
		}
	}
	for _, p := range []string{yesterdayRecord, ended, justEnded, running, runningRecord} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("removed %s", p)
		}
	}
	// Under pressure the ended checkout goes too, but never the running one.
	e.cacheDisk = fakeDisk(1*gb, 100*gb, 0)
	runTidy(context.Background(), []tidyStep{{list: e.checkoutItems}}, &bytes.Buffer{})
	if _, err := os.Stat(ended); !os.IsNotExist(err) {
		t.Errorf("under pressure %s stayed", ended)
	}
	if _, err := os.Stat(running); err != nil {
		t.Error("under pressure the running job's checkout went")
	}
	// A repository with no checkouts left goes on the next pass.
	_ = os.RemoveAll(loose)
	e.checkoutItems(context.Background())
	if _, err := os.Stat(filepath.Dir(loose)); !os.IsNotExist(err) {
		t.Error("an empty repository directory stayed")
	}
}

// A mirror nothing shipped to or checked out of for two weeks goes, as the
// stores worktrees had of their own before they shared their repository's
// do; under pressure a younger one goes too, but never one with a checkout
// left or one used minutes ago. A bundle left half received goes after a
// day.
func TestIdleMirrorsGo(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	day := 24 * time.Hour
	mirror := func(id string, age time.Duration) string {
		dir := filepath.Join(root, "mirrors", id+".git")
		for _, sub := range []string{"refs/takt", "objects/pack"} {
			if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		_ = os.WriteFile(filepath.Join(dir, "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)
		ts := now.Add(-age)
		for _, p := range []string{dir, filepath.Join(dir, "refs/takt"), filepath.Join(dir, "objects/pack"), filepath.Join(dir, "HEAD")} {
			_ = os.Chtimes(p, ts, ts)
		}
		return dir
	}
	idle := mirror("fix-pr-1-0505b4fe", 20*day)
	used := mirror("app-11111111", 2*day)
	checkedOut := mirror("lib-22222222", 20*day)
	_ = os.MkdirAll(filepath.Join(root, "worktrees", "lib-22222222", "20261201-100000-aaaaaaaa"), 0o755)
	stale := filepath.Join(root, "mirrors", "receive-1.bundle")
	fresh := filepath.Join(root, "mirrors", "receive-2.bundle")
	for p, age := range map[string]time.Duration{stale: 2 * day, fresh: time.Hour} {
		_ = os.WriteFile(p, []byte("# v2 git bundle\n"), 0o644)
		ts := now.Add(-age)
		_ = os.Chtimes(p, ts, ts)
	}

	justUsed := mirror("web-33333333", 5*time.Minute)

	// With room, only the idle mirror and the stale bundle go.
	e := &tidyEnv{now: now, root: root, cacheDisk: fakeDisk(50*gb, 100*gb, 0)}
	runTidy(context.Background(), []tidyStep{{list: e.mirrorItems}}, &bytes.Buffer{})
	for _, p := range []string{idle, stale} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s not removed: %v", p, err)
		}
	}
	for _, p := range []string{used, checkedOut, fresh, justUsed} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("removed %s", p)
		}
	}
	// Under pressure the one used two days ago goes too; never one with a
	// checkout left, nor one used minutes ago.
	e.cacheDisk = fakeDisk(1*gb, 100*gb, 0)
	runTidy(context.Background(), []tidyStep{{list: e.mirrorItems}}, &bytes.Buffer{})
	if _, err := os.Stat(used); !os.IsNotExist(err) {
		t.Errorf("under pressure %s stayed", used)
	}
	for _, p := range []string{checkedOut, fresh, justUsed} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("removed %s", p)
		}
	}
}

func TestCachePreviewKeepsEmptyDirectories(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "cache", "project")
	if err := os.MkdirAll(project, 0o700); err != nil {
		t.Fatal(err)
	}
	e := &tidyEnv{root: root, preview: true}
	_ = e.cacheItems(context.Background())
	if _, err := os.Stat(project); err != nil {
		t.Fatalf("preview removed an empty project directory: %v", err)
	}
}

type mountedCheckout struct {
	dockerOps
	path string
}

func (m mountedCheckout) Containers(context.Context) ([]dContainer, error) {
	return []dContainer{{State: "running", Binds: []string{m.path}}}, nil
}

func TestCancelledCheckoutChecksRunnerAndMounts(t *testing.T) {
	now := time.Now()
	e := &tidyEnv{now: now, root: t.TempDir(), jobs: t.TempDir(), cacheDisk: fakeDisk(gb, 100*gb, gb)}
	id := "20261214-220642-ca02c8f4"
	work := filepath.Join(e.root, "worktrees", "repo", id)
	record := filepath.Join(e.jobs, id+"-r0")
	for _, dir := range []string{work, record} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	old := now.Add(-2 * time.Hour)
	pid := func(n int) {
		if err := os.WriteFile(filepath.Join(record, "pid"), []byte(strconv.Itoa(n)), 0600); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{work, record} {
			if err := os.Chtimes(path, old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	assertProtected := func() {
		t.Helper()
		if got := e.checkoutItems(t.Context()); len(got) != 0 {
			t.Fatalf("exposed %v", names(got))
		}
	}
	pid(os.Getpid())
	assertProtected()
	pid(2147483647)
	e.docker = mountedCheckout{path: work}
	assertProtected()
	e.docker = nil
	if err := os.WriteFile(filepath.Join(record, "output.log"), []byte("last line"), 0600); err != nil {
		t.Fatal(err)
	}
	pid(2147483647)
	assertProtected()
	e.now = now.Add(11 * time.Minute)
	if got := e.checkoutItems(t.Context()); len(got) != 2 {
		t.Fatalf("expected checkout and record, got %v", names(got))
	}
	runTidy(t.Context(), []tidyStep{{"checkouts", e.checkoutItems}}, &bytes.Buffer{})
	for _, path := range []string{record, work} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("left %s: %v", path, err)
		}
	}
}

// A machine's cleanup command runs only while the cache disk is short of
// free space, first, and what the disk gained counts as what it freed. A
// failing one is logged and the pass goes on.
func TestTheCleanupCommandRunsWhenTheDiskIsShort(t *testing.T) {
	d := fakeDisk(50*gb, 100*gb, 30*gb) // over Takt's share, with room
	var ran []string
	fail := error(nil)
	defer func(f func(context.Context, string) error) { runCleanupCommand = f }(runCleanupCommand)
	runCleanupCommand = func(_ context.Context, cmd string) error {
		ran = append(ran, cmd)
		d.free += 3 * gb
		return fail
	}
	defer cleanupRanAt.Store(time.Time{})
	e := &tidyEnv{now: time.Now(), root: t.TempDir(), cacheDisk: d, cleanupCommand: "gc --max-size 40GiB"}
	steps := []tidyStep{{list: e.cleanupItems}}
	var log bytes.Buffer
	if rep := runTidy(context.Background(), steps, &log); len(ran) != 0 || rep.total() != 0 {
		t.Fatalf("ran %v with room on the disk", ran)
	}
	d.free = 10 * gb
	rep := runTidy(context.Background(), steps, &log)
	if len(ran) != 1 || ran[0] != "gc --max-size 40GiB" || rep.Freed[tidyCleanup] != 3*gb || !rep.Pressure {
		t.Fatalf("ran %v, report %+v", ran, rep)
	}
	if !strings.Contains(log.String(), "ran the cleanup command, which freed 3.0 GB on the fake disk") ||
		!strings.Contains(rep.message("box"), "to make room: files the cleanup command removed") {
		t.Fatalf("log %q, event %q", log.String(), rep.message("box"))
	}
	// Not again within diskCheckEvery, however many passes a short disk starts.
	d.free = 10 * gb
	if runTidy(context.Background(), steps, &log); len(ran) != 1 {
		t.Fatalf("ran again at once: %v", ran)
	}
	cleanupRanAt.Store(time.Now().Add(-diskCheckEvery))
	fail = errors.New("exit status 1: no store")
	log.Reset()
	runTidy(context.Background(), steps, &log)
	if len(ran) != 2 || !strings.Contains(log.String(), "takt: the cleanup command failed: exit status 1: no store") {
		t.Fatalf("ran %v, log %q", ran, log.String())
	}
	e.preview = true
	if items := e.cleanupItems(context.Background()); len(items) != 0 {
		t.Fatal("a dry run would run the command")
	}
}

func TestRunCleanupCommandRunsInHomeAndSaysWhyItFailed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := runCleanupCommand(context.Background(), `[ "$PWD" = "$HOME" ]`); err != nil {
		t.Fatalf("not run in the home directory: %v", err)
	}
	err := runCleanupCommand(context.Background(), "echo no store; exit 3")
	if err == nil || !strings.Contains(err.Error(), "exit status 3: no store") {
		t.Fatalf("error %v", err)
	}
}
