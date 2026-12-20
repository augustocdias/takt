# Takt

Watch builds and tests, see why a job is waiting, and switch between
Claude Code or Codex accounts without leaving Herdr. Start with one
computer or follow jobs across your fleet. Keep a shared sidebar next
to every terminal or open Fleet and Accounts side by side.

![Herdr with Claude Code testing an iPhone app and Takt Fleet showing the Xcode build on a Mac mini](preview.png)

![Takt Accounts in the same Herdr sidebar with sample usage limits and reset times](https://takt.now/assets/images/workspace/accounts-dark.png)

## What you see

Choose Takt Sidebar in the palette to add a 354 logical pixel pane on the
right, toggle visibility or remove it. Confirm duplication for a built-in
layout. Installation leaves the layout alone. A shared dock shows the Takt logo beside the tabs. Herdr labels unnamed Takt splits with a four-stroke text mark
and the app name. Two equal tabs sit above a scrollable list
of rows separated by hairlines. The footer shows counts for the selected
view. Use Herdr's surface, text, raised and border colors, 13px body type,
11.5px meter labels, green status badges and an amber warning for a meter at
90% or more. Below 300px, shorten the meter labels and reduce padding.

Accounts groups profiles by provider, with the built-in agent icon, name,
profile and plan above a line per allowance. Each line shows the percentage
used and the time until reset. Clean scratch previews expired folders and
asks before removal. Fleet lists machines, running jobs and the queue.

## How it behaves

Choose a tab to change views. The command palette opens each view in a new
right split. Hover meters for reset details and omit profiles without readings. Select Switch or Auto switch to review the host and impact.
Confirm to apply or cancel to leave it alone. Automatic switching starts off
and is offered only for eligible providers with multiple profiles.

Changing machines discards stale results and confirmations. Herdr's
built-in Agents view owns working, blocked, done and idle indicators.
Refreshing a remote host that cannot be reached shows an error on that host.

## Built from

Use one GPUI Kit view in `mods/takt/main.js` and three palette entries in
`mod.json`. Read `props().view` for `accounts` or `fleet`.
Use `theme()`, `spaces()`, `window()`, `checking()` and `exec()` from
`herdr`. Provider icons come from
Herdr. The mod uses no browser and requires no new server.

The selected space's machine supplies `exec`'s `on` option. Run
`takt panel --json VIEW` as separate arguments and render the returned
summary and rows. A confirmed change runs `takt accounts use PROVIDER ID`
or `takt accounts auto PROVIDER on|off`. Reread the view afterwards.
Clean scratch runs `takt gc --dry-run --json`, then `takt gc --json` on confirmation.
Refresh both views roughly every two seconds while the window is visible:
they read local state, and Takt measures usage about once a minute. The optional boolean `demo` prop
adds `--demo` and disables actions. Fleet uses Herdr surfaces with Takt’s original
chart, status and priority colors and the dashboard’s responsive layout. Review the command before applying a host setting,
deciding a join request, moving a machine or retrying a machine event.
The coordinator advertises support for ordering and machine event actions.

## Watch out

[Install Takt](https://takt.now/installing/) 0.2 or later on each agent host.
For the bundled mod, run `takt panel install desktop` on the computer running
Herdr Desktop. If you already added the mod from the gallery, skip that step.
Open **Takt Sidebar** in the command palette. [Setup and permissions](https://takt.now/herdr-panels/).

Takt reads local profile data, may query provider usage sources and
contacts the coordinator for Fleet. The desktop mod runs commands with
your local or remote user's permissions. Never pass shell strings, read
credentials in the mod, show raw command errors or fall back from a remote
machine to the local one. A pending action belongs to one machine and one
snapshot. Switching a profile can affect providers sharing a sign-in.

## Done when

Check the mod with `herdr-app check`. In an isolated test layout, try
both views with `demo` enabled in light and dark themes. Verify that
selecting a different machine discards the old results. With synthetic
profiles and two test Core instances, cancel a switch and verify both
defaults, then confirm and verify that only the target default changed.
