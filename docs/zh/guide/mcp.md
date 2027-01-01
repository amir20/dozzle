---
title: MCP 集成
description: 启用 Dozzle 的 MCP 服务器，让 Claude、Copilot 等 AI 助手读取 Docker 容器日志和统计数据，并配置客户端与认证。
sourceHash: f03983a15776
---

# MCP 集成

<Badge type="tip" text="Docker" />
<Badge type="tip" text="Swarm" />

Dozzle 支持 [Model Context Protocol (MCP)](https://modelcontextprotocol.io/)，让 AI 编程助手可以与你的 Docker 容器交互。启用后，Dozzle 会在 `/api/mcp` 上使用 Streamable HTTP 传输方式提供一个 MCP 端点，由同一个容器提供服务，不需要额外的进程或 sidecar。

该功能默认**禁用**。要启用它，请把 `--enable-mcp` 标志或 `DOZZLE_ENABLE_MCP` 环境变量设为 `true`。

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

## 可用工具

所有工具都是**只读**的，不会修改容器。

| 工具                    | 说明                                                                                                   |
| ----------------------- | ------------------------------------------------------------------------------------------------------ |
| `list_containers`       | 列出所有主机上的全部容器。支持可选的 `state` 过滤条件。除非 `include_labels` 为 true，否则不返回标签。 |
| `get_container_logs`    | 获取结构化日志，包含识别出的级别、JSON 解析和多行分组。                                                |
| `search_container_logs` | 在容器日志中搜索关键词或短语，只返回匹配的条目。                                                       |
| `list_hosts`            | 列出所有已连接的 Docker 主机。                                                                         |
| `get_container_stats`   | 获取某个容器的 CPU 和内存使用历史。                                                                    |

日志和统计工具的 `container_id` 可以填写容器 ID、短 ID 或名称，因此重新部署后容器换了新 ID，用名称依然能找到它。`host` 是可选的，不填时会在所有主机上查找该容器。如果一个名称匹配到多个容器，优先选择正在运行的那个，其次是最近活跃的那个，并在结果中列出其余匹配的容器。

`get_container_stats` 最多返回最近 5 分钟的数据。统计数据只在有人使用时才会采集，所以第一次调用会启动采集，需要几秒钟，并且只返回少量数据点。如果 12 小时内没有调用，也没有打开的浏览器，采集就会停止（远程 Agent 上是 6 小时）。

两个日志工具默认读取最近 5 分钟的日志。可以用 `since_minutes` 修改这个时长，或者传入 `start` 和 `end`（RFC 3339 格式）指定一个固定的时间窗口。`level` 只保留等于或高于某个级别的条目（例如 `warn`），`limit` 只返回最新的 N 条。返回结果最大为 1 MB。结果被截断时，会保留最新的条目，并附上一条说明，指出省略了多少条。消息中的 ANSI 颜色代码会被去除。

助手可以直接给你一个链接，指向它正在谈论的那一行日志。每个日志条目都有一个 `id`，包含条目的返回结果会附带一个适用于所有条目的链接模板：

```
https://dozzle.example.com/app/abc123def456/shop/web?at={timestamp}&logId={id}
```

填入条目自身的 `timestamp` 和 `id` 后，链接会打开 Dozzle 并定位到那一行。`list_containers` 也会为每个容器返回一个 `url`。

链接使用 MCP 客户端所连接的地址，包括基础路径。在反向代理之后，请转发 `Host`（或 `X-Forwarded-Host`）和 `X-Forwarded-Proto`。如果客户端连接的是你的浏览器无法访问的地址，例如 Docker 网络内部的 `http://dozzle:8080`，链接也会指向那个地址。

## 配置 MCP 客户端

### VS Code（GitHub Copilot / Copilot Chat）

把下面的内容加入你的 `.vscode/mcp.json` 或用户级 MCP 设置：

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

把下面的内容加入你的 Claude Desktop MCP 配置：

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
> 请把 `localhost:8080` 替换为你的 Dozzle 实例地址。如果 Dozzle 配置了自定义基础路径（例如 `--base /dozzle`），MCP 端点就位于 `/dozzle/api/mcp`。

## 身份验证

MCP 端点属于需要身份验证的 API 组。启用身份验证后，MCP 客户端必须提供有效的凭据。

### 简单身份验证和 OIDC

使用 `--auth-provider simple` 或 `--auth-provider oidc` 时，Dozzle 会作为 MCP 客户端的 OAuth 授权服务器。支持 MCP 授权的客户端（VS Code、Claude Code、Claude Desktop 等）会自行完成登录。添加服务器时无需任何请求头，客户端首次连接时会打开一个浏览器标签页：

1. 按平常的方式登录 Dozzle（密码、GitHub 或你的 OIDC 提供商）。
2. Dozzle 会显示一个授权页面，列出客户端名称以及登录后将返回的地址。选择 **允许**。
3. 浏览器返回客户端，客户端保存令牌并自动刷新。

该令牌只能用于 `/api/mcp`，并带有与你的浏览器会话相同的角色和容器过滤器。访问令牌有效期为一小时。刷新令牌在你批准客户端 30 天后失效，届时客户端会请你重新批准。任何会让所有人退出 Dozzle 的操作（例如修改 `users.yml` 或更换 OIDC issuer）也会吊销 MCP 令牌。

> [!NOTE]
> Dozzle 根据请求构造 OAuth URL，与构造 OIDC 回调的方式相同。在反向代理之后，请转发 `Host`（或 `X-Forwarded-Host`）和 `X-Forwarded-Proto`。如果使用了自定义基础路径，有些客户端会在域名根部的 `/.well-known/` 下查找元数据，因此请尽量把 `/.well-known/` 也转发给 Dozzle。

#### 不支持 OAuth 的客户端

使用简单身份验证时，只能发送固定请求头的客户端可以改用会话令牌：

1. 向 `/api/token` 发送包含用户名和密码的 `POST` 请求。
2. 配置 MCP 客户端，将令牌作为 Bearer 请求头发送。

例如在 VS Code 的 MCP 设置中：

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

oidc 模式下无法使用此方式，因为没有可以换取令牌的密码。

#### 无浏览器客户端的静态令牌

无法打开浏览器的客户端（例如 LiteLLM 这类 MCP 网关）可以改用静态令牌。将 `--mcp-token` 或 `DOZZLE_MCP_TOKEN` 设置为至少 32 个字符的随机字符串，例如用 `openssl rand -hex 32` 生成。简单认证和 oidc 都支持。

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

客户端以 `Authorization: Bearer <your-random-token>` 的形式发送它。在 LiteLLM 中配置如下：

```yaml
mcp_servers:
  dozzle:
    url: http://dozzle:8080/api/mcp
    transport: http
    auth_type: bearer_token
    auth_value: os.environ/DOZZLE_MCP_TOKEN
```

该令牌只在 `/api/mcp` 上有效。它不绑定任何用户，因此能看到全局 `--filter` 允许的所有容器，没有额外的按用户过滤。它永不过期。要撤销它，请修改或删除该变量并重启 Dozzle。

### 前置代理身份验证

使用 `--auth-provider forward-proxy` 时，由 Dozzle 前面的反向代理处理身份验证并注入相应的请求头。MCP 客户端应通过同一个代理连接，身份验证会被透明地处理。

### 无身份验证

在没有配置身份验证提供方（默认情况）时，MCP 端点是公开可访问的，不需要额外配置。
