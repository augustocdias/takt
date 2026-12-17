package sched

import (
	"takt.now/takt/internal/model"
	"testing"
	"time"
)

func TestOverflowLast(t *testing.T) {
	now := time.Now()
	local := wakeFleet(now)[1]
	burst := local
	burst.Name, burst.CommandPower, burst.Power, burst.Cores = "burst", true, nil, 64
	job := cwwJobs(now, 1)
	check := func(want string, kind ActionKind, ms ...model.Machine) {
		t.Helper()
		a := Plan(Snapshot{Now: now, Machines: ms, Queued: job})
		if len(a) != 1 || a[0].Machine != want || a[0].Kind != kind {
			t.Fatalf("want %s, got %+v", want, a)
		}
	}
	check(local.Name, ActionWait, burst, local)
	small := burst
	small.Cores = 4
	check("burst", ActionWait, small)
	local.DrainingSince = now
	check("burst", ActionWait, burst, local)
	local.DrainingSince = time.Time{}
	local.Online, local.AsleepSince = true, time.Time{}
	burst.Online, burst.AsleepSince = true, time.Time{}
	check(local.Name, ActionStart, burst, local)
	local.Cores = 4
	check(local.Name, ActionStart, burst, local)
	local.PausedSince = now
	check("burst", ActionStart, burst, local)
}
