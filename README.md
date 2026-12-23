<h1 align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/assets/readme/banner-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset=".github/assets/readme/banner-light.svg">
    <img src=".github/assets/readme/banner-light.svg" width="100%" alt="frpc-go · 本地隧道控制台">
  </picture>
</h1>

<p align="center">
  <a href="https://github.com/daijunhaoMinecraft/frpc-go/releases/latest">下载最新版</a> · <a href="#下载与启动">快速开始</a> · <a href="#功能图解">功能图解</a> · <a href="#配置备份与排查">配置与升级</a> · <a href="CHANGELOG.md">更新日志</a> · <a href="README.en.md">English</a>
</p>

**frpc-go** 是一个本地隧道控制台。在同一个网页管理 OpenFrp、SakuraFrp 和 LoliaFrp 账户，把内网服务映射到公网。你可以固定节点，也可以让控制台按延迟、可用性和剩余流量选择节点与账户。

<details>
<summary><strong>40 秒演示 · 从添加账户到验证公网访问</strong></summary>

橙框标出每一步的操作位置。演示和截图使用真实界面与模拟数据。发布包未附图片，可[查看在线图文版](https://github.com/daijunhaoMinecraft/frpc-go/blob/master/README.md)。

![40 秒演示 · 从添加账户到验证公网访问](.github/assets/readme/demo.gif)

</details>

## 下载与启动

> [!WARNING]
> **只在可信设备上运行。** 请使用本机或受信任的 HTTPS 连接。请勿将管理端口 <code>8050</code> 映射到公网。SQLite 中的账户凭据、DNS 密钥和推送密钥未在应用层加密，请妥善保护数据库和备份。

从 [GitHub Releases](https://github.com/daijunhaoMinecraft/frpc-go/releases/latest) 选择与操作系统、CPU 对应的 `frpc-go-v版本-系统-架构` 压缩包。发布包带有网页和后端程序，无需安装 Go 或 Node.js。服务商的 frpc 客户端在首次启动隧道时按需下载。

| 系统 | 适用设备与文件名中的架构 | 格式 |
| --- | --- | --- |
| Windows | Intel / AMD 64 位 `amd64`、ARM 64 位 `arm64`、x86 32 位 `386` | `.zip` |
| macOS（`darwin`） | Apple 芯片 `arm64`、Intel `amd64` | `.tar.gz` |
| Linux | `amd64`、`arm64`、`386`、`armv7`、`riscv64`、`loong64` | `.tar.gz` |

<details>
<summary>服务商客户端与 CPU 架构兼容性</summary>

Windows、macOS 和 Linux 的 `amd64` / `arm64` 以及 Windows `386` 均有三家服务商的适配。Linux `386`、`armv7` 和 `loong64` 适配 SakuraFrp、LoliaFrp，Linux `riscv64` 适配 SakuraFrp。实际可下载的版本取决于服务商的发布清单。

</details>

1. 同时下载 `SHA256SUMS`。用 Windows PowerShell 的 `Get-FileHash .\文件名.zip -Algorithm SHA256`、Linux 的 `sha256sum 文件名.tar.gz` 或 macOS 的 `shasum -a 256 文件名.tar.gz` 与清单中同名文件的摘要比对。
2. 将压缩包完整解压到可写目录。进入包含程序和 `frontend` 文件夹的目录，在终端中运行 Windows 的 `.\frpc-go.exe` 或 macOS / Linux 的 `./frpc-go`。使用 `--version` 可只查看版本。
3. 访问 <http://127.0.0.1:8050>。关闭网页后隧道继续运行，在终端按 `Ctrl+C` 可退出程序并停止子进程。

[创建第一条隧道](#创建第一条隧道) · [绑定 HTTPS 域名](#域名与解析) · [备份与升级](#配置备份与排查) · [常见问题](#常见问题)

## 登录与账户权限

**首次安装或从旧版升级**　打开控制台，从运行 frpc-go 的终端复制初始化码，设置管理员用户名和密码。密码至少 10 个字符，最多 72 字节。没有预设密码。已有的隧道与服务商账户会保留。

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>登录控制台</strong>
      <p><a href=".github/assets/readme/screenshots/login.png"><img src=".github/assets/readme/screenshots/login.png" width="100%" alt="控制台登录页"></a></p>
      输入用户名、密码和 5 位图形验证码。验证码两分钟内有效，仅可提交一次，点击图片即可更换。登录有效期为 12 小时，服务重启后需重新登录。
    </td>
    <td width="50%" valign="top">
      <strong>分配作用域</strong>
      <p><a href=".github/assets/readme/screenshots/permissions.png"><img src=".github/assets/readme/screenshots/permissions.png" width="100%" alt="给监控账户分配仪表盘和服务状态"></a></p>
      管理员在「控制台账户」添加或编辑账户。图中仅允许访问仪表盘和服务状态。保存变更会让该用户重新登录。
    </td>
  </tr>
</table>

作用域按功能模块授权，包含查看和操作该模块的所有共享资源。只有管理员能管理控制台账户。「设置」包含更新和重启权限，请谨慎授权。退出登录不会停止隧道。

### 登录风控

同一 IP 在 5 分钟内累计失败 5 次后暂停登录 15 分钟。初始化码错误、验证码错误和账户验证失败都计入。登录成功会清空计数，重启不会提前解除封禁。管理员可在「控制台账户 → 登录风控」查看近 7 天各 IP 的最近失败记录，并手动解封。

![登录风控与 IP 解封](.github/assets/readme/screenshots/login-security.png)

统计的是直连 IP。通过反向代理访问时，多人可能共用同一地址。封禁不影响已登录的会话和正在运行的隧道。

### 本机账户维护

在程序所在目录打开终端，或将 `FRPC_DB_PATH` 指向已有数据库。下面是 Windows 示例，macOS 和 Linux 请将 `.\frpc-go.exe` 换成 `./frpc-go`。用户名与 IP 请换成实际值。

```powershell
.\frpc-go.exe user list
.\frpc-go.exe user reset-password admin
.\frpc-go.exe user delete monitor
.\frpc-go.exe security list
.\frpc-go.exe security unban 192.0.2.10
```

命令可在服务运行时使用。重置密码时按提示输入两次，不会回显。删除账户要再次输入用户名确认，不能删除最后一个启用的管理员。重置密码或删除账户会撤销该账户的会话，保留隧道和服务商配置。请限制数据库文件的读写权限。更多选项见 `--help`。

## 创建第一条隧道

仪表盘首次打开会显示添加服务商账户、创建第一条隧道的引导。隧道表单先选协议与节点，再设置本机目标和公网访问端口，手机屏幕下也会分步显示。

下面把一张测试网页通过 **TCP** 发布到公网，无需域名。先在运行控制台的电脑上打开 <http://127.0.0.1:8080/>，确认网页可以访问。没有现成网页时，可新建一个只含测试用 `index.html` 的目录，在该目录运行 `python -m http.server 8080 --bind 127.0.0.1`（需要 Python 3）。

在「[服务商账户](#账户与隧道)」添加一个账户，然后打开「隧道管理 → 新建隧道」。

- **OpenFrp**　使用浏览器授权或 Authorization，支持手动选点和规则调度。
- **SakuraFrp**　使用访问密钥，支持手动选点和规则调度。
- **LoliaFrp**　直接完成 OAuth2 设备授权即可，默认 Client ID 已内置。需要时可通过 `FRPC_LOLIAFRP_CLIENT_ID` 指定自建应用。手动选点，创建后返回节点地址。

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>01　内网目标</strong>
      <p><a href=".github/assets/readme/screenshots/create.png"><img src=".github/assets/readme/screenshots/create.png" width="100%" alt="新建 TCP 隧道，目标为本机 8080 端口"></a></p>
      名称填「文档预览」，协议选 TCP。输入 <code>127.0.0.1</code> 和端口 <code>8080</code>，也可以点「选择端口」按程序查找。
    </td>
    <td width="50%" valign="top">
      <strong>02　选点保存</strong>
      <p><a href=".github/assets/readme/screenshots/node.png"><img src=".github/assets/readme/screenshots/node.png" width="100%" alt="普通创建模式下选择账户和杭州节点"></a></p>
      外网端口选「随机分配」，节点来源选「普通创建（选择节点）」。选好账户和支持 TCP 的在线节点，点「保存」。
    </td>
  </tr>
</table>

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>03　启动隧道</strong>
      <p><a href=".github/assets/readme/screenshots/saved.png"><img src=".github/assets/readme/screenshots/saved.png" width="100%" alt="已保存的文档预览隧道与启动按钮"></a></p>
      保存后只生成本地配置。在「本软件创建的隧道」找到「文档预览」，点卡片右下角的「启动」。
    </td>
    <td width="50%" valign="top">
      <strong>04　复制地址</strong>
      <p><a href=".github/assets/readme/screenshots/running.png"><img src=".github/assets/readme/screenshots/running.png" width="100%" alt="运行中的隧道及其公网入口"></a></p>
      等状态变为「运行中」，复制箭头右侧的地址。图中为 <code>hz.example.net:32080</code>，请使用自己卡片上的地址。
    </td>
  </tr>
</table>

**验证访问**　手机关闭 Wi-Fi，用移动网络打开 `http://` 加上刚复制的地址，确认显示同一张网页。失败时查看[节点状态](.github/assets/readme/screenshots/check.png)和[启动日志](.github/assets/readme/screenshots/tcp-log.png)。

**结束演示**　点「停止」，再关闭测试网页进程。停止会保留远端绑定，删除测试隧道才能释放相应配额。

## 功能图解

点击截图查看原图。下方的「文档站」示例将 `127.0.0.1:8443` 绑定到 `guide.example.com`，用「华东低延迟」规则选点。

### 账户与隧道

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>服务商账户</strong>
      <p><a href=".github/assets/readme/screenshots/providers.png"><img src=".github/assets/readme/screenshots/providers.png" width="100%" alt="三个账户的流量曲线和配额"></a></p>
      对比不同账户的可用流量、隧道配额和用户组。打开详情可核对实名状态和节点支持的协议。
    </td>
    <td width="50%" valign="top">
      <strong>frpc 依赖下载</strong>
      <p><a href=".github/assets/readme/screenshots/frp.png"><img src=".github/assets/readme/screenshots/frp.png" width="100%" alt="三个服务商的客户端安装与版本状态"></a></p>
      按服务商检查客户端版本，安装缺少的核心。更新或移除前先停止使用该核心的进程。
    </td>
  </tr>
</table>

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>隧道管理</strong>
      <p><a href=".github/assets/readme/screenshots/tunnels.png"><img src=".github/assets/readme/screenshots/tunnels.png" width="100%" alt="本地隧道和服务商原有隧道分区"></a></p>
      上方管理本地创建的隧道，点卡片查看绑定详情。下方按账户列出服务商原有隧道，可以独立启停。
    </td>
    <td width="50%" valign="top">
      <strong>隧道详情</strong>
      <p><a href=".github/assets/readme/screenshots/detail.png"><img src=".github/assets/readme/screenshots/detail.png" width="100%" alt="隧道详情侧栏与进程信息"></a></p>
      点开「文档站」，核对内网目标、域名和当前进程。换节点后，可以在这里确认实际绑定。
    </td>
  </tr>
</table>

同一实例同时运行一个受管隧道组。通过[节点或端口跟随](.github/assets/readme/screenshots/follow.png)关联的 TCP、UDP 隧道可以一起运行。停止任一成员会停止整组，勾选「程序启动时自动启动」可在下次运行时尝试恢复。

### 节点调度与优选

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>规则管理</strong>
      <p><a href=".github/assets/readme/screenshots/rules.png"><img src=".github/assets/readme/screenshots/rules.png" width="100%" alt="自动匹配和手动选点两种规则"></a></p>
      手选候选节点或用正则匹配。可以分别设置定时优选和存活检测，在隧道表单里选择要用的规则。
    </td>
    <td width="50%" valign="top">
      <strong>重启与重新优选</strong>
      <p><a href=".github/assets/readme/screenshots/restart.png"><img src=".github/assets/readme/screenshots/restart.png" width="100%" alt="文档站的重启下拉菜单"></a></p>
      原地重启保留远端绑定。要让新规则立即生效，在调度隧道的重启菜单选「重新优选并重启」。
    </td>
  </tr>
</table>

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>多账户选点</strong>
      <p><a href=".github/assets/readme/screenshots/selector.png"><img src=".github/assets/readme/screenshots/selector.png" width="100%" alt="按地区分组的多账户候选节点"></a></p>
      按服务商账户和地区缩小范围。同一服务商的相同节点合并为一行，展开可看每个账户的情况。
    </td>
    <td width="50%" valign="top">
      <strong>优选结果</strong>
      <p><a href=".github/assets/readme/screenshots/selections.png"><img src=".github/assets/readme/screenshots/selections.png" width="100%" alt="各轮延迟、最终选点和排除列表"></a></p>
      速度模式比较多轮 Ping 或 TCPing 的中位数。图中杭州节点三轮为 16、18、17 ms，中位数为 17 ms。排除项收在末尾。
    </td>
  </tr>
</table>

### 域名与解析

在「域名管理」中添加托管区域并检查权限。然后[新建 HTTPS 隧道](.github/assets/readme/screenshots/https.png)，将内网目标设为 `127.0.0.1:8443`，选择绑定域名 `example.com`，子域名填 `guide`。启动后在「解析记录」核对目标。

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>域名管理</strong>
      <p><a href=".github/assets/readme/screenshots/verify.png"><img src=".github/assets/readme/screenshots/verify.png" width="100%" alt="托管区域的访问权限检查结果"></a></p>
      添加托管区域后点「检查权限」，确认能读取区域和修改记录，再为 HTTP 或 HTTPS 隧道开启自动同步。
    </td>
    <td width="50%" valign="top">
      <strong>解析记录</strong>
      <p><a href=".github/assets/readme/screenshots/records.png"><img src=".github/assets/readme/screenshots/records.png" width="100%" alt="自动同步的 CNAME 和手动记录"></a></p>
      自动同步的记录置顶。图中 <code>guide</code> 的 CNAME 随节点更新，<code>static</code> 和 <code>images</code> 由用户手动管理。
    </td>
  </tr>
</table>

支持 Cloudflare、阿里云 DNS / ESA、腾讯云 DNSPod、传统 DNSPod Token 和华为云 DNS。编辑 HTTP/HTTPS 隧道会停止并重建远端隧道。更换域名时只清理旧域名下不再使用的受管记录，保留手动记录和共享记录。

### 监控与设置

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>仪表盘</strong>
      <p><a href=".github/assets/readme/screenshots/dashboard.png"><img src=".github/assets/readme/screenshots/dashboard.png" width="100%" alt="七天流量与实时连接统计"></a></p>
      点击账户名筛选近 7 天的流量曲线。下方显示运行中的隧道、TCP 连接数和 frpc 进程实时速率。
    </td>
    <td width="50%" valign="top">
      <strong>设置</strong>
      <p><a href=".github/assets/readme/screenshots/settings.png"><img src=".github/assets/readme/screenshots/settings.png" width="100%" alt="主题、启动确认与 GitHub 下载设置"></a></p>
      调整外观和启动成功判定。GitHub 下载默认直连，也可选择预设源或自定义可信的 HTTPS 前缀。
    </td>
  </tr>
</table>

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>服务状态</strong>
      <p><a href=".github/assets/readme/screenshots/status.png"><img src=".github/assets/readme/screenshots/status.png" width="100%" alt="节点连通性、DNS 同步和最近心跳"></a></p>
      HTTP/HTTPS 优先用缓存的节点地址测活，单独显示 DNS 同步状态。启用代理后只能确认域名能否解析。UDP 仅显示进程状态。
    </td>
    <td width="50%" valign="top">
      <strong>DNS 检查与流量保护</strong>
      <p><a href=".github/assets/readme/screenshots/limits.png"><img src=".github/assets/readme/screenshots/limits.png" width="100%" alt="自定义 DNS 和剩余流量阈值设置"></a></p>
      自定义 DNS 服务器和检查间隔，默认每 60 秒一次。设置剩余流量阈值，达到阈值时调度隧道尝试切换账户。
    </td>
  </tr>
</table>

点「[立即刷新](.github/assets/readme/screenshots/refresh.png)」可单独检查 DNS 或节点，不会触发自动切换。高级节点默认优先。剩余流量达到阈值时，无法切换的固定节点隧道会停止。将阈值设为 `0` 可关闭流量保护。

### 通知与排查

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>推送渠道</strong>
      <p><a href=".github/assets/readme/screenshots/notifications.png"><img src=".github/assets/readme/screenshots/notifications.png" width="100%" alt="两个推送渠道的事件订阅"></a></p>
      通过 Server 酱 Max 或 PushPlus 订阅启动成功和节点优选结果。旧渠道请替换为 <a href="https://max.ft07.com/">Max SendKey</a>（scx- 开头），测试后重新启用。
    </td>
    <td width="50%" valign="top">
      <strong>日志</strong>
      <p><a href=".github/assets/readme/screenshots/logs.png"><img src=".github/assets/readme/screenshots/logs.png" width="100%" alt="文档站进程的启动日志"></a></p>
      选择隧道进程，查找 <code>start proxy success</code> 等启动确认消息。系统事件和前端请求可以分别查看。
    </td>
  </tr>
</table>

## 配置、备份与排查

<details>
<summary>环境变量与数据目录</summary>

相对路径以启动程序时的工作目录为准。可在启动前设置环境变量。

| 变量 | 默认值或用途 |
| --- | --- |
| `FRPC_ADDR` | `127.0.0.1:8050`。端口占用时可改为 `127.0.0.1:8051` |
| `FRPC_DIST_DIR` | `frontend/dist`，出现前端未构建提示时检查此目录和 `index.html` |
| `FRPC_DB_PATH` | `data/frpc-go.sqlite`，同一数据库只供一个后端实例使用 |
| `FRPC_OPENFRP_DIR`、`FRPC_SAKURAFRP_DIR`、`FRPC_LOLIAFRP_DIR` | 分别为 `data/openfrp`、`data/sakurafrp`、`data/loliafrp` |
| `FRPC_LOLIAFRP_CLIENT_ID` | LoliaFrp OAuth2 Client ID。默认使用内置的 public Client ID `ft9t1cgeboc2j0sl`，自定义应用可覆盖 |
| `FRPC_LOLIAFRP_CLIENT_SECRET` | 仅 confidential OAuth2 应用需要；public 应用留空 |
| `VITE_API_BASE_URL` | 前端构建期变量，发布包使用同源 `/api` |

</details>

- **控制台更新**　程序启动后及每 6 小时检查 GitHub 正式版。默认弹窗提醒，可选择「稍后再说」或「更新并重启」。在「设置 → 控制台更新」可手动检查，或开启默认关闭的自动更新。开启后，即使浏览器关闭，后台检查到新版也会安装并重启。重启会中断隧道，请提前备份数据并确认自启动设置。
- **下载与恢复**　「设置 → GitHub 下载」可选直连、gh-proxy 等预设源或自定义 HTTPS 前缀。仅安装包使用加速源，版本信息和 SHA-256 校验值需要直连 GitHub。更新会在标准发布目录中备份并替换程序、`VERSION` 和 `frontend/dist`，保留 `data/`。确认新版正常后可删除 `.frpc-go-backup-*`。如需恢复，请停服后从备份还原以上三项。
- **手动升级**　源码、自定义前端目录或无写入权限的部署请手动升级。先退出程序，完整备份 `data/` 和自定义数据路径。解压新版本后保留原数据目录，同时更新程序、`VERSION` 和 `frontend/dist`。从早期开发版升级可能需要重新创建调度规则。

### 常见问题

- **外网打不开网页**　先在控制台主机访问内网目标，再核对隧道的运行状态和当前公网端口。用手机移动网络测试，确认协议与实际服务一致。
- **无延迟或端口列表**　Ping 依赖系统命令，无法使用时可选 TCPing。端口枚举和连接数依赖系统 `netstat` 的可用性及输出格式，读取失败时可手动输入内网端口。
- **DNS 未同步**　先核对目标记录、代理模式和 DNS 检查服务器，再在卡片上点「立即刷新」。TCPing 成功只说明端口可连接，仍需单独确认应用响应和 HTTPS 证书。

## 从源码构建

使用 `go.mod` 指定的 Go 版本和 Node.js 24，在仓库根目录运行以下命令。

```sh
npm ci --prefix frontend
npm run build --prefix frontend
go run .
```

前端热更新和独立开发见[前端说明](https://github.com/daijunhaoMinecraft/frpc-go/blob/master/frontend/README.md)。提交前运行 `go vet ./...`、`go test ./...`、`npm run lint --prefix frontend` 和 `npm test --prefix frontend`。

## PR 与发布

- PR 创建、重新打开、转为可审查或推送新提交时自动发起检查。外部贡献者需维护者批准工作流，同仓库分支由 `pr-checks` 环境审批。通过后在 Windows、macOS、Linux 测试 Go 代码，检查前端并试打全部平台包。PR 不发布版本。
- 平时把改动写入 [CHANGELOG.md](CHANGELOG.md) 的 `## [Unreleased]`。发布时在它下方新增如 `## [0.2.0]` 的小节，将本次更新移入，并把根目录 [VERSION](VERSION) 改为 `0.2.0`。两项随同一次更新进入 `master`。
- `VERSION` 变更触发完整构建，成功后自动为受测提交创建 `v0.2.0` 标签和 GitHub Release，只提取该版本小节，附带全部压缩包和 `SHA256SUMS`。预发布可用 `0.2.0-rc.1`、`-beta.1` 或 `-alpha.1`。已有标签不会被覆盖。
- 在 `master` 上手动运行 `Actions → Release` 可补发尚未创建标签的版本。维护者配置及本地打包方法见[发布指南](https://github.com/daijunhaoMinecraft/frpc-go/blob/master/.github/RELEASING.md)。

## 许可证与声明

本项目使用英文 [Non-Commercial License 1.0](LICENSE)。仅允许许可证规定的非商业用途，商业使用需事先取得版权所有者书面授权。再分发须保留许可证、版权和作者署名，修改须注明。第三方客户端和服务遵循各自的条款。

本项目使用 OpenFrp OPENAPI，由社区开发。OpenFrp 官方不负责除节点问题以外的技术支持。
