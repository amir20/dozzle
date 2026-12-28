<p align="center">
  <img src="assets/logo.svg" alt="Dozzle Logo" width="200"/>
</p>

# Dozzle - [dozzle.dev](https://dozzle.dev/)

Dozzle is a lightweight, web-based application for monitoring Docker logs in real time. It doesn't store any log files—it's designed purely for live log viewing.

![Dozzle demo](.github/demo.gif)

[![Docker Image Size (latest by date)](https://img.shields.io/docker/image-size/amir20/dozzle)](https://hub.docker.com/r/amir20/dozzle/)
[![Docker Pulls](https://img.shields.io/docker/pulls/amir20/dozzle.svg)](https://hub.docker.com/r/amir20/dozzle/)
[![Docker Version](https://img.shields.io/docker/v/amir20/dozzle?sort=semver)](https://hub.docker.com/r/amir20/dozzle/)
![Test](https://github.com/amir20/dozzle/workflows/Test/badge.svg)

> [!NOTE]
> If you like Dozzle, check out [`dtop`](https://github.com/amir20/dtop), a top-like application for monitoring Docker containers. It integrates with Dozzle to link directly to container logs.

## Features

- Intelligent fuzzy search for container names
- Search logs using regex
- Search logs using [SQL queries](https://dozzle.dev/guide/sql-engine)
- Small memory footprint
- Split screen for viewing multiple logs
- Live stats with memory and CPU usage
- Multi-user [authentication](https://dozzle.dev/guide/authentication) with support for forward proxy authorization
- [Swarm mode](https://dozzle.dev/guide/swarm-mode) support
- [Agent mode](https://dozzle.dev/guide/agent) for monitoring multiple Docker hosts
- Dark mode
- Optional [Dozzle Cloud](https://cloud.dozzle.dev) for history, alerts and help finding out what broke

Dozzle has been tested with hundreds of containers. It reads logs live and doesn't keep a copy, so once a container is removed, its logs are gone too.

### Dozzle Cloud

Dozzle works on its own, with no account. When you need to know what happened earlier, or why, you can link it to [Dozzle Cloud](https://cloud.dozzle.dev):

- **Look back.** Search logs from every container, including restarted and removed ones.
- **Find the cause.** Ask why a container crashed or what an error means, and get an answer based on your logs.
- **Hear about it first.** Get an alert on your phone, Telegram, Discord, Slack or email when something breaks.

There is a free plan, and no credit card is needed. Linking sends your container logs to Dozzle Cloud. A label stops a container's logs from being sent, and you can unlink at any time. See [what is sent and stored](https://dozzle.dev/guide/dozzle-cloud/your-data).

## Getting Started

Dozzle is a small container (7 MB compressed). Pull the latest release with:

```bash
docker pull amir20/dozzle:latest
```

### Running Dozzle

The simplest way to use Dozzle is to run the Docker container. Mount the Docker Unix socket with `--volume` to `/var/run/docker.sock`:

```bash
docker run --name dozzle -d --volume=/var/run/docker.sock:/var/run/docker.sock -v dozzle_data:/data -p 8080:8080 amir20/dozzle:latest
```

Dozzle will be available at [http://localhost:8080/](http://localhost:8080/).

Here is a Docker Compose example:

    services:
      dozzle:
        container_name: dozzle
        image: amir20/dozzle:latest
        volumes:
          - /var/run/docker.sock:/var/run/docker.sock
          - dozzle_data:/data
        ports:
          - 8080:8080
    volumes:
      dozzle_data:

For advanced options like [authentication](https://dozzle.dev/guide/authentication), [remote hosts](https://dozzle.dev/guide/remote-hosts), or common [questions](https://dozzle.dev/guide/faq), see the documentation at [dozzle.dev](https://dozzle.dev/guide/getting-started).

### Image Tags

Images are published to both [Docker Hub](https://hub.docker.com/r/amir20/dozzle) and [ghcr.io](https://github.com/amir20/dozzle/pkgs/container/dozzle) with identical tags.

| Tag                                             | Description                                                          |
| ----------------------------------------------- | -------------------------------------------------------------------- |
| `latest`                                        | Most recent release. Recommended for most users.                     |
| `v10.6.15`                                      | An exact release. Pin this for reproducible deployments.             |
| `v10.6`                                         | Latest patch within that minor version. Picks up bug fixes only.     |
| `v10`                                           | Latest release within that major version. Picks up new features too. |
| `alpine`                                        | Same as `latest`, but on an Alpine base instead of `scratch`.        |
| `v10.6.15-alpine`, `v10.6-alpine`, `v10-alpine` | Alpine variants of the version tags above.                           |
| `main`                                          | Built from the `main` branch on every push. Unreleased and unstable. |
| `pr-1234`, `pr-1234-alpine`                     | Built from pull request #1234, for testing a fix before it ships.    |

The default images are built `FROM scratch` and contain only the Dozzle binary, which is why they are around 7 MB compressed. That also means there is no shell inside them. Use the `alpine` variants only if something in your setup needs one, most commonly platforms that bind-mount a `#!/bin/sh` wrapper over the container entrypoint such as Unraid's per-container Tailscale toggle. See the [FAQ](https://dozzle.dev/guide/faq) for details.

Avoid `latest` and `main` in production. `latest` moves on every release and `main` is unreleased code.

## Swarm Mode

Dozzle works with Docker Swarm. You can run Dozzle as a global service:

```bash
docker service create --name dozzle --env DOZZLE_MODE=swarm --mode global --mount type=bind,source=/var/run/docker.sock,target=/var/run/docker.sock -p 8080:8080 amir20/dozzle:latest
```

See the [Swarm Mode](https://dozzle.dev/guide/swarm-mode) documentation for more details.

## Agent Mode

Dozzle can monitor multiple Docker hosts. Run Dozzle in agent mode with:

```bash
docker run -v /var/run/docker.sock:/var/run/docker.sock -p 7007:7007 amir20/dozzle:latest agent
```

See the [Agent Mode](https://dozzle.dev/guide/agent) documentation for more details.

## Technical Details

Dozzle uses automatic API negotiation, which works with most Docker configurations. Dozzle also works with [Colima](https://github.com/abiosoft/colima) and [Podman](https://podman.io/).

Dozzle requires Docker Engine 19.03 or newer (API version 1.40+). Older daemons are not supported by the underlying Docker SDK.

### Installation on Podman

By default, Podman doesn't have a background process, but you can enable the remote socket for Dozzle to work.

First, verify if your Podman installation has the remote socket enabled:

```bash
podman info
```

If you see output like this under the remote socket key, it's already enabled:

```
  remoteSocket:
    exists: true
    path: /run/user/1000/podman/podman.sock
```

If it's not enabled, follow [this tutorial](https://github.com/containers/podman/blob/main/docs/tutorials/socket_activation.md) to enable it.

Once the Podman remote socket is enabled, you can run Dozzle:

```bash
podman run --volume=/run/user/1000/podman/podman.sock:/var/run/docker.sock -d -p 8080:8080 docker.io/amir20/dozzle:latest
```

Nothing else is needed. Dozzle works out a stable host id for Podman on its own, since Podman is daemonless and has no engine identity to report.

> [!NOTE]
> Older versions of this page told you to create a `/var/lib/docker/engine-id` file to prevent `host not found` errors. That never worked. Podman's Docker-compatible `/info` endpoint does not read any file, it returns a new random UUID on every call, so Dozzle now derives the id instead. You can delete the file.

For more details, see [Podman Info](docs/guide/podman.md) or the [FAQ](docs/guide/faq.md#i-am-seeing-host-not-found-error-in-the-logs-how-do-i-fix-it).

## Security

Dozzle supports file-based authentication and forward proxy authentication with tools like [Authelia](https://www.authelia.com/). See the documentation at https://dozzle.dev/guide/authentication.

## Analytics

Dozzle collects anonymous user configurations using Google Analytics. Why? Dozzle is an open source project with no funding, so there's no time for formal user studies. Analytics help prioritize features and fixes based on how people use Dozzle. This data is completely public and can be viewed live on the [Data Studio dashboard](https://datastudio.google.com/s/naeIu0MiWsY).

To disable analytics, use the `--no-analytics` flag.

## Environment Variables and Configuration

Dozzle follows the [12-factor](https://12factor.net/) model. Configuration can be done via CLI flags or environment variables. See the documentation at [dozzle.dev/guide/supported-env-vars](https://dozzle.dev/guide/supported-env-vars) for more details.

## Support

There are many ways to support Dozzle:

- Use it! Write about it! Star it! If you love Dozzle, drop me a line and tell me what you love.
- Blog about Dozzle to spread the word. If you're good at writing, send PRs to improve the documentation at [dozzle.dev](https://dozzle.dev/).
- Sponsor my work at https://www.buymeacoffee.com/amirraminfar

<a href="https://www.buymeacoffee.com/amirraminfar" target="_blank"><img src="https://cdn.buymeacoffee.com/buttons/v2/default-yellow.png" alt="Buy Me A Coffee" style="height: 60px !important;width: 217px !important;" ></a>

## License

[MIT](LICENSE)

## Building

Want to contribute? Great! Dozzle has two parts: a **Go backend** that talks to Docker, and a **Vue frontend** that runs in the browser. You don't need to know both — pick the side that matches what you want to change. For documentation fixes, no setup is needed at all; just edit the file on GitHub.

### 1. Install the prerequisites

You'll need [Go](https://go.dev/doc/install) (1.25+), [Bun](https://bun.com/docs/installation), [just](https://just.systems/man/en/packages.html), and [protoc](https://grpc.io/docs/protoc-installation/).

On macOS, you can install everything in one go:

```bash
brew install go oven-sh/bun/bun just protobuf
```

On Linux (Debian/Ubuntu):

```bash
sudo apt install golang just protobuf-compiler
curl -fsSL https://bun.com/install | bash
```

On Windows, we recommend using [WSL2](https://learn.microsoft.com/en-us/windows/wsl/install) and following the Linux instructions.

### 2. Clone and set up

```bash
git clone https://github.com/amir20/dozzle.git
cd dozzle
bun install                 # installs frontend dependencies
go install tool             # installs Go build tools listed in go.mod (air, protoc-gen-go, etc.)
just generate               # generates TLS certificates and protobuf code (only needed once)
```

### 3. Start the dev server

```bash
just dev
```

Open [http://localhost:3100](http://localhost:3100) — you should see the Dozzle UI connected to your local Docker. Both the frontend and backend reload automatically when you save a file.

### Making your first change

Try editing `assets/pages/index.vue` and saving — the browser updates instantly. For backend changes, edit any `.go` file and the server will restart on its own.

### Troubleshooting

- **Nothing shows up at localhost:3100** — make sure Docker is running and the socket is accessible at `/var/run/docker.sock`.
- **`just generate` fails** — confirm `protoc` is on your PATH (`protoc --version`).
- **Still stuck?** Open a question in [GitHub Discussions](https://github.com/amir20/dozzle/discussions) — we're happy to help.

## Adding App Icons

Dozzle shows a logo next to containers whose image it recognizes. Icons are vendored from [homarr-labs/dashboard-icons](https://github.com/homarr-labs/dashboard-icons) into [`assets/icons/apps/`](assets/icons/apps/), and matching happens in `assets/utils/appIcons.ts`.

The repo ships an `add-app-icon` skill in `.claude/skills/`. To add icons with an AI coding agent, paste this prompt and fill in the images:

```
Use the add-app-icon skill in .claude/skills/add-app-icon/SKILL.md to add app icons
for these container images: <image1>, <image2>
```

## Fixing Log Levels

If Dozzle shows the wrong level for an app's logs, or none, the fix goes in [`internal/container/logparse`](internal/container/logparse). The `log-parsing` skill in `.claude/skills/` explains where each format belongs and which tests to add. It reads fine without an AI agent. To use one, paste this prompt with real lines from `docker logs`:

```
Use the log-parsing skill in .claude/skills/log-parsing/SKILL.md to detect the level
of these log lines from <app>: <line at info>, <line at error>
```
