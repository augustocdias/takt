package coord

import (
	"strings"
	"testing"
)

// The line for a machine with takt installed already names the same
// address, pin and token as the installer line, as takt worker join's flags.
func TestInstalledJoinLine(t *testing.T) {
	got := installedJoinLine("sha256//abc=", "https://coord.lan:7743", "tok123")
	want := "takt worker join --url https://coord.lan:7743 --pin 'sha256//abc=' --token tok123"
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if !strings.Contains(shJoinLine("sha256//abc=", "https://coord.lan:7743", "tok123"), "--token tok123") {
		t.Fatal("the installer line carries a different token")
	}
}
