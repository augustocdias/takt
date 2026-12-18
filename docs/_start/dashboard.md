---
layout: default
title: Job dashboard
nav_order: 4
seo:
  title: "Job dashboard for coding agents and GPU monitoring"
description: "Find out why a build is waiting, which agent started it and how much CPU, RAM and GPU memory it uses. Read the Takt dashboard in a browser or Herdr."
---

# Job dashboard

Open [http://127.0.0.1:7742](http://127.0.0.1:7742) on the computer running the coordinator. If you started Takt on one laptop, that’s your laptop.

For **Accounts**, run `takt accounts web` as your desktop user and open the private file it names. The [account page]({{ '/accounts/' | relative_url }}) runs separately so the coordinator never needs access to your sign-ins.

Using a remote agent host? Open **Fleet** in the [Herdr sidebar]({{ '/herdr-panels/' | relative_url }}). It uses your existing Herdr Core connection, so you can leave the web dashboard on localhost. In a terminal, run `takt panel fleet`.

{% include takt/screenshot.html name="dashboard" format="webp" width="1200" height="680" alt="Takt dashboard with unit tests running on atlas, an Xcode build on mini and integration tests waiting for GPU memory" %}

## Why is my job waiting?

Select a job in **Queue**. The short label names the bottleneck. Expand the row to read **Waits** for each machine Takt considered.

| What you see | What to check |
| --- | --- |
| CPU or memory | Expand the machine to see what the running jobs use and what Takt has reserved. |
| GPU memory | Compare the requested size with available VRAM on a compatible card. |
| A machine waking up | Takt is waiting for the worker to reconnect. If it stays asleep, check [Wake-on-LAN]({{ '/sleep-and-wake/' | relative_url }}). |
| A missing capability | Run `takt capabilities` to see which machines offer the required tool or runner. |

The queue keeps space for the first waiting job, so a short wait leaves the rest of the page in place. See [how priorities work]({{ '/scheduling/#queue-order-and-priority-classes' | relative_url }}) for what starts next.

## Why is a job waiting for GPU memory when the GPU is idle?

GPU activity measures computation. A model can stay loaded in memory between requests while the GPU reads 0% busy.

Select the machine name to replace its compact charts with detailed histories and allocation bars. In the example above, a 24 GB card has 12 GB in use and 1 GB held back. That leaves **11 GB available**. A job that needs 14 GB must wait.

- **VRAM 1** belongs to GPU 1 and **VRAM 2** to GPU 2. On measured cards, a job must fit on one eligible GPU.
- Stripes mark memory Takt keeps free or holds for jobs still loading. Where Takt schedules by pooled reservations, the bars show each card’s physical usage alone.
- GPUs that share system RAM use the memory bar. Open **Hardware details** for device names, per-core activity, swap and disk information.

Select the history strip to collapse it. See [GPU memory scheduling]({{ '/scheduling/#gpu-memory' | relative_url }}) for how Takt estimates a job’s needs.

## How much disk space can Takt free?

Open **Hardware details** in Fleet on the web or in Herdr. The worker measures its storage during hourly cleanup. **Reclaimable** estimates the size of job checkouts and caches eligible for cleanup. **Protected** covers those Takt needs to keep. Shared files and locks can make the space you get back smaller. The registry is counted separately.

![Fleet showing worker storage, a draining Mac mini and the resources blocking four queued jobs]({{ '/assets/images/workspace/storage.png' | relative_url }})

The free space reading covers the worker’s disk. Your own build caches can live elsewhere. See [a cleanup command of your own]({{ '/add-machines/#a-cleanup-command-of-your-own' | relative_url }}) to free those too.

## Which agent started this job?

Select a running job under its machine. The colored edge shows its priority. **Asked by** identifies the requester and session when available. **Project**, **Machine** and **Times** help you distinguish similar jobs.

Compare **Asked** with **Uses** to see how much of its request a job actually needs. **Reserved** appears when live measurements are unavailable. A shared job points to the original run. Herdr keeps raw commands and working directories on the agent host.

## What happened to a finished job?

Open **Event log** and search by job, project, machine or agent. Select **Failed** to include jobs lost when a worker disconnected. Expand a run for its exit code and recorded peak usage. Copy the job ID to read its output in a terminal.

```sh
takt logs JOB_ID
```
