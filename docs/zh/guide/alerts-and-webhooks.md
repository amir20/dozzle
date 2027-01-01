---
title: 警报
description: 为 Docker 容器日志、CPU 和内存指标以及生命周期事件设置 Dozzle 警报，并发送到 webhook、Slack、Discord 或 ntfy。
sourceHash: d307bae77dca
---

# 警报

Dozzle 可以监控容器日志、资源指标和生命周期事件，并在满足你描述的条件时通知你。规则用表达式书写，在你自己的实例上求值，然后投递到 webhook、Slack、Discord 或 ntfy。

规则始终留在这里，也就是自托管实例上，因为日志就在那里。如果你已经把实例连接到 [Dozzle Cloud](/zh/guide/dozzle-cloud)，同样的规则也会供给 Cloud，而投递方式（聚合、摘要、静音、手机渠道）在那边配置，而不是在下面逐个目标配置。

## <Icon icon="mdi:format-list-bulleted-type" inline /> 警报类型

Dozzle 支持三种警报，都在**通知**页面用同样的方式配置：

| 类型                       | 触发条件                       | 使用场景示例           |
| -------------------------- | ------------------------------ | ---------------------- |
| [**日志**](#log-alerts)    | 日志消息匹配某个模式           | 5xx 错误、堆栈跟踪     |
| [**指标**](#metric-alerts) | CPU / 内存越过阈值             | 容器 CPU 超过 90%      |
| [**事件**](#event-alerts)  | 来自 Docker 的容器生命周期事件 | OOM 杀进程、容器不健康 |

每条警报都由一个**容器表达式**（监控哪些容器）加上一个**触发表达式**（在什么条件下触发）组成。

> [!IMPORTANT]
> 警报和通知目标的配置保存在 `/data` 目录中。你必须把这个目录挂载为卷，通知设置才能在容器重启后保留。

::: code-group

```sh
docker run -v /var/run/docker.sock:/var/run/docker.sock -v /path/to/data:/data -p 8080:8080 amir20/dozzle:latest
```

```yaml [docker-compose.yml]
services:
  dozzle:
    image: amir20/dozzle:latest
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - /path/to/data:/data
    ports:
      - 8080:8080
```

:::

## <Icon icon="mdi:send-outline" inline /> 配置通知目标

创建警报之前，至少要配置一个通知目标。在 Dozzle 中打开**通知**页面，点击**添加目标**。

### Webhook

Webhook 会向你指定的 URL 发送一个 HTTP POST 请求。Dozzle 为常用服务内置了载荷模板：

- **Slack**，使用 blocks 和 markdown 格式
- **Discord**，按 Discord webhook API 的格式
- **ntfy**，按 [ntfy.sh](https://ntfy.sh) 推送通知的格式
- **自定义**，通用 JSON 载荷，可自行修改

你也可以用 Go 的 `text/template` 语法编写自己的载荷模板。可用的变量如下：

<div v-pre>

| 变量                      | 说明                       | 警报类型 |
| ------------------------- | -------------------------- | -------- |
| `{{.Detail}}`             | 摘要（日志消息或指标数值） | 全部     |
| `{{.Container.Name}}`     | 容器名称                   | 全部     |
| `{{.Container.Image}}`    | 容器镜像                   | 全部     |
| `{{.Container.HostName}}` | Docker 主机名称            | 全部     |
| `{{.Container.State}}`    | 容器状态                   | 全部     |
| `{{.Container.Labels}}`   | 容器标签（map）            | 全部     |
| `{{.Log.Message}}`        | 日志消息内容               | 日志     |
| `{{.Log.Level}}`          | 日志级别                   | 日志     |
| `{{.Log.Timestamp}}`      | 日志时间戳                 | 日志     |
| `{{.Log.Stream}}`         | 流类型（stdout/stderr）    | 日志     |
| `{{.Stat.CPUPercent}}`    | CPU 使用百分比             | 指标     |
| `{{.Stat.MemoryPercent}}` | 内存使用百分比             | 指标     |
| `{{.Stat.MemoryUsage}}`   | 内存使用量（字节）         | 指标     |
| `{{.Event.Name}}`         | 事件名称（事件警报）       | 事件     |
| `{{.Event.Attributes}}`   | 事件属性映射（事件警报）   | 事件     |
| `{{.Subscription.Name}}`  | 警报规则名称               | 全部     |
| `{{.Timestamp}}`          | 通知创建的时间             | 全部     |

`.Log`、`.Stat` 和 `.Event` 只在对应类型的警报中有值。一个目标会接收所有类型的警报，所以读取 `{{.Log.Level}}` 的模板在指标和事件警报（包括更新提醒）上会发送失败。请用 `{{ with .Log }}{{ .Level }}{{ end }}` 包住这些字段，或者使用所有警报都会设置的 `{{.Detail}}`。如果模板在测试未发送的警报类型上会失败，**测试**按钮会给出提示。

`{{.Timestamp}}` 以 Go 的默认时间格式输出，Discord 等服务会拒绝这种格式。请改为格式化成 ISO 8601：

```json
{
  "embeds": [{ "timestamp": "{{ .Timestamp.UTC.Format `2006-01-02T15:04:05Z07:00` }}" }]
}
```

`.Container.Labels` 是一个 map。用 `index` 读取单个标签，例如容器所属的 Compose 项目或 Coolify 项目：

```
{{ index .Container.Labels `com.docker.compose.project` }}
{{ index .Container.Labels `coolify.projectName` }}
```

</div>

> [!TIP]
> 保存前可以用**测试**按钮确认 webhook 是否正常工作。

#### 不把 URL 写进文件

Slack、Discord 等服务的 Webhook URL 本身就包含令牌。如果想把 `notifications.yml` 放进版本控制，可以把 URL 放到环境变量里，然后在 URL 或任意请求头的值中用 `${VAR}` 引用它。在表单中直接输入也同样有效。

```yaml
dispatchers:
  - id: 1
    name: Slack
    type: webhook
    url: ${SLACK_WEBHOOK_URL}
    headers:
      Authorization: Bearer ${NTFY_TOKEN}
```

Dozzle 保存和显示的是占位符本身。变量的值在发送通知时才读取，读取的是实际发送该通知的那个 Dozzle 的环境。使用[代理](/zh/guide/agent)时，代理上容器的警报由该代理发送，所以每个代理上也要设置这个变量。如果代理上缺少该变量，发送会失败并提示 `environment variable ... is not set`。

只有 `${VAR}` 形式会被展开，单独的 `$VAR` 保持原样。以 `DOZZLE_`、`AWS_`、`GOOGLE_`、`AZURE_`、`KUBERNETES_` 或 `DOCKER_` 开头的变量会被拒绝，因为任何能编辑 Webhook 的人都能决定它发往哪里。Dozzle 环境中的其他变量都可以通过这种方式读取，所以不要在那里存放无关的密钥。

### Dozzle Cloud <CloudBadge />

已连接的实例会自动获得 **Dozzle Cloud** 这个目标。和原始 webhook 不同，它会把重复的故障聚合成一条通知、总结发生了什么，并分发到邮件、Telegram、Discord、Slack、ntfy 和浏览器推送，无需在这里逐个配置。详见 [Dozzle Cloud](/zh/guide/dozzle-cloud)。

## <Icon icon="mdi:plus-circle-outline" inline /> 创建警报

打开**通知**页面，点击**添加警报**。每条警报都包含一个**容器表达式**，外加**日志**、**指标**或**事件**三种触发表达式中的一种。

### 为单个应用设置警报 {#alert-for-one-app}

最快的方法是从应用页面开始：打开 **⋮** 菜单，选择带有应用名称的“出问题时提醒我”。选择要在什么情况下收到提醒：**崩溃时**、**变为不健康时** 或 **记录错误时**，然后选择发送到哪里。

该警报涵盖应用的所有副本，更新后依然有效。它会作为普通规则保存在**通知**页面，你可以在那里修改。在 Kubernetes 上不提供 **变为不健康时**。

### 容器表达式

容器表达式用来选择要监控的容器。可用属性：

| 属性       | 类型   | 示例                            |
| ---------- | ------ | ------------------------------- |
| `name`     | 字符串 | `name contains "api"`           |
| `image`    | 字符串 | `image == "nginx:latest"`       |
| `state`    | 字符串 | `state == "running"`            |
| `health`   | 字符串 | `health == "unhealthy"`         |
| `hostName` | 字符串 | `hostName == "prod-host"`       |
| `labels`   | 映射   | `labels["env"] == "production"` |

可以用 `&&`（与）、`||`（或）和 `!`（非）组合多个条件：

```
name contains "api" && labels["env"] == "production"
```

## <Icon icon="mdi:text-search" inline /> 日志警报

### 日志表达式

日志表达式用来筛选哪些日志消息会触发警报。可用属性：

| 属性      | 类型        | 示例                       |
| --------- | ----------- | -------------------------- |
| `message` | 字符串/映射 | `message contains "error"` |
| `level`   | 字符串      | `level == "error"`         |
| `stream`  | 字符串      | `stream == "stderr"`       |
| `type`    | 字符串      | `type == "complex"`        |

对于 JSON 日志，可以用点号访问嵌套字段：

```
message.status >= 500 && message.path contains "/api"
```

支持的字符串运算符包括 `contains`、`startsWith`、`endsWith` 和 `matches`（正则）。

### 冷却时间

冷却时间将每条日志规则限制为在设定时段内对每个容器最多发送一次警报。后续匹配会被跳过，即使消息内容或严重程度发生变化。其他容器和规则不受影响。

冷却默认关闭，启用**立即发送**的 Dozzle Cloud 规则则默认为 10 秒。如果目标需要接收每次匹配，请保持冷却关闭。

### 日志示例

**对生产环境容器的所有错误发出警报：**

```
Container: labels["env"] == "production"
Log:       level == "error"
```

**对 API 容器的 HTTP 5xx 错误发出警报：**

```
Container: name contains "api"
Log:       message.status >= 500
```

**对某个镜像的任何 stderr 输出发出警报：**

```
Container: image startsWith "myapp/"
Log:       stream == "stderr"
```

**对生产环境中响应缓慢的 API 发出警报：**

```
Container: name contains "api" && labels["env"] == "production"
Log:       message.duration > 5000 && message.path contains "/api"
```

**用正则对认证失败发出警报：**

```
Container: name contains "auth" || name contains "gateway"
Log:       message matches "(?i)(unauthorized|forbidden|invalid token)"
```

> [!NOTE]
> 警报编辑器带有自动补全和实时校验。保存前你可以预览匹配到的容器和日志。

## <Icon icon="mdi:chart-line" inline /> 指标警报

当容器的 CPU、内存或磁盘使用率越过阈值时，指标警报就会触发。触发表达式针对的是滑动窗口内采样统计的平滑平均值，这样可以避免短暂尖峰造成误报。

### 指标表达式

可用属性：

| 属性          | 类型 | 说明                                |
| ------------- | ---- | ----------------------------------- |
| `cpu`         | 数字 | CPU 使用百分比（0–100），与界面一致 |
| `memory`      | 数字 | 内存使用百分比（0–100）             |
| `memoryUsage` | 数字 | 内存使用量（字节）                  |
| `mounts`      | 列表 | 容器各挂载点的可用空间（见下文）    |

`mounts` 中的每一项包含：

| 属性             | 类型   | 说明                               |
| ---------------- | ------ | ---------------------------------- |
| `destination`    | 字符串 | 挂载点在容器内的路径，例如 `/data` |
| `totalBytes`     | 数字   | 文件系统大小（字节）               |
| `freeBytes`      | 数字   | 可用空间（字节）                   |
| `availableBytes` | 数字   | 与 `freeBytes` 相同                |
| `usedBytes`      | 数字   | 已用空间（字节）                   |
| `usedPercent`    | 数字   | 已用空间百分比（0–100）            |

使用 `any(mounts, ...)` 可在至少一个挂载点满足条件时触发。无法测量可用空间的挂载点（例如 Windows 卷或权限错误）会被忽略，因此永远不会触发警报。

### 冷却时间与采样窗口

- **采样窗口**，在计算表达式前对多少秒的统计数据取平均。窗口越长，尖峰越平滑；窗口越短，反应越快。
- **冷却时间**，同一容器两次触发之间的最短间隔秒数。可以避免容器持续超过阈值时警报刷屏。

### 指标示例

**生产环境容器 CPU 过高：**

```
Container: labels["env"] == "production"
Metric:    cpu > 90
```

**某个服务的内存压力：**

```
Container: name contains "api"
Metric:    memory > 85
```

**内存使用量绝对值（1 GiB）：**

```
Container: name == "postgres"
Metric:    memoryUsage > 1073741824
```

**某个挂载点快满了（任一挂载点超过 85%）：**

```
Container: name == "nextcloud"
Metric:    any(mounts, .usedPercent >= 85)
```

**某个挂载点可用空间少于 20 GiB：**

```
Container: name == "postgres"
Metric:    any(mounts, .destination == "/var/lib/postgresql/data" && .availableBytes < 21474836480)
```

## <Icon icon="mdi:bell-outline" inline /> 事件警报

事件警报在 Docker 容器生命周期事件发生时触发，适合在不解析日志的情况下捕获崩溃、OOM 杀进程和健康状态变化。

### 事件表达式

可用属性：

| 属性         | 类型   | 说明                                           |
| ------------ | ------ | ---------------------------------------------- |
| `name`       | 字符串 | 事件名称（见下文）                             |
| `actorId`    | 字符串 | Docker actor ID（通常就是容器 ID）             |
| `attributes` | 映射   | 来自 Docker 的事件属性（随事件类型不同而不同） |
| `timestamp`  | 时间   | 事件发生的时间                                 |

常见的 Docker 事件名称有 `start`、`stop`、`die`、`kill`、`oom`、`restart`、`destroy` 和 `health_status`。更新或重新创建容器时会删除旧容器，因此这时也会触发 `destroy`，而且名称往往是临时的，例如 `web-dozzle-old-<id>`。

对于 `health_status` 事件，Dozzle 会把当前状态放在 `attributes["healthStatus"]` 中（`healthy` 或 `unhealthy`）。

### 有可用更新

当某个容器的镜像发布了新版本时，Dozzle 还会产生一个 `update_available` 事件。它每天在一个随机时间检查所有未标记 `dev.dozzle.update: off` 的容器，每个新镜像只发出一次警报。如需调整检查频率，请将 `DOZZLE_IMAGE_CHECK_INTERVAL` 设置为一个时长，例如 `6h`，最小值为 `1h`。重启 Dozzle 后，已经发送过的更新可能会再次触发警报。只有在至少启用了一条事件警报时才会执行检查；当 `--image-check-mode` 为 `manual` 或 `off` 时则完全不会检查。

| 属性             | 说明               |
| ---------------- | ------------------ |
| `image`          | 容器运行的镜像引用 |
| `currentVersion` | 当前运行镜像的版本 |
| `latestVersion`  | 新镜像的版本       |
| `currentDigest`  | 当前运行镜像的摘要 |
| `latestDigest`   | 新镜像的摘要       |

版本号取自镜像的 `org.opencontainers.image.version` 标签。很多镜像没有设置这个标签，所以两个版本都可能为空。当你的 Docker Hub 拉取次数快用完时，Dozzle 也会跳过读取新版本。

### 事件示例

**任何生产环境容器退出时发出警报：**

```
Container: labels["env"] == "production"
Event:     name == "die"
```

**对 OOM 杀进程发出警报：**

```
Container: true
Event:     name == "oom"
```

**容器变为不健康时发出警报：**

```
Container: true
Event:     name == "health_status" && attributes["healthStatus"] == "unhealthy"
```

**有更新的镜像可用时发出警报：**

```
Container: true
Event:     name == "update_available"
```

在 webhook 模板中，版本信息位于 `.Event.Attributes` 下：

<div v-pre>

```
New version for {{ .Container.Name }}: {{ .Event.Attributes.currentVersion }} -> {{ .Event.Attributes.latestVersion }}
```

</div>

**对意外退出发出警报（忽略正常和优雅关闭）：**

退出码 0（成功）、130（SIGINT）、143（SIGTERM）和 137（SIGKILL）在 `docker stop`、Ctrl+C 和更新时都会出现，因此排除掉以免噪音。真正的错误退出码（1、2、125 等）仍会触发警报。

```
Container: name contains "worker"
Event:     name == "die" && !(attributes["exitCode"] in ["0", "130", "143", "137"])
```

## <Icon icon="mdi:cog-outline" inline /> 管理警报

在通知页面上，你可以：

- **启用/停用**警报，而不必删除它们
- **编辑**警报的表达式和通知目标
- **查看统计信息**，包括触发次数、匹配的容器和最近一次触发时间
- **删除**不再需要的警报
