---
title: Swarm 模式
description: 如何以全局服务方式在 Docker Swarm 模式下部署 Dozzle，查看每个节点的日志，按 stack 和服务分组，并添加身份验证和 agent。
sourceHash: 65c1fdf58584
---

# Swarm 模式

<Badge type="warning" text="Docker Only" />

Dozzle 支持 Docker Swarm 模式。在 Swarm 模式下，Dozzle 会自动发现服务和自定义分组。Dozzle 内部并不使用 Swarm API，因为它的能力[有限](https://github.com/moby/moby/issues/33183)。取而代之的是，Dozzle 用 swarm 标签实现了自己的分组逻辑。此外，Dozzle 会合并同一分组中各容器的统计数据。也就是说，你可以在一个视图中看到分组内所有容器的日志和统计。不过这也意味着每台主机都需要部署 Dozzle。

## <Icon icon="mdi:cogs" inline /> 它是如何工作的？

在 Swarm 模式下部署时，Dozzle 会在 swarm 的所有节点之间建立一个安全的网状网络，用于各个 Dozzle 实例之间的通信。这个网状网络使用带私有 TLS 证书的 [mTLS](https://www.cloudflare.com/learning/access-management/what-is-mutual-tls) 建立。因此各个 Dozzle 实例之间的所有通信都是加密的，可以放心地部署在任何地方。

Dozzle 支持用 Docker [stack](https://docs.docker.com/reference/cli/docker/stack/deploy/)、[service](https://docs.docker.com/engine/swarm/how-swarm-mode-works/services/) 和自定义分组把日志合并在一起。分组容器时使用的是 `com.docker.stack.namespace` 和 `com.docker.compose.project` 标签。对于服务，Dozzle 使用服务名作为分组名，也就是 `com.docker.swarm.service.name`。

## <Icon icon="mdi:rocket-launch-outline" inline /> 如何启用 Swarm 模式？

要部署到 swarm 中的每个节点，可以使用 `mode: global`，它会把 Dozzle 部署到 swarm 的每个节点上。下面是一个使用 Docker Stack 的示例：

```yml
services:
  dozzle:
    image: amir20/dozzle:latest
    environment:
      - DOZZLE_MODE=swarm
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - /opt/dozzle/data:/data
    ports:
      - 8080:8080
    networks:
      - dozzle
    deploy:
      mode: global
networks:
  dozzle:
    driver: overlay
```

注意 `DOZZLE_MODE` 环境变量被设成了 `swarm`。这会让 Dozzle 自动发现 swarm 中的其他 Dozzle 实例。`overlay` 网络用于在各个 Dozzle 实例之间建立网状网络。

挂载 `/data` 卷是为了持久化 Dozzle 的配置（通知、云端设置、自定义 stack）。由于 Dozzle 以 global 方式部署在每个节点上，请在每个节点上挂载一个主机路径，让各个实例在重启后都能保留自己的本地状态。

> [!WARNING]
> 在 Docker Swarm 模式下无法使用监听 TCP 的 socket-proxy。服务之间通过 Swarm 互相访问，而 Dozzle 需要直接连接到自己节点上的 socket-proxy。在每个节点上创建过滤后套接字文件的 socket-proxy 则可以使用，请见[过滤套接字](/zh/guide/remote-hosts#filtering-the-socket-for-agents-and-swarm)。

## <Icon icon="mdi:arrow-expand-vertical" inline /> 扩缩服务

启用[操作](/zh/guide/actions)后，副本模式（replicated）的服务会在其合并视图的菜单中多出一个**调整服务规模**操作。它的作用与 `docker service scale` 相同：只修改副本数，服务定义的其余部分保持不变。随后 Swarm 会启动或停止任务以达到该数量。

只有管理节点（manager）才能修改服务。如果当前提供页面的节点是工作节点（worker），Dozzle 会把请求转交给管理节点上的 Dozzle 实例，因此只要至少有一个管理节点上运行着 Dozzle，就可以在任意节点上使用此操作。以 `DOZZLE_ENABLE_ACTIONS=false` 启动的独立代理永远不会执行扩缩。

全局（global）服务在每个节点上运行一个任务，没有副本数，因此对它们而言，此操作只会给出这一说明。最小副本数为 1，因为没有任务的服务在 Dozzle 中无可显示，连把它重新扩容的操作也会一起消失。与其他操作一样，它只作用于任务通过 Dozzle 过滤器的服务。

## <Icon icon="mdi:shield-lock-outline" inline /> 在 Swarm 模式下配置简单身份验证

要配置简单身份验证，可以用 Docker secret 来存放 `users.yml` 文件。下面是一个使用 Docker Stack 的示例：

```yml
services:
  dozzle:
    image: amir20/dozzle:latest
    environment:
      - DOZZLE_LEVEL=debug
      - DOZZLE_MODE=swarm
      - DOZZLE_AUTH_PROVIDER=simple
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - /opt/dozzle/data:/data
    secrets:
      - source: users
        target: /data/users.yml

    ports:
      - "8080:8080"
    networks:
      - dozzle
    deploy:
      mode: global

networks:
  dozzle:
    driver: overlay
secrets:
  users:
    file: users.yml
```

在这个例子中，`users.yml` 文件存放在 Docker secret 里。其内容与[简单身份验证](/zh/guide/authentication#generating-users-yml)示例中的相同。

## <Icon icon="mdi:server-plus-outline" inline /> 在 Swarm 模式下添加独立代理

在 Swarm 模式下运行时，Dozzle 支持添加独立的[代理](/zh/guide/agent)。

只需按照平常的方式，把[远程代理添加](/zh/guide/agent#how-to-connect-to-an-agent)到你的 Swarm compose 文件中即可。

> [!NOTE]
> 虽然支持远程代理，但套接字代理之类的远程连接方式不受支持。

```yml
services:
  dozzle:
    image: amir20/dozzle:latest
    environment:
      - DOZZLE_MODE=swarm
      - DOZZLE_REMOTE_AGENT=agent:7007
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - /opt/dozzle/data:/data
    ports:
      - 8080:8080
    networks:
      - dozzle
    deploy:
      mode: global
networks:
  dozzle:
    driver: overlay
```

现在这些远程代理会和其他节点一起显示在 Dozzle 中。
