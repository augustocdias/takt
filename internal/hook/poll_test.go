package hook

import (
	"strings"
	"testing"
)

// Agents polled Takt jobs with sleep loops despite the skill and the
// harness saying not to. The hook denies a loop that waits on a job and
// points at takt wait.
func TestPollingLoopsOnTaktJobsAreDenied(t *testing.T) {
	for cmd, id := range map[string]string{
		`until ! takt status 2>/dev/null | grep -q 20261129-030000-0702fe08; do sleep 20; done; echo finished`:                       "20261129-030000-0702fe08",
		`for i in $(seq 1 115); do grep -qE "^takt: 2.*(done|failed) " /tmp/claude-1000/x/tasks/b82c.output && break; sleep 5; done`: "",
		"while true; do\n  if grep -q 'takt: .* done' out.log; then break; fi\n  sleep 30\ndone":                                     "",
	} {
		f := Check(cmd, nil)
		if f == nil || !f.Poll || f.ForLine || f.JobID != id {
			t.Errorf("%q: %+v", cmd, f)
			continue
		}
		r := Reason(f, "app")
		want := "takt wait <job id>"
		if id != "" {
			want = "takt wait " + id
		}
		if !strings.Contains(r, want) || !strings.Contains(r, "background command") || strings.Contains(r, "--until") {
			t.Errorf("%q: reason %s", cmd, r)
		}
	}
	for _, cmd := range []string{
		`until curl -sf localhost:3000/up; do sleep 2; done`,
		`while true; do takt status --json > status.json; sleep 30; done`,
		`takt wait 20261129-161226-144a3d8b`,
		`sleep 5; takt logs 20261129-161226-144a3d8b | tail`,
		`for f in a b; do echo "takt: $f"; sleep 1; done`,
	} {
		if f := Check(cmd, nil); f != nil {
			t.Errorf("%q: denied as %s", cmd, f.Kind)
		}
	}
}

// A loop that greps a job's log for a line (a dev server's ready line)
// is still denied, and pointed at takt logs --until with the job's id:
// the agent gives its own pattern, which the hook never translates.
func TestLoopsWaitingForALogLinePointAtUntil(t *testing.T) {
	for _, cmd := range []string{
		`until takt logs 20261203-101500-0a1b2c3d | grep -q 'Listening on'; do sleep 2; done`,
		`for i in $(seq 1 17); do takt logs 20261203-101500-0a1b2c3d 2>&1 | grep -q "test result" && break; sleep 10; done`,
		`timeout 595 bash -c 'until takt logs 20261203-101500-0a1b2c3d | grep -q "Tests: System \(passed\|failed\)"; do sleep 30; done'`,
		`while ! takt logs 20261203-101500-0a1b2c3d | grep -qiF "ready (1.2s)"; do sleep 1; done`,
	} {
		f := Check(cmd, nil)
		if f == nil || !f.Poll || !f.ForLine {
			t.Errorf("%q: %+v", cmd, f)
			continue
		}
		r := Reason(f, "app")
		if !strings.Contains(r, "`takt logs 20261203-101500-0a1b2c3d --until '<regex>'`") || !strings.Contains(r, "your own pattern") ||
			!strings.Contains(r, "takt wait 20261203-101500-0a1b2c3d") || strings.Contains(r, "\u2014") {
			t.Errorf("%q: reason %s", cmd, r)
		}
	}
	// Without an id on the line, the command keeps its placeholder.
	f := Check(`until takt logs "$JOB" | grep -q ready; do sleep 1; done`, nil)
	if f == nil || !f.ForLine || !strings.Contains(Reason(f, "app"), "`takt logs <job id> --until '<regex>'`") {
		t.Errorf("no id: %+v", f)
	}
}
