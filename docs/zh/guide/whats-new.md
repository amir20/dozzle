---
title: v11.6 新变化
description: Dozzle v11.6 会把已删除的容器留在侧边栏，并从 Dozzle Cloud 打开它们的日志；Dozzle Cloud iPhone 应用已在 App Store 上架；日志行新增易读样式和折叠。
sourceHash: ff346a7b4df7
---

# <Icon icon="mdi:party-popper" inline /> v11.6 新变化

v11.6 的重点是容器消失之后会发生什么。被删除的容器现在会留在侧边栏里，只要 Dozzle Cloud 存有它的日志行，你仍然可以读它的日志。Dozzle Cloud 的 iPhone 和 iPad 应用也已在 App Store 上架。

## 已删除的容器保留日志

以前，`docker rm` 或一次重新部署会把容器的日志一并带走。等你打开 Dozzle，想看的那次崩溃已经不见了。

- **已删除的容器留在侧边栏。** 打开 **显示已停止的容器** 后，过去 24 小时内删除的容器会以一行淡色条目显示在它所属的分组里（compose 项目、stack、namespace），带有应用图标和一个垃圾桶角标。鼠标悬停可以看到它是什么时候被删除的。侧边栏过滤也能找到它们。
- **打开它，读它的日志。** 连接了 Dozzle Cloud 后，点击这一行会以只读方式打开该容器存储的日志，URL 和容器在世时相同。容器删除前别人发给你的链接依然有效。标题栏会说明它是怎么结束的：退出码，或者内存耗尽。向上滚动可以加载更早的行，一直到 Cloud 保存的最早位置。
- **下载与复制。** 菜单里有下载、复制日志和复制永久链接，最多 20,000 行。
- **重启后依然在。** Dozzle 重启后会向 Cloud 查询哪些容器存有日志，并列出已经不存在的那些，包括 Dozzle 停机期间被删除的容器。
- **重新部署不会留下幽灵。** 同一个服务或 compose 容器重新出现时，已删除的那一行会被移除，链接会带你到新的容器。
- **从搜索到上下文。** Cloud 搜索中命中已删除容器的结果带有 **在上下文中查看**，会在那一行打开它的日志。

没有 Cloud 时，已删除的容器仍会显示在侧边栏，并说明它是怎么结束的，它的页面会用一句话说明这一点。只有向 Cloud 转发日志的容器才会保留日志，默认是所有容器。带有 `dev.dozzle.cloud.min_level=disabled` 标签的容器什么都不发送，所以也就没有可显示的内容。见[你的数据](/zh/guide/dozzle-cloud/your-data)和[连接你的实例](/zh/guide/dozzle-cloud/connecting)。

**显示已停止的容器** 现在也作用于 Swarm 的 stack、服务和分组，开启后已停止的任务也会显示在那里。

## Dozzle Cloud iPhone 应用已在 App Store 上架

应用已在 App Store 上架，支持 iPhone 和 iPad。在 iPhone 上打开 [cloud.dozzle.dev/ios](https://cloud.dozzle.dev/ios?from=dozzle_docs_whats_new)，它会直接带你前往下载。任何 Dozzle Cloud 账号都可以免费使用。

- **可以直接处理的推送告警。** 长按告警即可 **Restart** 重启容器，或 **Mute** 静音这类告警，不用打开应用。
- 任意容器的**实时日志**，向上滚动时会加载更早的存储日志行。
- **Findings、告警和更新**，包括对出了问题的更新执行 **Roll Back**。
- 随时随地**向 Dozzle Cloud 提问**你的容器情况，回答里带有图表。
- 显示未处理 Findings 的**主屏幕小组件**、通过 Apple 登录、支持 iPad，应用提供七种语言。

设置方法见 [iPhone 应用](/zh/guide/dozzle-cloud/channels#iphone-app-beta)。

## 日志

- **易读行样式。** 打开 **设置 > 日志 > 行样式 > 易读**，JSON 行会以加粗的消息开头，错误显示为红色。一条请求会显示为 `POST /api/orders 201 35ms`，状态码带有颜色。其余字段按原有顺序跟在后面。纯文本行不变。
- **折叠重复行。** 打开 **折叠重复行** 后，同一容器连续输出的相同内容只显示一次，并带有 ×N。点击 ×N 可以展开这一串。
- JSON 行自带的 `level` 和 `time` 字段会变暗，因为这一行已经显示了这两项。
- 识别 Monolog 的数字级别。
- 在很长的历史中向回滚动时会保持当前位置，并持续加载更早的行，无论是否折叠。

## 其他改进

- **过滤侧边栏。** 侧边栏标题上的放大镜可以就地过滤容器、服务和 namespace。匹配的分组会保留其全部容器。
- **扩缩 Swarm 服务**：在服务的合并视图中，**⋮ > 调整服务规模** 用来设置副本数，相当于 `docker service scale`。只要 Dozzle 至少在一个 manager 节点上运行，从任意节点都能操作。
- **桌面端统一的图标栏。** 新变化、通知规则、设置和你的账号都移到了右侧图标栏，在日志视图里一键即达。
- **OIDC 跳过登录页**，直接前往你的身份提供方。`/login?direct=1` 仍然可以打开登录页。
- Dozzle Cloud 聊天面板可以绘制网络流量和主机使用率图表。
- 不在 Mac 上时，快捷键提示显示 Ctrl 而不是 ⌘。
- 在触摸屏上点击后，悬停菜单会保持打开。
- 新增印地语翻译，以及更多应用图标。

## 修复与加固

- 保存通知设置不会再丢失规则或 webhook，校验失败的 webhook 会被保留而不是丢弃。
- Agent 数据流断开后会重新打开，Swarm 会移除已经离开服务的节点。
- 在高负载下，统计数据、容器列表和通知发送都保持在有限范围内。
- 写操作路由要求 JSON，`pprof` 需要登录才能访问，webhook 防护会拦截更多内部地址段。
- Podman：`--cpus` 限制和 SELinux 级别在更新后得以保留，pod 中的容器不会被更新。

## 升级说明

- **在公网域名上不启用认证会失去 shell。** 没有认证提供方时，attach 和 exec 现在只在以下地址上响应：IP、`localhost`、单标签名称（`nas`），或者 `.local`、`.lan`、`.home.arpa`、`.internal`、`.localhost` 下的名称。通过 `logs.example.com` 这类地址访问、只在反向代理上做认证的安装，需要启用 Dozzle 自己的[认证](/zh/guide/authentication)才能恢复 shell。见[安全性](/zh/guide/shell#安全性)。
- **向 Dozzle 发送 POST 的脚本需要加 JSON 请求头。** 对操作路由直接 `curl -X POST` 现在会得到 415。请加上 `-H 'Content-Type: application/json'`。升级期间一直开着的浏览器标签页需要刷新，操作按钮才能工作。
- **OIDC 直接前往身份提供方。** 如果需要登录页本身，请使用 `/login?direct=1`。
- 使用 `--base` 时，调试分析器从 `/debug/pprof` 移到 `<base>/debug/pprof`。
