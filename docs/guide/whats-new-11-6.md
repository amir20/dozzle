---
title: What's New in v11.6
description: Dozzle v11.6 keeps removed containers in the sidebar and opens their logs from Dozzle Cloud, the Dozzle Cloud iPhone app is in public beta, and log lines get a readable style and folding.
---

# <Icon icon="mdi:party-popper" inline /> What's New in v11.6

The headline in v11.6 is what happens after a container is gone. A removed container now stays in the sidebar, and if Dozzle Cloud has its lines, you can still read its logs. Dozzle Cloud for iPhone is also open to everyone now, as a public beta.

## Removed containers keep their logs

Until now, `docker rm` or a redeploy took a container's logs with it. The crash you wanted to look at was gone by the time you opened Dozzle.

- **Removed containers stay in the sidebar.** With **Show all containers** on, a container removed in the last 24 hours shows as a muted row inside its group (compose project, stack, namespace), with its app icon and a trash badge. Hover it to see when it was removed. The sidebar filter finds them too.
- **Open one and read its logs.** With Dozzle Cloud linked, the row opens the container's stored logs, read-only, at the same URL the container had. A link someone sent you before the container was removed still works. The title bar says how it ended: the exit code, or that it ran out of memory. Scroll up for older lines, back to the start of what Cloud kept.
- **Download and copy.** The menu has Download, Copy logs and Copy permanent link, up to 20,000 lines.
- **It survives a restart.** After Dozzle restarts, it asks Cloud which containers have stored logs and lists the ones that are gone, including containers removed while Dozzle was down.
- **Redeploys don't leave ghosts.** When the same service or compose container comes back, the removed row is dropped and the link takes you to the new one.
- **From search to context.** A Cloud search hit on a removed container has **See in context**, which opens its logs at that line.

Without Cloud, a removed container still shows in the sidebar with how it ended, and its page says so in one line. Logs are kept for containers that stream to Cloud, which is every container by default. A container labelled `dev.dozzle.cloud.min_level=disabled` sends nothing, so there is nothing to show for it. See [Your Data](/guide/dozzle-cloud/your-data) and [Connecting Your Instance](/guide/dozzle-cloud/connecting).

**Show all containers** now applies in Swarm stacks, services and groups as well, so stopped tasks show there when it is on.

## Dozzle Cloud for iPhone, now a public beta

The iPhone app is open to everyone through TestFlight, with no waitlist. Open [cloud.dozzle.dev/ios](https://cloud.dozzle.dev/ios?from=dozzle_docs_whats_new) on your iPhone and it takes you straight to TestFlight. It is free with any Dozzle Cloud account.

- **Push alerts you can act on.** Long-press an alert to **Restart** the container or **Mute** that kind of alert, without opening the app.
- **Live logs** for any container, with older stored lines loading as you scroll up.
- **Findings, alerts and updates**, including **Roll Back** for an update that went wrong.
- **Ask Dozzle Cloud** about your containers from anywhere, with charts in the answers.
- **A Home Screen widget** with your open findings, Sign in with Apple, iPad support, and the app in seven languages.

See [iPhone app](/guide/dozzle-cloud/channels#iphone-app-beta) for setup.

## Logs

- **Readable line style.** Turn on **Settings > Logs > Line style > Readable** and a JSON line leads with its message in bold and its error in red. A request reads as `POST /api/orders 201 35ms` with the status colored. Every other field follows, in its original order. Plain text lines are unchanged.
- **Fold repeated lines.** With **Fold repeated lines** on, lines in a row from the same container that say the same thing show once with ×N. Click ×N to open the run.
- A JSON line's own `level` and `time` fields are dimmed, since the row already shows both.
- Monolog numeric levels are recognized.
- Scrolling back through long histories keeps your place and keeps loading older lines, folded or not.

## Everywhere else

- **Filter the sidebar.** The magnifier in the sidebar header filters containers, services and namespaces in place. A matching group keeps all of its containers.
- **Scale a Swarm service** from its merged view: **⋮ > Scale service** sets the replica count, like `docker service scale`. It works from any node, as long as Dozzle runs on at least one manager.
- **One icon rail on desktop.** What's new, notification rules, settings and your account moved to the right rail, so log views get them one click away.
- **OIDC skips the login page** and goes straight to your provider. `/login?direct=1` still reaches the page.
- The Dozzle Cloud chat pane draws network traffic and host usage charts.
- Shortcut hints show Ctrl instead of ⌘ when you are not on a Mac.
- Hover menus stay open after a tap on touchscreens.
- Hindi translation, and more app icons.

## Fixes and hardening

- Saving notification settings no longer loses rules or webhooks, and a webhook that fails validation is kept instead of dropped.
- Agent streams reopen after they drop, and Swarm drops peers that left the service.
- Stats, container lists and notification sends stay bounded under load.
- Write routes require JSON, `pprof` sits behind login, and the webhook guard blocks more internal address ranges.
- Podman: a `--cpus` limit and the SELinux level survive an update, and containers in a pod are not updated.

## Upgrading

- **No auth on a public domain loses the shell.** Without an auth provider, attach and exec now only answer on an IP, `localhost`, a single-label name (`nas`), or a name under `.local`, `.lan`, `.home.arpa`, `.internal` or `.localhost`. An install reached at something like `logs.example.com`, with auth done only at a reverse proxy, needs Dozzle's own [authentication](/guide/authentication) to get the shell back. See [Security](/guide/shell#security).
- **Scripts that POST to Dozzle need a JSON header.** A plain `curl -X POST` to an action route now gets 415. Add `-H 'Content-Type: application/json'`. A browser tab left open across the upgrade needs a reload before its action buttons work.
- **OIDC goes straight to the provider.** Use `/login?direct=1` if you need the login page itself.
- With `--base`, the debug profiler moves from `/debug/pprof` to `<base>/debug/pprof`.
