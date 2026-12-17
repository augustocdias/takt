package protect

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A bare machine gets all three slices; a second run changes nothing, and a
// changed size rewrites only the slices that carry it.
func TestWriteSlicesOnABareMachine(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "systemd", "user")
	written, err := writeSlices(dir, "4G", "28G")
	if err != nil || strings.Join(written, " ") != "takt-agents.slice takt-jobs.slice takt.slice" {
		t.Fatalf("first run wrote %v (%v)", written, err)
	}
	jobs, _ := os.ReadFile(filepath.Join(dir, "takt-jobs.slice"))
	agents, _ := os.ReadFile(filepath.Join(dir, "takt-agents.slice"))
	parent, _ := os.ReadFile(filepath.Join(dir, "takt.slice"))
	if !strings.Contains(string(jobs), "ManagedOOMMemoryPressure=kill") ||
		!strings.Contains(string(agents), "MemoryLow=4G") || !strings.Contains(string(agents), "ManagedOOMPreference=avoid") ||
		!strings.Contains(string(parent), "MemoryMax=28G") ||
		strings.Contains(string(agents), "ManagedOOMMemoryPressure=") {
		t.Fatalf("slices:\n%s\n%s\n%s", jobs, agents, parent)
	}
	if written, _ := writeSlices(dir, "4G", "28G"); len(written) != 0 {
		t.Fatalf("second run rewrote %v", written)
	}
	if written, _ := writeSlices(dir, "8G", "28G"); strings.Join(written, " ") != "takt-agents.slice takt.slice" {
		t.Fatalf("new MemoryLow rewrote %v", written)
	}
}

func TestUserUnitDirFollowsXDGConfigHome(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/cfg")
	if d, _ := userUnitDir(); d != "/cfg/systemd/user" {
		t.Fatalf("unit dir %q", d)
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "/home/u")
	if d, _ := userUnitDir(); d != "/home/u/.config/systemd/user" {
		t.Fatalf("unit dir %q", d)
	}
}

// A machine with every controller delegated and systemd-oomd running needs
// nothing; each gap gets a note with the command that closes it.
func TestSupportNotes(t *testing.T) {
	if n := supportNotes("cpuset cpu io memory pids", true, true, "ID=arch\n"); len(n) != 0 {
		t.Fatalf("fully supported machine got notes: %v", n)
	}
	n := supportNotes("memory pids", true, true, "")
	if len(n) != 1 || !strings.Contains(n[0], "cpu, io cgroup controller") || !strings.Contains(n[0], "Delegate=cpu cpuset io memory pids") {
		t.Fatalf("missing cpu and io: %v", n)
	}
	n = supportNotes("", false, true, "")
	if len(n) != 1 || !strings.Contains(n[0], "cgroup v2") {
		t.Fatalf("no unified hierarchy: %v", n)
	}
	n = supportNotes("cpu io memory", true, false, "ID=fedora\n")
	if len(n) != 1 || !strings.Contains(n[0], "systemd-oomd isn't running") || !strings.Contains(n[0], "sudo dnf install systemd-oomd-defaults") {
		t.Fatalf("no oomd on Fedora: %v", n)
	}
}

func TestOomdFixPerDistribution(t *testing.T) {
	for release, want := range map[string]string{
		"ID=arch\n":                  "sudo systemctl enable --now systemd-oomd",
		"ID=manjaro\nID_LIKE=arch\n": "sudo systemctl enable --now systemd-oomd",
		"ID=fedora\n":                "sudo dnf install systemd-oomd-defaults && sudo systemctl enable --now systemd-oomd",
		`ID="rocky"` + "\nID_LIKE=\"rhel centos fedora\"\n": "sudo dnf install systemd-oomd-defaults && sudo systemctl enable --now systemd-oomd",
		"ID=debian\n":                 "sudo apt install systemd-oomd && sudo systemctl enable --now systemd-oomd",
		"ID=ubuntu\nID_LIKE=debian\n": "sudo apt install systemd-oomd && sudo systemctl enable --now systemd-oomd",
	} {
		if got := oomdFix(release); got != want {
			t.Errorf("%q: %q, want %q", release, got, want)
		}
	}
	all := oomdFix("ID=gentoo\n")
	// systemd-oomd ships with Arch's systemd: nothing to install there.
	for _, s := range []string{"Arch:", "Fedora:", "Debian/Ubuntu:", "dnf install", "apt install"} {
		if !strings.Contains(all, s) {
			t.Errorf("unknown distribution's fix lacks %q: %s", s, all)
		}
	}
}

// The agent names Takt knows are generic tools, and the walk up the process
// tree stops at the first one.
func TestFindAgentAncestorStopsAtTheAgent(t *testing.T) {
	pid, name := findAgentAncestor(1 << 30) // no such process
	if pid != 1<<30 || name != "session" {
		t.Fatalf("missing process: %d %q", pid, name)
	}
}

// systemd before 257 doesn't know ManagedOOMMemoryPressureDurationSec=:
// takt-jobs.slice leaves it out there and keeps the oomd rule.
func TestJobsSliceOOMDurationNeedsSystemd257(t *testing.T) {
	old := systemdVersion
	t.Cleanup(func() { systemdVersion = old })
	for version, want := range map[int]bool{255: false, 256: false, 257: true, 0: true} {
		systemdVersion = func() int { return version }
		jobs := sliceUnits("4G", "28G")["takt-jobs.slice"]
		if got := strings.Contains(jobs, "ManagedOOMMemoryPressureDurationSec=20s"); got != want {
			t.Errorf("systemd %d: duration %v, want %v:\n%s", version, got, want, jobs)
		}
		if !strings.Contains(jobs, "ManagedOOMMemoryPressure=kill\nManagedOOMMemoryPressureLimit=60%\n") {
			t.Errorf("systemd %d lost the oomd rule:\n%s", version, jobs)
		}
	}
}

// An agent session's scope survives the kernel killing one of its
// processes at the memory cap (OOMPolicy=continue, from systemd 253): the
// session lives on when a build or a takt wait it started is the one to go.
func TestAgentScopeContinuesAfterAnOOMKill(t *testing.T) {
	old := systemdVersion
	t.Cleanup(func() { systemdVersion = old })
	for version, want := range map[int]bool{252: false, 253: true, 262: true, 0: true} {
		systemdVersion = func() int { return version }
		got := strings.Join(startScopeArgs("takt-agent-claude-1.scope", []int{1, 2}, 0, 0), " ")
		if has := strings.Contains(got, "OOMPolicy s continue"); has != want {
			t.Errorf("systemd %d: OOMPolicy %v, want %v: %s", version, has, want, got)
		}
		count := "fail 3 "
		if want {
			count = "fail 4 "
		}
		if !strings.Contains(got, count) || !strings.HasSuffix(got, "PIDs au 2 1 2 0") {
			t.Errorf("systemd %d: properties miscounted: %s", version, got)
		}
	}
}

// A session takt protect --self moves into its scope is capped like one
// takt agent starts: MemoryHigh and MemoryMax, in bytes.
func TestSelfProtectedSessionIsCapped(t *testing.T) {
	old := systemdVersion
	t.Cleanup(func() { systemdVersion = old })
	systemdVersion = func() int { return 262 }
	got := strings.Join(startScopeArgs("takt-agent-claude-1.scope", []int{7}, 12288, 16384), " ")
	for _, want := range []string{"fail 6 ", "MemoryHigh t 12884901888", "MemoryMax t 17179869184", "OOMPolicy s continue", "PIDs au 1 7 0"} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q: %s", want, got)
		}
	}
}

func TestActivateSlicesChecksManager(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	for _, fail := range []string{"daemon-reload", "start", "show"} {
		if err := os.WriteFile(filepath.Join(dir, "systemctl"), []byte("#!/bin/sh\nif [ \"$2\" = "+fail+" ]; then exit 1; fi\n"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := activateSlices(true, "4G", "28G"); err == nil || !strings.Contains(err.Error(), fail) {
			t.Fatalf("%s: %v", fail, err)
		}
	}
}

func TestVerifyLoadedSlices(t *testing.T) {
	const active = `Id=takt.slice
ActiveState=active
MemoryLow=4294967296
MemoryMax=30064771072

Id=takt-agents.slice
ActiveState=active
MemoryLow=4294967296
ManagedOOMPreference=avoid

Id=takt-jobs.slice
ActiveState=active
ManagedOOMMemoryPressure=kill
`
	if err := verifySlices(active, "4G", "28G"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", strings.ReplaceAll(active, "30064771072", "infinity"), strings.ReplaceAll(active, "active", "inactive"), strings.ReplaceAll(active, "kill", "auto")} {
		if err := verifySlices(bad, "4G", "28G"); err == nil {
			t.Fatal("accepted incorrect systemd settings")
		}
	}
}
