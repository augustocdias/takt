package main

import "testing"

// A command the hook moved into a job says so in its first line, once.
func TestFromHookLine(t *testing.T) {
	want := "takt: ran this as Takt job 20261203-1 (the Takt hook moved it out of your session; `takt logs 20261203-1` has the full log)"
	if got := fromHookLine("20261203-1"); got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
}

func TestDedicatedScope(t *testing.T) {
	parent := "0::/user.slice/app-terminal.scope"
	for _, tc := range []struct {
		group string
		keep  bool
	}{
		{"0::/user.slice/my-agents.slice/agent.scope", true},
		{parent, false},
		{"0::/user.slice/session-3.scope", false},
		{"0::/user.slice/takt.slice/takt-agents.slice/takt-agent.scope", false},
	} {
		if dedicatedScope(tc.group, parent) != tc.keep {
			t.Fatal(tc.group)
		}
	}
}
