---
title: MCP Integration
description: Enable Dozzle's MCP server so AI assistants like Claude and Copilot can read Docker container logs and stats, and set up clients and authentication.
---

# MCP Integration

<Badge type="tip" text="Docker" />
<Badge type="tip" text="Swarm" />

Dozzle supports the [Model Context Protocol (MCP)](https://modelcontextprotocol.io/) to allow AI coding assistants to interact with your Docker containers. When enabled, Dozzle exposes an MCP endpoint at `/api/mcp` using the Streamable HTTP transport, served from the same container — no extra processes or sidecars needed.

This feature is **disabled** by default. To enable it, set the `--enable-mcp` flag or `DOZZLE_ENABLE_MCP` environment variable to `true`.

::: code-group

```sh [cli]
docker run --volume=/var/run/docker.sock:/var/run/docker.sock -p 8080:8080 amir20/dozzle --enable-mcp
```

```yaml [docker-compose.yml]
services:
  dozzle:
    image: amir20/dozzle:latest
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
    ports:
      - 8080:8080
    environment:
      DOZZLE_ENABLE_MCP: true
```

:::

## Available Tools

All tools are **read-only** and do not modify containers.

| Tool                    | Description                                                                                                                  |
| ----------------------- | ---------------------------------------------------------------------------------------------------------------------------- |
| `list_containers`       | List all containers across all hosts. Supports optional `state` filter. Labels are left out unless `include_labels` is true. |
| `get_container_logs`    | Fetch structured logs with detected levels, JSON parsing, and multi-line grouping.                                           |
| `search_container_logs` | Search container logs for a keyword or phrase. Returns only matching entries.                                                |
| `list_hosts`            | List all connected Docker hosts.                                                                                             |
| `get_container_stats`   | Get CPU and memory usage history for a container.                                                                            |

The log and stats tools take a container ID, short ID or name in `container_id`, so a name keeps working after a redeploy gives the container a new ID. `host` is optional. Without it the container is looked up across every host. If a name matches several containers, a running one wins, then the most recently active, and the result names the others.

`get_container_stats` returns up to the last 5 minutes. Stats only stream while something uses them, so the first call starts them, takes a few seconds and returns a few points. They stop after 12 hours without a call or an open browser (6 hours on a remote agent).

Both log tools read the last 5 minutes by default. `since_minutes` changes that, or pass `start` and `end` (RFC 3339) for a fixed window. `level` keeps entries at or above a level (for example `warn`), and `limit` returns only the newest N entries. Answers are capped at 1 MB. When an answer is cut, the newest entries are kept and a note says how many were left out. ANSI colour codes are stripped from messages.

An assistant can link you to the exact line it is talking about. Each log entry has an `id`, and an answer with entries carries one link pattern for all of them:

```
https://dozzle.example.com/app/abc123def456/shop/web?at={timestamp}&logId={id}
```

With the entry's own `timestamp` and `id` filled in, it opens Dozzle on that line. `list_containers` also returns a `url` for each container.

Links use the address the MCP client connects to, including the base path. Behind a reverse proxy, forward `Host` (or `X-Forwarded-Host`) and `X-Forwarded-Proto`. If the client connects to an address your browser can't reach, such as `http://dozzle:8080` inside a Docker network, the links point there too.

## Configuring MCP Clients

### VS Code (GitHub Copilot / Copilot Chat)

Add the following to your `.vscode/mcp.json` or user MCP settings:

```json
{
  "servers": {
    "dozzle": {
      "type": "http",
      "url": "http://localhost:8080/api/mcp"
    }
  }
}
```

### Claude Desktop

Add the following to your Claude Desktop MCP configuration:

```json
{
  "mcpServers": {
    "dozzle": {
      "type": "streamable-http",
      "url": "http://localhost:8080/api/mcp"
    }
  }
}
```

> [!NOTE]
> Replace `localhost:8080` with your Dozzle instance address. If Dozzle is configured with a custom base path (e.g., `--base /dozzle`), the MCP endpoint will be at `/dozzle/api/mcp`.

## Authentication

The MCP endpoint is part of the authenticated API group. When authentication is enabled, MCP clients must provide valid credentials.

### Simple Auth and OIDC

With `--auth-provider simple` or `--auth-provider oidc`, Dozzle is an OAuth authorization server for MCP clients. Clients that support MCP authorization (VS Code, Claude Code, Claude Desktop and others) sign in on their own. Add the server with no headers, and the first time the client connects it opens a browser tab:

1. Sign in to Dozzle the way you normally do (password, GitHub or your OIDC provider).
2. Dozzle shows a consent page with the client's name and the address it will send you back to. Choose **Allow**.
3. The browser returns to the client, which stores the token and refreshes it on its own.

The token only works on `/api/mcp` and carries the same roles and container filters as your browser session. Access tokens last an hour. Refresh tokens stop working 30 days after you approved the client, and the client then asks you to approve it again. Anything that signs everyone out of Dozzle, such as editing `users.yml` or changing the OIDC issuer, also revokes MCP tokens.

> [!NOTE]
> Dozzle builds its OAuth URLs from the request, the same way it builds the OIDC callback. Behind a reverse proxy, forward `Host` (or `X-Forwarded-Host`) and `X-Forwarded-Proto`. With a custom base path, some clients look for metadata under `/.well-known/` at the root of the domain, so route `/.well-known/` to Dozzle if you can.

#### Clients without OAuth support

With simple auth, a client that can only send static headers can use a session token instead:

1. Send a `POST` request to `/api/token` with your username and password.
2. Configure your MCP client to send the token as a Bearer header.

For example, in VS Code MCP settings:

```json
{
  "servers": {
    "dozzle": {
      "type": "http",
      "url": "http://localhost:8080/api/mcp",
      "headers": {
        "Authorization": "Bearer <your-jwt-token>"
      }
    }
  }
}
```

This is not available with oidc, because there is no password to exchange for a token.

#### Static token for headless clients

A client that can't open a browser, such as an MCP gateway like LiteLLM, can use a static token instead. Set `--mcp-token` or `DOZZLE_MCP_TOKEN` to a random string of at least 32 characters, for example from `openssl rand -hex 32`. It works with both simple auth and oidc.

```yaml [docker-compose.yml]
services:
  dozzle:
    image: amir20/dozzle:latest
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
    environment:
      DOZZLE_ENABLE_MCP: true
      DOZZLE_MCP_TOKEN: <your-random-token>
```

The client sends it as `Authorization: Bearer <your-random-token>`. In LiteLLM that is:

```yaml
mcp_servers:
  dozzle:
    url: http://dozzle:8080/api/mcp
    transport: http
    auth_type: bearer_token
    auth_value: os.environ/DOZZLE_MCP_TOKEN
```

The token only works on `/api/mcp`. It isn't tied to a user, so it sees every container the global `--filter` allows, with no per-user filter on top. It never expires. To revoke it, change or remove the variable and restart Dozzle.

### Forward Proxy Auth

With `--auth-provider forward-proxy`, the reverse proxy in front of Dozzle handles authentication and injects the appropriate headers. MCP clients should connect through the same proxy, and authentication will be handled transparently.

### No Auth

With no authentication provider configured (default), the MCP endpoint is publicly accessible. No additional configuration is needed.
