//go:build !windows

package worker

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"takt.now/takt/internal/model"
)

// The settings the coordinator sends are kept for the probe and the image
// keepers, which run in processes of their own: turning off what a Mac runs
// drops its image from what it downloads, and turning Windows VMs on asks
// for the image at once.
func TestCapabilitiesAreKeptAndRead(t *testing.T) {
	t.Setenv("TAKT_CACHE_DIR", t.TempDir())
	t.Setenv("TAKT_WINDOWS_VMS", "")
	kicks := 0
	oldKick := kickWindowsImage
	kickWindowsImage = func() { kicks++ }
	defer func() { kickWindowsImage = oldKick }()
	if macOSVMsOn() || linuxVMOn() {
		t.Fatal("unexpected VM enabled by default")
	}
	if got := len(macImages()); got != 0 {
		t.Fatalf("a Mac keeps %d images by default", got)
	}
	on, off := true, false
	ApplyCapabilities(Capabilities{WindowsVMs: &off})
	if windowsVMsOn() || kicks != 0 {
		t.Fatalf("Windows VMs off: on %v, kicked %d", windowsVMsOn(), kicks)
	}
	lines := ApplyCapabilities(Capabilities{WindowsVMs: &on, MacOSVMs: &on, LinuxVM: &off})
	if kicks != 1 {
		t.Fatalf("turning Windows VMs on asked for the image %d times, want once", kicks)
	}
	if !windowsVMsOn() || !macOSVMsOn() || linuxVMOn() {
		t.Fatalf("after applying: %+v", readCapabilities())
	}
	if len(lines) == 0 || !strings.Contains(lines[0], "windows_vms=on macos_vms=on linux_vm=off") {
		t.Fatalf("said %q", lines)
	}
	if images := macImages(); len(images) != 1 || images[0].ref != MacOSXcodeImage {
		t.Fatalf("expected just the Xcode image: %v", images)
	}
	ApplyCapabilities(Capabilities{WindowsVMs: &on, MacOSVMs: &off, LinuxVM: &off})
	if len(macImages()) != 0 || macReadiness(model.Machine{}) != nil {
		t.Fatal("a Mac with both VMs off still downloads images or needs something")
	}
	// The tests' own switch keeps Windows VMs off whatever the file says.
	t.Setenv("TAKT_WINDOWS_VMS", "off")
	if windowsVMsOn() {
		t.Fatal("TAKT_WINDOWS_VMS=off")
	}
	// The command the coordinator sends over the link.
	if _, err := applyCapabilityArgs([]string{"windows_vms=sometimes"}); err == nil {
		t.Fatal("took a bad value")
	}
}

// TestHelperHoldBuildLock is the image build another test stops: it holds
// the build lock until it is killed.
func TestHelperHoldBuildLock(t *testing.T) {
	dir := os.Getenv("TAKT_TEST_HOLD_BUILD_LOCK")
	if dir == "" {
		t.Skip("a helper process for TestWindowsVMsOffDeletesTheImage")
	}
	if _, err := lockImageDir(dir); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Minute)
}

// Turning Windows VMs off stops the image build (its process, by the PID in
// the lock, and its VM) and deletes the image, its downloads and its state,
// but leaves a running job's VM its directory until the job ends.
func TestWindowsVMsOffDeletesTheImage(t *testing.T) {
	dir := t.TempDir()
	stamp := "20261130-120000"
	for _, p := range []string{"images/" + stamp + "/disk.qcow2", "images/old/disk.qcow2", "downloads/Win11_25H2_English_x64.iso.part", "downloads/virtio-win.iso", "build.json", "keeper.json", "jobs/takt-winvm-ab12-r0/overlay.qcow2"} {
		_ = os.MkdirAll(filepath.Join(dir, filepath.Dir(p)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, p), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.Symlink(filepath.Join("images", stamp), filepath.Join(dir, "current"))

	build := exec.Command(os.Args[0], "-test.run=^TestHelperHoldBuildLock$")
	build.Env = append(os.Environ(), "TAKT_TEST_HOLD_BUILD_LOCK="+dir)
	if err := build.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = build.Process.Kill(); _ = build.Wait() })
	exited := make(chan struct{})
	go func() { _ = build.Wait(); close(exited) }()
	for i := 0; i < 400 && !winBuildRunning(dir); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if !winBuildRunning(dir) {
		t.Fatal("the helper never took the lock")
	}

	var destroyed []string
	old := virsh
	virsh = func(_ context.Context, args ...string) (string, error) {
		switch args[0] {
		case "list":
			// The build's VM, a job's VM, and another Takt's build.
			return "takt-winbuild-" + stamp + "\ntakt-winvm-ab12-r0\ntakt-winbuild-20250101-000000\n", nil
		case "destroy":
			destroyed = append(destroyed, args[1])
		}
		return "", nil
	}
	defer func() { virsh = old }()

	lines := removeWindowsImageIn(dir)
	select {
	case <-exited:
	case <-time.After(10 * time.Second):
		t.Fatal("the build process is still running")
	}
	if winBuildRunning(dir) {
		t.Fatal("the build lock is still held")
	}
	if lookTool("virsh") && !slices.Equal(destroyed, []string{"takt-winbuild-" + stamp}) {
		t.Fatalf("destroyed %v: only this directory's build VM", destroyed)
	}
	left, _ := os.ReadDir(dir)
	var names []string
	for _, e := range left {
		names = append(names, e.Name())
	}
	if lookTool("virsh") && !slices.Equal(names, []string{"jobs"}) {
		t.Fatalf("left %v, want only the running job's directory", names)
	}
	if !lookTool("virsh") && len(names) != 0 {
		t.Fatalf("left %v without libvirt", names)
	}
	if got := strings.Join(lines, "\n"); !strings.Contains(got, "stopped the Windows image build") || !strings.Contains(got, "deleted the Windows image") {
		t.Fatalf("said %q", got)
	}
	// Again: nothing left to do, nothing said.
	_ = os.RemoveAll(filepath.Join(dir, "jobs"))
	if lines := removeWindowsImageIn(dir); len(lines) != 0 {
		t.Fatalf("a second time said %q", lines)
	}
}

// Until the coordinator decides, a machine does what it did before the
// settings: no settings file, or one that can't be read, is never Windows
// VMs off, and nothing but an explicit off from the coordinator deletes
// the image. At a coordinator's start, taking "no file yet" for off once
// deleted its own machine's image.
func TestUndecidedWindowsVMsKeepTheImage(t *testing.T) {
	t.Setenv("TAKT_CACHE_DIR", t.TempDir())
	t.Setenv("TAKT_WINDOWS_VMS", "")
	oldKick := kickWindowsImage
	kickWindowsImage = func() {}
	defer func() { kickWindowsImage = oldKick }()
	disk := filepath.Join(windowsImageDir(), "images", "20261130-120000", "disk.qcow2")
	_ = os.MkdirAll(filepath.Dir(disk), 0o755)
	if err := os.WriteFile(disk, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !windowsVMsOn() {
		t.Fatal("no settings file: Windows VMs taken for off")
	}
	_ = os.WriteFile(capabilitiesPath(), []byte("{not json"), 0o644)
	if !windowsVMsOn() {
		t.Fatal("an unreadable settings file: Windows VMs taken for off")
	}
	// Settings that say nothing about Windows VMs (a Mac's, say) leave it.
	on := true
	ApplyCapabilities(Capabilities{MacOSVMs: &on})
	if _, err := os.Stat(disk); err != nil || !windowsVMsOn() {
		t.Fatalf("settings without Windows VMs: image %v, on %v", err, windowsVMsOn())
	}
	// Only the coordinator's explicit off deletes it.
	if _, err := applyCapabilityArgs([]string{"windows_vms=off"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(disk); err == nil {
		t.Fatal("an explicit off kept the image")
	}
}

// A Debian machine that had just joined showed "! Windows VMs: sudo apt
// install libvirt-clients ..." in takt status before the coordinator
// decided its Windows VMs (off, with no image): nobody had asked for them.
// What a host lacks for them is said only once they are turned on.
func TestWindowsHostToolsOnlyOnceAskedFor(t *testing.T) {
	t.Setenv("TAKT_CACHE_DIR", t.TempDir())
	t.Setenv("TAKT_WINDOWS_VMS", "")
	oldKick := kickWindowsImage
	kickWindowsImage = func() {}
	defer func() { kickWindowsImage = oldKick }()
	winHostMu.Lock()
	winHostItm, winHostBad, winHostAt, winHostDone = model.ReadyItem{What: "Windows VMs", Fix: "sudo apt install libvirt-clients"}, true, time.Now().Add(time.Hour), true
	winHostMu.Unlock()
	defer func() {
		winHostMu.Lock()
		winHostDone = false
		winHostMu.Unlock()
	}()
	if windowsVMsAsked() || len(windowsReadiness()) != 0 {
		t.Fatalf("undecided: asked %v, readiness %v", windowsVMsAsked(), windowsReadiness())
	}
	on := true
	ApplyCapabilities(Capabilities{WindowsVMs: &on})
	if !windowsVMsAsked() {
		t.Fatal("turned on, not asked")
	}
	if !windowsVMsCapable() {
		t.Skip("no /dev/kvm here: the rest needs a host that could run them")
	}
	if items := windowsReadiness(); len(items) != 1 || items[0].Fix != "sudo apt install libvirt-clients" {
		t.Fatalf("turned on: %v", items)
	}
}

func TestNativeMacSettingsRoundTrip(t *testing.T) {
	t.Setenv("TAKT_CACHE_DIR", t.TempDir())
	if err := os.WriteFile(capabilitiesPath(), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if c := readCapabilities(); c.MacOSVMs == nil || *c.MacOSVMs {
		t.Fatal("corrupt setting must disable shipped Mac jobs")
	}
	for _, on := range []bool{true, false} {
		if err := writeCapabilities(Capabilities{MacOSVMs: &on}); err != nil {
			t.Fatal(err)
		}
		if _, err := applyCapabilityArgs(Capabilities{NativeMac: true}.Args()); err != nil {
			t.Fatal(err)
		}
		if readCapabilities().MacOSVMs != nil || macOSVMsWanted() {
			t.Fatal("native mode didn't clear VM setting")
		}
	}
}

// The coordinator sends the cleanup command with the other settings each
// time; one it no longer sends is cleared.
func TestCleanupCommandTravelsWithTheSettings(t *testing.T) {
	t.Setenv("TAKT_CACHE_DIR", t.TempDir())
	off := false
	cmd := "cache-tool gc --max-size=40GiB"
	if _, err := applyCapabilityArgs(Capabilities{LinuxVM: &off, CleanupCommand: cmd}.Args()); err != nil {
		t.Fatal(err)
	}
	if got := readCapabilities(); got.CleanupCommand != cmd || got.LinuxVM == nil || *got.LinuxVM {
		t.Fatalf("kept %+v", got)
	}
	if _, err := applyCapabilityArgs(Capabilities{LinuxVM: &off}.Args()); err != nil {
		t.Fatal(err)
	}
	if got := readCapabilities().CleanupCommand; got != "" {
		t.Fatalf("a command no longer sent stayed: %q", got)
	}
}
