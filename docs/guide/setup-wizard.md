---
title: Setup Wizard
description: How the Dozzle setup wizard turns on login and container actions and connects Dozzle Cloud on a fresh Docker install.
---

# Setup Wizard

<Badge type="warning" text="Docker Only" />

A fresh Dozzle install opens with a short setup wizard: one screen with the few things most people change right after installing. It can require a login, allow container actions and connect Dozzle Cloud. Everything it saves can also be set with flags or environment variables, so the wizard is optional. Everything it does is also in Settings: **Security** for login and actions, and **Dozzle Cloud**.

The wizard only appears on a fresh install running in server mode. Swarm and Kubernetes deployments never show it. Their Settings show login, actions, shell and hosts read-only. You can run the wizard again any time from **Settings → About**.

For throwaway environments that are created and torn down often, set `DOZZLE_DISABLE_SETUP_WIZARD=true` so the wizard never opens by itself. It can still be run from **Settings → About**.

## <Icon icon="mdi:format-list-checks" inline /> What it asks

- **Require a login** creates a single user with a username and a password. Dozzle writes `/data/users.yml` and sets `authProvider: simple`. See [Simple authentication](/guide/authentication/simple) to add more users or roles later. To use a proxy such as Authelia or Cloudflare Access, or OpenID Connect, follow the [authentication guide](/guide/authentication) instead.
- **Start, stop and restart containers** turns on [container actions](/guide/actions) (`enableActions`).
- **Dozzle Cloud** links this instance to [Dozzle Cloud](/guide/dozzle-cloud). **Connect** saves what you chose first, and the wizard is there again when you come back. You only see it when you are allowed to link this instance.

**Save and open my logs** saves your choices. If they need a restart, Dozzle restarts once, waits until it is back and signs you in with the account you just made. With nothing chosen it only closes the wizard. Closing the wizard saves nothing, and it does not open by itself again.

If a setting is already fixed by a flag or environment variable, it is read-only and says so.

If Dozzle cannot restart itself (for example when it cannot find its own container), the wizard shows the environment variables to add to your compose file instead. Settings shows the same on every page while changes are waiting: a banner that counts them, with **Restart Dozzle** or those lines.

### Keep `/data` on a volume

Settings and users are written to `/data`, and without a volume they would disappear the next time the container is recreated. Until `/data` is on a volume, the wizard is read-only and shows how to mount it.

```yaml [docker-compose.yml]
services:
  dozzle:
    image: amir20/dozzle:latest
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - dozzle_data:/data
    ports:
      - 8080:8080
volumes:
  dozzle_data:
```

### Everything else

These are in Settings:

- **Settings → Security** has [shell access](/guide/shell), and the login choices for a proxy and OpenID Connect.
- **Settings → Hosts** adds other machines through [agents](/guide/agent).
- **Settings → Updates** keeps Dozzle and your containers [up to date on a schedule](/guide/updates#auto-updating-containers).

## <Icon icon="mdi:file-cog-outline" inline /> Where settings are saved {#dozzle-yml}

The wizard saves its choices to `/data/dozzle.yml`. Dozzle reads this file once at startup, which is why changes need a restart to apply. Dozzle restarts itself from the wizard, so you do not need to do it by hand. The auto-update keys are the exception: Dozzle checks them again every minute, so they apply without a restart. `remoteAgents` is the other exception: hosts are connected the moment they are added.

```yaml [/data/dozzle.yml]
authProvider: simple
enableActions: true
enableShell: false
autoUpdate: weekly
autoUpdateTime: "03:00"
updateContainers: labelled
remoteAgents:
  - 10.0.0.5:7007|nas
privateAgents:
  - 10.0.0.5:7007|nas
```

| Key                | Values                                                                                              | Same as                    |
| ------------------ | --------------------------------------------------------------------------------------------------- | -------------------------- |
| `authProvider`     | `none`, `simple`, `forward-proxy`                                                                   | `DOZZLE_AUTH_PROVIDER`     |
| `enableActions`    | `true`, `false`                                                                                     | `DOZZLE_ENABLE_ACTIONS`    |
| `enableShell`      | `true`, `false`                                                                                     | `DOZZLE_ENABLE_SHELL`      |
| `autoUpdate`       | `off`, `daily`, `weekly`                                                                            | `DOZZLE_AUTO_UPDATE`       |
| `autoUpdateTime`   | `HH:MM`, server local time                                                                          | `DOZZLE_AUTO_UPDATE_TIME`  |
| `updateContainers` | `off` (Dozzle only), `labelled`, `all`. Which containers the schedule updates. Absent is `labelled` | `DOZZLE_UPDATE_CONTAINERS` |
| `autoUpdateDelay`  | `0` to `30`, in days. How long a newer image waits before the schedule installs it. Absent is `0`   | `DOZZLE_AUTO_UPDATE_DELAY` |
| `remoteAgents`     | list of agent addresses                                                                             | `DOZZLE_REMOTE_AGENT`      |
| `privateAgents`    | agents in `remoteAgents` that use the [private certificate](/guide/agent#private-certificate)       | none                       |

Flags and environment variables always win over the file. If `DOZZLE_ENABLE_ACTIONS` is set, the value in `dozzle.yml` is ignored and the wizard shows the toggle as locked. To go back to managing a setting from the wizard, remove the variable from your compose file. `remoteAgents` works differently: agents from the file are added to the ones in `DOZZLE_REMOTE_AGENT` instead of being replaced by them.

## <Icon icon="mdi:update" inline /> How self-update works {#self-update}

Dozzle updates itself from the `Update` action on its own container or on the auto-update schedule. Both do the same thing:

1. Dozzle pulls the image tag it is running. If the tag still points at the image already running, it stops there and reports it is up to date.
2. Dozzle starts a short-lived helper container from the new image, with access to the same Docker socket. Dozzle goes away a few seconds later.
3. The helper renames the old container and creates a replacement under the original name with the same configuration, networks and volumes. Only then does it stop the old container and start the replacement. Anonymous volumes are kept too, so data in `/data` survives even without a named volume.
4. The helper waits for the replacement to stay running (and healthy, if it has a healthcheck). If it does, the old container is removed and its volumes are left alone, and the image before the previous one is [cleaned up](/guide/updates#cleaning-up-old-images) like after any other update. If it does not, the replacement is removed and the old container is renamed back and started again.

Containers started with `--rm` update the same way. The old container deletes itself when it stops, but by then the replacement already holds its volumes, so they survive. If the update rolls back, the helper recreates the old container from its saved configuration.

The helper's logs are the only record of an update. It removes itself when it finishes, so to follow one, watch the `dozzle-self-update-*` container while it runs.

Some setups cannot update this way:

- **Actions must be on.** Self-update needs `DOZZLE_ENABLE_ACTIONS`, and the `Update` action needs the actions role when login is on.
- **Server mode, including as a Swarm service.** When Dozzle runs as a task of a Swarm service, there is no helper container: Dozzle asks the Swarm manager to roll the service onto the new image, and Swarm's own update and rollback settings apply. That needs Dozzle to run on a manager node. With several replicas, only the first one runs the schedule. Kubernetes and Dozzle agents do not update themselves.
- **Pinned version tags never update.** Pulling `amir20/dozzle:v8.12.0` always returns the same image, so auto-update is unavailable and a manual update reports up to date. Use `latest` or change the tag yourself.

## <Icon icon="mdi:shield-lock-outline" inline /> Security

- **Login is saved first and applied by the same restart.** If another choice can't be saved, login still is.
- **Only a signed in user can change actions, shell, auto-update, add or remove hosts, or restart Dozzle.** The user needs all roles. Settings follows the same rules and says why a value is read-only.
- **Without login, only a new install gets a 15 minute window.** When `authProvider` is `none`, these settings can only be changed within 15 minutes of the first start of a new install, one whose `/data` was empty. An install that already has data from earlier runs never gets the window, so a reboot or an image update can't open it. Outside the window, use environment variables or turn on login.
- **Routes are still decided at startup.** The wizard only writes to `dozzle.yml`. The endpoints for actions and shell are registered when Dozzle starts, exactly as with environment variables, so nothing is enabled until Dozzle restarts.
