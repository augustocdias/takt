package coord

import (
	"errors"
	"fmt"
	"net/http"
	"os"

	"takt.now/takt/internal/model"
)

// Each joined machine's token reaches the client API, so by default a
// command on any machine can send jobs to every other machine. The Submit
// jobs setting turns that off for one machine: a laptop someone else uses,
// a rented server, a machine that runs code you trust less. With it off,
// commands there automatically run jobs on that machine, read
// the fleet's status and wait on their own jobs. They can't send jobs
// that run elsewhere, cancel or delete the artifacts of jobs they didn't
// submit, sleep and wake other machines, or change their settings. It is on unless someone turns
// it off, and any machine that has it on changes it for any machine (takt
// machine set, the dashboard on the coordinator's machine). A machine that
// has it off never turns it on: one that could lift its own limit would
// have none.

// SetSubmit turns a machine's Trusted setting on or off, and logs who
// asked.
func (c *Coordinator) SetSubmit(name string, on bool, from string) error {
	m, ok, err := c.store.GetMachine(name)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("no machine named %q", name)
	}
	if m.EphemeralJob != "" {
		return fmt.Errorf("%s is a Windows job's own VM, which submits no jobs", name)
	}
	if m.Coordinator && !on {
		return errors.New("the coordinator's own machine always submits jobs: its commands reach the coordinator on this machine, with no token to limit")
	}
	if m.SubmitOff == !on {
		return nil
	}
	if from == "" {
		from = "an API call"
	}
	if err := c.store.SetSubmitOff(name, !on); err != nil {
		return err
	}
	if on {
		fmt.Fprintf(os.Stderr, "takt: %s is trusted again, from %s\n", name, from)
	} else {
		fmt.Fprintf(os.Stderr, "takt: %s is no longer trusted, from %s\n", name, from)
	}
	c.triggerTick()
	return nil
}

// submitOff says whether from, the joined machine a request came from, has
// Trusted off. The coordinator's own socket ("") never has.
func (c *Coordinator) submitOff(from string) bool {
	if from == "" {
		return false
	}
	m, ok, err := c.store.GetMachine(from)
	return err != nil || ok && m.SubmitOff
}

// submitFix says how to turn Trusted on for name.
func submitFix(name string) string {
	return fmt.Sprintf("To trust it, on another machine in the fleet run takt machine set %s --trusted on, or turn Trusted on in its menu on the dashboard", name)
}

// submissionMachines limits runner selection and secret recipients on the
// client. The coordinator repeats the check with the authenticated name.
func submissionMachines(machines []model.Machine, from string, j *model.Job) ([]model.Machine, bool, error) {
	for _, m := range machines {
		if from == "" || m.Name != from || m.MaySubmit() {
			continue
		}
		if j.PinMachine != "" && j.PinMachine != from {
			return nil, true, fmt.Errorf("%s isn't trusted. Leave --machine out to run on %s automatically. %s", from, from, submitFix(from))
		}
		// Pin before placement and deduplication. Never turn a snapshot
		// job into permission to run in the live checkout.
		if !j.Here {
			j.PinMachine = from
		}
		return []model.Machine{m}, true, nil
	}
	return machines, false, nil
}

// refuseOthersJob says why from, a machine that isn't trusted, can't
// do what (cancel, say) to job id: it didn't submit it. nil otherwise.
func (c *Coordinator) refuseOthersJob(from, id, what string) error {
	if !c.submitOff(from) {
		return nil
	}
	if j, ok, _ := c.store.GetJob(id); ok && j.Submitter != from {
		return fmt.Errorf("%s may %s only the jobs it submitted (it isn't trusted), and %s isn't one. %s", from, what, id, submitFix(from))
	}
	return nil
}

// refuseOtherMachine says why from, a machine that isn't trusted, can't
// do what (sleep, wake) to machine name: it is another machine. nil
// otherwise.
func (c *Coordinator) refuseOtherMachine(from, name, what string) error {
	if !c.submitOff(from) {
		return nil
	}
	if m, err := c.resolveMachine(name); err == nil && m.Name != from {
		return fmt.Errorf("%s may not %s other machines (it isn't trusted). %s", from, what, submitFix(from))
	}
	return nil
}

// forbidden answers a request refused by the Trusted setting.
func forbidden(w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}
	http.Error(w, err.Error(), http.StatusForbidden)
	return true
}
