---
title: Container Updates
description: How Dozzle checks Docker containers for newer images and updates them by hand or on a schedule, with automatic rollback and old image cleanup.
---

# Container Updates

Dozzle checks your containers for newer images and updates them: one at a time from the app's page, several at once from the home page, or on a schedule. Checking works out of the box. Updating needs [actions](/guide/actions) turned on.

Every update is watched, and the old container comes back if the new one fails to stay up. Coming from Watchtower? See [Moving from Watchtower](/guide/moving-from-watchtower).

## How an update works {#how-an-update-works}

The old container is kept, renamed, until the new one has run for 10 seconds without restarting, and has reported healthy if its image has a healthcheck. If the new container fails to start, exits, restarts or turns unhealthy, Dozzle removes it and puts the old one back, and the update reports **rolled back** with the reason. The new container is labelled `dev.dozzle.previous-image` with the image id it replaced, and `dev.dozzle.previous-ref` with that image's `repo@sha256:…` digest (absent for images built locally). A stopped container is never updated, since it may be stopped on purpose. It still shows when a newer image is available, but **Update** is not offered for it, the schedule skips it, and an update asked for anyway, from Dozzle Cloud for one, is refused with "Start the container first". Start it, and it can be updated.

### Slow-starting containers {#slow-starting-containers}

Dozzle waits for a healthcheck as long as the healthcheck itself needs to decide: its `start_period`, then `retries + 1` checks of `interval` plus `timeout`, never less than 3 minutes and never more than 10. With Docker's defaults that is 4 minutes. A container that takes a while to start should set `start_period`, so Docker doesn't call it unhealthy while it is still loading and Dozzle waits that long too.

To choose the wait yourself, or to wait longer than 10 minutes, label the container `dev.dozzle.update.health-timeout` with a duration such as `15m`. The label only counts when it is set on the container. One that comes from the image is ignored. Rollbacks wait the same way, and so do [remote agents](/guide/agent) running this version or later.

```yaml
services:
  ollama:
    image: ollama/ollama
    healthcheck:
      test: ["CMD", "ollama", "list"]
      start_period: 10m
    labels:
      dev.dozzle.update.health-timeout: 15m
```

## Update checking {#update-checking}

Dozzle checks whether the image a container is running is still the one its registry serves. When they differ, the app's page shows it next to the version, and the home page lists the app under **Updates waiting**.

The check asks the registry for the digest of the tag the container was created from, and compares it against the digest the container is actually running. It does this with a `HEAD` request for the image manifest, so no layers are downloaded and it does not count against Docker Hub pull rate limits. Answers are cached for six hours, and the same image is only ever looked up once no matter how many containers or hosts run it.

Because the comparison is against what the container is _running_, a container stays out of date until it is recreated, even if a newer image was already pulled onto the host.

### Which tag is followed {#which-tag-is-followed}

Dozzle only ever follows the exact tag in the container's image reference, the same way Watchtower does. It never looks at other tags and does not compare version numbers, so an update always means "this tag now points to a different image", and updating pulls that same tag again. How far a container can move is decided by the tag you pick:

| Image reference                              | What an update brings                                                  |
| -------------------------------------------- | ---------------------------------------------------------------------- |
| `nginx:latest`                               | Whatever the publisher calls latest, including a new major version     |
| `postgres:18`                                | New 18.x releases, if the publisher keeps the `18` tag moving          |
| `postgres:18.1`                              | Patch releases and rebuilds of 18.1, if the publisher moves that tag   |
| `linuxserver/speedtest-tracker:1.15.0`       | Rebuilds of 1.15.0 only (for example `1.15.0-ls175` to `1.15.0-ls176`) |
| `linuxserver/speedtest-tracker:1.15.0-ls176` | Nothing, unless the publisher re-pushes that exact tag                 |
| `postgres:18@sha256:…`                       | Nothing. A digest pin is [not checked](#what-cannot-be-checked)        |

To stay on a minor version, the publisher has to publish a tag for it. If it only publishes full versions, pin one and change it yourself when you want to move on. A tag can also be rebuilt in place, often for a patched base image, so an update can carry the same version number it already had.

Checking is separate from actions. Knowing a container is out of date is useful whether or not Dozzle is allowed to do anything about it, so the notice appears even when `DOZZLE_ENABLE_ACTIONS` is off. Only the `Update` button requires actions.

### Updating to a version {#updating-to-a-version}

**Update to version** in a container's menu moves it to another tag of the same image, newer or older. The popup starts with the current tag and lists the ones in the registry, filtered as you type. Change it, and Dozzle pulls that tag and swaps the container [the same way as any update](#how-an-update-works), putting the old one back if the new one does not stay up. From then on the container follows the new tag. With Dozzle Cloud linked, you can ask its chat for the same thing.

Dozzle does not edit the file the container was created from. Change the tag there too, or the next `docker compose up` goes back to the old one. On Swarm the whole service moves, every replica included, and Swarm rolls it out by the service's own update settings; a later `docker stack deploy` goes back to the tag in the stack file. Dozzle itself and its agents can be moved this way too, but an older version may not let you change it back from Dozzle, only on the server. Kubernetes doesn't support it, nor does a Dozzle that runs in Podman for its own container, and a [remote agent](/guide/agent) has to run a version that does.

### Release notes {#release-notes}

When an update is available, Dozzle links to the image's release notes so you can check for breaking changes first. The link is read from the labels the image already carries: a GitHub repository in `org.opencontainers.image.source` (or the older `org.label-schema.vcs-url`) links to that repository's releases page. Many published images set it, but most official Docker Hub images such as `nginx` and `postgres` do not, and some point at a packaging repository rather than the app.

To set or correct the link, label the container with any `http` or `https` URL:

```yaml [docker-compose.yml]
services:
  database:
    image: postgres:18
    labels:
      dev.dozzle.releases: https://www.postgresql.org/docs/release/
```

### Turning it off

`DOZZLE_IMAGE_CHECK_MODE` controls whether Dozzle contacts registries at all.

| Value       | Behavior                                                                 |
| ----------- | ------------------------------------------------------------------------ |
| `automatic` | Checks in the background when a container is viewed.                     |
| `manual`    | Never checks on its own. The menu offers a "Check for updates" action.   |
| `off`       | The feature is gone. No endpoint is registered and no requests are made. |

It defaults to whatever `DOZZLE_RELEASE_CHECK_MODE` is set to, so if you have already told Dozzle not to fetch releases automatically, it will not check images automatically either.

```yaml [docker-compose.yml]
services:
  dozzle:
    image: amir20/dozzle:latest
    environment:
      DOZZLE_IMAGE_CHECK_MODE: off
```

To stop checking a single container, such as one deliberately pinned to a version, label it. That also keeps it off the [auto-update schedule](#auto-updating-containers).

```yaml [docker-compose.yml]
services:
  database:
    image: postgres:18-alpine
    labels:
      dev.dozzle.update: off
```

A notification can also be shown when an update is found. It is off by default and lives under Settings.

### What cannot be checked {#what-cannot-be-checked}

Some containers have nothing to compare, and Dozzle stays quiet rather than guessing:

- Images built locally, which carry no registry digest
- References pinned to a digest, which cannot drift. Swarm adds a digest to every image it deploys, so a service deployed as `nginx:latest` still follows its tag. A digest in the stack file itself counts as pinned.
- Private registries Dozzle has no [login](#private-registries) for. In Kubernetes that includes images pulled with `imagePullSecrets`, until the same secret is mounted.

### Kubernetes

In Kubernetes mode the check compares the digest in the pod's status against the registry, so it works on containerd clusters such as k3s, EKS and GKE without extra permissions. The notice is informational and never comes with an `Update` button, because a pod's image belongs to its workload. For a moving tag like `:latest` with `imagePullPolicy: Always`, a [rollout restart](/guide/k8s#rollout-restart) picks up the new image. Anything else is a change to the workload's spec. **Updates waiting** and the Updates drawer are not shown in Kubernetes mode.

### Updating Dozzle itself

The `Update` action on Dozzle's own container updates Dozzle in place. It pulls the new image and hands the swap to a short-lived helper container, so Dozzle goes away for a few seconds and comes back on the new version with the same configuration and volumes. It can also run on a schedule. See [How self-update works](/guide/setup-wizard#self-update) for what is kept and the setups it does not cover. Running Dozzle as a Swarm service updates through the orchestrator. Dozzle agents on other hosts are ordinary containers and update like anything else.

## Private registries {#private-registries}

Dozzle checks and updates images from private registries using the logins in a Docker `config.json`, the file `docker login` writes and Watchtower reads. Being logged in on the host is not enough. Dozzle runs in a container and the Docker daemon does not read that file, so it has to be mounted:

```yaml [docker-compose.yml]
services:
  dozzle:
    image: amir20/dozzle:latest
    environment:
      DOCKER_CONFIG: /docker
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - ~/.docker:/docker:ro
```

`DOCKER_CONFIG` names the directory holding `config.json`, and without it Dozzle looks for `/config.json`, so a Watchtower mount of `~/.docker/config.json:/config.json` works too. Prefer the directory: `docker login` replaces the file, and a single-file mount keeps showing the old one. Changes are picked up without a restart.

To keep this login apart from your own, write a file just for Dozzle, ideally with a read-only access token. For Docker Hub, the key is `https://index.docker.io/v1/`. The `auth` value comes from:

```json [config.json]
{
  "auths": {
    "registry.example.com": { "auth": "dXNlcm5hbWU6cGFzc3dvcmQ=" }
  }
}
```

```sh
printf '%s' 'username:password' | base64 | tr -d '\n'
```

A login is only ever sent to the registry it is listed under. If the registry refuses it, Dozzle tries again without it, so an expired login does not break public images. Swarm services are the exception, see below.

### Where the file goes

The file is read where the check and the pull happen, so with [agents](/guide/agent) every agent needs its own copy, mounted the same way. With [remote hosts](/guide/remote-hosts), Dozzle reads its own copy and sends the login to the remote daemon when pulling.

In [Swarm mode](/guide/swarm-mode), a secret reaches every node. Create it with `docker secret create registry_login ~/.docker/config.json`. Service updates pass the login on to the manager, like `docker service update --with-registry-auth`. The nodes then pull with it and do not retry without it, so a refused login fails the update even for a public image: remove an expired entry rather than leave it. A secret cannot be changed in place, so a new login needs a new secret and a redeploy.

```yaml [docker-compose.yml]
services:
  dozzle:
    image: amir20/dozzle:latest
    secrets:
      - source: registry_login
        target: /config.json

secrets:
  registry_login:
    external: true
```

In [Kubernetes](/guide/k8s), mount the secret your `imagePullSecrets` already use. It has to be in Dozzle's namespace, so copy it there if your apps run in another. Dozzle only reads it for the check, and needs no extra permissions:

```yaml
env:
  - name: DOCKER_CONFIG
    value: /docker
volumeMounts:
  - name: registry-login
    mountPath: /docker
    readOnly: true
volumes:
  - name: registry-login
    secret:
      secretName: regcred
      items:
        - key: .dockerconfigjson
          path: config.json
```

### What is not supported

- Credential helpers (`credsStore` and `credHelpers`), which include Docker Desktop's keychain. The Dozzle image has no helpers to run, and logs a warning when a config relies on one. Write a file with an `auth` entry instead.
- Logins that expire on their own, such as Amazon ECR tokens, since nothing renews them.
- Identity tokens (`identitytoken` in `config.json`).
- Watchtower's `REPO_USER` and `REPO_PASS`, which would send one login to every registry.

## Updating several containers at once

The home page checks every container in one pass. Apps with a newer image are listed under **Updates waiting**, with the version they run and the new one. They also get a small ring next to their name in the app list. With actions on, **Update** next to an app updates all of its copies. **Update all** and the ring open the Updates drawer, which lists every container with a newer image, all selected. Untick anything you want to leave alone, then press **Update**.

Hosts update in parallel, and each host updates one container at a time, so no daemon has to pull a dozen images at once. The drawer shows each container moving through pulling, recreating and updated, and a failure on one container does not stop the rest. The update runs on the server, so closing the tab does not interrupt it. Opening the drawer again picks up where it is.

If Dozzle's own container is in the list, it always goes last, because updating it restarts Dozzle.

With `DOZZLE_IMAGE_CHECK_MODE=manual`, nothing is listed until you press **Check for updates** above the app list. With actions off, the home page still lists the updates, without the buttons to install them.

## Auto-updating containers {#auto-updating-containers}

Dozzle can update containers on a schedule. Set it up under **Settings → Updates**:

- **When:** off, daily or weekly on Sunday, at a time of day. The same as `DOZZLE_AUTO_UPDATE` and `DOZZLE_AUTO_UPDATE_TIME`.
- **Which containers:** **Dozzle only**, **Labelled containers** (the default) or **Everything**. Dozzle itself follows the schedule in all three. The same as `DOZZLE_UPDATE_CONTAINERS` (`off`, `labelled` or `all`).
- **Wait before updating:** off (the default), 3 days or 7 days. See [waiting before updating](#waiting-before-updating). The same as `DOZZLE_AUTO_UPDATE_DELAY`, in days.

One label on a container decides the rest:

| `dev.dozzle.update` | What happens                                                                                            |
| ------------------- | ------------------------------------------------------------------------------------------------------- |
| `auto`              | Updated on the schedule, unless **Which containers** is **Dozzle only**                                 |
| _(no label)_        | Updated on the schedule under **Everything**. Otherwise checked and shown as an update, which you apply |
| `check`             | Checked and shown as an update, never updated by Dozzle. Update it yourself, say with `docker compose`  |
| `off`               | Never checked, never updated                                                                            |

```yaml
services:
  app:
    image: ghcr.io/example/app:latest
    labels:
      dev.dozzle.update: auto
```

Older labels still work: `dev.dozzle.auto-update=true` reads as `auto`, and `dev.dozzle.update-check=false` as `off`.

At the scheduled time Dozzle checks each container on the schedule against its registry and updates only the ones with a newer image, Dozzle itself last. Every update is the safe swap described above, so a new container that fails to stay up is replaced by the old one again. Containers that are stopped or unhealthy, that Dozzle [cannot check](#what-cannot-be-checked), or that were [rolled back](#rolling-back) from the image on offer are skipped. **Settings → Updates** lists the containers the next run will update.

Under **Everything**, a database on a floating tag like `postgres:latest` can move to a major version its data files cannot read. Picking **Everything** lists the containers that keep data in named volumes. Label those `dev.dozzle.update: off` to keep them out.

**Which containers** is saved in [`dozzle.yml`](/guide/setup-wizard#dozzle-yml) as `updateContainers`, so changing it from the UI needs `/data` on a volume. Auto-update runs in server mode, including containers on [remote agents](/guide/agent), and needs actions on. Coming from Watchtower? See [Moving from Watchtower](/guide/moving-from-watchtower).

### Waiting before updating {#waiting-before-updating}

A bad release is often noticed and pulled within a few days. With **Wait before updating** set, the schedule leaves a newer image alone until Dozzle has known about it for that many days. **Settings → Updates** shows how long each container still waits. Dozzle's own update waits too.

- The wait starts when a scheduled run, the dashboard or **Settings → Updates** first finds the image. The build date in the image does not count, since it is set by whoever built it. Nothing is counted while the wait is off.
- A newer image starts its own wait. A tag that is rebuilt every day never gets through a 3 day wait, so leave the wait off or update such a container yourself.
- With a weekly schedule, an update is installed on the first Sunday after its wait ends.
- Updating by hand never waits, so a security fix can go out right away.

Dozzle keeps track in `auto-update-seen.json` in `/data`. Without a volume there, every wait starts again when Dozzle is recreated.

## Cleaning up old images {#cleaning-up-old-images}

Every update leaves the image it replaced on the host, so Dozzle removes old images after an update, like Watchtower's `--cleanup`. It always runs, for every update: scheduled, from a container's `Update` action, or from the Updates drawer. There is nothing to turn on.

Dozzle keeps the image the container ran until now, so the container can still go back to it, and removes the one before that. An update from 1.4.1 to 1.4.2 removes 1.4.0 and keeps 1.4.1, so each container keeps at most one spare image. An image that still has its own tag is never removed, so [moving between versions](#updating-to-a-version) leaves the earlier ones on disk. Dozzle reads which image to remove from the old container's `dev.dozzle.previous-image` label, so a container's first update removes nothing.

Cleanup only runs after the update has gone through and the old container is gone. A rolled back update removes nothing. Dozzle only removes an untagged image that no container uses: an image that still has a tag, such as one you pulled or built yourself, is kept, and the removal is not forced, so Docker refuses while any other container, running or stopped, still uses it. A refusal never fails the update.

Containers on [remote agents](/guide/agent) are cleaned up the same way, and so is Dozzle's own container: the [self-update](/guide/setup-wizard#self-update) helper removes the image before the previous one once the new Dozzle has stayed up. Swarm services, including Dozzle running as one, are not cleaned up, since each node keeps its own images and Swarm prunes its own task history.

## Rolling back <CloudBadge /> {#rolling-back}

Rolling an update back is a [Dozzle Cloud](/guide/dozzle-cloud) feature. Dozzle Cloud watches each update the schedule makes and, when the new version starts failing, offers to roll it back. Dozzle then swaps the container back to the image it ran before, the one its `dev.dozzle.previous-image` label names, the same way an update swaps it: the current container is kept until the previous image has stayed up, and is put back if it does not. Settings and volumes stay as they are. Nothing is pulled, so if the previous image is no longer on the host the rollback fails and the container is left alone.

The rolled back container is labelled `dev.dozzle.rolled-back-from` with the image it left, and the auto-update schedule leaves it alone until its tag points to a newer image. Once the rollback has stayed up, the image rolled back from is [cleaned up](#cleaning-up-old-images) like any old image, so it is removed only when no tag points to it any more.

Rollback works for standalone containers, including containers on [remote agents](/guide/agent). It is not available for Swarm services, Kubernetes, or Dozzle's own container.

## Updates in the log view

An app's log carries on when its container is replaced, and a marker shows where the new container starts. When Dozzle made the update, on the schedule, from the Dozzle UI or from Dozzle Cloud, the marker names the image it moved from and to and what started it, and the log volume strip above the log has a mark at the same time. An update that was undone is marked too. Dozzle keeps its recent updates in memory, so after Dozzle restarts the marker is gone. A container replaced in another way, for example with `docker compose up`, shows **Container replaced** instead.

<CloudBadge /> With Dozzle Cloud linked, the marker also shows what Dozzle Cloud made of the update, with a link to it there. Rollbacks are marked as well, and the markers of scheduled updates and rollbacks come back after a restart.
