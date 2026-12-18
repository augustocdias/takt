package hook

import (
	"regexp"
	"strings"
)

// Agents told never to poll still wrote sleep loops around takt logs,
// takt status or a grep for a job's "takt: ... done" line. The hook denies
// such a loop, and says how to wait instead: takt wait, or the job as a
// background command whose end the harness reports. A loop that greps
// takt logs for a line partway through a running job (a server's ready
// line) is pointed at takt logs --until, for the agent to give its own
// pattern.

const kindPoll = "a polling loop"

var jobID = regexp.MustCompile(`^\d{8}-\d{6}-[0-9a-f]{8}$`)

// pollLoop is the finding for cmds when they are a loop (while, until,
// for) that sleeps and checks on a Takt job; nil otherwise.
func pollLoop(cmds []command) *Finding {
	var loop, sleeps, takt, status, logs, forLine bool
	id := ""
	for _, c := range cmds {
		w := c.texts()
		i := 0
		for i < len(w) && keywords[w[i]] {
			if w[i] == "while" || w[i] == "until" {
				loop = true
			}
			i++
		}
		if i < len(w) && w[i] == "for" {
			loop = true
		}
		if i >= len(w) {
			continue
		}
		prog := progName(w[i])
		switch prog {
		case "sleep":
			sleeps = true
		case "takt":
			if i+1 < len(w) && w[i+1] == "logs" {
				takt, logs = true, true
			}
			if i+1 < len(w) && w[i+1] == "status" {
				status = true // polling only when the loop looks for a job in it
			}
		case "grep", "egrep", "rg", "ag":
			done := false
			for _, a := range w[i+1:] {
				if strings.Contains(a, "takt:") {
					takt, done = true, true // a grep for a job's "takt: <id> done" line
				}
			}
			if !done && !forLine {
				forLine = grepsForLine(w[i+1:])
			}
		}
		for _, a := range w[i:] {
			if id == "" && jobID.MatchString(a) {
				id = a
			}
		}
	}
	if status && id != "" {
		takt = true
	}
	if !loop || !sleeps || !takt {
		return nil
	}
	f := &Finding{Kind: kindPoll, Poll: true, JobID: id}
	if logs && forLine {
		f.ForLine = true
	}
	return f
}

// grepsForLine says whether a grep (given its args) looks for a line in
// what it reads: not -v, -c or -L, and not in a file.
func grepsForLine(args []string) bool {
	pattern := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			rest := args[i+1:]
			return len(rest) == 0 || (!pattern && len(rest) == 1)
		case a == "-e" || a == "--regexp" || a == "-m" || a == "-A" || a == "-B" || a == "-C" || a == "--max-count":
			pattern = pattern || a == "-e" || a == "--regexp"
			i++
		case strings.HasPrefix(a, "--regexp="):
			pattern = true
		case a == "--invert-match" || a == "--count" || a == "--files-without-match":
			return false
		case strings.HasPrefix(a, "--"):
		case strings.HasPrefix(a, "-") && len(a) > 1:
			if strings.ContainsAny(a[1:], "vcL") {
				return false
			}
			if strings.HasSuffix(a, "e") && i+1 < len(args) {
				i++ // -qe PATTERN
				pattern = true
			}
		case !pattern:
			pattern = true
		default:
			return false // it reads a file, not the job's log
		}
	}
	return true
}

// pollReason is what the agent reads for a polling loop.
func pollReason(f *Finding) string {
	id := "<job id>"
	if f.JobID != "" {
		id = f.JobID
	}
	wait := "takt wait " + id
	if f.ForLine {
		return "Takt: this loop polls a Takt job's log for a line. To wait for that line while the job runs, run `takt logs " + id + " --until '<regex>'`, " +
			"with your own pattern as a regular expression in place of <regex>: it prints the line as soon as one matches, and fails if the job ends first. " +
			"To wait for the job to end instead, run `" + wait + "`. " +
			"Never wait with sleep."
	}
	return "Takt: this loop polls a Takt job. Wait for it instead: run `" + wait + "` (it blocks until the job ends and prints its result), " +
		"as a background command when it may outlast your shell tool's timeout; the harness tells you when it exits. " +
		"Don't read the job's log or its output file until then."
}
