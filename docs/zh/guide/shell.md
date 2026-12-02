---
title: 容器终端访问
description: 如何在 Dozzle 中开启终端访问，从浏览器附加到 Docker 和 Kubernetes 容器或在其中执行命令，以及如何保障其安全。
sourceHash: ef2f41ed7ef8
---

# 附加到容器并执行命令

<Badge type="tip" text="Docker" />
<Badge type="tip" text="K8s" />

Dozzle 支持附加到容器或在容器内执行命令。它提供了一个基于网页的界面来与 Docker 容器交互，用户可以直接在浏览器中附加到运行中的容器并执行命令。这个功能在调试和排查容器化应用问题时特别有用。由于可能带来安全风险，该功能默认是**关闭**的。要启用它，请把 `DOZZLE_ENABLE_SHELL` 环境变量设为 `true`。

::: code-group

```sh
docker run --volume=/var/run/docker.sock:/var/run/docker.sock -p 8080:8080 amir20/dozzle --enable-shell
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
      DOZZLE_ENABLE_SHELL: true
```

:::

> [!NOTE]
> 终端访问应当适用于所有类型的容器，包括 Docker、Kubernetes 以及其他编排平台。

## <Icon icon="mdi:shield-lock-outline" inline /> 安全性

任何能访问 Dozzle 界面的人都能在你的容器里打开一个终端，效果等同于 `docker exec`。在可公开访问的 Dozzle 上启用 `--enable-shell` 之前，请先为它加上[认证](/zh/guide/authentication)。基于角色的权限可以把终端访问限制给特定用户。

未启用认证时，只有通过别人无法注册的名称打开 Dozzle，终端才可用：IP 地址、`localhost`、`nas` 这样的单词名称，或以 `.local`、`.lan`、`.home.arpa`、`.internal` 或 `.ts.net`（Tailscale）结尾的名称（例如 `http://192.168.1.10:8080` 或 `http://dozzle.lan:8080`）。通过 `logs.example.com` 这样的公共域名打开时（包括经由反向代理），终端会被拒绝，因为恶意网页可以借助 DNS 重绑定，以它自己拥有的域名访问 Dozzle。如需通过公共域名使用终端，请启用[认证](/zh/guide/authentication)，或者把你自己的域名列在 `DOZZLE_SHELL_ALLOWED_HOSTS` 中（用逗号分隔，以点开头表示允许其下所有名称）：

```sh
DOZZLE_SHELL_ALLOWED_HOSTS=logs.example.com,.home.example.org
```

只列出你能控制的域名，并注意任何能访问这些域名的人都无需登录即可获得终端。如果某个公共域名直接暴露在互联网上且前面没有认证，请改为启用认证。

这些规则只用于防止 DNS 重绑定，并不能让暴露在外的 Dozzle 变得安全：任何把它发布到互联网的方式，例如公网 IP 或 [Tailscale Funnel](https://tailscale.com/kb/1223/funnel)，在开启终端之前仍然需要启用认证。

## <Icon icon="mdi:kubernetes" inline /> Kubernetes

在 k8s 模式下，终端访问走 Kubernetes API，而不是 `docker exec`。目标 pod 中必须有可执行的 shell（`/bin/sh`、`/bin/bash` 等），基于 `FROM scratch` 构建的极简镜像或不带 shell 的 distroless 镜像无法附加。
