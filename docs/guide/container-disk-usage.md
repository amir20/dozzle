---
title: Container Disk Usage
description: How Dozzle measures the disk used by each Docker container and its volumes, what it leaves out, and how to clean up unused images, volumes and build cache.
---

# Container Disk Usage

The **Disk** column in the app list on the home page shows how much disk each app takes up, for running and stopped apps alike. It adds up two things Docker can measure: what the app's containers wrote to their own filesystem, and the Docker volumes they mount. Copies of an app are added together. Hover the value to see each part.

Sizes are in binary units, so Docker's `20.5kB` reads as `20 KB` here.

## What it counts

- **The writable layer**: every file a container creates or changes outside its mounts, such as temp files, caches, or packages installed after it started. This is the first value in the `SIZE` column of `docker ps -s`.
- **Volumes**, named or anonymous, that the container mounts. These are the sizes `docker system df -v` lists. A volume that copies of the same app share counts once. One that different apps share counts in each of them, and the tooltip says it is shared.

It does not count:

- **Bind mounts**, such as `./data:/var/lib/postgresql/data`
- **The image** the container runs, which every container from that image shares
- **Docker's own log file** for the container
- **Volumes no container uses**, since they have no row to show up on. They count toward the host's [reclaimable space](#reclaimable-space) instead.

## Bind mounts

Docker knows nothing about what is inside a host folder you bind mount, and measuring one means walking every file in it, which Dozzle does not do. A database that keeps its data in a bind mount shows a few KB here even when it holds many GB. To measure one, run this on the host:

```sh
du -sh /data/postgres
```

To watch the disk those folders live on, mount it on the host card as described in [Host Metrics](/guide/host-metrics#more-drives).

## Reclaimable space

The host card shows **Reclaimable** next to its disk meter: space held by things no container is using, the same total as the `RECLAIMABLE` column of `docker system df`. Hover it to see how much sits in unused images, unused volumes, stopped containers and build cache. It refreshes along with the volumes, so at most every 20 minutes.

### Cleaning up

With [actions](/guide/actions) enabled, the same popover can delete what it lists. Tick the kinds to remove and click **Clean up**. Dozzle lists exactly what will go and asks before anything is deleted, then measures the host again so the numbers update right away.

Each kind runs the matching prune:

- **Unused images**: `docker image prune -a`. A stopped stack pulls its images again on its next start.
- **Unused volumes**: `docker volume prune -a`, which takes named volumes too. They start unticked and need a second confirmation, since a volume no container uses right now can still hold a database whose container was removed for a redeploy.
- **Stopped containers**: `docker container prune`, except containers labelled `dev.dozzle.keep=true`
- **Build cache**: `docker builder prune -a`

An [agent](/guide/agent) older than the Dozzle it reports to cannot clean up, and the popover says so.

### On a schedule

Under **Clean up automatically** at the bottom of the same popover, pick daily or weekly (Sunday) and a time in the server's time zone. Off is the default. Tick which kinds to delete on every connected host when the schedule runs: unused images, stopped containers and build cache. Unused volumes are not part of the schedule; remove those from the reclaimable popover above when you need to. The default schedule keeps all three kinds on. The same schedule is on **Settings → Updates**. The popover shows what the last run freed.

A container you keep stopped on purpose, say one you only start at a set hour, would go if you include stopped containers. Label it `dev.dozzle.keep=true` and no clean up removes it, by hand or on a schedule. Its image stays too, since the container still uses it, and neither counts toward reclaimable space.

```yaml
services:
  backup:
    image: restic/restic
    labels:
      dev.dozzle.keep: "true"
```

The schedule and which kinds it deletes are saved in `dozzle.yml` next to the [auto-update](/guide/updates#auto-updating-containers) settings and apply without a restart:

```yaml
autoPrune: weekly
autoPruneTime: "04:00"
autoPruneKinds:
  images: true
  buildCache: true
  containers: true
```

A kind you leave out of `autoPruneKinds` stays on. Set it to `false` to keep it out of the clean up. If a name in the list is not one Dozzle knows, such as `container`, the schedule deletes nothing until you fix it.

The schedule runs in server mode only, and waits for any container update in progress to finish first. Setting `DOZZLE_AUTO_CLEANUP` or `DOZZLE_AUTO_CLEANUP_TIME` fixes the schedule, and the popover then only shows it, along with the kinds it deletes. Change the kinds with `autoPruneKinds` in `dozzle.yml` instead.

## When it updates

Docker does not keep these numbers anywhere. It works them out by walking the files each time it is asked, so Dozzle asks rarely.

The writable layer is measured:

- once for every container, shortly after Dozzle starts
- once more when a container stops, since its layer cannot change after that
- for a running container, after it has written about 100 MB, or every 5 minutes if it has written anything at all

Volumes are measured right after that first pass, then at most every 20 minutes. Docker can only measure all volumes at once, so each refresh walks every volume on the host. A container created in between shows its volumes at the next refresh.

Everything after the first pass only happens while someone has Dozzle open. A container shows `–` until its first measurement.

## Limits

- On Kubernetes the column needs the `nodes/stats` permission, see [Network and Disk](/guide/k8s#network-and-disk).
- Volumes from a plugin driver usually cannot report a size and are left out.
- An [agent](/guide/agent) measures its own containers. One older than the Dozzle it reports to sends no sizes, and its containers show `–`.
