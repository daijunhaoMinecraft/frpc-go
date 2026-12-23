<h1 align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/assets/readme/banner-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset=".github/assets/readme/banner-light.svg">
    <img src=".github/assets/readme/banner-light.svg" width="100%" alt="frpc-go · Local tunnel console">
  </picture>
</h1>

<p align="center">
  <a href="https://github.com/daijunhaoMinecraft/frpc-go/releases/latest">Download</a> · <a href="#download-and-run">Quick start</a> · <a href="#feature-guide">Features</a> · <a href="#configuration-and-upgrades">Upgrades</a> · <a href="CHANGELOG.md">Changelog</a> · <a href="README.md">简体中文</a>
</p>

**frpc-go** is a local web console for OpenFrp, SakuraFrp and LoliaFrp. It runs each provider’s frpc client on the host that can reach your private service. Pin a node or let the console select one based on latency, availability and remaining traffic.

<details>
<summary><strong>40-second walkthrough · From sign-in to public access</strong></summary>

The orange outline marks each control. The walkthrough and screenshots use the Chinese UI with sample data. Release archives omit images. [View the illustrated guide online](https://github.com/daijunhaoMinecraft/frpc-go/blob/master/README.en.md).

![40-second walkthrough · From sign-in to public access](.github/assets/readme/demo.gif)

</details>

## Download and run

> [!WARNING]
> **Use a trusted host.** Use loopback or a trusted HTTPS connection. Keep port <code>8050</code> private. The database stores account, DNS and notification credentials without application-level encryption. Protect the database and its backups.

Choose an archive from [GitHub Releases](https://github.com/daijunhaoMinecraft/frpc-go/releases/latest) that matches your operating system and processor. Each archive includes the server and web console. You do not need Go or Node.js to use a release. Provider clients are downloaded on demand.

| Operating system | Architecture in the filename | Format |
| --- | --- | --- |
| Windows | Intel / AMD 64-bit `amd64`, ARM64 `arm64`, 32-bit x86 `386` | `.zip` |
| macOS (`darwin`) | Apple silicon `arm64`, Intel `amd64` | `.tar.gz` |
| Linux | `amd64`, `arm64`, `386`, `armv7`, `riscv64`, `loong64` | `.tar.gz` |

<details>
<summary>Provider support by CPU architecture</summary>

All three integrations support `amd64` and `arm64` on these systems, plus Windows `386`. Linux `386`, `armv7` and `loong64` support SakuraFrp and LoliaFrp. Linux `riscv64` supports SakuraFrp. Client availability depends on each provider's release catalog.

</details>

1. Download `SHA256SUMS`. Compare the entry for your archive with the output of `Get-FileHash .\archive.zip -Algorithm SHA256` in PowerShell, `sha256sum archive.tar.gz` on Linux or `shasum -a 256 archive.tar.gz` on macOS. Substitute the downloaded filename.
2. Extract the entire archive into a writable directory. Open a terminal in the directory containing the executable and the `frontend` folder. Run `.\frpc-go.exe` on Windows or `./frpc-go` on macOS and Linux. Add `--version` to print the version and exit.
3. Open <http://127.0.0.1:8050>. Closing the browser leaves tunnels running. Press `Ctrl+C` in the terminal to stop the server and its child processes.

[First tunnel](#set-up-a-tunnel) · [HTTPS setup](#domains-and-dns) · [Upgrades](#configuration-and-upgrades) · [Troubleshooting](#troubleshooting)

## Sign-in and permissions

**First installation or upgrade from an earlier build** — Copy the setup code from the frpc-go terminal and create the first administrator. Use at least 10 characters and at most 72 bytes for the password. There is no default password. Existing tunnels and provider accounts are preserved.

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>Sign in</strong>
      <p><a href=".github/assets/readme/screenshots/login.png"><img src=".github/assets/readme/screenshots/login.png" width="100%" alt="Console login"></a></p>
      Enter your username, password and the five digits in the image. Each CAPTCHA lasts two minutes and can be submitted once. Click the image to refresh it. Sessions last 12 hours and end when the server restarts.
    </td>
    <td width="50%" valign="top">
      <strong>Assign scopes</strong>
      <p><a href=".github/assets/readme/screenshots/permissions.png"><img src=".github/assets/readme/screenshots/permissions.png" width="100%" alt="Assign Dashboard and Service status to a monitoring account"></a></p>
      Administrators add or edit users under 控制台账户. This user can access only Dashboard and Service status. Editing an account revokes its sessions.
    </td>
  </tr>
</table>

Each scope grants access to view and operate all shared resources in that module. Only administrators can manage console users. Settings includes updates and restarts. Signing out leaves tunnels running.

### Login protection

Five failed attempts from the same IP within five minutes block new sign-ins for 15 minutes. Setup code, CAPTCHA and credential failures count toward the limit. Successful sign-in resets the count. Blocks survive restarts. Under **控制台账户 → 登录风控**, administrators can review the latest failure per IP for the past seven days and unblock addresses.

![Login protection and manual unblocking](.github/assets/readme/screenshots/login-security.png)

The server uses the direct peer IP. Users behind a reverse proxy may share an address. Existing sessions and tunnels continue during a block.

### Local account maintenance

Run from the application directory or point `FRPC_DB_PATH` to the existing database. Replace the sample names and IP below. On macOS and Linux use `./frpc-go` instead of `.\frpc-go.exe`.

```powershell
.\frpc-go.exe user list
.\frpc-go.exe user reset-password admin
.\frpc-go.exe user delete monitor
.\frpc-go.exe security list
.\frpc-go.exe security unban 192.0.2.10
```

Commands work while the service runs. Enter the new password twice at the hidden prompts. Confirm deletion by typing the username again. The last active administrator cannot be removed. Resetting or deleting an account revokes its sessions and preserves tunnels and provider configurations. Restrict access to the database file. See `--help` for scripting options.

## Set up a tunnel

On first visit, the dashboard guides you through adding a provider account and creating a tunnel. The tunnel form starts with the protocol and node, then asks for the local target and public port. It is split into steps on narrow screens.

This example publishes a test page through **TCP** without a domain. Open <http://127.0.0.1:8080/> on the console host first. For a test page, create a directory containing only a sample `index.html`. In that directory, run `python -m http.server 8080 --bind 127.0.0.1` with Python 3.

Add an account under [服务商账户](#accounts-and-tunnels) (Provider accounts), then open **隧道管理 → 新建隧道** (New tunnel).

- **OpenFrp** — Sign in via browser authorization or an Authorization value. Choose nodes manually or by rule.
- **SakuraFrp** — Sign in with an access key. Choose nodes manually or by rule.
- **LoliaFrp** — Register an OAuth2 app, enter the client ID and complete device authorization. Select nodes manually. The address appears after creation.

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>01　Local target</strong>
      <p><a href=".github/assets/readme/screenshots/create.png"><img src=".github/assets/readme/screenshots/create.png" width="100%" alt="New TCP tunnel targeting port 8080"></a></p>
      Name the tunnel 文档预览, choose TCP and enter <code>127.0.0.1</code> and <code>8080</code>. Use 选择端口 to find a port by process.
    </td>
    <td width="50%" valign="top">
      <strong>02　Node</strong>
      <p><a href=".github/assets/readme/screenshots/node.png"><img src=".github/assets/readme/screenshots/node.png" width="100%" alt="Manual account and node selection"></a></p>
      Pick 随机分配 (random public port) and 普通创建（选择节点）. Choose an account and an online TCP node, then click 保存 (Save).
    </td>
  </tr>
</table>

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>03　Start</strong>
      <p><a href=".github/assets/readme/screenshots/saved.png"><img src=".github/assets/readme/screenshots/saved.png" width="100%" alt="Start button on the saved tunnel"></a></p>
      Saving creates a local configuration. Find 文档预览 under 本软件创建的隧道 and click 启动 (Start) on its card.
    </td>
    <td width="50%" valign="top">
      <strong>04　Endpoint</strong>
      <p><a href=".github/assets/readme/screenshots/running.png"><img src=".github/assets/readme/screenshots/running.png" width="100%" alt="Running tunnel and public endpoint"></a></p>
      Wait for 运行中 (Running). Copy the address to the right of the arrow. Use your own endpoint in place of <code>hz.example.net:32080</code>.
    </td>
  </tr>
</table>

**Verify access**　On a phone using mobile data, open `http://` followed by the copied address. Confirm the page content. If it fails, check [node status](.github/assets/readme/screenshots/check.png) and [startup logs](.github/assets/readme/screenshots/tcp-log.png).

**Finish the demo**　Click 停止 (Stop) and shut down the test page. Delete the test tunnel to release its remote slot.

## Feature guide

Click any screenshot to view it at full size. The 文档站 example maps `127.0.0.1:8443` to `guide.example.com` using the 华东低延迟 rule.

### Accounts and tunnels

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>Accounts · 服务商账户</strong>
      <p><a href=".github/assets/readme/screenshots/providers.png"><img src=".github/assets/readme/screenshots/providers.png" width="100%" alt="Traffic and quotas for three accounts"></a></p>
      Compare available traffic, quotas and groups. Open an account to check verification status and supported protocols.
    </td>
    <td width="50%" valign="top">
      <strong>Clients · frpc 依赖下载</strong>
      <p><a href=".github/assets/readme/screenshots/frp.png"><img src=".github/assets/readme/screenshots/frp.png" width="100%" alt="Client versions and installation status"></a></p>
      Check versions and install missing clients. Stop processes using a client before updating or removing it.
    </td>
  </tr>
</table>

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>Tunnels · 隧道管理</strong>
      <p><a href=".github/assets/readme/screenshots/tunnels.png"><img src=".github/assets/readme/screenshots/tunnels.png" width="100%" alt="Managed and existing provider tunnels"></a></p>
      Open a managed tunnel to see its binding. Existing provider tunnels appear below and can run independently.
    </td>
    <td width="50%" valign="top">
      <strong>Details · 隧道详情</strong>
      <p><a href=".github/assets/readme/screenshots/detail.png"><img src=".github/assets/readme/screenshots/detail.png" width="100%" alt="Bindings and process details"></a></p>
      Open 文档站 to check the local target, hostname and process. Confirm which node was used after a switch.
    </td>
  </tr>
</table>

One managed group runs at a time. [Link tunnels by node or port](.github/assets/readme/screenshots/follow.png) to run TCP and UDP together. Stopping one member stops the group. Enable auto-start to restore the group on startup.

### Node selection

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>Rules · 规则管理</strong>
      <p><a href=".github/assets/readme/screenshots/rules.png"><img src=".github/assets/readme/screenshots/rules.png" width="100%" alt="Automatic and manual node pools"></a></p>
      Pick nodes or match them with regular expressions. Configure scheduled selection and health checks separately, then assign the rule to a tunnel.
    </td>
    <td width="50%" valign="top">
      <strong>Restart options · 重启</strong>
      <p><a href=".github/assets/readme/screenshots/restart.png"><img src=".github/assets/readme/screenshots/restart.png" width="100%" alt="Restart menu on a scheduled tunnel"></a></p>
      Restart in place to keep the remote binding. Choose 重新优选并重启 to rerun selection with the new rule.
    </td>
  </tr>
</table>

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>Node pool · 选择节点</strong>
      <p><a href=".github/assets/readme/screenshots/selector.png"><img src=".github/assets/readme/screenshots/selector.png" width="100%" alt="Candidate nodes grouped by region"></a></p>
      Filter by account and region. The same node across accounts at one provider appears once. Expand it to inspect individual accounts.
    </td>
    <td width="50%" valign="top">
      <strong>Selection history · 优选结果</strong>
      <p><a href=".github/assets/readme/screenshots/selections.png"><img src=".github/assets/readme/screenshots/selections.png" width="100%" alt="Probe rounds and median latency"></a></p>
      Speed rules compare median Ping or TCPing times. The Hangzhou node recorded 16, 18 and 17 ms, a median of 17 ms. Exclusions appear last.
    </td>
  </tr>
</table>

### Domains and DNS

Add a zone under 域名管理 and verify permissions. [Create an HTTPS tunnel](.github/assets/readme/screenshots/https.png) to `127.0.0.1:8443`, choose `example.com` as the domain and enter `guide` as the subdomain. Start the tunnel and verify the target under 解析记录.

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>Domains · 域名管理</strong>
      <p><a href=".github/assets/readme/screenshots/verify.png"><img src=".github/assets/readme/screenshots/verify.png" width="100%" alt="DNS permission checks for a managed zone"></a></p>
      Verify zone access and record permissions before enabling automatic DNS updates for an HTTP or HTTPS tunnel.
    </td>
    <td width="50%" valign="top">
      <strong>Records · 解析记录</strong>
      <p><a href=".github/assets/readme/screenshots/records.png"><img src=".github/assets/readme/screenshots/records.png" width="100%" alt="Managed CNAME and manual records"></a></p>
      Synced records appear first. The <code>guide</code> CNAME follows the node, while <code>static</code> and <code>images</code> are manual records.
    </td>
  </tr>
</table>

Supported services include Cloudflare, Alibaba Cloud DNS and ESA, Tencent Cloud DNSPod, legacy DNSPod tokens and Huawei Cloud DNS. Editing an HTTP/HTTPS tunnel stops and recreates the remote tunnel. A hostname change removes unused managed records for the old name and preserves manual and shared records.

### Monitoring and settings

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>Dashboard · 仪表盘</strong>
      <p><a href=".github/assets/readme/screenshots/dashboard.png"><img src=".github/assets/readme/screenshots/dashboard.png" width="100%" alt="Seven days of traffic and live connections"></a></p>
      Select an account to filter the seven-day traffic chart. Check active tunnels, TCP connection counts and live frpc transfer rates below.
    </td>
    <td width="50%" valign="top">
      <strong>Settings · 设置</strong>
      <p><a href=".github/assets/readme/screenshots/settings.png"><img src=".github/assets/readme/screenshots/settings.png" width="100%" alt="Theme, startup detection and GitHub downloads"></a></p>
      Choose a theme and startup log pattern. GitHub downloads use a direct connection by default. You can select a trusted HTTPS mirror.
    </td>
  </tr>
</table>

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>Service status · 服务状态</strong>
      <p><a href=".github/assets/readme/screenshots/status.png"><img src=".github/assets/readme/screenshots/status.png" width="100%" alt="Node health, DNS status and recent checks"></a></p>
      HTTP/HTTPS checks use the cached node address when available. DNS is separate. For proxied hosts only resolution can be confirmed. UDP shows process status only.
    </td>
    <td width="50%" valign="top">
      <strong>DNS and traffic limits · 设置</strong>
      <p><a href=".github/assets/readme/screenshots/limits.png"><img src=".github/assets/readme/screenshots/limits.png" width="100%" alt="DNS resolver and traffic threshold"></a></p>
      Choose a resolver and interval. DNS checks run every 60 seconds by default. Scheduled tunnels try another account when remaining traffic reaches your threshold.
    </td>
  </tr>
</table>

Use [立即刷新](.github/assets/readme/screenshots/refresh.png) to check DNS or node health without triggering failover. Premium nodes have priority by default. A fixed tunnel stops at the threshold if it cannot switch. Set the threshold to `0` to disable traffic protection.

### Notifications and diagnostics

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>Notifications · 推送渠道</strong>
      <p><a href=".github/assets/readme/screenshots/notifications.png"><img src=".github/assets/readme/screenshots/notifications.png" width="100%" alt="Event subscriptions for two channels"></a></p>
      Subscribe via ServerChan Max or PushPlus. For legacy ServerChan channels, replace the old key with a <a href="https://max.ft07.com/">Max SendKey</a> starting with scx-, test and re-enable.
    </td>
    <td width="50%" valign="top">
      <strong>Logs · 日志</strong>
      <p><a href=".github/assets/readme/screenshots/logs.png"><img src=".github/assets/readme/screenshots/logs.png" width="100%" alt="Startup output for the HTTPS tunnel"></a></p>
      Select a process and look for a startup message such as <code>start proxy success</code>. System events and frontend requests have separate views.
    </td>
  </tr>
</table>

## Configuration and upgrades

<details>
<summary>Environment variables and data directories</summary>

Relative paths resolve from the working directory. Set these environment variables before starting the process.

| Variable | Default or purpose |
| --- | --- |
| `FRPC_ADDR` | `127.0.0.1:8050`. Change ports if this address is busy. |
| `FRPC_DIST_DIR` | `frontend/dist`. Check for `index.html` here if the console fails to load. |
| `FRPC_DB_PATH` | `data/frpc-go.sqlite`. Use one server instance per database. |
| `FRPC_OPENFRP_DIR`, `FRPC_SAKURAFRP_DIR`, `FRPC_LOLIAFRP_DIR` | `data/openfrp`, `data/sakurafrp` and `data/loliafrp`, respectively |
| `FRPC_LOLIAFRP_CLIENT_ID` | LoliaFrp OAuth2 client ID. Defaults to the built-in public client ID `ft9t1cgeboc2j0sl`, or set your own. |
| `FRPC_LOLIAFRP_CLIENT_SECRET` | Only needed for confidential OAuth2 apps. Leave blank for public apps. |
| `VITE_API_BASE_URL` | Frontend build-time setting. Release packages use same-origin `/api`. |

</details>

- **Console updates** — The server checks GitHub for stable releases on startup and every six hours. By default, a dialog lets you defer or install and restart. Under **设置 → 控制台更新**, you can check manually or enable automatic updates (off by default). Background updates restart the console even with the browser closed. This interrupts tunnels. Back up your data and review tunnel startup settings first.
- **Downloads and recovery** — Choose a direct connection, gh-proxy or a custom HTTPS prefix under **设置 → GitHub 下载**. Only packages use the mirror. Version and SHA-256 metadata require direct access to GitHub. Standard installations back up and replace the executable, `VERSION` and `frontend/dist`, preserving `data/`. To roll back, stop the server and restore these three items from `.frpc-go-backup-*`. You can delete old backups after verifying the upgrade.
- **Manual upgrade** — Use this method for source builds, custom web directories and read-only installations. Stop the server, back up `data/` and custom data paths, then replace the executable, `VERSION` and `frontend/dist` together. Keep the original data directory. Old development builds may require recreating scheduling rules.

### Troubleshooting

- **Page unreachable** — Test the local service from the console host. Check that the tunnel is running and verify its current public port. Try mobile data and use the protocol served by the local application.
- **Missing latency or ports** — Ping requires the system utility. Choose TCPing if ICMP is unavailable. Port discovery and connection counts depend on the installed `netstat` and its output format. You can enter ports manually.
- **DNS pending** — Check the record, proxy mode and selected resolver. Use **立即刷新** (Refresh now) to check again. A successful TCP connection alone cannot confirm application responses or HTTPS certificates.

## Development and releases

Use the Go version in `go.mod` and Node.js 24. From the repository root, run the following commands.

```sh
npm ci --prefix frontend
npm run build --prefix frontend
go run .
```

Run `go vet ./...`, `go test ./...`, `npm run lint --prefix frontend` and `npm test --prefix frontend` before submitting a pull request. After maintainer approval, GitHub Actions tests the server on Windows, macOS and Linux, checks the frontend and builds all archives. Pull requests cannot publish releases through this workflow.

To release, move the relevant entries from `## [Unreleased]` in [CHANGELOG.md](CHANGELOG.md) into a section such as `## [0.2.0]` and set [VERSION](VERSION) to `0.2.0` in the same change. When the version change reaches `master`, a successful build publishes the matching section, archives and `SHA256SUMS` with a `v0.2.0` tag on the tested commit. Use a version such as `0.2.0-rc.1` for a prerelease. Existing tags are protected against reuse by the workflow. See the [maintainer guide](https://github.com/daijunhaoMinecraft/frpc-go/blob/master/.github/RELEASING.md) for configuration and retries.

## License and attribution

The [Non-Commercial License 1.0](LICENSE) permits only the non-commercial uses described in its terms. Commercial use requires prior written authorization from the copyright holder. Keep the license, copyright notice and author attribution when redistributing the software and identify any modifications. Third-party clients and services have their own terms.

This community project uses the OpenFrp OPENAPI. OpenFrp's official support covers node-related issues only.
