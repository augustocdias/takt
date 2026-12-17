# Bundled MXC sandbox

Release binaries include an adapter built against the locked crates.io
version of `mxc-sdk`. Installing Takt requires no Rust toolchain.
On Linux the package also installs bubblewrap. If you unpack an archive
yourself, install bubblewrap 0.5 or later and check that the worker can
create user namespaces.

Run `takt doctor --mxc` as the worker account to check local isolation.
Run `takt capabilities` to see which workers advertise it. Takt unpacks
the adapter into a versioned directory in the worker's local Takt cache
and verifies the contents before each probe. A failed probe leaves MXC
unavailable. Automatic jobs never fall back to a bare host.

Set `TAKT_MXC=off` in the worker service to disable MXC. An absolute path
selects a trusted replacement. Keep it outside project directories under
the worker owner's control. On Windows place `takt_mxc_check.exe` next
to the adapter. Restart the worker after changing the setting.

## Development

Keep `mxc-sdk` upgrades separate from routine dependency updates. Version
1.2.0 requires `native-tls` even with default features disabled. Both Linux
musl release targets fail to build without a compatible OpenSSL toolchain.
Keep 1.0.0 until both static Linux adapters build and pass isolation checks.

Ordinary Go builds omit the adapter. To build and test a bundled Linux
amd64 worker from the repository root, use the following commands.

```sh
script/release-mxc dist/helpers/linux_amd64 linux/amd64
script/with-mxc dist/helpers/linux_amd64 go test ./internal/worker -run '^TestMXC' -count=1
script/release-build 0.0.0 dist dist/helpers linux/amd64
```

The build runs on the target operating system. See [packaging](../../PACKAGING.md)
for release signing. The SDK's MIT notice is in [LICENSE-MXC](LICENSE-MXC).

## Isolation checks

The worker expects `takt-mxc-v1` from the probe. It checks access to a
writable workspace, a sentinel outside it and a host loopback listener.
The worker repeats the probe before dispatch. It passes a single JSON request
on stdin with the version, job root, working directory, read-only Git object
directories, command, timeout in seconds and explicit environment. Job output
streams to stdout and stderr. The adapter returns the guest exit code or 124
on timeout.

This is experimental. The probe checks specific operations. It cannot certify
every platform's isolation. The policy asks MXC to deny network access and
allows platform tools and the job's Git objects to be read. Use preinstalled
tools and stage offline dependencies in the checkout. The adapter has been
tested on Linux, a Mac mini and a Windows 11 guest. A particular toolchain
may require additional files or services.

With `TAKT_MXC` set in the test environment, run
`go test ./internal/worker -run '^TestMXC' -count=1` from Takt to exercise
a shipped checkout with uncommitted changes. Linux also checks process
cleanup, exit status and the systemd memory limit.
