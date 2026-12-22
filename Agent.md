# frpc-go 维护指南

本文件供维护者和编码助手在仓库内工作时使用。先读项目边界和相关调用链，再查具体模块。安装、使用和升级见 [中文 README](README.md) 和 [English README](README.en.md)。发布步骤见[维护者发布指南](.github/RELEASING.md)。

| 要处理的问题 | 优先查阅 |
| --- | --- |
| 确定改动范围、模块依赖、启动和退出 | [项目边界](#项目边界) · [项目结构](#项目结构) · [运行架构](#运行架构) |
| 新页面、交互、流量与账户信息 | [界面约定](#界面约定) · [仪表盘](#仪表盘) · [服务商账户](#服务商账户) |
| 隧道创建、编辑、分组、端口、节点切换 | [资源标识与状态](#资源标识与状态) · [隧道与节点规则](#隧道与节点规则) · [隧道扩展选项](#隧道扩展选项) · [隧道详情](#隧道详情) |
| 延迟、故障、DNS 和通知 | [优选结果](#优选结果) · [服务状态](#服务状态) · [DNS 与解析记录](#dns-与解析记录) · [启动确认与推送](#启动确认与推送) · [推送渠道](#推送渠道) · [日志](#日志) |
| 修改数据库、增加适配器或接口 | [SQLite 与凭据](#sqlite-与凭据) · [扩展与兼容](#扩展与兼容) · [接口契约](#接口契约) · [常用 API](#常用-api) |
| 本地复现、提交前验证、发布 | [构建与运行](#构建与运行) · [开发与验收](#开发与验收) · [控制台更新](#控制台更新) · [交付与发布](#交付与发布) |

## 项目边界

frpc-go 运行在能够访问内网服务的主机上，通过各服务商 API 管理账户和远端隧道，按需安装并启动相应的 frpc 子进程。浏览器可以关闭，调度和监控随 Go 主进程继续运行。公网入口、转发节点、配额及客户端版本由服务商提供。控制台自身不实现 frps，也不承载隧道业务流量。

| 范围 | 维护要求 |
| --- | --- |
| 本机管理 | 默认监听 `127.0.0.1:8050`。当前无管理端登录鉴权，CORS 允许任意来源。发布包使用同源 `/api`。不得把本机默认值描述为访问控制，也不要把控制台自身作为示例公网隧道。 |
| 资源归属 | 分清本地配置、受管远端隧道、服务商原有隧道和 DNS 记录。各自使用对应的操作入口。删除账户、停止进程、删除远端资源和清理记录的范围不同，见下文。 |
| 数据与测试 | 本地 `data/`、`personalData/`、`.env`、SQLite 及其备份可能含真实数据。测试使用临时目录、模拟服务和虚构凭据。启动真实配置可能自动创建隧道、更新解析或发出推送。 |
| 用户体验 | 中文界面，代码标识符使用英文。默认值、失败原因、缺失数据、禁用状态和操作后果保持可见。适配器未提供的数据按未知或不支持展示，不伪造成功、零流量或零延迟。 |
| 兼容性 | 保留既有 API 字段语义、用户配置与旧数据读取路径。涉及删除、默认行为或不兼容迁移时，说明影响、恢复方法并覆盖升级测试。 |
| 版本与授权 | 根目录 `VERSION` 是应用版本来源。服务商 frpc 版本、数据库迁移标记、SSE 快照版本各有独立用途。保留英文 [LICENSE](LICENSE) 的非商用限制、署名和变更说明要求，以及 OpenFrp 社区声明。 |

变更前先检查工作区状态，保留与任务无关的已有修改。按当前需求决定改动范围。若本指南与实现不一致，结合需求、调用方和测试判断实际行为，修正对应文档或代码。涉及用户可见变化时同步检查两份 README 与更新日志。

## 项目结构

frpc-go 是本地 frp 控制台。Go 1.27 与 Gin 提供 `/api` 及 `frontend/dist` 静态文件，React、TypeScript、Vite 与 Fluent UI v9 提供界面。默认监听 `127.0.0.1:8050`。

| 路径 | 职责 |
| --- | --- |
| `main.go` | 打开 SQLite、注册适配器、启动 HTTP 服务和后台任务、关闭 frpc |
| `VERSION` / `CHANGELOG.md` | 唯一的应用版本号与按版本分段的更新日志 |
| `.github/workflows` / `.github/scripts` | PR 审批、跨平台测试、打包与自动发布，详见 [发布指南](.github/RELEASING.md) |
| `internal/store` / `internal/model` | 配置验证、资源 DTO、SQLite 读写、优选记录与推送渠道 |
| `internal/httpapi` | 通用 API、错误格式、静态文件和 SPA 回退 |
| `internal/rules` | Go 正则校验（名称/标题/简介）、候选节点快照与后台刷新 |
| `internal/schedule` | 解析和校验规则的共同计划，计算下一次节点池刷新与隧道检测时间 |
| `internal/monitor` | 对运行中的隧道执行 TCPing，在本地缓存节点地址并独立检查 HTTP/HTTPS 域名解析状态 |
| `internal/tunnels` | 受管隧道生命周期、部署组、恢复、流量保护、节点过滤、多轮 Ping / TCPing、优选记录和详情聚合 |
| `internal/provider` | 服务商目录、通用 DTO（含账户资料）、隧道部署与进程控制接口 |
| `internal/openfrp` / `internal/sakurafrp` / `internal/loliafrp` | 各服务商的授权、节点、远端隧道、客户端下载清单与启动参数 |
| `internal/update` | 控制台自身的版本检查、发布包校验、安装、备份和重启。与服务商 frpc 客户端更新分开管理。 |
| `internal/frpc` | 共用 frpc 下载、解包、运行和日志缓冲 |
| `internal/dns` | DNS 凭据校验、区域定位、预检、手动记录和自动同步，分派 Cloudflare、阿里云 DNS / ESA、腾讯云 / 传统 DNSPod、华为云 DNS |
| `internal/cloudflare` | Cloudflare 区域、Token 权限检查、记录操作与目标地址识别 |
| `internal/localports` | 枚举当前计算机 TCP/UDP 监听端口和进程信息，统计单个或多个端口上的已建立连接数 |
| `internal/telemetry` | 采样 frpc 进程网络速率并汇总仪表盘实时隧道连接数 |
| `internal/notify` | 推送渠道类型目录（Server 酱 / PushPlus）、密钥校验和推送请求 |
| `frontend/src/api` | API 类型、请求和错误处理 |
| `frontend/src/main.tsx`、`AppRoot.tsx`、`App.tsx` | React 挂载、主题、应用内通知、导航与页面缓存 |
| `frontend/src/pages/`、`components/`、`styles/` | 页面数据与交互、按业务分组的组件、响应式布局 |
| `frontend/src/navigation.ts`、`hooks/`、`theme/`、`utils/` | 路由、通用 hooks、主题首屏恢复、日志和格式化 |
| `internal/**/*_test.go`、`frontend/tests/`、`.github/scripts/test_release.py` | Go 包测试、前端逻辑测试与打包契约测试 |

## 运行架构

### 一次请求经过哪些模块

```text
浏览器 → 页面 / 组件 → api/client.ts + api/types.ts → Gin /api
  ├─ 配置读取和校验 → store ↔ SQLite
  ├─ 账户、节点、客户端 → provider.Manager → 具体服务商 → 上游 API
  ├─ 规则 → rules → provider.Manager.RuleNodes → store 中的候选快照
  ├─ 启停、编辑、重选 → tunnels → provider.Manager → 适配器 → frpc 子进程
  │                         ├─ dns → 区域和记录 API
  │                         └─ notify → 已订阅的推送渠道
  ├─ 服务状态 → monitor → 进程快照、TCPing 历史和 DNS 缓存
  └─ 仪表盘 → provider 流量汇总 / telemetry → localports 和系统采样
```

上图表示业务调用方向。共享数据结构在 `model`，服务商通用能力和错误在 `provider`，计划解析在 `schedule`。`main.go` 负责组装具体适配器。HTTP 层负责路由、请求校验、超时和响应映射，选点及远端副作用留在相应服务中。前端通过统一 API 访问后端，避免直接访问服务商或持有长期密钥。

### 启动、并发和关闭

1. `main.go` 优先处理 `--version`，随后读取环境变量，打开数据库并完成兼容处理。注册 OpenFrp、SakuraFrp、LoliaFrp，创建规则、隧道、监控和遥测服务。用 `monitor.SetUnhealthyHandler` 连接 `tunnels.HandleLivenessFailure`，避免监控包直接操作部署。
2. 成功监听端口后启动后台任务和三家账户资料刷新。HTTP 请求继承服务上下文。接收中断信号或服务退出后取消上下文，给 HTTP 服务 5 秒关闭，等待后台任务结束，再关闭适配器和数据库。新增长期任务应响应取消，释放定时器、网络连接、子进程和临时文件。
3. `rules.Service` 按规则串行刷新候选池。`tunnels.Service.mu` 保护部署、重选和恢复计划，部分操作忙时返回冲突，后台检查可跳过本轮。`provider.Manager.processMu` 协调进程和客户端文件变更。`store.Store.mu` 保护内存视图。避免持有存储锁访问网络、等待进程或回调会再次取同一把锁的方法。
4. 读取外部信息后，回写或切换前核对隧道、账户和当前绑定。以 `traffic.go` 为例，取得流量后会重新确认活动组、账户及阈值。避免把上一轮部署的 DNS、延迟或就绪事件套到新进程上。

| 后台任务 | 周期与职责 |
| --- | --- |
| `rules.Service.Run` | 每秒检查到期规则。候选获取超时 1 分钟，刷新失败后按 5 分钟重试。保留可用的旧快照，避免用缺失账户的部分结果覆盖整个规则。 |
| `tunnels.Service.Run` | 启动时处理自启动组，每秒检查活动组，按计划复查，失败重试间隔 1 分钟，部署上下文最长 4 分钟。剩余流量检查间隔 1 分钟。 |
| `monitor.Service.Run` | TCPing 与 DNS 两个独立循环先立即检查，再每秒选择到期项目。实际探测间隔由各自计划决定。 |
| `update.Service.Run` | 启动 3 秒后首次检查正式版，此后每 6 小时检查一次。定时检查、手动检查和安装共用一个串行队列。 |
| `telemetry.Service.Run` | 每秒按进程采样。仪表盘查询使用约 900 毫秒的连接数缓存。采样失败不等于隧道离线。 |

## 资源标识与状态

| 字段或标识 | 用途与限制 |
| --- | --- |
| `kind` / `providerKind` | OpenFrp、SakuraFrp、LoliaFrp 的服务商类型。客户端安装按类型共享。DNS 域名上的 `provider` 是另一套 DNS 服务商标识。 |
| `providerId` / `accountId` | 前者是本地保存的服务商账户 ID，用于路由、规则和绑定。后者是上游账户资料中的编号。显示名可以重复或变更。 |
| `providerKind + nodeId` / `providerId + nodeId` | 前者合并同一物理节点，后者保留单个账户的部署资格、配额与失败原因。真实探测还需核对地址。 |
| `tunnel.id` / `remoteId` / `remoteName` | 本地 ID 贯穿编辑和重建。上游 ID 需结合账户使用，重建后可能变化。受管名称用于幂等查找。原有隧道按账户和上游 ID 操作。 |
| `ruleId` / `matchTunnelId` / `domainId` | 分别引用本地规则、跟随目标和托管区域。`hostname` 是完整业务域名，`nodeHostname` 是部署时保存的节点地址，`remoteAddress` 是对外访问入口。 |

判断「隧道是否工作」时按层核对，避免由某个布尔值推断整条链路。

| 层次 | 可信依据 |
| --- | --- |
| 启动偏好 | `autoStart` 决定下次程序启动时是否尝试恢复。切换偏好不会直接启停。 |
| 当前意图 | `ActiveTunnelID` 指向期望运行的受管组长。`recovering` 由运行时派生，手动停止应清除恢复意图。 |
| 远端绑定 | 账户、节点、远端 ID 和地址表明曾部署。上游资源可能被外部删除，重新部署时仍要核对。 |
| 子进程 | `ProcessStatus.running` 说明进程存活，`state` 区分启动中与确认就绪。多进程下核对 `runs` 中对应账户和隧道。 |
| 公网与 DNS | TCPing 仅检查端口能否连接，不代表 HTTP 响应、证书或应用逻辑正常。DNS 同步单独检查。UDP 不做 TCPing。 |

## 界面约定

- 保持页面简洁、美观，首屏直接进入「隧道管理」。每页突出一个主操作。使用清晰的标题、对齐和留白组织信息。
- 浏览器标签、导航品牌和关于面板共用 `frontend/public/favicon.svg`。标签标题跟随当前页面。桌面导航分为工作区、资源管理和系统，平板收为图标栏，手机通过顶部菜单打开抽屉。
- 「设置」在同一页展示外观、启动确认、GitHub 下载、DNS 检查、节点调度与流量保护和关于。宽屏在右侧显示关于，窄屏按顺序纵向排列。主题预览可选择跟随系统、浅色或深色，选中即保存。
- 「设置 → GitHub 下载」默认直接下载。选择「通过下载源下载」后可用 `https://gh-proxy.com/`、`https://github.akams.cn/` 或自定义 HTTPS 前缀。前缀保留路径并规范为一个结尾斜杠，然后直接拼接原始完整下载地址。只处理 `github.com`、`githubusercontent.com` 及其子域的 HTTPS 发布包地址，非 GitHub 地址和版本查询保持原样。依赖页检查更新、手动安装、更新和隧道启动时补装均采用相同设置，原有文件校验继续生效。
- 一组同类资源优先使用紧凑的列表。状态、内网目标、公网地址和规则可在同一行扫读。小屏允许自然换行，保留操作按钮和可访问名称。
- 页面职责以 `navigation.ts` 和 `Sidebar.tsx` 为准。隧道卡片展示来源、协议、运行状态、内网目标、公网入口、节点和规则，卡片正文打开详情。控制台创建的隧道与服务商原有隧道分区展示，原有隧道只开放启停和删除。
- 新页面在 `navigation.ts` 注册路径，并更新侧栏分组和 `App.tsx` 的页面挂载逻辑。桌面、平板、手机使用相同的导航状态。全局主题和通知由 `AppRoot.tsx` 挂载，避免每个页面重复订阅。
- 侧栏分为工作区（仪表盘、隧道管理、规则管理、优选结果、服务状态）、资源管理（服务商账户、frpc 依赖下载、域名管理、解析记录）和系统（推送渠道、日志）。设置固定在侧栏底部。
- 页面负责加载、操作与错误状态，重复表单和列表放在 `components/`。主题样式沿用 Fluent tokens。窄屏允许字段换行、表单分栏降为单列，弹窗标题和按钮保持可达，正文独立滚动。长域名、IPv6、账户名和多行提示不得压住按钮或被固定高度裁掉。

- 对新增页面，隐藏时暂停页面专用轮询，清理 SSE 和事件监听，避免迟到的请求覆盖新选择。全局通知继续工作。
- 只在操作需要时呈现权限不足、加载失败或缺少前置资源等提示。去掉重复说明、演示统计和常驻说明条。保留 OpenFrp OPENAPI 的社区声明。
- 延续现有 Fluent UI 组件和明暗主题 tokens。新增弹窗保持单层交互，同时只打开一个模态层。顶层 `FluentProvider` 保持 `applyStylesToPortals={false}`，避免 Portal 继承应用外壳样式。
- 页面与地址栏保持同步：`/dashboard`、`/tunnels`、`/rules`、`/status`、`/selections`、`/providers`、`/frp`、`/domains`、`/records`、`/notifications`、`/logs`、`/settings`。切换导航时调用 `pushState` 更新路径，刷新、直链和前进后退按当前路径恢复页面；根路径或未知路径规范化为 `/tunnels`。后端 SPA 回退把非 API 路径交给前端。
- 访问过的导航页面保持挂载，切换时只隐藏非当前页，回到页面时保留已加载数据、滚动位置和页面内状态。离开页面时关闭该页打开的弹窗，隐藏中的缓存页不保留模态层。

## 仪表盘

- 「仪表盘」是左侧导航的第一项，展示「流量概览」：今日已用、最近 7 天合计与每日流量折线图，并提供刷新按钮同时重读账户列表和流量数据。概览窗口固定为 7 天，因为 SakuraFrp 与 LoliaFrp 的流量历史接口最多提供最近 7 天。没有账户时显示空状态并引导去添加账户。
- 折线图由前端自绘（SVG + ResizeObserver）：每个账户一条折线，颜色按账户在列表中的位置从 Fluent 调色板固定取色。默认显示全部账户；点击账户按钮切换该账户的显示/隐藏（`aria-pressed`），「全部显示」恢复所有账户。统计项（今日已用、窗口合计、显示账户数）只统计当前显示的账户。
- 悬浮时显示竖向标记线与各折线自己的数据点，提示框按账户列出当天流量，名称使用「服务商 · 账户」格式（例如 `OpenFrp · daijunhao`），超过一个账户时追加合计行；账户按钮使用相同命名和色点，避免不同服务商的同名账户混淆。
- 仪表盘和卡片趋势共用 `GET /api/traffic-overview` 一次请求：后端并行读取各账户的每日流量，把日期统一为 `YYYY-MM-DD`（SakuraFrp 的 `MM-DD` 按当前年份补全）后合并。单个账户读取失败只在结果中标记该账户的 `error`，其余账户与合计不受影响。账户条目带 `kindName`（适配器显示名，如 OpenFrp），供提示框和筛选按钮展示。两个页面各自在首次挂载时读取一次。
- 「仪表盘」下方「实时状态」面板在页面激活时每 1 秒请求 `GET /api/dashboard/live`，离开页面停止轮询，回到页面立即重新读取。顶部汇总运行中隧道数、当前连接总数与 frpc 总速率。左侧列出本软件创建的隧道及连接数：运行中的 TCP 隧道通过一次本机 `netstat` 批量统计所有本地端口的 `ESTABLISHED` 入站连接（结果缓存约 0.9 秒），UDP 显示不支持，未运行隧道显示未运行；右侧列出每个服务商账户的 frpc 子进程数量和实时速率，没有运行中 frpc 的账户显示未运行。用户可以点击「隧道管理」跳转。
- 用户速率由后端后台每秒采样该账户所有运行中 frpc 子进程的网络字节计数得到：Windows 通过 `GetExtendedTcpTable` 枚举进程的 TCP 连接，并用 `GetPerTcpConnectionEStats`/`GetPerTcp6ConnectionEStats` 的 Data 统计读取各连接 `DataBytesIn + DataBytesOut`（需要管理员权限；失败时退化到 `GetProcessIoCounters`，但后者对 Windows socket 字节统计不完整）；Linux 读取 `/proc/<pid>/io` 的 `rchar`/`wchar`；macOS 调用系统自带 `nettop -P -L 1 -x -n -p <pid>` 的 CSV 汇总输出，按列名解析 `bytes_in`/`bytes_out`（兼容不同列顺序，3 秒超时）。所有连接收发增量之和除以 2 与采样间隔，折算为双向总吞吐（字节/秒）；Windows ESTATS 按连接维护单调累计，首次采样建立基线、之后新建连接计入完整流量，连接关闭不会造成速率回落；各平台每次采样使用实际读取完成时间计算间隔，避免 macOS 调用耗时导致速率放大。尚无基线或读取失败时返回空速率，界面显示「采样中…」或「—」；未知系统暂不支持该指标。采样进程清单来自各适配器的独立 frpc 进程（`ProcessRun`），同一账户多个进程的速率求和。

## 服务商账户

- 「服务商账户」以卡片网格展示账户：服务商与账户名、用户组、实名状态，卡片下方是「使用情况」面板，汇总剩余流量与进度、隧道数量配额、服务商给出的带宽和限速，以及最近 7 天的迷你流量趋势（折线与今日已用）。账户详情页从服务商实时读取资料：用户组与等级、实名认证、注册时间、用户组到期、剩余与今日流量、流量上限，以及服务商给出的带宽和隧道数量限制。
- 「隧道管理」的「服务商原有隧道」按账号分组展示，排除本软件创建的随机名称隧道（`frp` + 12 位十六进制及旧版 `tun-` + 12 位十六进制）以及本地仍保留绑定的受管隧道；LoliaFrp 按隧道 `remark` 中的受管名称识别，避免误排除服务端随机命名的用户隧道，并在原有隧道列表、通知与日志分类标题中优先显示 `remark`（为空时回退真实 `name`）；真实 `name` 继续用于远端接口、日志缓冲和本地绑定匹配。原有隧道只提供启动、停止和删除，不支持修改；每组支持多选后批量启动或停止，启动只追加尚未运行的独立子进程，停止只结束所选隧道的子进程，其余原有隧道继续运行。原有隧道与受管隧道可以同时运行，互不拦截。删除运行中的原有隧道会先停止该隧道进程。
- 网页右上角提供应用内通知。全局状态监听同时观察受管隧道列表和每条独立 frpc 进程：隧道从启动中进入运行状态时提示启动成功，并展示可一键复制的公网连接地址；启动接口报错或进程在启动确认前异常退出时提示启动失败及错误原因。通知在切换页面后仍可显示，首次加载不会把已经运行的隧道重复提示；启动接口返回的即时进程快照也会送入监听，避免在两次轮询之间快速失败而被漏报。
- 账户详情的节点地址默认显示为圆点掩码，点击节点行内的眼睛图标或工具栏「显示全部地址」后才显示，且不提供批量复制节点地址的入口，避免地址被截图或误复制外传。搜索与筛选仍按真实节点信息匹配。
- LoliaFrp 节点列表兼容数字型的 `traffic_ratio` 与 `load`，单个节点字段无法解析时只跳过该节点，不会让整页节点全部消失；节点选择器与账户详情统一显示服务商名称「LoliaFrp」。
- OpenFrp 读取 `getUserInfo`：`inLimit`/`outLimit` 以 0.01 Mbps 为单位，展示为 `15.36 Mbps` 这类保留小数的文本；`traffic` 和 `monthlyTrafficLimit` 以 MiB 计。SakuraFrp 读取 `/user/info`，展示 `speed` 限速与 `tunnels` 隧道上限；`traffic` 为 `[今日消耗, 总剩余]`，单位是字节，适配器换算为 MiB 后再写入摘要。SakuraFrp 的 `realname` 是整数状态码：`0` 未实名、`1` 认证中、`2` 及以上已实名，只有认证通过才算已实名。LoliaFrp 读取 `/user/info`：`bandwidth_limit` 以 MB/s 展示，`traffic_limit`/`traffic_used` 为字节，适配器按 1024 换算剩余流量与上限（剩余不足上限的一半 MiB 向上取整，超额截断为 0）；用户角色 `user`/`sponsor`/`admin` 映射为普通用户/赞助者/管理员，`has_kyc` 与 `kyc_status`（`success`/`certifying`/`failed`）映射实名状态。读取失败时详情页保留节点列表并提示错误。
- 账户摘要的 `limits` 与详情页的限制项来自同一适配器映射：OpenFrp 输出「下行带宽」「上行带宽」「隧道数量」，SakuraFrp 输出「用户组限速」「隧道数量上限」，LoliaFrp 在数值大于 0 时输出「带宽限制」（`N MB/s`）与「隧道数量上限」（`N 条`）。服务商没有返回的配额不写入摘要，卡片对应项自动隐藏。
- 后端启动后会在后台重新读取已保存的账户资料：OpenFrp、SakuraFrp 与 LoliaFrp 各自刷新实名状态、流量单位、用户组、剩余流量与 `limits` 配额摘要。刷新失败只写入后端日志，不影响启动。
- 账户摘要的流量统一使用 MiB。升级后首次启动会用 `dataVersion` 标记把旧版本按字节保存的 SakuraFrp 剩余流量一次性换算为 MiB，避免把字节当成 MiB 显示成天文数字。
- 流量统一按 1024 换算：低于 1024 MiB 显示 MiB，否则显示 GB。服务商提供上限时显示「剩余 / 上限」和剩余百分比进度条（与服务商面板一致），未提供上限时只显示剩余用量。
- 读取账户资料会刷新 SQLite 中的账户摘要（流量、流量上限、用户组、实名状态、配额），列表页无需为每个账户额外请求。服务商没有返回的资料项不在界面显示。
- 删除账户会移除本地凭据，清理规则节点池中属于该账户的节点，并把按账户筛选的正则规则恢复为全部账户、尽快重新匹配节点；本地隧道与该账户的远程绑定一并解除（保留受管远端名称，重新添加账户后可按名称找回），下次启动重新选节点。服务商上的远程隧道和已下载的客户端核心不随账户删除。
- 账户上的隧道正在运行或等待恢复，或该账户的 frpc 进程仍在运行时拒绝删除，由用户先停止隧道。

## 隧道与节点规则

### 操作入口与副作用

| 入口 | 允许改变的资源与失败处理 |
| --- | --- |
| 创建 | `POST /api/tunnels` 先写本地配置，返回 201 和 `Location`。部署由启动请求触发。创建后启动失败时保留本地 ID，先读取当前状态再重试。 |
| 部署或换节点 | `startLocked → deployWithOptions → deployOnNode`。先确定组、选点、为开启自动同步的成员预检 DNS。由 `provider.Manager.DeployTunnel` 或 `DeployTunnelGroup` 安装客户端、处理旧绑定、保存目标和受管名称、调用 `EnsureTunnel`、回写远端信息、同步 DNS、启动进程。 |
| 编辑 | `Update` 先验证新配置和活动组冲突，再停旧进程、移除旧远端、按主机名变化清理旧受管 DNS、写新配置。新协议为 HTTP/HTTPS 时保存后启动。清理失败中止后续步骤，已完成的远端操作无法由 SQLite 回滚。 |
| 停止与重启 | 手动停止清除当前恢复意图，保留配置、远端绑定、DNS 和自启动偏好。`current` 重启已绑定的进程，`reselect` 重新优选后重启。同一节点普通定期复查可复用运行中的进程。 |
| 删除 | `Delete` 按停组、移除对应受管远端、清理未共享的受管 DNS、删除本地记录的顺序执行。原有隧道删除走 `RemoteTunnelDeleter`，只操作指定账户和远端 ID。 |
| 仅更新规则或自启动 | `PATCH /tunnels/:id` 变更规则，活动隧道可触发复查。`PATCH /tunnels/:id/auto-start` 仅改偏好。不得用完整编辑替代这两个操作。 |

部署横跨本地数据库、服务商、域名和系统进程。排错时先确认最后成功的步骤，检查本地绑定和远端同名资源，再决定重试。远端创建失败由 `ProvisionError` 标识，只有可回退的创建失败才继续尝试候选。DNS、持久化、进程启动等错误需保留上下文，避免把它们误记为节点不可达。

### 规则与计划

- 「规则管理」的新建和编辑表单依次展示名称、候选节点摘要、节点选择方式、速度检测方式（仅连接速度）、探测次数（仅连接速度）和「触发选项」（带边框分组）。节点选择方式包括「随机选择」与「连接速度」；连接速度可选择 TCPing（默认）或 Ping 作为速度检测方式。探测次数（API 字段为 `pingCount`）按规则保存，范围为 1-10 次，默认 3 次；TCPing 通过 TCP 连接耗时判断，Ping 调用系统 Ping 命令（兼容 Windows、macOS 与 Linux）。触发选项提供「定时触发」（`scheduleEnabled`，默认勾选，计划默认每天凌晨 5 点 `0 0 5 * * *`）与「存活检测」（`livenessEnabled` + `livenessCron`，默认每 1 分钟 `@every 1m`）两个独立复选框：定时触发支持固定间隔、每天、每周、每月或自定义 Cron；存活检测按间隔探测运行中的 TCP / HTTP / HTTPS 隧道并将结果写入「服务状态」，超时或无法连接时自动触发重新优选并排除当前节点（优选记录排除原因为 `liveness_failed`）。规则卡片展示节点选择方式；连接速度规则另展示探测方式与次数，触发状态统一标为「触发选项」，未开启任何触发器时显示「仅手动触发」。节点选择器按服务商返回的地区分组，手动模式可逐项、按地区或按全部筛选结果勾选，保留被过滤隐藏的选择，按账户 ID 和节点 ID 区分节点。手动和自动模式均可多选账户。同服务商相同节点 ID 合并成一张卡片，展开可单独勾选账户。自动匹配模式可预览账户、地区与 Go 正则的组合结果。创建规则成功后留在规则管理页并刷新规则列表，不自动跳转隧道管理；进入隧道管理时再同步可选规则、域名和账户。
- 开启定时触发时，自动匹配规则的节点池更新与运行中隧道的重新优选共用 `cron`；关闭定时触发时，自动匹配规则每 6 小时更新一次节点池，隧道不再定时重选。固定间隔支持秒、分钟、小时，最短 30 秒，从创建或最近保存规则的时刻起算。每天、每周（可多选）、每月按服务端本地时间执行，缺少指定日期的月份跳过。自定义支持六段（秒 分 时 日 月 周）及 `@every`、`@hourly`、`@daily`、`@weekly`、`@monthly`。运行中修改计划后，后台在下次轮询时重新计算。规则数据结构已重构为 `random` / `speed` 与 `speedProbe`，与旧版规则不兼容：启动时按 `rulesVersion` 一次性清理 SQLite 中全部旧规则记录并解除隧道对旧规则的绑定，之后新建的规则不受影响；升级前未写入 `scheduleEnabled` 字段且 `cron` 非空的规则在加载时默认视为开启定时触发。

### 节点来源与选点流程

1. 在「隧道管理」保存协议、内网地址和端口。HTTP/HTTPS 还需选择已添加的域名。新建和编辑隧道均通过「节点来源」Combobox 选择「普通创建（选择节点）」「走调度（节点优选）」或「指定隧道的节点」：普通创建直接选择服务商账户和节点，部署时只使用该节点，不进行 TCP 探测、节点优选或自动切换，也不写入优选记录；走调度按调度规则优选；指定隧道时复用目标隧道当前绑定的账户和节点。新建时默认普通创建，编辑时可改选规则或恢复自动选择。选择走调度且未指定规则时使用全部支持优选的服务商节点，没有调度规则时表单会提醒并可直接前往「规则管理」创建。每条调度隧道保存后仍可在卡片上调整规则。可选跟随目标排除自身、已跟随其他隧道节点或端口的隧道，以及会与当前配置形成相同「协议 + 外网端口 + 节点」组合的隧道，避免循环依赖和重复端点；没有可用目标时表单提示且不允许保存启动。外网端口选择「跟随指定隧道」时，节点也会复用同一目标节点。TCP/UDP 的外网端口策略新建时默认「手动指定」，端口输入框右侧提供「随机端口」按钮，按所选手动节点、调度规则候选节点或指定隧道节点的开放端口范围和当前占用情况生成端口；也可选择「随机分配」或跟随另一条 TCP/UDP 隧道。
2. 点击启动后，后端保存运行意图，获取账户当前可用节点并执行规则。手动规则按账户和节点 ID 匹配。正则规则可分别按节点名称、节点标题（服务商 comments）和节点简介（description）匹配，三者同时填写时需同时满足，并可限制账户、地区和在线状态。可同时选择多个账户，账户、地区和正则至少选择一种条件。正则使用 Go 语法，默认忽略大小写。选择「指定隧道的节点」时，使用目标隧道绑定的节点，不应用跟随隧道的调度规则；目标隧道不存在、节点不满足当前隧道要求或与目标形成相同协议、外网端口、节点组合时直接失败并跳过启动，不会回退到调度节点。启动节点跟随隧道时，被跟随的目标隧道也会一起启动：目标尚未绑定节点时先按目标自身的规则启动并绑定节点，再与跟随隧道一起部署；目标已运行时会重新部署并保留同组隧道。TCP/UDP 隧道可以在自身配置中选择随机端口、固定端口或跟随另一条 TCP/UDP 隧道。
3. 调度先按规则得到候选池，再自动排除不符合当前隧道要求的节点并记录原因：节点不支持隧道协议、固定外网端口不在节点允许范围（OpenFrp 的 `allowPort`）、固定外网端口已被同账户其他远端隧道或本地隧道占用、节点离线或满载、开启 DNS 自动同步时节点没有公开目标。OpenFrp 根据用户组和实名认证筛掉不可用节点；LoliaFrp 根据 `need_kyc` 与账户实名状态筛掉不可用节点。LoliaFrp 不公开节点连接地址，节点 IP 只在创建隧道后返回，因此其节点不再进入调度规则候选池、规则节点选择器和调度候选；使用 LoliaFrp 时改走普通创建（选择节点），仍可在普通创建里看到并选择节点。若账号有节点使用权限但服务商隐藏了连接地址，页面省略该地址，调度可依据服务商在线状态。
4. 随机选择不执行延迟探测，直接随机打乱物理节点分组和组内账户顺序；创建失败时仍先尝试同一物理节点下的其他账户，再尝试下一个节点。连接速度方式按多轮延迟的中位数从低到高选择，并设有 15ms 切换阈值，当前节点只在中位数接近最优时保留。速度检测方式为 TCPing 时对候选公开地址并发执行 TCP 连接探测，为 Ping 时调用系统 Ping 命令；均按规则设置的探测次数执行（默认 3 轮，1-10 次），单次超时 1.5 秒。`selection.go` 限制并发探测数为 24，单轮预算 2 秒，总预算取 10 秒与「轮数 × 2 秒 + 1 秒」的较大值。运行中按规则计划复查。未绑定规则时按连接速度（TCPing）每六小时复查。已运行时，候选账户读取失败会延后本次调度。 同一物理节点下地址相同的账户共享每轮探测结果，分别保留账户的部署资格与排除原因。
5. 选点后按最终候选顺序依次尝试创建远端隧道：同一物理节点按候选账户顺序依次尝试，某个账户创建失败后换其他可用账户重试；所有账户都失败再尝试下一个节点。创建失败不会阻断后续候选，只有成功创建并启动的节点才标记为最终使用，失败原因写入优选记录。OpenFrp、SakuraFrp 与 LoliaFrp 创建隧道前都会复用已读取的隧道列表并请求 `/user/info` 获取最大隧道数，统一按 `当前隧道数 + 1 > 最大隧道数` 判断账号是否已满（OpenFrp 取 `proxies`，SakuraFrp 取 `tunnels`，LoliaFrp 取 `max_tunnel_count`）；已满且不存在可复用的同名同配置隧道时直接返回账号级上限错误并跳过创建请求，错误文案明确标记为本地预检拦截。若 `/user/info` 读取失败，则中止本次创建，不发起创建请求。若创建接口仍返回隧道数量已达到上限（包括 SakuraFrp 的 HTTP 500 响应体中 `code` 为 403 的上限提示），同样识别为账号级配额错误：自动跳过该账号的其余节点并尝试下一个账号；若已没有其他可用账号，则跳过剩余全部节点，不再逐个节点重试。每次启动前检查目标服务商的 frpc 核心，缺少时自动下载。固定端口或跟随端口在同一节点重启时复用已有绑定；随机分配模式每次启动都会先重新优选节点，再删除旧的受管远端隧道并重新创建，以获取符合新节点条件的新随机端口。换节点时先准备目标客户端，再停止 frpc、删除旧的受管远端隧道、创建新隧道并启动。OpenFrp 的 TCP/UDP 在选定节点后从允许范围随机选择公网端口，并跳过同账号同节点已占用的端口；SakuraFrp 与 LoliaFrp 交由服务端在选定节点后随机分配端口。
6. 「设置 → 节点调度与流量保护」默认开启「高级节点优先」，按 SakuraFrp 的 VIP 等级和 OpenFrp 的节点用户组限制识别高级节点，优先尝试符合条件的高级节点，同档沿用规则顺序，失败后仍可回退到普通节点。可配置剩余流量阈值（单位 MiB，`0` 表示关闭）。启用后，调度候选会跳过剩余流量达到或低于阈值的账户；后台每分钟检查当前活动受管隧道所用账户，达到或低于阈值时停用该账户并重新优选切换，结果通过 `node_selected` 订阅推送通知。普通创建（固定节点）无法自动重新优选，触发时停止隧道并推送原因；所有账户都达到或低于阈值或重新优选失败时同样停止原隧道，不再继续使用低流量账户。读取失败或服务商没有返回剩余流量时，跳过本次阈值判断，不把未知值当作零。

### 恢复与重启

1. 每条受管隧道可保存 `autoStart` 自启动偏好（卡片复选框、新建/编辑表单和 `PATCH /api/tunnels/:id/auto-start` 均可设置）；响应中的 `recovering` 是运行时派生的当前活动恢复状态，二者不能混用。后端启动时先找出 `autoStart=true` 的隧道，按节点/端口跟随组归组并启动其中一个受管部署组（同一时间仍只运行一个受管部署组，其余组写入后端日志并跳过）；随后按规则选节点，启动失败或 frpc 意外退出后按退避间隔重试。旧版本保存的 `activeTunnelId` 会在首次启动时一次性迁移为对应隧道的 `autoStart=true`，迁移只执行一次，之后用户主动关闭的自启动不会被重新打开。手动停止会清除当前活动恢复意图（`ActiveTunnelID`）并使隧道停止，但保留用户保存的 `autoStart` 偏好；正常退出后端会停止子进程并保留偏好。关闭浏览器页面不影响后端进程。
2. 删除会停止受管进程并取消自动恢复，再删除服务商上的对应隧道和 SQLite 本地记录。远端清理失败时保留本地记录，便于重试。远端已不存在时可以完成本地删除。
3. 编辑前校验配置、规则、跟随关系及启动组冲突。保存 HTTP/HTTPS 隧道时先停止旧进程，删除旧远端隧道。若规范化后的完整主机名改变（包括不再绑定域名），再清理旧主机名的受管解析记录。其他隧道共用的记录和手工记录保留。清理失败时保留原配置和恢复意图。保存后的 HTTP/HTTPS 隧道即使原来已停止也会走正常启动流程，按新配置选点、创建远端、同步 DNS、启动 frpc。TCP/UDP 仍按原活动恢复状态决定是否重启。
4. 运行中的受管隧道卡片提供「重启」，默认按当前绑定重启 frpc，保留远端 ID、端口和 DNS。调度隧道可从下拉菜单选择「重新优选并重启」，先按最新规则优选，选回原节点也重新启动进程。跟随组通过组长重启，保留正在运行的组员。

### 端口和进程分组

TCP/UDP 隧道的外网端口策略保存在隧道配置中。新建时界面默认「手动指定」，端口输入框右侧的「随机端口」按钮调用 `POST /api/tunnels/random-port`，结合所选调度规则（未选规则时为全部可用节点）或指定隧道绑定节点的开放端口范围（OpenFrp 的 `allowPort`、SakuraFrp 的高位端口范围及其他服务商默认高位范围）和本地/远程已占用端口选出一个可用的随机端口；仅当当前选择或跟随目标的服务商是 LoliaFrp 时隐藏该按钮。LoliaFrp 的外网端口输入框允许留空，留空提交时按随机分配保存，创建请求省略 `remote_port` 由服务端随机选择端口。TCP 与 UDP 的公网端口空间相互独立：同一节点上两类协议使用相同端口号可以正常创建，端口占用校验、随机端口和 OpenFrp 自动选端口都按协议分开统计。固定端口必须落在节点开放端口范围内，跟随端口会复用目标隧道的节点和公网端口；同协议的端口跟随目标不可选，避免产生相同协议、外网端口和节点。使用同一端口关系的 TCP/UDP 隧道会组成同一个部署组并一起启动，组内每条隧道使用独立 frpc 进程，适合 Windows RDP 的 TCP 主隧道与 UDP 辅助隧道；目标隧道运行中时，界面允许直接启动其端口跟随隧道。随机分配模式每次启动都会先执行节点优选，再重新随机端口，且端口必须满足所选节点的开放范围和占用条件；固定端口在同一节点重启时保持原绑定。OpenFrp 创建请求中的 `local_port` 和 `remote_port` 均使用 JSON 整数。创建前根据实时节点的 `protocolSupport` 校验协议，未指定时按允许范围随机选择。HTTP/HTTPS 使用绑定域名，不分配随机远端端口。SakuraFrp 的字段与节点能力继续由 SakuraFrp 适配器处理。LoliaFrp 的隧道名称由服务端随机生成，适配器把稳定的本地受管名称写入 `remark` 以便超时重试时按名称找回；HTTP/HTTPS 使用绑定域名，TCP/UDP 省略 `remote_port` 时由服务端自动分配，开启 Proxy Protocol 时在创建请求的 `config.proxy_protocol_version` 写入 `v2`。节点列表若返回 `ip_address`/`frps_port` 等连接字段会用于展示与探测，未返回时按在线状态兜底。

启动 frpc 时每条隧道使用独立进程，由 `frpc.ProcessSet` 统一启停、聚合状态并共享按隧道分桶的日志存储。已有进程运行时，新启动的原有隧道或受管隧道会追加为新的独立子进程，而不是停止现有进程；停止按账户与远端隧道 ID 精确匹配，不影响同账户或其他账户的其他隧道。管理器为受管隧道保存本地隧道到远端进程的绑定，并返回逐进程状态 `runs`，使原有隧道与受管隧道可以同时运行且界面仍能分别显示在线状态。OpenFrp 和 SakuraFrp 适配器使用各自服务商要求的命令行参数传递账户凭据和单条远端隧道 ID：OpenFrp 使用 `-u <token> -p <id> -n --disable-log-color`，SakuraFrp 使用 `-f <access-key>:<id> --disable_log_color`。LoliaFrp 实现 `ConfigProvider` 并按单条隧道构建配置文件启动：通过 OAuth2 调用 `/user/frpc/config` 并优先使用 `lolia_config`，再由共用运行器把配置写入权限受限的临时 TOML 文件并以 `-c` 启动；隧道详情预览或 `BuildConfig` 仍支持把同节点多条隧道合并为一份配置。LoliaFrp 的客户端核心使用 `LoliaFRP-CLI <版本>` 作为下载清单与配置接口的 User-Agent。LoliaFrp 进程输出通过 `ProcessStartOptions.OnOutput` 回调解析「您可通过 <地址> 访问您的服务」，把运行期公网地址与端口回写到对应的受管隧道，供隧道列表、仪表盘连接数及服务状态测活使用；日志缓冲仍原样保留完整输出，不依据输出内容筛选隧道日志。凭据只传给受管子进程并在日志中脱敏。其他服务商仍可实现 `ConfigProvider`，由共用运行器把远端配置文本写入权限受限的临时文件后使用 `-c` 或服务商声明的配置参数启动。需要 Proxy Protocol v2 时，OpenFrp 在远端创建请求中设置 `proxyProtocolVersion`，Lolia 的单隧道配置文件也会为 TOML 或 INI 代理段补充 v2 选项。

节点跟随与端口跟随隧道会与目标隧道组成同一个部署组，活动与恢复入口使用目标隧道 ID。组内各隧道保留自己的公网端口策略，端口跟随成员复用目标端口；部署时按顺序为每条隧道启动独立 frpc 进程，停止组内任一隧道会停止整个进程组并清除恢复意图，同时标记组内隧道停止；目标隧道因复查、恢复或编辑重新部署时会保留仍处于运行状态的同组隧道。「本软件创建的隧道」支持多选同一部署组内的隧道一次性启动，或批量停止所选隧道；跨组多选启动会提示只选择同一组内的隧道。等待恢复但 frpc 并未实际运行的受管隧道不再阻塞其他手动启动，后端会先清除其恢复意图。同一后端实例同一时间只运行一个受管部署组，但原有隧道的独立进程可同时运行；停止或重新部署受管部署组只影响该组的远端隧道进程。服务商实现 `provider.Adapter`、`provider.TunnelProvisioner` 和 `provider.ClientManager`，HTTP 层使用通用路由。远端新建时生成随机字母数字名称，先写入 SQLite 再提交服务商 API，超时重试时可按原名找回。已建立的 OpenFrp 旧命名隧道仍可识别；LoliaFrp 的远端随机名称保存在本地绑定中，并按受管 `remark` 识别重复创建。界面使用用户填写的本地名称。

## 隧道扩展选项

- 隧道创建/编辑表单提供「服务商选项」分组，按所选节点所属服务商显示；走调度时根据规则的候选账户展示服务商选项，混合规则可同时配置 OpenFrp 和 SakuraFrp，按实际部署节点所属服务商生效。OpenFrp 支持数据加密（`dataEncrypt`）、数据压缩（`dataGzip`）、自动 TLS（关闭/开启/自定义证书文件名 `autoTls`）、自定义 TOML（`custom`）以及 HTTP/HTTPS 的强制 HTTPS（`forceHttps`）；Proxy Protocol v2 继续使用通用 `proxyProtocol` 开关并写入 `proxyProtocolVersion`。SakuraFrp 支持自动 HTTPS（`auto_https`：关闭/`auto`/自定义域名证书）、`auto_https_mode`（自动探测/`http`/`passthrough`/`https`）、`auto_https_policy`（`loose`/`exist`/`strict`）、访问认证密码 `auth_pass`、HTTPS 强制跳转状态码 `force_https`、仅 TCP 可用的多端口穿透模式（`moonlight` 对应「Moonlight 串流」）及其密码，以及每行 `key = value` 的额外 `extra` 配置。
- 扩展选项保存在隧道的 `options` 字段，由存储层统一校验：拒绝换行/控制字符、非法枚举、含路径的证书文件名、非 TCP 隧道启用多端口模式、未选模式却填写多端口密码等。OpenFrp 创建请求发送 `dataEncrypt`、`dataGzip`、`autoTls`、`custom`、`forceHttps`，HTTP/HTTPS 的域名绑定字段 `domain_bind` 使用仅包含该域名的字符串数组（非域名隧道发送空数组）；读取 `getUserProxies` 时兼容 `domain` / `domain_bind` 的字符串或字符串数组，并从 `useEncryption`、`useCompression`、`autoTls`、`custom`、`forceHttps` 回填；同名隧道比较会包含这些字段，不一致返回冲突。SakuraFrp 将选项合并为换行分隔的 `extra`（`key = value`），结构化选项覆盖额外配置中的同名键；多端口模式以 `__natfrp__mux = {"profile":"moonlight","key":"..."}` 单行 JSON 传给服务商，同名隧道比较按配置项语义比较 `extra`。本地 OpenFrp `BuildConfig` 同时输出 `transport.useEncryption`、`transport.useCompression`、`transport.proxyProtocolVersion` 与自定义 TOML。

## 隧道详情

- 「隧道管理」卡片的正文可以点击，打开右侧详情抽屉。数据来自 `GET /api/tunnels/:id/detail`：隧道本体、frpc 进程状态、是否正被当前进程承载、内网端口连接数、所属账户流量、按当前绑定生成的 frpc 配置文件，以及该隧道最近 5 条优选摘要。除隧道本体与进程状态外都是附加信息，单项失败只写入各自的 `error` 字段，不会让整个请求失败。
- 连接数统计内网端口上已建立的 TCP 连接：后端调用本机 `netstat`（Windows `netstat -ano -p tcp`，其他系统 `netstat -tn`）统计远端端口等于隧道 `localPort` 的 `ESTABLISHED` 连接。frpc 每转发一个客户端会话就会与本机服务建立一条 TCP 连接，因此该数字近似等于隧道当前活跃会话数。UDP 隧道是无连接的，接口返回 `supported: false`，界面说明无法统计。
- 配置文件由服务商适配器的 `BuildConfig` 生成（OpenFrp 输出 TOML，SakuraFrp 直接返回服务商下发的 INI，LoliaFrp 解码服务商返回的 Base64 TOML 配置并优先使用 `lolia_config`），再经 `provider.MaskConfigSecrets` 把 `token`、`password`、`user`、`secret`、`key` 等键的值替换为 `******`，凭据不会出现在响应里。隧道尚未部署到服务商（没有远程隧道 ID）时返回提示文案而不是报错。
- 服务商只提供账户级流量（今日、剩余、上限），不提供按隧道拆分的数据。详情中的流量区展示该隧道所属账户的流量，并在界面上明确说明这一点，不虚构隧道级流量。

## 优选结果

- 每次为调度隧道选择节点（启动、切换、按规则复查或账户剩余流量达到或低于阈值）都会写入一条优选记录，最多保留最近 300 条，记录包含隧道、规则、节点选择方式、速度检测方式（连接速度时）、按规则轮数（默认 3 轮）的延迟、每个候选的排除原因、最终节点、错误和推送状态；随机选择不记录延迟轮次。普通创建固定使用所选节点，不探测也不生成优选记录。
- 「隧道管理」「优选结果」以及编辑后部署中的弹窗通过 SSE 显示实时进度，包含读取节点、逐轮 Ping / TCPing 与部署阶段。完成后刷新优选历史。面板较窄或轮数较多时使用可排序列表，展示每轮延迟、中位数、高级标记和排除原因；弹窗内仅滚动结果列表，保留标题及操作区域。
- 「优选结果」左侧按时间倒序列出优选，右侧展示概要和候选节点。实时进度和历史结果均按服务商类型 `providerKind` 与节点 ID 合并，候选数、测通数和排除数按物理节点统计。旧记录根据现存账户补齐类型，无法确认服务商时保留独立账户。展开账户可查看各自的地址、每轮延迟、最终使用情况和排除原因。节点摘要优先展示实际选中的账户，否则展示可用账户中延迟中位数最低的一个。
- 连接速度模式默认按成功轮次的延迟中位数升序展示，无有效延迟的节点排在有延迟的节点之后。随机模式不执行延迟探测。只有所有账户均被排除的节点才归入末尾的「已排除节点」，默认折叠，手动更改排序不改变分组。表格支持按表头排序，紧凑列表通过下拉框和升降序按钮排序。历史支持刷新、清空、单条删除或导出为 JSON，导出保留全部账户和排除原因。
- 记录保存后按推送渠道的 `node_selected` 订阅发送推送；推送失败只写后端日志，不影响隧道部署，记录上的推送状态表示是否至少有一个渠道成功。

## 服务状态

- 左侧「工作区」的「服务状态」页面改为监控本软件创建的全部隧道（不再按规则监控节点）。每条隧道按当前进程与测活结果呈现状态：运行中且最近 TCPing 成功为「可访问」，失败为「不可访问」，尚无测活为「等待测活」；frpc 未运行 / 正在等待启动确认为「未运行」/「启动中」；尚未部署到服务商为「未部署」；缺少有效公网地址为「无法测活」；运行中的 UDP 隧道为「运行中」并说明不支持 TCPing。
- 后端 `internal/monitor` 每秒检查到期的运行中隧道（仅状态为 `running` 的进程参与探测），按隧道公网地址并发执行 TCPing（单次超时 1.5 秒）。TCP 隧道使用 `RemoteAddress` 的 `host:port`；HTTP/HTTPS 隧道优先直连部署时保存在本地的 `nodeHostname`，沿用公网显式端口或默认的 80/443，未取得节点地址且仅有绑定域名时等待首次成功解析，再使用本次部署缓存的 IP 测活；UDP 隧道跳过探测，只展示进程状态。绑定开启了「存活检测」规则的隧道使用规则的 `livenessCron` 作为测活间隔，并在探测超时或连接失败时触发 `HandleLivenessFailure` 自动重新优选（排除当前节点）；未开启存活检测或未绑定规则时默认 `@every 60s`，仅用于状态展示、不触发切换。首次没有历史记录、或进程本次启动后尚未测活时立即探测；进程禁用 ICMP 不影响 TCPing。
- 运行中的 HTTP/HTTPS 隧道会单独检查 DNS，首次立即检查，默认每 60 秒复查。切换节点、域名、检查服务器或重启后重新检查。对 A/AAAA 或节点域名，用同一 DNS 服务器比对最终 IP，至少一个地址匹配即为已同步。开启代理或无法取得节点地址时只能检查是否解析出地址，界面注明限制。检查结果仅保留在内存中，显示「DNS 检查中」、带黄色进度环的「DNS 未同步」或绿色「DNS 已同步」。DNS 检查不写入 TCPing 历史，不参与可用率计算或触发重新优选。
- 服务状态卡片的「立即刷新」打开复选列表，默认勾选可用项目。可独立刷新 DNS 同步状态和节点状态，也可同时刷新。手动检查仅针对当前运行中的隧道，跳过定时间隔。DNS 检查仅更新解析缓存，节点检查执行一次 TCPing 并记录结果，手动操作不触发自动切换。不可用的选项会禁用并显示原因。
- 每条隧道最多保留最近 120 条测活记录到 SQLite（`service_check`，键为 `tunnel|<隧道 ID>`），包含时间、可访问状态、延迟与失败原因。删除隧道时清理其测活历史；旧版按规则节点保存的记录不再展示。
- 页面展示所有隧道：隧道名、协议、服务商账户、节点、公网地址、状态标签（可访问/不可访问/等待测活/未运行/启动中/未部署/运行中/无法测活）、当前/平均延迟、最近窗口可用率、最近测活时间、测活间隔与最多 60 条心跳条；心跳条悬停显示时间、可访问状态、延迟或失败原因。顶部汇总监控隧道数、可访问数、不可访问数、整体可用率与等待测活数。页面激活时每 10 秒自动刷新，也可手动刷新；没有隧道时引导前往隧道管理。

## 推送渠道

- 「推送渠道」独立于「设置」，负责新增、编辑、删除推送渠道，启用或停用、订阅事件（启动成功或节点优选结果）以及发送测试推送。当前支持 Server 酱（Turbo、Server 酱³ 与 Max 按 SendKey 格式自动识别）和 PushPlus（推送加，使用 Token）；渠道类型的名称、密钥标签与说明由 `GET /api/notification-kinds` 提供给前端，新增服务商时在 `internal/notify` 登记即可。SendKey / Token 只保存在 SQLite 的凭据列，API 响应仅返回是否已配置。
- 每个渠道可订阅 `tunnel_ready`（受管隧道启动成功）与 `node_selected`（节点优选完成，也包含账户剩余流量达到或低于阈值引发的停用、重新优选或失败通知），后端按事件遍历启用且已配置的渠道，按渠道类型分别请求对应推送接口。测试推送使用已保存的密钥。
- 旧版本保存在「设置 → 通知」的 Server 酱配置会在启动时一次性迁移为一个订阅两个事件的推送渠道，并清空旧设置中的密钥；设置 API 的旧字段保留以兼容旧调用，界面不再展示。

## 日志

- 「日志」按 frpc 进程关联日志，不解析、不匹配输出内容：每条隧道启动独立 frpc 进程，启动时把隧道名称传入运行器（`ProcessStartOptions.LogTunnels`），该进程的全部 stdout/stderr 原样写入本隧道的独立日志缓冲。标准 `[隧道名]`、SakuraFrp 前缀、以及没有隧道名的版本、节点、限速等输出都会完整保留；同组其他隧道的进程输出不会混入。原有隧道单独列在「原有隧道」分组并标注「原有」。
- 进程启停、读取输出失败等运行器生命周期事件只写入「系统 / 通用」缓冲；原始 frpc stdout/stderr 不进入系统分类。「前端日志」单独记录接口与界面日志。
- 前端按分类分别请求 `GET /api/process/logs`：选中隧道携带 `tunnel=<远端隧道名>` 与 `after` 游标，直接读取该隧道的日志缓冲并增量返回；系统分类携带 `general=1` 与 `after`，读取生命周期缓冲；两者均不传时返回全部日志。响应中的 `counts` 提供各隧道缓冲与系统日志的条数统计；`source` 变化时从头读取。清空只清除当前适配器的全部日志缓冲。

## DNS 与解析记录

DNS 托管操作与解析测活分开。`internal/dns` 和 `internal/cloudflare` 读写托管记录，`internal/monitor/dns.go` 只查询解析结果。修改检查服务器不应修改托管服务商或现有记录。

| `provider` | 授权字段与区域规则 |
| --- | --- |
| `cloudflare` | 使用 `apiToken`，区域 ID 可选，支持代理。旧数据未写 `provider` 时按此类型读取。 |
| `aliyun` | 阿里云 DNS，使用 AccessKey ID / Secret，按域名查找。 |
| `esa` | 阿里云 ESA，使用 AccessKey ID / Secret，可指定数字站点 ID，支持代理和 A / CNAME。 |
| `tencent` | 腾讯云 DNSPod API 3.0，使用 SecretId / SecretKey，按域名查找。 |
| `dnspod` | 传统 DNSPod，使用正整数 Token ID 与 Token，和腾讯云密钥分开处理。 |
| `huawei` | 华为云公网 DNS，使用 AK / SK，可提供区域 ID 区分同名区域。 |

除 Cloudflare 外，凭据通过 `credentialId` 和 `credentialSecret` 成对提交。区域列表和权限检查可引用 `domainId`，已保存的密钥仅限原服务商。其他服务商的验证读取解析记录，写权限显示 `unknown`，实际同步时才验证。`dns.Prepare` 返回延迟执行的写入函数，无需修改时可为空。

### 同步与清理

- HTTP 和 HTTPS 隧道使用绑定域名的自动同步设置。首次启动、恢复或切换节点时，先检查区域和同名记录，再在启动 frpc 前把 DNS 指向选中的节点。节点域名使用 CNAME，公开 IPv4 和 IPv6 分别使用 A 和 AAAA。自动同步需要节点提供公开地址。
- 「设置 → DNS 检查」可选择系统默认、阿里 DNS、腾讯 DNSPod、Cloudflare、Google 或自定义 IPv4 / IPv6 服务器。默认端口为 53，可用 `192.0.2.1:5353` 或 `[2001:db8::1]:5353` 指定其他端口。检查服务器仅用于服务状态的解析核对，设置和检查间隔保存在 SQLite 中。
- 域名页默认启用自动同步并使用「仅 DNS」。需要 Cloudflare 代理时可按域名开启。Token 需要该区域的 DNS Edit 权限。Zone ID 留空时按域名查找，另需 Zone Read 权限。
- 同名记录中只有一条普通 A/AAAA/CNAME 时会自动覆盖为目标内容并写入本软件归属注释，不再因为原有备注不同而报错；多条同名地址记录、与新类型冲突的系统记录或服务商标记为多值、非默认线路、特殊状态的记录仍按冲突处理。内容和代理设置均一致的现有记录直接使用并保留原备注。删除 HTTP/HTTPS 隧道时会先停止 frpc，再删除远端隧道和本软件自动同步创建的主机解析记录；若仍有其他隧道使用同一主机名则保留，评论/备注不属于本软件的手工记录不会被删除。停止隧道与删除域名配置仍保留解析记录。
- 域名管理可以使用保存中的 Token 或本次输入的 Token 读取全部可用 Cloudflare 区域，保存所选 Zone ID 以减少后续启动时的区域查询。
- 域名页的卡片展示域名、自动同步开关、代理方式、Zone 来源和正在使用它的隧道数量；列表页可以编辑、删除域名，并可逐张卡片或保存前「检查权限」。
- 「解析记录」页按已配置域名分组读取服务商记录，隐藏 NS/SOA 系统记录，并区分「自动同步」与「手动」记录。自动同步记录始终置顶且不可删除，接口会返回冲突并提示去隧道管理停止或删除对应隧道。支持添加和编辑单值 A/AAAA/CNAME 记录（Cloudflare/ESA 支持代理开关，ESA 不支持 AAAA）；含多条值、非默认线路或特殊状态的记录不可在页面编辑，但可删除。保存在服务商记录备注/描述中的自动同步归属会在编辑时保留。
- Cloudflare 权限检查由后端执行。`/user/tokens/verify` 验证 Token 状态；Zone ID 留空时读取区域列表并要求 Zone Read，保存了 Zone ID 时跳过该步；随后探测 DNS 读取与写入——写权限通过 `PATCH` 一个不存在的随机记录 ID 判断，缺少权限返回 401/403，有权限返回 404/400，不会创建或修改任何记录。结果按项返回 `ok`/`failed`/`skipped`/`unknown`，前端逐项展示；检查结果只保存在页面内，不写入数据库。
- 删除域名会移除本地配置和凭据，保留上游 DNS 记录。仍有本地隧道引用该域名时拒绝删除，前端会列出这些隧道并要求先修改或删除。

- 记录归属判断集中在 `internal/dns/records.go`，识别 `frpc-go-<域名配置 ID>` 和 Cloudflare 的 `frpc-go:<域名配置 ID>`。清理前按完整主机名检查其他隧道引用，不能仅凭目标 IP 相同删除记录。编辑换域名与删除隧道共用 `removeTunnelDNS`。

## 启动确认与推送

- frpc 进程启动后进入 `starting`。只匹配当次进程的 stdout 或 stderr，首次命中才切到 `running`。`ProcessStatus.running` 表示进程是否仍在运行，状态确认读 `state`。
- 「设置 → 启动确认」可以修改启动成功正则或恢复默认。默认识别「启动成功」「成功启动隧道」（LoliaFrp 的 `LoliaFRP-CLI` 输出）和 `start proxy success` 等日志；保存过的旧版默认正则会在启动时自动迁移为新版，不覆盖用户自定义正则。规则在下一次启动生效。等待超过一分钟时显示提示，后续匹配仍可确认成功。
- 启动确认只推送一次，内容包含隧道名、账户、节点和可用的公网入口，按「推送渠道」中订阅了 `tunnel_ready` 的启用渠道发送。渠道与事件在前述「推送渠道」页面维护；Server 酱 Turbo、Server 酱³ 和 Max 根据 SendKey 前缀分别请求对应官方入口，PushPlus 请求推送加接口，均保留密钥大小写。推送失败写入后端日志，隧道继续运行。
- SendKey / Token 保存在 SQLite 的凭据列，渠道 API 仅返回配置状态。旧版「设置 → 通知」字段已迁移，接口保留兼容。

## SQLite 与凭据

### 存储和迁移

生产入口 `store.Open` 创建 `records(kind, id, payload, secret)`，以 `(kind, id)` 为复合主键。业务数据以 JSON 保存在 `payload` 中。`store.New()` 适合内存测试，无法验证关闭、重开和迁移。需要验证持久化时，在 `t.TempDir()` 下使用 `store.Open`。

| `kind` | 生命周期和敏感字段 |
| --- | --- |
| `settings` | 单例 `app`。`savedSettings` 额外保存 `activeTunnelId`、`autoStartMigrated`、`rulesVersion`、`dataVersion`。公开设置 DTO 不应暴露内部迁移标记。 |
| `provider` / `domain` / `channel` | 账户资料、托管区域、推送订阅的展示信息与凭据分列。旧 Cloudflare 记录的 `secret` 是 Token 原文，其他 DNS 服务商使用序列化的凭据对。 |
| `rule` / `tunnel` | 规则包含候选快照与刷新时间。隧道包含用户输入、跟随关系、远端绑定及最近错误。自定义 TOML、扩展选项和访问密码也可能含敏感内容。 |
| `selection` / `service_check` | 优选历史全局最多 300 条。每条受管隧道的 TCPing 历史最多 120 条，键为 `tunnel\|<本地 ID>`。 |
| 仅驻留内存 | 进程对象、实时优选快照、日志缓冲、DNS 检查结果、采样基线与连接数缓存。`nodeHostname` 随部署绑定保存，临时解析到的 IP 不写入持久化历史。 |

- SQLite 连接池上限为 1。加载先读设置以判定兼容版本，随后解码各类记录。遍历查询后检查 `rows.Err()` 并显式关闭结果集，再执行迁移写入，否则可能一直等待同一连接。
- 加字段时同时检查 `model` 的 JSON 标签、请求中缺省值与显式零值、校验、存储读写、深拷贝及旧数据修复。切片、映射和指针字段不能让调用者绕开存储锁修改内部视图。
- 迁移应可重入。现有加载流程补齐旧节点的服务商类型，清理旧规则级测活记录，修复设置，按版本处理旧规则、默认启动正则、自启动和旧推送设置。不要为了新字段随意提高 `rulesRefactorVersion`，该迁移会删除不兼容规则并解除隧道绑定。
- 修改迁移时覆盖空数据库、旧版本内容、重复重开、显式关闭的开关和损坏字段。涉及数据清理时先说明如何在程序停止后备份和恢复整个数据目录。

### 凭据和隐私

- 本地数据库默认位于 `data/frpc-go.sqlite`，使用 `FRPC_DB_PATH` 覆盖。每个数据库仅由一个实例使用。凭据与数据库文件都应按敏感信息处理，浏览器仅缓存主题偏好。

- `settings/app` 的读取对异常字节做了容错：若 JSON 因外部原因损坏（例如混入 ESC/NUL 控制字节），启动时会尽量恢复仍完整的已知字段（主题、启动正则、流量阈值、活动隧道、数据版本等）并立即重写合法 JSON，避免数据库无法打开；未知或损坏字段使用默认值。启动成功正则写入与读取时都会移除 ANSI 颜色/控制序列和非法控制字符，避免从终端日志粘贴的字符串破坏设置。
- 凭据存放在 SQLite 的独立列，目前未做应用层加密。将数据库及其备份作为私密数据保管。已保存的账户、DNS 和推送密钥不得回传到管理 API、写入浏览器存储或日志。OpenFrp 与 SakuraFrp 按官方客户端要求传递启动参数；LoliaFrp 只保存 OAuth2 access/refresh token 和登录时使用的 Client ID，刷新令牌时串行执行并在 401 时最多重试一次，临时 frpc 配置文件使用受限权限并在进程结束后删除；进程输出会对凭据脱敏。
- 避免记录完整请求体、令牌、命令行、临时配置及上游原始错误。日志与详情预览分别核对运行器脱敏和 `provider.MaskConfigSecrets`。截图、问题报告、测试夹具和导出示例应替换真实账户、地址和密钥。前端构建变量会进入网页资源，不承载秘密。

## 扩展与兼容

### 接入新的 frp 服务商

1. 在 `internal/<服务商>/` 封装登录、取消授权、上游响应、限流和错误映射。实现 `internal/provider/adapter.go` 中的 `Adapter`，声明 `Kind`、能力及授权方式，在 `main.go` 注册、初始化数据目录并接入退出清理。
2. 按支持范围实现下面的接口。声明能力与实际方法保持一致。账户、节点、协议、实名、配额、流量单位等差异在适配器内归一。不要把具体服务商的原始响应传到通用页面。
3. 补齐模拟上游测试，包括授权过期、账户隔离、字段缺失、服务商错误码、同名复用、额度不足和部分失败。新增配置时检查前端选项、凭据脱敏、平台清单和用户说明。

| 接口 | 职责和边界 |
| --- | --- |
| `AccountInformer`、`TrafficHistoryProvider` | 账户详情与按日历史。缺失和真实的零值需要区分。 |
| `TunnelProvisioner`、`RemoteTunnelDeleter` | 受管资源使用 `EnsureTunnel / RemoveTunnel`，服务商原有隧道按远端 ID 单独删除。仅有同名但配置不同时应报告冲突。 |
| `ClientManager`、`ClientUpdater` | 查询本地状态、安装、移除、查新与更新。客户端清单按运行平台匹配，控制台能编译不代表服务商发布了该架构的核心。 |
| `ConfigProvider`、`ConfigStartProvider`、`ConfigFlagProvider` | 提供配置预览、选择启动方式与配置文件参数。启动用的原始配置只传给对应子进程。 |
| `PerTunnelProcessProvider`、`TunnelProcessStopper`、`ProcessLister` | 单隧道进程、精准停止与状态枚举。需验证同账户原有隧道、受管组和其他账户互不误停。 |

### 其他扩展入口

- **客户端安装**　各家提供发布清单，`frpc.Runtime` 负责下载、校验、提取目标文件、写入版本清单和进度。保持 128 MiB 下载限制、256 MiB 二进制大小限制和文件类型检查。查询版本不占进程操作锁，替换或删除前核对客户端使用状态。应用 Release 与客户端更新各自独立。
- **DNS 服务商**　更新 `internal/dns` 的凭据校验、区域解析、记录适配器、类型和代理限制，核对 `store` 中凭据编码及 `frontend/src/components/domains/dnsProviders.ts`。测试单值覆盖、重复记录冲突、特殊线路拒绝、手动和共享记录保留。
- **推送渠道**　扩展 `internal/notify/catalog.go` 的类型、密钥校验和发送分派，核对 `model` 事件、`store/channels.go` 和前端显示。分别测试禁用、未订阅、密钥缺失和单渠道失败。
- **新平台**　先核对 Go、纯 Go SQLite 和服务商清单，再检查 `localports`、`tunnels/ping.go` 与 `telemetry/process_io_*.go`。平台命令缺失或无权限时保留可用功能，明确提示缺失指标。打包目标维护在 `.github/scripts/release.py`。
- **新设置或接口**　先确定数据所有者与默认值，依次检查 Go 请求和响应、存储兼容、服务调用、Gin 路由、前端类型与客户端、对应页面、测试和文档。前端禁用选项只能提供提示，后端仍需独立校验。

## 接口契约

- 通用路由在 `internal/httpapi/api.go` 的 `New` 中注册。控制台更新路由由 `main.go` 调用 `httpapi.RegisterUpdates` 注册。统一前缀 `/api`，请求体上限 1 MiB，结构体 JSON 绑定拒绝未知字段。跨端使用 camelCase，服务商节点及隧道 ID 以字符串传递。可选字段需区分省略、空值和显式 `false`。
- 创建资源通常返回 201 和 `Location`。删除等无正文成功响应使用 204，前端按 `undefined` 处理。错误结构为 `{"error":{"code":"…","message":"…"}}`。使用 `errors.As` 解析类型，包装时保留错误链。
- 常见映射为 400 无效 JSON 或校验失败，401 上游授权失败，404 资源缺失，405 方法不支持，409 业务冲突，429 上游限流，502 上游调用异常，500 未分类错误。上游授权失败与控制台本身的访问控制是两个概念。
- `frontend/src/api/client.ts` 的 `rawRequest` 统一处理网络中断、错误响应、空响应及解析失败。`ApiRequestError` 保留状态码和错误码。新增接口同时维护 `types.ts`，避免页面自行拼接后端地址或根据中文错误文案判断业务分支。
- 实时优选使用 `text/event-stream`。`httpapi/selections.go` 首次发送当前快照，每 100 毫秒核对版本，15 秒发送保活注释。慢客户端可以略过中间快照，按最新快照渲染。退出时关闭 `EventSource`。完成结果以历史记录为准。
- 非 API 的 GET / HEAD 请求优先匹配静态资源，页面深链回退到 `index.html`。缺少构建产物时返回 503，缺失的 `assets/` 文件返回 404。保留目录边界校验、入口页不缓存及哈希资源长缓存策略。

## 常用 API

以下路径均相对于 `/api`。同一行列出集合和单项时，新增作用于集合，更新和删除通常作用于单项。

| 路径 | 方法与用途 |
| --- | --- |
| `/health`、`/system` | `GET` 健康状态和系统环境 |
| `/local-ports` | `GET` 读取当前计算机 TCP/UDP 监听端口，包含监听地址、端口、PID 和进程名，供隧道表单快速填充内网端口 |
| `/clients`、`/clients/:kind` | `GET` 查看各家客户端。`POST` 下载核心。`DELETE` 删除已停止的客户端和版本清单 |
| `/clients/:kind/release`、`/clients/:kind/update` | `GET` 检查服务商客户端最新版本、下载地址和是否可更新。`POST` 更新对应核心 |
| `/settings` | `GET` 读取设置，`PATCH` 更新主题、`startupPattern`、`autoUpdate`（控制台自动更新，默认关闭）、`githubDownloadMode`（`direct` 或 `mirror`）、`githubDownloadSource`（HTTPS 前缀）、`preferPremiumNodes`（默认 `true`）、`trafficThresholdMiB`（账户剩余流量阈值，`0` 关闭）、`dnsCheckServer`（空字符串使用系统 DNS）及 `dnsCheckIntervalSeconds`（1–86400，默认 60）。旧版 `serverChanEnabled` / `serverChanSendKey` 字段保留兼容，界面已迁移到推送渠道 |
| `/update` | `GET` 查询当前版本、最新正式版、检查时间、可用性、手动升级原因、错误和阶段。阶段为 `idle`、`checking`、`installing` 或 `restarting`。 |
| `/update/check`、`/update/install` | `POST` 手动检查或安装。安装只接受已检查的版本，如 `{"version":"0.2.0"}`。202 表示已受理，轮询状态确认结果。任务冲突或版本已变化返回 409。 |
| `/settings/notifications/test` | `POST` 用旧版保存的 SendKey 发送一条测试消息，仅为兼容保留 |
| `/notification-kinds` | `GET` 支持的推送渠道类型：类型标识、显示名称、密钥标签与说明（Server 酱 / PushPlus），供前端渲染类型选择 |
| `/notification-channels`、`/notification-channels/:id` | `GET` 列出推送渠道。`POST` 新建（`kind` + Server 酱 SendKey 或 PushPlus Token + 事件）。`PATCH` 更新名称、启用状态、订阅事件或替换 / 移除密钥。`DELETE` 删除渠道 |
| `/notification-channels/:id/test` | `POST` 用该渠道已保存的密钥发送测试消息 |
| `/provider-catalog` | `GET` 适配器、能力与登录方式 |
| `/providers`、`/providers/:id` | 列出、添加、读取服务商账户。`DELETE` 删除账户，并清理规则节点池和本地隧道的引用 |
| `/providers/:id/profile` | `GET` 从服务商实时读取账户资料：用户组、实名、流量与流量上限、带宽和隧道数量限制 |
| `/traffic-overview?days=7` | `GET` 汇总所有账户的每日流量：今日已用、窗口合计与按账户拆分的序列，供流量概览和卡片趋势使用 |
| `/dashboard/live` | `GET` 返回仪表盘实时状态：每条本软件隧道的运行状态、当前 TCP 连接数（UDP 不支持）以及每个账户的运行中 frpc 进程数、基于 TCP 连接 ESTATS / 进程 I/O 的实时速率和总速率 |
| `/providers/:id/nodes`、`/nodes` | `GET` 账户或所有账户有权使用的节点 |
| `/providers/:id/tunnels` | `GET` 该账户在服务商上的原有隧道，已排除本软件创建及本地绑定的受管隧道 |
| `/providers/:id/tunnels/:tunnelId/start`、`/providers/:id/tunnels/:tunnelId/stop` | `POST` 启动或停止一条服务商原有隧道，沿用当前启动成功确认规则 |
| `/providers/:id/tunnels/batch/start`、`/providers/:id/tunnels/batch/stop` | `POST` 批量启动或停止该账户的原有隧道，请求体 `{"tunnelIds":[…]}`；启动时保留同账户已运行的原有隧道，停止只结束命中的独立子进程 |
| `/providers/:id/tunnels/:tunnelId` | `DELETE` 停止并删除一条服务商原有隧道 |
| `/provider-auth-requests`、`/provider-auth-requests/:id` | `POST` 发起授权（可选 `credentials` 传 `remote` 方式所需参数，如 LoliaFrp 的 `client_id`），`GET` 轮询结果，`DELETE` 取消 |
| `/domains`、`/domains/:id` | `GET` 列表和单项，`POST` 添加托管区域，`PATCH` 更新凭据、区域、自动同步和代理设置。`DELETE` 删除本地配置与凭据，被隧道引用时返回 409 |
| `/domains/zones` | `POST` 使用当前提交的凭据或原有 `domainId` 获取该服务商的区域或站点 |
| `/domains/verify` | `POST` 检查凭据与 DNS 权限。按服务商能力返回分项状态，写入能力可能为 `unknown` |
| `/domains/:id/records` | `GET` 读取该域名下全部可见解析记录（含自动同步标记与是否可编辑）；`POST` 新增一条手动 A/AAAA/CNAME 解析记录 |
| `/domains/:id/records/:recordId` | `PUT` 修改一条单值 A/AAAA/CNAME 解析记录，保留原有归属备注；`DELETE` 删除手动解析记录，自动同步记录返回 409 并提示前往隧道管理处理 |
| `/rules`、`/rules/:id` | `GET` 列出或读取规则，`POST` 新建，`PUT` 整体编辑，`DELETE` 删除。写入时提供 `name`、`strategy`（`random` 或 `speed`）、`speedProbe`（`tcping` 默认或 `ping`，仅速度方式生效）、`cron`、`pingCount`（1-10，省略或 `0` 默认 3）和 `nodes` 或 `nodeSelector`。`nodeSelector.providerIds` 保存多账户范围，兼容旧 `providerId`。外网端口策略在隧道配置中保存 |
| `/rules/node-preview`、`/rules/:id/refresh-nodes` | `POST` 预览匹配结果：传 `names` 时按名称正则返回字符串数组（旧接口），传 `nodes` 时按名称 / 标题 / 简介正则返回 `matched` 键数组。强制刷新候选节点 |
| `/service-status` | `GET` 返回所有本软件隧道的状态与 TCPing 测活汇总：每条隧道的协议、账户/节点、公网地址、状态（可访问/不可访问/等待测活/未运行/启动中/未部署/运行中/无法测活）、当前/平均延迟、最近 120 次中的可用率、测活间隔与最多 120 条测活记录，运行中 HTTP/HTTPS 的 `dnsCheck`（检查时间、服务器、预期节点、同步结果及说明）、全局 `dnsCheckIntervalSeconds` 以及总数、可访问/不可访问/等待和整体可用率 |
| `/service-status/:id/refresh` | `POST` 接收 `{"dns":true,"node":true}`，至少选一项。刷新指定隧道所选项目后返回最新服务状态快照 |
| `/selections`、`/selections/:id` | `GET` 读取优选摘要列表或单条完整记录，`probeCount` 为合并后的节点数，`probes` 保留各账户原始探测数据；`DELETE /selections` 清空历史，`DELETE /selections/:id` 删除单条记录 |
| `/selections/live` | `GET` SSE，`progress` 事件包含 `version`、`stage` 和 `record`，空闲时 `record` 为 `null`。进行中仅发送已完成的轮次，失败用 `-1` 表示 |
| `/tunnels`、`/tunnels/:id` | `GET` 列表或单条隧道，`POST` 创建。`nodeMode` 支持 `manual`（固定 `providerId` 和 `nodeId`）、`schedule`（可指定 `ruleId`，留空自动选择）和 `match`（跟随目标），跟随端口时节点也按 `match` 处理，`matchTunnelId` 指定目标并校验循环引用和相同协议、外网端口、节点冲突；`autoStart` 为持久化自启动偏好，创建时省略默认 `false`，编辑时省略保留原值；`PUT` 保存 HTTP/HTTPS 配置后重建并启动，换域名时清理旧受管解析记录，其他协议在原隧道启用时重新部署，传入 `ruleId` 时同步更新绑定（省略保留，空字符串解除）；`PATCH` 更新 `ruleId`，空字符串恢复自动选择；`DELETE` 删除隧道 |
| `/tunnels/:id/auto-start` | `PATCH` 设置隧道自启动偏好，请求体 `{"autoStart":true}`，返回更新后的隧道（含持久化的 `autoStart` 与派生的 `recovering`） |
| `/tunnels/random-port` | `POST` 根据隧道协议、手动模式的账户和节点、`ruleId` 规则候选节点（已有隧道可传 `tunnelId`）或 `nodeMode=match` + `matchTunnelId` 指定隧道节点，随机选择一个位于节点开放端口范围内且未被本地或远程隧道占用的公网端口，响应 `{"port": …}` |
| `/tunnels/:id/detail` | `GET` 读取隧道详情：进程状态、内网端口连接数、所属账户流量、脱敏的 frpc 配置文件与最近优选摘要。附加信息单项失败只写 `error` 字段 |
| `/tunnels/:id/start`、`/tunnels/:id/stop` | `POST` 启停受管隧道。返回状态、远端绑定、自启动偏好 `autoStart` 与当前恢复状态 `recovering` |
| `/tunnels/:id/restart` | `POST`，`{"mode":"current"}` 原地重启（默认），`{"mode":"reselect"}` 重新优选并重启，固定节点只支持原地重启 |
| `/tunnels/batch/start`、`/tunnels/batch/stop` | `POST` 批量启停本软件创建的隧道，请求体 `{"ids":[…]}`；批量启动只允许同一节点跟随组内的隧道，返回更新后的隧道数组 |
| `/process` | `GET` 进程状态。为既有调用保留 `POST` 直接启动和 `DELETE` 停止能力 |
| `/process/logs?after=N&tunnel=<远端隧道名>` | `GET` 按隧道增量读取日志，使用上一页的 `nextCursor`；`general=1` 只读取系统 / 通用日志；不传 `tunnel` 与 `general` 时返回全部日志。响应 `counts` 给出各隧道及系统日志条数。`DELETE` 清空 |

## 构建与运行

使用 `go.mod` 指定的 Go 版本、Node.js 24 和 npm。前端依赖以 `frontend/package-lock.json` 为准。打包脚本和测试使用 Python 3.11 或更新版本的标准库。发布包已包含网页与后端，运行时无需这些构建工具。

### 从源码启动

以下命令在仓库根目录执行。`go run .` 会打开当前配置的数据库，已有自启动配置时可能产生真实远端操作。首次试用或界面测试可使用下一节的隔离方式。

```powershell
npm ci --prefix frontend
npm run build --prefix frontend
go build ./...
go run . --version
go run .
```

Go 服务从工作目录读取 `frontend/dist`。前端单独开发时按 [frontend/README.md](frontend/README.md) 设置 `frontend/.env`，再执行 `npm run dev --prefix frontend`。修改构建期变量后重启 Vite 或重建网页。浏览器访问的后端地址必须与所用测试实例一致。

### 隔离验证

在单独的 PowerShell 终端中从仓库根目录执行以下命令。使用一个空闲本机端口和新目录，同时隔离 SQLite 和三家客户端。进程退出后关闭该终端即可结束这些环境变量的作用。

```powershell
$testRoot = Join-Path ([IO.Path]::GetTempPath()) ("frpc-go-" + [guid]::NewGuid().ToString("N"))
$env:FRPC_ADDR = "127.0.0.1:18050"
$env:FRPC_DB_PATH = Join-Path $testRoot "frpc-go.sqlite"
$env:FRPC_OPENFRP_DIR = Join-Path $testRoot "openfrp"
$env:FRPC_SAKURAFRP_DIR = Join-Path $testRoot "sakurafrp"
$env:FRPC_LOLIAFRP_DIR = Join-Path $testRoot "loliafrp"
$env:FRPC_DIST_DIR = Join-Path $testRoot "web"
$env:VITE_API_BASE_URL = "/api"
npm run build --prefix frontend -- --outDir "$env:FRPC_DIST_DIR"
if ($LASTEXITCODE -ne 0) { throw "前端构建失败" }
go run .
```

打开 `http://127.0.0.1:18050/api/health` 检查 `status=ok`，再打开 `/`、`/settings`，检查首页、深链和静态资源。用 `Ctrl+C` 停止服务。隔离目录仅隔离本地文件，真实登录、下载、远端写入或测试推送仍会访问网络。

### 运行配置

HTTP 服务同时提供控制台和 API。OpenFrp 支持 Authorization 和浏览器授权。SakuraFrp 使用访问密钥登录。LoliaFrp 仅支持 OAuth2 设备授权：用户在 LoliaFrp 面板创建 OAuth2 应用（public 类型即可）后填写 Client ID，或由后端环境变量提供，授权页展示用户码并在浏览器确认。各家核心分别安装到自己的数据目录。OpenFrp 从官方发布包只提取 frpc 文件，SakuraFrp 下载官方清单指定的独立 frpc 文件并校验大小与 MD5，LoliaFrp 从 GitHub Release 下载对应平台压缩包并校验清单中的 SHA256。

| 环境变量 | 默认值或用途 |
| --- | --- |
| `FRPC_ADDR` | `127.0.0.1:8050` |
| `FRPC_DIST_DIR` | `frontend/dist` |
| `FRPC_DB_PATH` | `data/frpc-go.sqlite` |
| `FRPC_OPENFRP_DIR` | `data/openfrp` |
| `FRPC_OPENFRP_API_BASE` | `https://api.openfrp.net` |
| `FRPC_OPENFRP_ACCESS_BASE` | `https://access.openfrp.net` |
| `FRPC_OPENFRP_UA` | 覆盖 OpenFrp API 应用标识，与凭据分开设置 |
| `FRPC_SAKURAFRP_DIR` | `data/sakurafrp` |
| `FRPC_SAKURAFRP_API_BASE` | `https://api.natfrp.com/v4` |
| `FRPC_LOLIAFRP_DIR` | `data/loliafrp` |
| `FRPC_LOLIAFRP_API_BASE` | `https://api.lolia.link/api/v1` |
| `FRPC_LOLIAFRP_CLIENT_ID` | LoliaFrp OAuth2 应用 Client ID（public 类型即可；也可在前端授权时填写） |
| `FRPC_LOLIAFRP_CLIENT_SECRET` | confidential OAuth2 应用的 Client Secret，可选 |
| `VITE_API_BASE_URL` | 构建期设置。缺省时使用同源 `/api` |

## 开发与验收

### 改动约定

- Go 文件使用 `gofmt`，沿用包内的错误类型、上下文传递和超时控制。只格式化涉及的文件。保持 `CGO_ENABLED=0` 可构建。系统特有实现放在对应平台文件，提供不支持时的降级路径。
- TypeScript 保持严格模式，使用现有 ESLint 和 Fluent UI 组件。单位换算、状态标签、排序与分组优先复用纯函数。涉及轮询、定时器和事件流的组件要验证重复挂载和卸载清理。
- 修复缺陷时先记录触发条件和预期结果，尽量增加能复现原问题的回归测试。新增依赖同时维护对应的 `go.mod / go.sum` 或 npm 清单和锁文件。不要把本机构建产物、真实配置或缓存放入提交。
- 测试按实际改动选择。纯文档修改核对路径、链接、代码示例与实现。跨模块变化再运行完整检查。报告应区分本地测试、交叉编译、目标系统实测和真实第三方联调。

### 按改动选择测试

| 改动 | 主要测试入口 | 至少核对的行为 |
| --- | --- | --- |
| 设置、资源或迁移 | `go test ./internal/model ./internal/store` | 缺省值、零值、重开、旧库迁移、引用清理、凭据不出现在公开 DTO 中 |
| API 和错误响应 | `go test ./internal/httpapi` | 正常请求、未知字段、资源缺失、冲突、取消和脱敏。使用临时存储和 `httptest`。 |
| 规则及隧道 | `go test ./internal/schedule ./internal/rules ./internal/tunnels` | 计划边界、多账户候选过滤、部分失败、组长与跟随成员、固定节点、额度、切换和重启 |
| 服务商与客户端 | `go test ./internal/provider ./internal/frpc ./internal/openfrp ./internal/sakurafrp ./internal/loliafrp` | 模拟登录及服务商响应、同名重试、下载校验、独立进程、日志隔离与退出清理 |
| 域名和测活 | `go test ./internal/dns ./internal/cloudflare ./internal/monitor ./internal/tunnels ./internal/httpapi` | 同域名保留、换域名清理、共享和手工记录保护、代理限制、缓存过期、手动刷新不触发切换 |
| 仪表盘和本机能力 | `go test ./internal/telemetry ./internal/localports` | 首次采样、计数回退、命令输出差异、空值和缺少权限 |
| 前端 | `npm test --prefix frontend`、`npm run lint --prefix frontend`、`npm run build --prefix frontend` | 逻辑单测、类型检查和打包。界面变更另做浏览器验证。 |
| 发布脚本 | `python -B -m unittest discover -s .github/scripts`、`python .github/scripts/release.py prepare` | 版本格式、更新说明、目标列表、归档内容与执行权限。工作流变更可用 `actionlint` 校验。 |

### 集成检查

```powershell
go mod verify
go vet ./...
go test -count=1 ./...
go build ./...
npm run lint --prefix frontend
npm test --prefix frontend
npm run build --prefix frontend
git diff --check
git diff --cached --check
```

并发、锁或进程管理变更可在支持 Go race 且具备所需编译工具链的环境运行 `go test -race ./internal/monitor ./internal/store ./internal/tunnels ./internal/provider ./internal/frpc ./internal/httpapi`。注意 `-race` 的环境要求与发布时关闭 CGO 的设置不同。

### 手动回归与排查

- **布局**　覆盖桌面和窄屏，例如 320、375、620 像素。检查明暗主题、键盘焦点、长文本换行、弹窗底部按钮、路由前进后退、空列表与加载失败。优选结果可用多账户、64 个候选和多轮样本检查滚动、折叠和排序。
- **隧道**　用模拟服务记录调用顺序。分别验证新建后启动、原地重启、重新优选、编辑 HTTP/HTTPS、换域名、端口跟随和停止单条原有隧道。主动制造失败时检查本地绑定、进程及远端记录的最终状态。
- **状态**　将进程启动、节点可达和 DNS 同步分别模拟。确认延迟为 0 时仍视为成功，无数据与失败值分别呈现。手动仅刷新 DNS 时不增加 TCPing 历史；仅刷新节点时不触发自动重选。
- **定位故障**　页面打不开先核对监听地址、`/api/health`、工作目录及网页构建地址。进程停在启动中时核对当前进程日志和确认正则。没有候选时查看规则快照、服务商权限、端口范围、流量和逐账户排除原因。看到 DNS 未同步时分别验证托管记录、代理模式和选定解析服务器。

## 控制台更新

- 在「设置 → 控制台更新」检查版本。默认提示用户确认，「稍后再说」在当前页面会话内忽略该版本。手动检查只展示结果。开启 `autoUpdate` 后，后台定时检查可直接安装并重启，即使浏览器已关闭。重启会中断隧道，恢复仍遵循自启动设置。
- 更新写请求及修改自动更新、GitHub 下载方式或下载源的请求经过 `allowUpdateWrite` 跨来源检查。开发时允许本机 Vite 默认端口 5173。此检查不提供用户身份验证。服务端只从指定仓库选择更高的正式版本，不接受前端传入的包地址、路径或摘要。
- 版本与 SHA-256 摘要来自 GitHub，缺少附件摘要时读取官方 `SHA256SUMS`。只有压缩包允许经过配置的 HTTPS 下载源。修改发布脚本时同步检查 `internal/update/github.go` 的文件命名、ARM 映射和 `archive.go` 的解包白名单。
- 原地更新仅支持标准发布目录。校验摘要、解包路径、大小、网页、版本文件和新程序的 `--version` 后，备份并替换可执行文件、`frontend/dist` 和 `VERSION`，保留数据。关闭 HTTP、后台任务、适配器与数据库后再启动新版。替换失败或重新启动命令失败时尝试还原。新版进程启动后的运行故障需停服并从 `.frpc-go-backup-*` 手动恢复这三项。
- 使用 `go test ./internal/update ./internal/httpapi ./internal/store` 和 `npm test --prefix frontend` 验证正式版筛选、异常归档、摘要不匹配、回滚、请求限制、设置持久化和弹窗行为。安装演练使用临时发布目录，避免替换正在使用的程序。

## 交付与发布

根目录 `VERSION` 使用不带 `v` 的版本号。Go 嵌入该文件，`go run . --version` 只打印版本，不打开数据库。Vite 构建时读取该文件，在「设置 → 关于」显示同一版本。更新版本时同步在 `CHANGELOG.md` 写入唯一且非空的 `## [版本号]` 小节，日常更新可先记入 `## [Unreleased]`。

外部 PR 由仓库的 Fork 工作流策略审批，同仓库 PR 使用 `pr-checks` 环境的维护者审批。共享工作流只读代码，执行三系统 Go 检查、前端检查与打包测试，按 `.github/scripts/release.py` 中的 `TARGETS` 构建。默认分支 `master` 的 `VERSION` 变动或在该分支手动运行 Release 时，通过检查后创建对应标签和 GitHub Release。只有发布任务拥有写权限。发布包保留 `frontend/dist` 并固定同源 `/api`，禁止将本地配置、凭据和运行数据打入发布包。

- [PR 工作流](.github/workflows/pr.yml) 使用 `pull_request`。新提交会取消同一 PR 过时的运行。审批运行与批准合并分开处理。复制仓库后需按[发布指南](.github/RELEASING.md) 检查外部贡献者策略和 `pr-checks` 环境审查人。
- [共享构建](.github/workflows/build.yml) 检查版本、说明和打包脚本，构建一次前端，分别在 Linux、Windows、macOS 执行 Go 测试。交叉编译产物按 `TARGETS` 分开上传。原生测试机器的 CPU 类型与目标包清单相互独立。
- [发布工作流](.github/workflows/release.yml) 检查完整的产物集合、生成 `SHA256SUMS`、核对同名标签，再为受测提交创建 Release。Windows 使用 ZIP，macOS 与 Linux 使用 tar.gz。更新日志只提取当前版本段落。预发布采用 `0.2.0-rc.1` 这类格式。
- 发布前检查提交范围、版本、升级提示和许可文件。发布后核对工作流结论、标签提交、正文和全部附件。若运行因托管资源不足未分配机器，查看任务注释，再重试或更换同系统的可用运行环境，保留原生测试。补发前检查已有标签与草稿，避免覆盖已公开版本。

## 外部参考

[OpenFrp OPENAPI 文档](https://github.com/ZGIT-Network/OPENFRP-APIDOC/blob/main/README.md)

[SakuraFrp API 文档](https://api.natfrp.com/docs/) · [SakuraFrp frpc 指南](https://doc.natfrp.com/frpc/usage.html)

[LoliaFrp API 文档](https://api-docs.lolia.link/llms.txt)

[Server 酱文档](https://sct.ftqq.com/)

[PushPlus 推送加文档](https://www.pushplus.plus/doc/)

[Cloudflare DNS API 文档](https://developers.cloudflare.com/api/resources/dns/subresources/records/)
