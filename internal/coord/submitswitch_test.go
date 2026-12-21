package coord

import (
	"context"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"takt.now/takt/internal/link"
	"takt.now/takt/internal/model"
	"takt.now/takt/internal/sched"
)

// With Trusted off for a machine, commands there (its token) run jobs
// on that machine only: they still read the fleet and cancel their own
// jobs, and can't send jobs elsewhere, cancel others' jobs or sleep other
// machines. It is on for every machine until someone turns it off, and
// only the coordinator's machine changes it.
func TestSubmitOffKeepsAMachinesCommandsToItself(t *testing.T) {
	c, cfg := remoteFleet(t)
	for _, m := range []model.Machine{
		{Name: "gpubox", OS: "linux", Online: true, Cores: 8, MemTotalMB: 16000, Features: []string{"linux", "on:gpubox"}},
		{Name: "tower", OS: "linux", Online: true, Cores: 8, MemTotalMB: 16000, Features: []string{"linux", "on:tower"}},
		{Name: "desk", OS: "linux", Online: true, Coordinator: true, Features: []string{"linux", "on:desk"}},
	} {
		if err := c.store.UpsertMachine(m); err != nil {
			t.Fatal(err)
		}
	}
	cl := NewRemoteClient(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	fleetJob := model.Job{Command: "echo hi", Kind: "submit-switch", Needs: model.Needs{Cores: 1, MemMB: 64}}
	hereJob := model.Job{Command: "echo hi", Kind: "submit-switch-here", Here: true, WorkDir: t.TempDir(), Needs: model.Needs{Cores: 1, MemMB: 64}}

	// On by default: a joined machine sends jobs to the fleet, as before.
	if m, _, _ := c.store.GetMachine("gpubox"); !m.MaySubmit() {
		t.Fatal("a machine nobody changed may not submit")
	}
	first, err := cl.Submit(ctx, fleetJob)
	if err != nil {
		t.Fatalf("submit with the setting on: %v", err)
	}
	if first.Submitter != "gpubox" {
		t.Fatalf("the job doesn't say which machine submitted it: %q", first.Submitter)
	}
	other := fleetJob
	theirs, err := c.Submit(other) // from the coordinator's own machine
	if err != nil {
		t.Fatal(err)
	}

	if err := c.SetSubmit("desk", false, "a test"); err == nil {
		t.Fatal("the coordinator's own machine stopped being trusted")
	}
	if err := c.SetSubmit("gpubox", false, "a test"); err != nil {
		t.Fatal(err)
	}
	if err := cl.SetSubmit(ctx, "gpubox", true); err == nil {
		t.Fatal("a machine turned its own Trusted setting back on")
	}

	// No client changes or --here needed. The token wins over a supplied
	// submitter, and a matching hostname on another worker must not fit.
	auto := other
	auto.Submitter, auto.Detached = "tower", true
	local, err := cl.Submit(ctx, auto)
	if err != nil || local.Here || local.PinMachine != "gpubox" || !slices.Contains(local.Needs.Features, "on:gpubox") {
		t.Fatalf("automatic placement: %+v, %v", local, err)
	}
	if sched.FeaturesFit(model.Machine{Name: "tower", Hostname: "gpubox"}, local, local.Needs) {
		t.Fatal("a hostname alias matched a restricted job")
	}
	if _, err := cl.Submit(ctx, withPin(fleetJob, "tower")); err == nil || !strings.Contains(err.Error(), "takt machine set gpubox --trusted on") {
		t.Fatalf("explicit remote pin: %v", err)
	}
	impossible := fleetJob
	impossible.Needs.Features = []string{"cuda"}
	if _, err := cl.Submit(ctx, impossible); err == nil || !strings.Contains(err.Error(), "gpubox isn't trusted") {
		t.Fatalf("missing local capability: %v", err)
	}
	// Jobs on itself still go: --here, and one sent to itself by name.
	mine, err := cl.Submit(ctx, hereJob)
	if err != nil {
		t.Fatalf("a --here job that isn't trusted: %v", err)
	}
	if _, err := cl.Submit(ctx, withPin(fleetJob, "gpubox")); err != nil {
		t.Fatalf("a job sent to itself that isn't trusted: %v", err)
	}
	// It reads the fleet, and cancels what it submitted, nothing else.
	if _, err := cl.Status(ctx); err != nil {
		t.Fatalf("status that isn't trusted: %v", err)
	}
	if err := cl.Cancel(ctx, theirs.ID); err == nil || !strings.Contains(err.Error(), "only the jobs it submitted") {
		t.Fatalf("cancelled another machine's job: %v", err)
	}
	if j, _, _ := c.store.GetJob(theirs.ID); j.State == model.StateCancelled {
		t.Fatal("another machine's job was cancelled")
	}
	if err := cl.CancelGroup(ctx, theirs.ID); err != nil {
		t.Fatalf("an empty group: %v", err)
	}
	if err := cl.Cancel(ctx, mine.ID); err != nil {
		t.Fatalf("cancelling its own job: %v", err)
	}
	if err := cl.Cancel(ctx, first.ID); err != nil {
		t.Fatalf("cancelling a job it submitted before: %v", err)
	}
	if err := cl.Sleep(ctx, "tower"); err == nil || !strings.Contains(err.Error(), "may not sleep other machines") {
		t.Fatalf("slept another machine: %v", err)
	}
	if _, err := cl.Wake(ctx, "tower"); err == nil || !strings.Contains(err.Error(), "may not wake other machines") {
		t.Fatalf("woke another machine: %v", err)
	}

	// A probe keeps the setting, and turning it on restores everything.
	probed := model.Machine{Name: "gpubox"}
	cur, _, _ := c.store.GetMachine("gpubox")
	keepCoordinatorFields(&probed, cur)
	if probed.MaySubmit() {
		t.Fatal("a probe turned Trusted back on")
	}
	if err := c.SetSubmit("gpubox", true, "a test"); err != nil {
		t.Fatal(err)
	}
	if unrestricted, err := cl.Submit(ctx, fleetJob); err != nil || unrestricted.PinMachine != "" {
		t.Fatalf("submit after turning it on again: %+v, %v", unrestricted, err)
	}
}

func withPin(j model.Job, machine string) model.Job {
	j.PinMachine = machine
	return j
}

// The dashboard's Trusted toggle does what takt machine set --trusted
// does, from this machine's browser only.
func TestDashboardSubmitToggle(t *testing.T) {
	c, err := New(Config{StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.store.UpsertMachine(model.Machine{Name: "laptop", OS: "linux"})
	srv := httptest.NewServer(c.WebHandler())
	defer srv.Close()
	post := func(body string, header bool) int {
		req, _ := http.NewRequest("POST", srv.URL+"/api/submit", strings.NewReader(body))
		if header {
			req.Header.Set("X-Takt", "1")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if got := post(`{"machine":"laptop","on":false}`, false); got != http.StatusForbidden {
		t.Fatalf("without the dashboard's header: %d", got)
	}
	if got := post(`{"machine":"laptop","on":false}`, true); got != http.StatusOK {
		t.Fatalf("turning it off: %d", got)
	}
	if m, _, _ := c.store.GetMachine("laptop"); m.MaySubmit() {
		t.Fatal("the toggle changed nothing")
	}
	if got := post(`{"machine":"laptop","on":true}`, true); got != http.StatusOK {
		t.Fatalf("turning it on: %d", got)
	}
	if m, _, _ := c.store.GetMachine("laptop"); !m.MaySubmit() {
		t.Fatal("it stayed off")
	}
}

func TestSubmitOffShipsOnlyToLocalRunner(t *testing.T) {
	t.Setenv("GIT_CONFIG_PARAMETERS", "'gc.auto=0' 'maintenance.auto=false'")
	c, cfg := remoteFleet(t)
	cl := NewRemoteClient(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, m := range []model.Machine{
		{Name: cfg.Name, OS: "linux", Features: []string{"linux"}, SubmitOff: true},
		{Name: "tower", OS: "linux", Features: []string{"linux", "mxc", "linux-sandbox"}},
	} {
		if err := c.store.UpsertMachine(m); err != nil {
			t.Fatal(err)
		}
	}
	ctx, notes := WithNotes(ctx)
	noImage := model.Job{WorkDir: gitRepo(t, map[string]string{"README": "project"})}
	if err := cl.Ship(ctx, &noImage); err == nil || !strings.Contains(err.Error(), "no Linux MXC") || noImage.Here {
		t.Fatalf("remote MXC changed local execution: %v", err)
	}
	if !strings.Contains(strings.Join(notes.Lines(), " "), cfg.Name+" isn't trusted") {
		t.Fatal("missing local-only explanation for MCP")
	}
	job := model.Job{WorkDir: gitRepo(t, map[string]string{"Dockerfile": "FROM alpine\n"}), Command: "echo ok", Isolation: "isolated"}
	if err := cl.Ship(ctx, &job); err != nil {
		t.Fatal(err)
	}
	got, err := cl.Submit(ctx, job)
	if err != nil || got.Here || got.PinMachine != cfg.Name || got.SnapshotRef == "" || got.Container == nil || got.Isolation != "isolated" {
		t.Fatalf("project isolation lost: %+v, %v", got, err)
	}
}

func TestSubmitOffRunsOnSubmittingWorker(t *testing.T) {
	hostJobs(t)
	c, cfg := remoteFleet(t)
	linkWorker(t, c, "desk", true)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cfg.URL = cfg.URLs[1]
	hello := link.Hello{Machine: cfg.Name, Version: model.BuildVersion, OS: runtime.GOOS, Arch: runtime.GOARCH}
	go func() {
		_ = link.Serve(ctx, cfg, hello, link.Handler(testWorkerCalls(cfg.Name)), func(string, ...any) {})
	}()
	for {
		if m, ok, _ := c.store.GetMachine(cfg.Name); ok && m.Online && c.hub.Connected(cfg.Name) {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("submitting worker never connected")
		case <-time.After(10 * time.Millisecond):
		}
	}
	if err := c.SetSubmit(cfg.Name, false, "test"); err != nil {
		t.Fatal(err)
	}
	cl := NewRemoteClient(cfg)
	job, err := cl.Submit(ctx, model.Job{Command: "echo local", Detached: true, Needs: model.Needs{Cores: 1, MemMB: 128}})
	if err != nil {
		t.Fatal(err)
	}
	done, err := cl.Wait(ctx, job.ID)
	if err != nil || done.State != model.StateDone || done.Machine != cfg.Name || done.Here {
		t.Fatalf("local job finished on %q, state %q: %v", done.Machine, done.State, err)
	}
}

// A person at any joined machine changes the fleet's settings from there,
// not only from the coordinator's machine.
func TestAJoinedMachineChangesAnotherMachinesSettings(t *testing.T) {
	c, cfg := remoteFleet(t)
	_ = c.store.UpsertMachine(model.Machine{Name: "gpubox", OS: "linux", Arch: "amd64", Online: true})
	_ = c.store.UpsertMachine(model.Machine{Name: "laptop", OS: "linux", Arch: "amd64", Online: true})
	cl := NewRemoteClient(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := cl.SetAutoSleepAfter(ctx, "laptop", 5*time.Minute); err != nil {
		t.Fatalf("gpubox setting when the laptop sleeps: %v", err)
	}
	if m, _, _ := c.store.GetMachine("laptop"); m.SleepsAfter() != 5*time.Minute {
		t.Fatalf("the laptop sleeps after %v, want 5m", m.SleepsAfter())
	}
	if res, err := cl.SetPaused(ctx, "laptop", true); err != nil || !res.Machine.Paused() {
		t.Fatalf("gpubox turning the laptop's jobs off: %+v %v", res, err)
	}

	if err := c.SetSubmit("gpubox", false, "a test"); err != nil {
		t.Fatal(err)
	}
	if err := cl.SetAutoSleepAfter(ctx, "laptop", 10*time.Minute); err == nil || !strings.Contains(err.Error(), "isn't trusted") {
		t.Fatalf("gpubox, that isn't trusted, setting when the laptop sleeps: %v", err)
	}
	if m, _, _ := c.store.GetMachine("laptop"); m.SleepsAfter() != 5*time.Minute {
		t.Fatalf("a machine that isn't trusted changed the laptop: sleeps after %v", m.SleepsAfter())
	}
}
