---
title: What's Coming in v12
description: Dozzle v12 gives every app one page and one log that stay the same across updates, and opens on the apps that need attention.
---

# <Icon icon="mdi:party-popper" inline /> What's Coming in v12

v12 is built around your apps instead of their containers. An app is a Compose service, a Swarm service, a Kubernetes workload or a container you started on its own. It has one row, one page and one log, and they stay the same when an update or a redeploy replaces the container.

## One page and one log per app

- **The page carries on over an update.** When a container is replaced, the app's page stays open and the new container's lines follow the old ones. A line in the log marks the spot: the update with its versions, or **Container replaced** with how the old one ended.
- **Copies together.** A service with three copies is one row with ×3 and one log with the lines of all three. Open the menu on the name to hide copies, show just one, or restart one.
- **A link that lasts.** The address names the app, such as `/app/<host>/<project>/<service>`, not a container ID. It still works after the next redeploy.

Docker deletes a container's log along with the container. Scrolling back into containers that were already deleted needs [Dozzle Cloud](/guide/dozzle-cloud), which keeps their lines.

## Find the right moment

- **Log volume.** A strip above the log shows how much was logged and when, with errors in red and a mark for each update. Click or drag to go to that time. Hide it under **⋮ > Display > Log volume**.
- **Go to time.** Pick **Go to time** in the time menu and enter a day and a time.
- **Container start.** In the same menu, **Container start** goes to the first line of the container you are reading, and then to the one before it. Further back, **Latest start** returns to the newest.
- **New since your last visit.** After an hour or more away, a line in the log shows where you stopped, and a button at the top takes you there.
- **Find in this log.** The magnifier at the top of the log opens the search. In the command palette (⌘K, or Ctrl+K), type a word and pick **Find in this log**.

## The home page starts with what matters

- **Needs attention** lists apps that are unhealthy, keep restarting or ended with an error, and disks that are almost full.
- **Updates waiting** lists apps with a newer image. With [actions](/guide/actions) on, update one or all of them from there.
- **Apps** has one row per app instead of one per container.

With Dozzle Cloud linked, **Needs attention** also shows what it found in your logs, and each app gets a memory line for the last 24 hours.

## Everywhere else

- **Sidebar and search by app.** Both list each app once, however many copies it has. Pins belong to the app.
- **Alerts that follow the app.** **⋮ > Alert me about** an app sets up alerts for a crash, a failed health check or an error in the log. They cover every copy and keep working after an update. See [Alerts](/guide/alerts-and-webhooks#alert-for-one-app).
- **Stacks, groups, namespaces and hosts** open in the same log view, with the log volume, go to time and search.
- **Setup on one screen.** See [Setup Wizard](/guide/setup-wizard).

## Upgrading to v12

There is nothing to migrate. Settings, pins, users and alert rules in `/data` are kept, and no environment variable or label has changed.

**Old links keep working:**

- `/container/<id>` opens the app's page. If the app runs several copies, it opens that one copy.
- `/container/<id>/time/<datetime>` opens the app's page at that time.
- `/service/<name>` and `/owner/<name>` open the app. If the name matches more than one app, they show all of them.
- `/show?name=<name>` opens the app, and now also accepts a Compose service name.
- `/stack/`, `/group/`, `/namespace/`, `/host/`, `/host-group/` and `/merged/` have not changed.

Dozzle remembers which container belonged to which app in `/data/app-links.json`, so a link to a container that has since been replaced still opens the app. Without `/data` on a volume, those links stop working when Dozzle is recreated. Links to containers that were gone before you upgraded cannot be matched to an app.

**What may surprise you:**

- **The ⋮ menu acts on every copy.** On the page of an app with several copies, stop and restart apply to all of them. To act on one copy, use the menu on the name.
- **Follow recreated containers** is gone from Settings. The page always follows the app.
- **Running Containers** in the sidebar is now called **Apps**.
- **The update notice moved** from a dot on the ⋮ menu to a button next to the version at the top of the page.
- **Agents from v11 keep working.** Update them too: an older agent may not report how a stopped container ended.

## What's New in v11.6

The headline in v11.6 is what happens after a container is gone. A removed container now stays in the sidebar, and if Dozzle Cloud has its lines, you can still read its logs. Dozzle Cloud for iPhone and iPad is also on the App Store now.

### Removed containers keep their logs

Until now, `docker rm` or a redeploy took a container's logs with it. The crash you wanted to look at was gone by the time you opened Dozzle.

- **Removed containers stay in the sidebar.** With **Show stopped containers** on, a container removed in the last 24 hours shows as a muted row inside its group (compose project, stack, namespace), with its app icon and a trash badge. Hover it to see when it was removed. The sidebar filter finds them too.
- **Open one and read its logs.** With Dozzle Cloud linked, the row opens the container's stored logs, read-only, at the same URL the container had. A link someone sent you before the container was removed still works. The title bar says how it ended: the exit code, or that it ran out of memory. Scroll up for older lines, back to the start of what Cloud kept.
- **Download and copy.** The menu has Download, Copy logs and Copy permanent link, up to 20,000 lines.
- **It survives a restart.** After Dozzle restarts, it asks Cloud which containers have stored logs and lists the ones that are gone, including containers removed while Dozzle was down.
- **Redeploys don't leave ghosts.** When the same service or compose container comes back, the removed row is dropped and the link takes you to the new one.
- **From search to context.** A Cloud search hit on a removed container has **See in context**, which opens its logs at that line.

Without Cloud, a removed container still shows in the sidebar with how it ended, and its page says so in one line. Logs are kept for containers that stream to Cloud, which is every container by default. A container labelled `dev.dozzle.cloud.min_level=disabled` sends nothing, so there is nothing to show for it. See [Your Data](/guide/dozzle-cloud/your-data) and [Connecting Your Instance](/guide/dozzle-cloud/connecting).

**Show stopped containers** now applies in Swarm stacks, services and groups as well, so stopped tasks show there when it is on.

### Dozzle Cloud for iPhone, now on the App Store

The app is on the App Store for iPhone and iPad. Open [cloud.dozzle.dev/ios](https://cloud.dozzle.dev/ios?from=dozzle_docs_whats_new) on your iPhone and it takes you straight there. It is free with any Dozzle Cloud account.

- **Push alerts you can act on.** Long-press an alert to **Restart** the container or **Mute** that kind of alert, without opening the app.
- **Live logs** for any container, with older stored lines loading as you scroll up.
- **Findings, alerts and updates**, including **Roll Back** for an update that went wrong.
- **Ask Dozzle Cloud** about your containers from anywhere, with charts in the answers.
- **A Home Screen widget** with your open findings, Sign in with Apple, iPad support, and the app in seven languages.

See [iPhone app](/guide/dozzle-cloud/channels#iphone-app-beta) for setup.

### Logs

- **Readable line style.** Turn on **Settings > Logs > Line style > Readable** and a JSON line leads with its message in bold and its error in red. A request reads as `POST /api/orders 201 35ms` with the status colored. Every other field follows, in its original order. Plain text lines are unchanged.
- **Fold repeated lines.** With **Fold repeated lines** on, lines in a row from the same container that say the same thing show once with ×N. Click ×N to open the run.
- A JSON line's own `level` and `time` fields are dimmed, since the row already shows both.
- Monolog numeric levels are recognized.
- Scrolling back through long histories keeps your place and keeps loading older lines, folded or not.

### Everywhere else

- **Filter the sidebar.** The magnifier in the sidebar header filters containers, services and namespaces in place. A matching group keeps all of its containers.
- **Scale a Swarm service** from its merged view: **⋮ > Scale service** sets the replica count, like `docker service scale`. It works from any node, as long as Dozzle runs on at least one manager.
- **One icon rail on desktop.** What's new, notification rules, settings and your account moved to the right rail, so log views get them one click away.
- **OIDC skips the login page** and goes straight to your provider. `/login?direct=1` still reaches the page.
- The Dozzle Cloud chat pane draws network traffic and host usage charts.
- Shortcut hints show Ctrl instead of ⌘ when you are not on a Mac.
- Hover menus stay open after a tap on touchscreens.
- Hindi translation, and more app icons.

### Fixes and hardening

- Saving notification settings no longer loses rules or webhooks, and a webhook that fails validation is kept instead of dropped.
- Agent streams reopen after they drop, and Swarm drops peers that left the service.
- Stats, container lists and notification sends stay bounded under load.
- Write routes require JSON, `pprof` sits behind login, and the webhook guard blocks more internal address ranges.
- Podman: a `--cpus` limit and the SELinux level survive an update, and containers in a pod are not updated.

### Upgrading

- **No auth on a public domain loses the shell.** Without an auth provider, attach and exec now only answer on an IP, `localhost`, a single-label name (`nas`), or a name under `.local`, `.lan`, `.home.arpa`, `.internal` or `.localhost`. An install reached at something like `logs.example.com`, with auth done only at a reverse proxy, needs Dozzle's own [authentication](/guide/authentication) to get the shell back. See [Security](/guide/shell#security).
- **Scripts that POST to Dozzle need a JSON header.** A plain `curl -X POST` to an action route now gets 415. Add `-H 'Content-Type: application/json'`. A browser tab left open across the upgrade needs a reload before its action buttons work.
- **OIDC goes straight to the provider.** Use `/login?direct=1` if you need the login page itself.
- With `--base`, the debug profiler moves from `/debug/pprof` to `<base>/debug/pprof`.
