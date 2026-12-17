---
layout: default
title: FAQ
nav_order: 5
description: "How Takt compares with agent orchestrators, CI runners and Nomad, and answers on Docker, Windows, security and licensing."
---

# FAQ

## Is Takt an agent orchestrator?

An orchestrator decides which agent works on a task. Takt decides where and when each build, test or render runs. A single agent can start a build on a Mac and GPU tests on a Linux workstation while it keeps editing files locally.

## Does a remote job share the agent's filesystem?

Each shipped job gets a [snapshot of the working tree]({{ '/how-it-works/' | relative_url }}#can-i-run-a-remote-build-with-uncommitted-changes), including edits you haven't committed yet. Later edits won't change a running build. You can request specific output files back with `--artifact`.

## Why not HashiCorp Nomad?

Nomad and Takt have a similar shape: a coordinator, a worker on each machine, containers and VMs, placement by constraints. Nomad is the more mature system, with highly available servers, ACLs and years of production use. Takt is built for a different fleet: the computers people and their agents already work on, not servers set aside for jobs.

- **Placement on real use.** Nomad places by declared asks. Agents over-ask, so a fleet scheduled by asks sits idle. Takt forecasts each job's size from its runs, and on Linux starts jobs by the memory and CPU really in use.
- **Sessions come first.** Jobs run inside limits the system enforces, so they can't take the memory your session needs; on Linux, sessions also get a guaranteed floor, and under pressure jobs go back to the queue or are stopped first. Nomad assumes the machine is its own.
- **Machines that sleep.** Takt sleeps idle machines and wakes them for work. To Nomad, a sleeping machine is a lost node.
- **Macs and Windows.** Automatic jobs run in offline MXC sandboxes or fresh VMs.
- **Agent semantics.** Shipping uncommitted changes, MCP, groups that fail fast, supersede keys and in-flight deduplication are built in.
- **Licence.** Nomad moved to the Business Source License in 2023. Takt is AGPL-3.0.

## What does the AGPL mean for me?

Running Takt on your machines, for any work, private or commercial, asks nothing of you. The AGPL-3.0 matters when you pass Takt on, or let others use a modified Takt over a network: then they get its source, your changes included, under the same licence.

## Does every job run in Docker?

Portable projects use a devcontainer, Dockerfile or configured image when available. Without an image they need an offline Linux MXC sandbox. Automatic macOS and Windows jobs use MXC or configured VMs. Reserve `--here` for a live checkout, device or local service.

## Can I run Linux jobs on a Windows machine?

Yes: turn on its Linux VM (`takt machine set <machine> --linux-vm on`) and it runs container jobs in a WSL2 distro of Takt's own, alongside its Windows jobs. It's tested on real hardware. Takt never touches your own distros or your `.wslconfig`.

## Where does the coordinator run?

On Linux, macOS or Windows: one machine per fleet, usually the computer your agents run on. Workers run on all three. See [How Takt works](/how-it-works/) for the setups Takt supports.

## How is it secured?

- A machine joins with a code you approve, or with a one-time token from `takt join` or `takt join-command`, and pins the coordinator's TLS key.
- Workers dial out over that pinned connection and open no ports. Takt needs no SSH; `takt join` uses yours if you have it, and a tunnel's key can only forward one port.
- By default Takt runs as an account of its own, `takt`, so jobs don't run as you.
- Secrets are sealed to the one worker running the job. The coordinator only sees ciphertext.

Only join machines and run projects you trust. The details: [Run Takt safely](/safety/).

## Does it need anyone logged in?

No, on Linux and Windows: by default Takt runs as a machine-level service that starts at boot. A Mac runs macOS VMs only from a login, so there Takt installs for you and starts at your login; `--whole-machine` starts it at boot, for Linux container jobs only. Running `takt setup --user` with the standalone binary sets it up for you alone, and then it starts once you log in (on Linux, at boot through lingering).

## Does Takt replace CI or a merge queue?

No. It is the execution layer underneath. A merge queue runs batches at `P0` in a `--group`, so one failure cancels the rest; agents submit their own checks at `P1`. Takt never touches your branches or GitHub.

A self-hosted CI runner runs a pipeline for a commit someone pushed. Takt runs one command on an agent's working tree, uncommitted changes included, on whichever machine has room, and hands the result to the agent that waits for it.

## Why Go and SQLite?

Go builds one static binary for every OS and architecture. Pure-Go SQLite means no database server to run.
