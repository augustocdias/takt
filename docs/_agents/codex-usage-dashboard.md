---
title: Codex usage dashboard
image:
  path: /assets/images/workspace/accounts-dark.png
  width: 2680
  height: 1592
  alt: "Takt in Herdr showing sample Claude Code and Codex accounts, usage limits and reset times"
nav_order: 5
description: "Check Codex usage limits and reset times in a terminal or Herdr. See which profile is selected, refresh a stale reading and switch accounts for your next session."
---

# Codex usage dashboard

How much of your Codex allowance have you used, and when does it reset?
On the computer where you run Codex, [install Takt]({{ '/installing/' | relative_url }}) and open the Accounts tab.

```sh
takt panel accounts
```

Look for **Codex** and the **Selected** label. Each meter shows the proportion
**used**. If Weekly says 66%, you have about a third of that allowance left.
Check the time beside the meter before starting a long run. A shorter session
window can reset while the weekly limit still applies.

{% include takt/figure.html name="workspace/accounts" format="png" width="2680" height="1592" alt="Example Codex and Claude Code usage meters, reset times and selected accounts in the Herdr sidebar" %}

These are sample profiles. To explore the terminal layout without reading
any accounts, use `takt panel --demo`. The real Accounts tab works on one
computer without a coordinator.

## Check Codex usage from the command line

```sh
takt accounts
takt accounts refresh
takt accounts --json
```

The first command lists your accounts. The second asks available sources
for a fresh reading. Use the third for your own status bar. Keep the output
private because it can contain profile names and timestamps.

## Why is my usage missing or out of date?

Takt can ask the installed Codex app-server for the rate limits of the
signed-in profile. The check sends no model prompt. Takt asks once a
minute and marks the last reading stale if a check fails.

1. Open Codex on the same host and confirm which account is signed in.
2. Run `takt accounts refresh` there. If you use Herdr Core, the host may be your desktop even while you work on a laptop.
3. Check that the **Selected** row matches the profile you intended. If you see a stale reading, confirm the current limits with Codex before relying on it.

## Switch Codex accounts

Choose **Switch** beside an existing Takt profile before opening your next
session. Existing sessions keep their environment. If you need a second
login, [add a separate profile]({{ '/accounts/#add-a-second-account' | relative_url }}).
You can also [enable automatic switching]({{ '/accounts/#automatic-switching' | relative_url }}) between eligible Codex profiles.

Use [Takt Sidebar in Herdr]({{ '/herdr-panels/' | relative_url }}) to keep
the meters beside your terminal, or [add Claude Code usage]({{ '/claude-code-usage-monitor/' | relative_url }}) to the same view.
