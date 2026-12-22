# frpc-go · 本地隧道控制台

[English](README.en.md) · [下载发布包](https://github.com/daijunhaoMinecraft/frpc-go/releases) · [更新日志](CHANGELOG.md) · [许可证](LICENSE)

frpc-go 把多个服务商的账户、节点和隧道放在一个本地网页中管理。它在运行控制台的电脑上启动服务商提供的 frpc 客户端，把内网服务映射到公网。你可以固定使用某个节点，也可以让控制台按延迟、可用性和剩余流量自动选点。

例如，家中电脑上的 Web 服务监听 `127.0.0.1:8080`。你可以创建一条 HTTPS 隧道，绑定自己的子域名，指定两个账户参与优选。切换节点后，控制台会分别展示新节点是否可达、域名是否已解析到新地址。

> **使用范围**　请只在可信设备上运行。控制台默认监听本机，没有登录鉴权，API 允许跨来源访问。不要把控制台端口映射到公网。SQLite 数据库包含未在应用层加密的账户凭据、DNS 密钥和推送密钥。

## 下载与启动

从 [GitHub Releases](https://github.com/daijunhaoMinecraft/frpc-go/releases) 选择与操作系统、CPU 对应的 `frpc-go-v版本-系统-架构` 压缩包。发布包带有网页和后端程序，无需安装 Go 或 Node.js。服务商的 frpc 客户端在首次启动隧道时按需下载。

| 系统 | 适用设备与文件名中的架构 | 格式 |
| --- | --- | --- |
| Windows | Intel / AMD 64 位 `amd64`、ARM 64 位 `arm64`、x86 32 位 `386` | `.zip` |
| macOS（`darwin`） | Apple 芯片 `arm64`、Intel `amd64` | `.tar.gz` |
| Linux | `amd64`、`arm64`、`386`、`armv7`、`riscv64`、`loong64` | `.tar.gz` |

**客户端兼容性**　Windows、macOS 和 Linux 的 `amd64` / `arm64` 以及 Windows `386` 均有三家服务商的适配。Linux `386`、`armv7` 和 `loong64` 适配 SakuraFrp、LoliaFrp，Linux `riscv64` 适配 SakuraFrp。实际可下载的版本取决于服务商的发布清单。

1. 同时下载 `SHA256SUMS`。用 Windows PowerShell 的 `Get-FileHash .\文件名.zip -Algorithm SHA256`、Linux 的 `sha256sum 文件名.tar.gz` 或 macOS 的 `shasum -a 256 文件名.tar.gz` 与清单中同名文件的摘要比对。
2. 将压缩包完整解压到可写目录。进入包含程序和 `frontend` 文件夹的目录，在终端中运行 Windows 的 `.\frpc-go.exe` 或 macOS / Linux 的 `./frpc-go`。使用 `--version` 可只查看版本。
3. 访问 <http://127.0.0.1:8050>。关闭网页后隧道继续运行，在终端按 `Ctrl+C` 可退出程序并停止子进程。

## 创建第一条隧道

1. 在「服务商账户」添加一个账户。

   | 服务商 | 登录方式 | 选点方式 |
   | --- | --- | --- |
   | OpenFrp | 浏览器授权或 Authorization | 手动、规则调度 |
   | SakuraFrp | 访问密钥 | 手动、规则调度 |
   | LoliaFrp | 创建 OAuth2 应用，填写 Client ID 后完成设备授权 | 手动，节点地址在创建后返回 |

2. 确认内网服务可访问。HTTP/HTTPS 还需要先在「域名管理」添加托管域名并检查权限。建议使用专用子域名，自动同步可能更新已有的同名解析记录。
3. 在「隧道管理」新建隧道，填写名称、协议、内网地址与端口。TCP/UDP 可指定、随机分配或跟随另一条隧道的公网端口。HTTP/HTTPS 选择域名并填写子域名。
4. 选择「普通创建」并指定账户和节点，或先在「规则管理」选好账户、地区和候选节点，再选择「走调度」和对应规则。也可复用指定隧道的节点。
5. 保存并启动，在「服务状态」检查公网连通性，再从外网实际访问服务。可在「日志」查看客户端输出。

同一实例同时运行一个由控制台创建的隧道组。通过节点或端口跟随关联的隧道可以一起运行，例如远程桌面的 TCP 和 UDP。服务商原有隧道可独立启停。勾选「程序启动时自动启动」后，控制台下次运行时会尝试恢复该组。

## 调度、DNS 和日常运维

| 功能 | 用法与行为 |
| --- | --- |
| 节点优选 | 手动选择或用正则匹配节点。速度模式按多轮 TCPing / Ping 的中位数选点，默认优先高级节点。实时和历史结果合并同一服务商的相同节点，展开可查看每个账户的资格、延迟与排除原因。 |
| 故障与流量 | 规则可启用定时优选和存活检测。设置剩余流量阈值后，调度隧道会尝试切换账户，固定节点无法切换时会停止。阈值设为 `0` 可关闭流量保护。 |
| 编辑与重启 | 原地重启保留远端绑定。调度隧道可以重新优选并重启。编辑 HTTP/HTTPS 会停止并重建远端隧道，更换域名时清理旧域名的受管记录，保留手工和共享记录。 |
| DNS 管理 | 支持 Cloudflare、阿里云 DNS / ESA、腾讯云 DNSPod、传统 DNSPod Token 和华为云 DNS。可在「解析记录」查看和管理记录。 |
| 服务状态 | HTTP/HTTPS 优先使用缓存的节点地址测活。DNS 默认每 60 秒独立检查，支持自定义解析服务器。开启代理时只能确认域名可解析。手动刷新可单独检查 DNS 或节点，不触发自动切换。UDP 仅显示运行状态。 |
| 仪表盘与通知 | 查看最近 7 天流量、TCP 连接数和进程速率。可通过 Server 酱、PushPlus 订阅启动和优选结果。 |
| 客户端更新 | 在「frpc 依赖下载」安装、更新或移除核心。「设置 → GitHub 下载」可切换直连、预设或自定义 HTTPS 下载源。请只使用可信下载源。 |

## 配置、备份与排查

相对路径以启动程序时的工作目录为准。可在启动前设置环境变量。

| 变量 | 默认值或用途 |
| --- | --- |
| `FRPC_ADDR` | `127.0.0.1:8050`。端口占用时可改为 `127.0.0.1:8051` |
| `FRPC_DIST_DIR` | `frontend/dist`，出现前端未构建提示时检查此目录和 `index.html` |
| `FRPC_DB_PATH` | `data/frpc-go.sqlite`，同一数据库只供一个后端实例使用 |
| `FRPC_OPENFRP_DIR`、`FRPC_SAKURAFRP_DIR`、`FRPC_LOLIAFRP_DIR` | 分别为 `data/openfrp`、`data/sakurafrp`、`data/loliafrp` |
| `FRPC_LOLIAFRP_CLIENT_ID`、`FRPC_LOLIAFRP_CLIENT_SECRET` | LoliaFrp OAuth2 应用配置。公共客户端只需 Client ID |
| `VITE_API_BASE_URL` | 前端构建期变量，发布包使用同源 `/api` |

- **控制台更新**　程序启动后及每 6 小时检查 GitHub 正式版。默认弹窗提醒，可选择「稍后再说」或「更新并重启」。在「设置 → 控制台更新」可手动检查，或开启默认关闭的自动更新。开启后，即使浏览器关闭，后台检查到新版也会安装并重启。重启会中断隧道，请提前备份数据并确认自启动设置。
- **下载与恢复**　「设置 → GitHub 下载」可选直连、gh-proxy 等预设源或自定义 HTTPS 前缀。仅安装包使用加速源，版本信息和 SHA-256 校验值需要直连 GitHub。更新会在标准发布目录中备份并替换程序、`VERSION` 和 `frontend/dist`，保留 `data/`。确认新版正常后可删除 `.frpc-go-backup-*`。如需恢复，请停服后从备份还原以上三项。
- **手动升级**　源码、自定义前端目录或无写入权限的部署请手动升级。先退出程序，完整备份 `data/` 和自定义数据路径。解压新版本后保留原数据目录，同时更新程序、`VERSION` 和 `frontend/dist`。从早期开发版升级可能需要重新创建调度规则。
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
