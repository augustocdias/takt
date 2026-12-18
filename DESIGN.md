# Takt: design

How Takt schedules, in the vocabulary of Borg, Kubernetes and Nomad, is [docs/_reference/scheduling.md](docs/_reference/scheduling.md), published at [takt.now/scheduling](https://takt.now/scheduling/). What a job can touch, and how jobs are bounded on each OS: [takt.now/safety](https://takt.now/safety/).

## Execution design

Keep Takt in Go. A job describes a command, a checkout, resources and required
features. Placement belongs to the coordinator. A client submits once and can
disconnect, reconnect, follow logs, cancel or collect the result by ID. The CLI
waits by default so shell scripts get an exit code. MCP and other language
clients can use the same job lifecycle over the coordinator API. A completion
event should tell a subscriber to fetch the result. Losing that event must
never lose the result.

### Automatic placement

Prefer the least expensive compatible environment that is already available.
New workers do not provision guest images by default. Keep existing VM
settings on upgrade. A Mac can offer MXC alongside one optional macOS image
with Xcode. Use the host sandbox when its tools fit. An automatic job can
queue for capacity on a ready guest, but should report missing tools or
images before shipping. Ask before enabling downloads.

1. Resolve the project's environment once. A portable build gets the project's
   devcontainer, Dockerfile or configured image. A request for macOS or Windows
   gets a clean snapshot for that OS. Keep VM setup scripts inside their guest.
2. Filter machines by the required environment, tools, trust and resources.
   Only then rank them by available room. A busy runner can take the job later.
   A missing prerequisite needs an explanation. An agent should ask the owner
   before installing tools, enabling a VM or downloading a large image.
3. Execute within the selected boundary. Keep cancellation, process accounting,
   timeouts, secrets and artifact collection independent of runner choice.
   Record the machine and VM for the attempt. Show the execution environment
   alongside the original diagnostic. Never infer installation instructions
   from arbitrary command output.
4. Reserve local execution for a dependency on the live checkout, device or
   service. A machine preference alone should never require local execution.
   Require an explicit `--here` outside Git.

| Request | Automatic choice | Constraint |
| :--- | :--- | :--- |
| Portable project with an image | Linux container, including inside a configured Linux VM | Image or snapshot failure must surface to the caller |
| Metal | A ready macOS VM | MXC cannot access the GPU |
| macOS, Xcode or simulator | Offline MXC on an eligible Mac, otherwise a configured macOS VM | Respect disabled machines and existing VM settings |
| Windows | Offline MXC on an eligible Windows host, otherwise a configured Windows VM | Explicit VM or project Windows setup requires a VM, explicit native bypasses project VM setup |
| Portable Git project without an image | Offline Linux MXC sandbox | Refuse if unavailable |
| Live local dependency | Local worker with resource limits | Runs in the user's environment |

### Boundaries and rollout

Native execution uses the worker account and is suitable only for trusted
projects. A separate checkout and a memory cap provide no filesystem sandbox.
Only an explicit local job may run in place. An isolation requirement
must survive retries and coordinator outages.

The CLI, named jobs and MCP share one isolation policy. `auto` follows the
table above. `isolated` requires the project image or a guest for the target
OS. `native` requires a trusted worker and skips guest setup. `sandbox`
requires a native checkout and a working [MXC helper](integrations/mxc/README.md).
The client resolves these constraints before shipment and the coordinator
validates them again. A job that requires isolation never falls back to the
submitter's checkout.

Herdr Core owns the terminal session. Takt protects the agent process and
manages job lifetime and scratch cleanup. Local jobs lease managed scratch
directories through completion. MCP clients can subscribe to
`takt://jobs/completions` before submitting work and use `wait` by ID for
durable results and artifacts, including after a reconnect. A detached CLI
job reaches subscribers in the same `takt agent` session. Set a shared
`TAKT_SESSION` for independently launched clients. Linux can also identify
an agent by its ancestor process and start time.

## Reading the code

| Package | What it does |
| :--- | :--- |
| `cmd/takt` | CLI flags and dispatch |
| `internal/coord` | Coordinator: the client API (Unix socket, and HTTPS for other machines), the worker links, placement loop, retries, the installer, sleep and wake, the dashboard |
| `internal/sched` | Pure-function scheduler: filter, spread, wake, sizing, fail-fast, dedupe |
| `internal/store` | SQLite schema, jobs, machines, history, pruning |
| `internal/worker` | The worker service: probe, containers, Tart VMs, `--here` scopes, telemetry, readiness |
| `internal/link` | The worker connection: the coordinator calls commands the worker runs in its own process |
| `internal/registry` | The built-in image registry |
| `internal/container` | Finding a project's image and sidecars |
| `internal/gitship` | Working-tree snapshots and code transport |
| `internal/secrets` | Sealing and opening secrets |
| `internal/config` | `takt.yml` |
| `internal/power` | Wake-on-LAN and sleep |
| `internal/protect` | Protected agent sessions (`takt protect`, `takt agent`) |
| `internal/mcp` | The MCP server |
| `internal/install` | `takt setup`, services, the agent skill |
