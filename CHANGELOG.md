# 更新日志

## [Unreleased]

- 新建和编辑隧道改为先选协议与节点，再填写本机目标、公网端口和服务商选项。端口选择布局适配窄屏。
- 仪表盘首次打开时显示添加服务商、创建隧道的两步引导，可关闭。
- 内置 LoliaFrp public OAuth Client ID，可直接开始设备授权；仍支持环境变量覆盖。

## [0.2.0]

现在可以为每位使用者分配独立的控制台账户，按模块授权，在后台查看登录失败记录，并直接从控制台更新 frpc-go。

### 从 v0.1.0 升级

1. 退出程序，备份 `data/` 和自定义数据目录。完整解压新版本，保留原有数据，同时替换主程序、`VERSION` 和 `frontend/dist`。
2. 在终端启动新版，打开控制台，使用终端显示的**初始化码**创建第一位管理员。原有隧道和服务商账户会保留。
3. 使用旧版 Server 酱的用户，请在「推送渠道」替换为 [Max SendKey](https://max.ft07.com/)，测试成功后重新启用渠道。旧密钥已暂停推送。

### 登录与账户权限

登录时输入用户名、密码和 5 位图形验证码。验证码 2 分钟内有效，仅可提交一次，点击图片即可换一张。

![登录控制台并输入图形验证码](https://raw.githubusercontent.com/daijunhaoMinecraft/frpc-go/v0.2.0/.github/assets/readme/screenshots/login.png)

管理员可从 12 个功能模块中为普通账户分配权限。下图中的监控账户只能访问「仪表盘」和「服务状态」。授权包含该模块内所有共享资源的查看和操作权限。修改权限或禁用账户后，该账户原有会话立即失效。

![为监控账户分配仪表盘和服务状态权限](https://raw.githubusercontent.com/daijunhaoMinecraft/frpc-go/v0.2.0/.github/assets/readme/screenshots/permissions.png)

### 登录风控与本机维护

同一 IP 在 **5 分钟内累计失败 5 次**后，系统暂停该 IP 的登录请求 **15 分钟**。管理员可在「控制台账户 → 登录风控」查看近 7 天各 IP 的最近失败记录，按封禁状态筛选并手动解封。系统按直连 IP 计数，使用反向代理时多个用户可能共用同一地址。

![查看登录失败记录、自动解封时间和立即解封按钮](https://raw.githubusercontent.com/daijunhaoMinecraft/frpc-go/v0.2.0/.github/assets/readme/screenshots/login-security.png)

忘记密码或需要提前解封时，可在运行 frpc-go 的主机上执行以下命令。请将示例中的用户名和 IP 换成实际值。Windows 下将 `./frpc-go` 换成 `.\frpc-go.exe`。

```sh
./frpc-go user list
./frpc-go user reset-password admin
./frpc-go user delete monitor
./frpc-go security list
./frpc-go security unban 192.0.2.10
```

### 推送渠道

Server 酱已升级到 Max v1。可分别为 Server 酱 Max 和 PushPlus 选择「启动成功」和「节点优选结果」通知，并在渠道卡片上测试推送。

![Server 酱 Max 和 PushPlus 的事件订阅与测试推送](https://raw.githubusercontent.com/daijunhaoMinecraft/frpc-go/v0.2.0/.github/assets/readme/screenshots/notifications.png)

### 在线更新与文档

- 在「设置 → 控制台更新」检查 GitHub 正式版。默认弹窗确认，也可开启后台自动更新。安装前会校验 SHA-256 并备份旧版，重启时隧道会短暂中断。
- 控制台采用黑白细线图标。中英文 README 新增深浅色横幅、隧道创建演示和按功能分组的截图。

[下载与启动指南](https://github.com/daijunhaoMinecraft/frpc-go/blob/v0.2.0/README.md#下载与启动) · [查看 v0.1.0 到 v0.2.0 的全部变更](https://github.com/daijunhaoMinecraft/frpc-go/compare/v0.1.0...v0.2.0)

## [0.1.0]

首个跨平台发布包。解压后保留 `frontend/dist`，在解压目录中运行 `frpc-go`（Windows 为 `frpc-go.exe`），打开 <http://127.0.0.1:8050>。

### 隧道与账户

- 在同一个控制台管理 OpenFrp、SakuraFrp 与 LoliaFrp，按需下载和更新各服务商的 frpc 客户端。
- 支持 TCP、UDP、HTTP 和 HTTPS，提供本地端口选择、随机端口、节点和端口跟随、自动启动与异常恢复。
- HTTP/HTTPS 编辑先校验配置，再停止并重建远端隧道。更换域名时清理不再使用的自动解析记录，保留手动和共享记录。

### 调度与监控

- 支持多账户选点、多轮 Ping 或 TCPing、定时调度、存活检测、高级节点优先及剩余流量保护。
- 实时优选和历史记录按物理节点合并账户，显示各轮延迟、选中结果和排除原因。
- 支持 Cloudflare、阿里云 DNS / ESA、腾讯云 DNSPod、传统 DNSPod Token 和华为云 DNS。节点测活与 DNS 检查独立运行，可分别手动刷新。
- 仪表盘展示流量趋势、连接数和进程速率。可通过 Server 酱或 PushPlus 接收启动与优选通知。

### 下载与升级

- Windows 提供 ZIP，macOS 和 Linux 提供 tar.gz。下载后可用 `SHA256SUMS` 校验。
- 从开发版迁移前请先停止程序并备份 `data/`。早期不兼容的调度规则可能需要重建。
- 控制台默认仅供本机使用，未提供登录鉴权。数据库含账户凭据，请妥善保管。
