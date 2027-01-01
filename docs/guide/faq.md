---
title: FAQ
description: Fixes for common Dozzle problems, such as upgrading, backing up /data, logs that never load behind nginx or Traefik, and duplicate host IDs.
---

# Frequently Asked Questions

## Dozzle fails to start with `client version 1.x is too new`. What does this mean?

Dozzle requires Docker Engine 19.03 or newer (API version 1.40+). Older daemons — for example Docker 18.06 (API 1.38) — are not supported by the underlying Docker SDK and will fail at startup with an error like `failed to create docker client: ... client version 1.54 is too new. Maximum supported API version is 1.38`.

Upgrade Docker Engine to a supported version. As a temporary workaround, pin Dozzle to `v10.5.2` or earlier, which used a Docker SDK that still negotiated down to older API versions.

## How do I upgrade Dozzle?

Dozzle follows standard Docker image practices. To upgrade, pull the new image and recreate the container:

```sh
docker pull amir20/dozzle:latest
docker compose up -d dozzle
```

User settings, notification rules, and other state are stored in `/data` (see below), so keep that volume mounted across upgrades. For production use, pin a specific tag (e.g. `amir20/dozzle:v10.9.2`) rather than `latest` so upgrades are deliberate. Release notes are published on the [GitHub releases page](https://github.com/amir20/dozzle/releases). Rolling back is as simple as redeploying an older tag.

## My platform wraps the container entrypoint and Dozzle fails with `no such file or directory`

The default image is built `FROM scratch`, so it contains the Dozzle binary and nothing else. No shell, no interpreter.

Some platforms add optional features by bind-mounting a `#!/bin/sh` wrapper over the container entrypoint and re-exec'ing the original one. Unraid's per-container Tailscale toggle works this way, as do some sidecar and init injectors. Without `/bin/sh` in the image the wrapper cannot be executed and the container exits with an error naming the wrapper rather than the missing shell:

```
exec /opt/unraid/tailscale: no such file or directory
```

For these cases use the `alpine` variant, which is the same binary on an Alpine base:

```sh
docker run \
  --volume=/var/run/docker.sock:/var/run/docker.sock \
  -p 8080:8080 \
  amir20/dozzle:alpine
```

Versioned tags follow the same pattern (`amir20/dozzle:v10.9.2-alpine`). The scratch-based `latest` stays the recommended image for everything else, since it has a much smaller footprint and no distro packages to patch.

## What is stored in `/data` and how do I back it up?

The `/data` directory is where Dozzle persists anything that needs to survive a container restart:

- `users.yml` / `users.yaml` — simple-auth user file (if you created one)
- Notification rules, destinations, and delivery state
- Per-user UI settings (only in multi-user mode; single-user settings live in browser localStorage)
- A small set of internal files like dismissed-announcement state

The directory is small (typically well under 10 MB) and can be backed up with a simple `tar` or `rsync` of the mounted volume. When upgrading or migrating to a new host, moving the `/data` volume carries all settings with it.

## I installed Dozzle, but logs are slow or they never load. What do I do?

Dozzle uses Server Sent Events (SSE) which connects to a server using a HTTP stream without closing the connection. If any proxy tries to buffer this connection, then Dozzle never receives the data and hangs forever waiting for the reverse proxy to flush the buffer. Since version `1.23.0`, Dozzle sends the `X-Accel-Buffering: no` header which should stop reverse proxies buffering. However, some proxies may ignore this header. In those cases, you need to explicitly disable any buffering.

### Disabling buffering in nginx

Below is an example with nginx and using `proxy_pass` to disable buffering:

```
server {
    ...

    location / {
        proxy_pass                  http://<dozzle.container.ip.address>:8080;
    }

    location /api {
        proxy_pass                  http://<dozzle.container.ip.address>:8080;

        proxy_buffering             off;
        proxy_cache                 off;
    }
}
```

### Disabling compression in traefik

Traefik reverse proxy can be configured via middlewares to support compression. If implemented, the usual configuration looks like this:

```
http:
  middlewares:
    middlewares-compress:
      compress: {}
```

With this setup, you may find that certain containers do not show logs in dozzle anymore if you open dozzle via traefik (e.g., dozzle.mydomain.com).
You will also note that the same dozzle instance does show the logs when accessed directly (e.g., localhost:8080).

Containers where this has been observed (non-exhaustive list) are: dozzle, homepage, glances, filebrowser.

To re-enable the logs to flow, exclude `text/event-stream` from the compression middleware:

```
http:
  middlewares:
    middlewares-compress:
      compress:
        excludedContentTypes:
          - text/event-stream
```

## We have tools that use Dozzle when a new container is created. How can I get a direct link to a container by name?

Dozzle has a special [route](https://github.com/amir20/dozzle/blob/main/assets/pages/show.vue) that can be used to search containers by name and then forward to that container. For example, if you have a container with name `"foo.bar"`, you can send your users to `/show?name=foo.bar` which will be forwarded to the page of its app, such as `/app/my-server/foo.bar`. The link keeps working after an update replaces the container. The name of a compose service works too, as long as no container has that name and only one app does.

To open several containers in one merged view, separate the names with commas: `/show?name=foo,bar` forwards to `/merged/<ids>`. When more than one container has the same name, the most recently started one wins. Add `host=<host id>` to only match containers on that host, e.g. `/show?name=foo,bar&host=abc`, or `hostname=<host name>` to match by the [name Dozzle shows for the host](/guide/hostname) instead, e.g. `/show?name=foo.bar&hostname=my-server`. Names that match nothing are skipped.

## How do I merge containers into one stream, and how do I undo it?

Open a container first, then add others to it. Hover another container in the sidebar and click the merge icon in the popup, or press <kbd>⌘K</kbd> (<kbd>Ctrl+K</kbd> on Windows and Linux), select a container and press <kbd>⌘↵</kbd> (<kbd>Ctrl+Enter</kbd>). **Merge all into one stream**, next to a host or group in the sidebar, opens all of its containers at once.

To take a container out, use the same merge icon or shortcut on it again: it now reads **Remove from stream**. When one container is left, you are back on its own page. To leave the merged view altogether, click any container in the sidebar.

A merged view is only a page address, such as `/merged/<ids>`. It changes nothing on the containers and nothing is saved, so there is no setting to turn off.

## I installed Dozzle but memory consumption doesn't show up!

_This is an issue specific to ARM devices._

Dozzle uses the Docker API to gather information about the containers' memory usage. If the memory usage is not showing up, then it is likely that the Docker API is not returning the memory usage.

You can verify this by running docker info, and you should see the following:

```
WARNING: No memory limit support
WARNING: No swap limit support
```

In this case, you'll need to add the following line to your `/boot/cmdline.txt` file and reboot your device:

```
cgroup_enable=cpuset cgroup_enable=memory cgroup_memory=1
```

## I am seeing duplicate hosts error in the logs. How do I fix it?

If you are seeing the following error in the logs, then you may have duplicate hosts configured with the same host ID:

```
time="2024-07-10T13:35:53Z" level=warning msg="duplicate host ID: *********, Endpoint: 1.1.1.1:7007 found, skipping"
```

Dozzle uses the Docker API to gather information about the hosts. Each host must have a unique ID. This ID is used to identify the host in the UI. In swarm mode, Dozzle uses the node ID from `docker system info` to identify the host. If you are not using swarm mode, then Dozzle will use the system ID from `docker system info` as the host ID.

Sometimes, VMs may be restored from backups with the same host ID. This can cause Dozzle to think that the host is already present and skip adding it to the list of hosts. To fix this, you need to remove `/var/lib/docker/engine-id` file. This file contains the host ID and is created when the Docker daemon starts.

## I am seeing host not found error in the logs. How do I fix it?

This is mainly a Podman error. Podman is daemonless and tracks no engine identity, so its Docker-compatible `/info` endpoint returns a brand new random UUID on every call. Dozzle reads that ID once when it connects and uses it to identify the host, so every restart used to produce a different host, and the main server kept routing to an ID that no longer answered.

Dozzle now derives a stable ID on Podman from the hostname and the container storage path, so this should fix itself once both the server and the agents are updated. If you are still seeing it, restart the main Dozzle server so it picks up the new IDs.

> [!WARNING]
> Earlier versions of this page told you to create `/var/lib/docker/engine-id`. That never had any effect on Podman, which reads no file for this. You can safely delete it.

If you are using Docker rather than Podman, check that `engine-id` exists in `/var/lib/docker` with a UUID inside and is readable by the Docker daemon.

Two Podman hosts that share both a hostname and a storage path will still collide, since that is all Podman gives Dozzle to work with. Set `DOZZLE_HOST_ID` on one of them to break the tie:

```sh
podman run -e DOZZLE_HOST_ID=web-01 ...
```

See the [Podman guide](/guide/podman) for the full setup.

## Why am I only seeing running containers? How do I see stopped containers?

By default, Dozzle only shows running containers. To see stopped containers, you need to enable the `Show Stopped Containers` option in the settings. This option is disabled by default to reduce the number of containers shown in the UI.

## Is there a way to sync my settings across multiple instances of Dozzle?

In single-user mode, Dozzle stores the settings in the browser's local storage. This means that the settings are only available on the browser where they were set. For Dozzle to enable syncing settings across multiple instances, it needs to know who the user is. In multi-user mode, Dozzle uses the user's username to store the settings on disk and sync them across multiple instances. This information is stored in `/data` directory. If you want to sync settings across multiple instances, you need to [enable](/guide/authentication) multi-user mode and provide a username.

## How do I send Dozzle alerts to Slack, Discord, Telegram, or email?

Dozzle sends alerts through **webhooks**, and ships ready-made payload templates for Slack, Discord, and ntfy. Telegram, PagerDuty, Opsgenie, or any other service that accepts an HTTP request works the same way with a custom template. Dozzle has no built-in email sender; email delivery comes with [Dozzle Cloud](/guide/dozzle-cloud). Setup is in [Alerts & Webhooks](/guide/alerts-and-webhooks).

Dozzle uses webhooks instead of one integration per provider on purpose:

- **Universality.** Webhooks work with virtually every notification platform. Adding provider-specific integrations would cover only a fraction of what users need, while webhooks cover all of them.
- **Maintenance.** Each provider integration brings its own API quirks, authentication flows, rate limits, and breaking changes. Supporting them means Dozzle maintainers become responsible for debugging issues with third-party services — which is outside the scope of a log viewer.
- **Simplicity.** Dozzle is a lightweight, focused tool for viewing Docker logs. Keeping the notification layer generic keeps the codebase small and the project sustainable.

If you need a more opinionated experience with richer provider integrations (e.g., web push notifications, ntfy action buttons), [Dozzle Cloud](/guide/dozzle-cloud) is designed for that.

## Why does Dozzle keep dockerd and containerd at slightly elevated CPU when no browser is connected?

Dozzle keeps container stats streaming for up to 6 hours (2 hours on Kubernetes) after the last browser disconnects, then shuts the stats collector down on its own. This is intentional. Stats are streamed continuously so that when you reopen the UI you see historical CPU and memory history instead of a blank chart. With [MCP](/guide/mcp) enabled, both limits are 12 hours, and calling `get_container_stats` counts as watching. Agents keep their own 6 hours. Dozzle Cloud asking for container stats counts as watching too. If streaming stopped the moment you closed the tab, there would be no history to show.

The cost is a small, steady amount of CPU in dockerd and containerd, since Docker's stats API is polling based. Restarting the Dozzle container resets the timer immediately, which is why a restart drops the host back to idle. This is not configurable by design. A small timeout would break other functionality that assumes stats are still streaming, so lowering it defeats the purpose of the stats history.

## My Dozzle instances are timing out in Swarm Mode or I'm not seeing all my Swarm nodes when behind a load balancer. How do I fix it?

In Swarm Mode, Dozzle instances may require their own overlay network. If you see inconsistent behavior when connecting to different Dozzle nodes, consider adding a separate overlay network which only contains the Dozzle instances, as shown below:

```
services:
  logs:
    ...
    networks: [ traefik, dozzle ]
    ...

networks:
  dozzle:
    driver: overlay
  traefik:
    external: true
```

The external network `traefik` is the overlay network which is used for the load balancer service discovery, and we've created a new `dozzle` overlay network for the Dozzle nodes to talk to one another.
