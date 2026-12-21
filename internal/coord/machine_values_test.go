package coord

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"takt.now/takt/internal/model"
	"takt.now/takt/internal/power"
	"takt.now/takt/internal/sched"
)

// An auto-sleep machine sleeps after its own time when someone set one:
// later than Takt's ten minutes, or sooner.
func TestAnAutoSleepMachineSleepsAfterItsOwnTime(t *testing.T) {
	c, slept, _ := powerCoord(t)
	now := time.Now()
	patient := model.Machine{Name: "patient", OS: "linux", Online: true, Cores: 12, MemTotalMB: 31000, MemAvailMB: 28000,
		Features: []string{"linux"}, Power: ready(), AutoSleep: true, AutoSleepAfterSec: 1800}
	eager := patient
	eager.Name, eager.AutoSleepAfterSec = "eager", 120
	usual := patient
	usual.Name, usual.AutoSleepAfterSec = "usual", 0
	all := []model.Machine{patient, eager, usual}
	tick := func(idle time.Duration) map[string]bool {
		t.Helper()
		c.mu.Lock()
		c.powerTickLocked(all, nil, nil, nil, now) // first sight: idle counts from now
		for _, m := range all {
			c.lastBusy[m.Name] = now.Add(-idle)
		}
		c.powerTickLocked(all, nil, nil, nil, now)
		c.mu.Unlock()
		out := map[string]bool{}
		for n := got(slept); n != ""; n = got(slept) {
			out[n] = true
		}
		return out
	}
	if s := tick(3 * time.Minute); !s["eager"] || s["usual"] || s["patient"] {
		t.Fatalf("idle for 3 minutes, slept %v: want only the one set to 2 minutes", s)
	}
	if s := tick(11 * time.Minute); !s["eager"] || !s["usual"] || s["patient"] {
		t.Fatalf("idle for 11 minutes, slept %v: want all but the one set to 30 minutes", s)
	}
	if s := tick(31 * time.Minute); !s["patient"] {
		t.Fatalf("idle for 31 minutes, slept %v: the one set to 30 minutes stayed awake", s)
	}

	// With jobs off, it goes by how long nobody has used it, against the same time.
	idle := 11 * 60
	patient.PausedSince, patient.InputIdleSec = now.Add(-time.Hour), &idle
	all = []model.Machine{patient}
	if s := tick(time.Hour); s["patient"] {
		t.Fatal("jobs off and unused for 11 minutes: it slept before its 30 minutes")
	}
	idle = 31 * 60
	if s := tick(time.Hour); !s["patient"] {
		t.Fatal("jobs off and unused for 31 minutes: it didn't sleep")
	}
}

// How long auto-sleep waits and what Interactive mode keeps are set from the
// dashboard and by a machine for itself (never for another; remoteFleet's
// joined machine is "gpubox"), within bounds, survive a fresh probe and a
// restart of the coordinator, and show in status.
func TestMachineValuesFromTheDashboardAndFromTheMachineItself(t *testing.T) {
	c, cfg := remoteFleet(t)
	_ = c.store.UpsertMachine(model.Machine{Name: "gpubox", Online: true, Cores: 12, MemTotalMB: 32768, Power: ready()})
	_ = c.store.UpsertMachine(model.Machine{Name: "laptop", Online: true, Cores: 24, MemTotalMB: 32768, Laptop: true, Power: ready()})
	_ = c.store.UpsertMachine(model.Machine{Name: "tower", Online: true, Cores: 8, MemTotalMB: 16384, Coordinator: true})
	_ = c.store.UpsertMachine(model.Machine{Name: "tablet", Online: true, Cores: 8, MemTotalMB: 16384, Power: &power.Info{SleepsItself: true, IdleSleepMin: 15}})

	status := func(name string) model.MachineStatus {
		t.Helper()
		st, _ := c.Status()
		for _, m := range st.Machines {
			if m.Name == name {
				return m
			}
		}
		t.Fatalf("no %s in status", name)
		return model.MachineStatus{}
	}
	if m := status("laptop"); m.SleepAfterSec != 600 || m.KeepCores != 2 || m.KeepMemMB != 4096 || m.InteractiveCores != 2 {
		t.Fatalf("defaults: sleeps after %ds, keeps %d cores and %d MB", m.SleepAfterSec, m.KeepCores, m.KeepMemMB)
	}
	// Off, gpubox still says what Interactive mode would keep, and books none of it.
	if m := status("gpubox"); m.KeepCores != 2 || m.KeepMemMB != 4096 || m.InteractiveCores != 0 || m.InteractiveMemMB != 0 {
		t.Fatalf("gpubox, Interactive off: %+v", m)
	}

	srv := httptest.NewServer(c.WebHandler())
	defer srv.Close()
	post := func(path, body string, header bool) int {
		t.Helper()
		req, _ := http.NewRequest("POST", srv.URL+path, strings.NewReader(body))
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
	if code := post("/api/auto-sleep-after", `{"machine":"laptop","seconds":1800}`, false); code != http.StatusForbidden {
		t.Fatalf("without the dashboard's header: %d", code)
	}
	if code := post("/api/interactive-keep", `{"machine":"laptop","cores":4}`, false); code != http.StatusForbidden {
		t.Fatalf("without the dashboard's header: %d", code)
	}
	if code := post("/api/auto-sleep-after", `{"machine":"laptop","seconds":1800}`, true); code != 200 {
		t.Fatalf("30 minutes from the dashboard: %d", code)
	}
	if code := post("/api/interactive-keep", `{"machine":"laptop","cores":4,"mem_mb":8192}`, true); code != 200 {
		t.Fatalf("4 cores and 8 GB from the dashboard: %d", code)
	}
	if m := status("laptop"); m.SleepAfterSec != 1800 || m.KeepCores != 4 || m.KeepMemMB != 8192 || m.InteractiveCores != 4 || m.InteractiveMemMB != 8192 {
		t.Fatalf("after the dashboard: sleeps after %ds, keeps %d cores and %d MB, books %d and %d", m.SleepAfterSec, m.KeepCores, m.KeepMemMB, m.InteractiveCores, m.InteractiveMemMB)
	}
	// Only one of the two: the other stays.
	if code := post("/api/interactive-keep", `{"machine":"laptop","mem_mb":2048}`, true); code != 200 {
		t.Fatalf("2 GB from the dashboard: %d", code)
	}
	if m, _, _ := c.store.GetMachine("laptop"); m.InteractiveKeepCores != 4 || m.InteractiveKeepMemMB != 2048 {
		t.Fatalf("memory alone: keeps %d cores and %d MB", m.InteractiveKeepCores, m.InteractiveKeepMemMB)
	}
	// Out of bounds, or a machine that can't have it: refused, nothing changes.
	for _, bad := range [][2]string{
		{"/api/auto-sleep-after", `{"machine":"laptop","seconds":30}`},
		{"/api/auto-sleep-after", `{"machine":"laptop","seconds":90000}`},
		{"/api/auto-sleep-after", `{"machine":"tower","seconds":1800}`},  // the coordinator's never sleeps
		{"/api/auto-sleep-after", `{"machine":"tablet","seconds":1800}`}, // sleeps by its own timer
		{"/api/interactive-keep", `{"machine":"laptop","cores":24}`},     // all of its cores
		{"/api/interactive-keep", `{"machine":"laptop","cores":-1}`},
		{"/api/interactive-keep", `{"machine":"laptop","mem_mb":512}`},
		{"/api/interactive-keep", `{"machine":"laptop","mem_mb":32768}`},           // all of its memory
		{"/api/interactive-keep", `{"machine":"laptop","cores":6,"mem_mb":32768}`}, // one bad: neither is saved
	} {
		if code := post(bad[0], bad[1], true); code != http.StatusConflict {
			t.Errorf("%s %s: %d, want refused", bad[0], bad[1], code)
		}
	}
	if code := post("/api/interactive-keep", `{"machine":"laptop"}`, true); code != http.StatusBadRequest {
		t.Fatalf("no value: %d", code)
	}
	if m, _, _ := c.store.GetMachine("laptop"); m.AutoSleepAfterSec != 1800 || m.InteractiveKeepCores != 4 || m.InteractiveKeepMemMB != 2048 {
		t.Fatalf("a refused value changed the machine: %+v", m)
	}

	// A fresh probe knows nothing of them; they stay.
	updated := model.Machine{Name: "laptop", Online: true, Cores: 24, MemTotalMB: 32768, Laptop: true}
	cur, _, _ := c.store.GetMachine("laptop")
	keepCoordinatorFields(&updated, cur)
	if updated.SleepsAfter() != 30*time.Minute || sched.InteractiveCores(updated) != 4 || sched.InteractiveMem(updated) != 2048 {
		t.Fatalf("a probe lost them: sleeps after %s, keeps %d cores and %d MB", updated.SleepsAfter(), sched.InteractiveCores(updated), sched.InteractiveMem(updated))
	}

	// A machine changes its own over HTTPS, never another's.
	cl := NewRemoteClient(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := cl.SetAutoSleepAfter(ctx, "gpubox", 5*time.Minute); err != nil {
		t.Fatalf("gpubox setting when it sleeps: %v", err)
	}
	three, noMem := 3, (*int)(nil)
	if err := cl.SetInteractiveKeep(ctx, "gpubox", &three, noMem); err != nil {
		t.Fatalf("gpubox setting what it keeps: %v", err)
	}
	if m, _, _ := c.store.GetMachine("gpubox"); m.SleepsAfter() != 5*time.Minute || m.InteractiveKeepCores != 3 || m.InteractiveKeepMemMB != 0 {
		t.Fatalf("gpubox's own values didn't stick: %+v", m)
	}
	// Any joined machine changes another's settings, unless it isn't trusted.
	if err := c.SetSubmit("gpubox", false, "a test"); err != nil {
		t.Fatal(err)
	}
	if err := cl.SetAutoSleepAfter(ctx, "laptop", 5*time.Minute); err == nil || !strings.Contains(err.Error(), "only its own") {
		t.Fatalf("gpubox setting when the laptop sleeps: %v", err)
	}
	if err := cl.SetInteractiveKeep(ctx, "laptop", &three, noMem); err == nil || !strings.Contains(err.Error(), "only its own") {
		t.Fatalf("gpubox setting what the laptop keeps: %v", err)
	}
	if err := cl.SetAutoSleepAfter(ctx, "gpubox", 48*time.Hour); err == nil || !strings.Contains(err.Error(), "1 minute to 24 hours") {
		t.Fatalf("48 hours: %v", err)
	}
	if err := cl.SetInteractiveKeep(ctx, "gpubox", &[]int{12}[0], noMem); err == nil || !strings.Contains(err.Error(), "1 to 11 of gpubox's 12 cores") {
		t.Fatalf("all 12 cores: %v", err)
	}

	// Takt's own values are nothing to remember: the machine follows them again.
	zero, two, fourGB := 0, 2, 4096
	if err := c.SetAutoSleepAfter("gpubox", model.DefaultAutoSleepAfter, ""); err != nil {
		t.Fatal(err)
	}
	if err := c.SetInteractiveKeep("gpubox", &two, &fourGB, ""); err != nil {
		t.Fatal(err)
	}
	if m, _, _ := c.store.GetMachine("gpubox"); m.AutoSleepAfterSec != 0 || m.InteractiveKeepCores != 0 || m.InteractiveKeepMemMB != 0 {
		t.Fatalf("Takt's own values were kept as set: %+v", m)
	}
	if err := c.SetInteractiveKeep("laptop", &zero, &zero, ""); err != nil {
		t.Fatal(err)
	}
	if m := status("laptop"); m.KeepCores != 2 || m.KeepMemMB != 4096 {
		t.Fatalf("back to default: keeps %d cores and %d MB", m.KeepCores, m.KeepMemMB)
	}
}

// What someone set for a machine is still there after the coordinator restarts.
func TestMachineValuesSurviveARestart(t *testing.T) {
	dir := t.TempDir()
	c, err := New(Config{StateDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	_ = c.store.UpsertMachine(model.Machine{Name: "gpubox", Online: true, Cores: 12, MemTotalMB: 32768, Power: ready()})
	four, eightGB := 4, 8192
	if err := c.SetAutoSleepAfter("gpubox", time.Hour, "a test"); err != nil {
		t.Fatal(err)
	}
	if err := c.SetInteractiveKeep("gpubox", &four, &eightGB, "a test"); err != nil {
		t.Fatal(err)
	}
	c.Close()

	c, err = New(Config{StateDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	m, ok, _ := c.store.GetMachine("gpubox")
	if !ok || m.SleepsAfter() != time.Hour || sched.KeepCores(m) != 4 || sched.KeepMemMB(m) != 8192 {
		t.Fatalf("after a restart: sleeps after %s, keeps %d cores and %d MB", m.SleepsAfter(), sched.KeepCores(m), sched.KeepMemMB(m))
	}
}
