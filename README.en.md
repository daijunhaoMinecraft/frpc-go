# frpc-go

[简体中文](README.md) · [Downloads](https://github.com/daijunhaoMinecraft/frpc-go/releases) · [Changelog](CHANGELOG.md) · [License](LICENSE)

frpc-go is a local web console for managing tunnels across OpenFrp, SakuraFrp and LoliaFrp accounts. It runs each provider's frpc client on the host that can reach your private service. Use a fixed node or let the console choose a node and account based on availability, latency and remaining traffic.

For example, you can publish a web app listening on `127.0.0.1:8080` through an HTTPS tunnel, attach a subdomain and let two accounts compete for the lowest latency. When the selected node changes, the console shows the node's reachability and DNS propagation separately. The web interface is in Simplified Chinese.

> **Run on a trusted host.** The console listens on loopback by default. It has no login and allows cross-origin API requests. Keep the console port private. The SQLite database stores account, DNS and notification credentials without application-level encryption. Protect both the database and its backups.

## Download and run

Choose an archive from [GitHub Releases](https://github.com/daijunhaoMinecraft/frpc-go/releases) that matches your operating system and processor. Each archive includes the server and web console. You do not need Go or Node.js to use a release. Provider clients are downloaded on demand.

| Operating system | Architecture in the filename | Format |
| --- | --- | --- |
| Windows | Intel / AMD 64-bit `amd64`, ARM64 `arm64`, 32-bit x86 `386` | `.zip` |
| macOS (`darwin`) | Apple silicon `arm64`, Intel `amd64` | `.tar.gz` |
| Linux | `amd64`, `arm64`, `386`, `armv7`, `riscv64`, `loong64` | `.tar.gz` |

All three integrations support `amd64` and `arm64` on these systems, plus Windows `386`. Linux `386`, `armv7` and `loong64` support SakuraFrp and LoliaFrp. Linux `riscv64` supports SakuraFrp. Client availability depends on each provider's release catalog.

1. Download `SHA256SUMS`. Compare the entry for your archive with the output of `Get-FileHash .\archive.zip -Algorithm SHA256` in PowerShell, `sha256sum archive.tar.gz` on Linux or `shasum -a 256 archive.tar.gz` on macOS. Substitute the downloaded filename.
2. Extract the entire archive into a writable directory. Open a terminal in the directory containing the executable and the `frontend` folder. Run `.\frpc-go.exe` on Windows or `./frpc-go` on macOS and Linux. Add `--version` to print the version and exit.
3. Open <http://127.0.0.1:8050>. Closing the browser leaves tunnels running. Press `Ctrl+C` in the terminal to stop the server and its child processes.

## Set up a tunnel

1. Add an account under **服务商账户** (Provider accounts).

   | Provider | Sign-in | Node selection |
   | --- | --- | --- |
   | OpenFrp | Browser authorization or Authorization value | Manual or scheduled |
   | SakuraFrp | Access key | Manual or scheduled |
   | LoliaFrp | Register an OAuth2 application, enter its client ID and complete device authorization | Manual. The node address becomes available after creation. |

2. Verify that the host can reach your private service. For HTTP/HTTPS, add a domain under **域名管理** (Domains) and check permissions. Use a dedicated hostname because automatic synchronization can update an existing record.
3. In **隧道管理** (Tunnels), create a tunnel with a name, protocol, local address and port. For TCP/UDP, select a fixed or random public port, or follow another tunnel's port. For HTTP/HTTPS, choose the domain and enter a subdomain.
4. Choose an account and node directly, follow an existing tunnel's node, or select a rule under **走调度** (Scheduled selection). Create rules under **规则管理** (Rules).
5. Save and start. Check **服务状态** (Service status), test the public endpoint from another network and review **日志** (Logs) for client output.

One instance runs one managed tunnel group at a time. Linking tunnels by node or port lets them run together, for example TCP and UDP for remote desktop. Existing tunnels imported from providers can run independently. Enable auto-start to restore your managed group the next time the console starts.

## Operations

| Feature | Behavior |
| --- | --- |
| Node selection | Choose nodes manually or match them with regular expressions. Speed rules compare median Ping or TCPing latency over multiple rounds. Premium nodes have priority by default. Expand a node in live or historical results to see account eligibility, timings and exclusions. |
| Failover | Schedule reselection or enable liveness checks. With traffic protection enabled, scheduled tunnels try another account when the remaining quota reaches the threshold. A fixed tunnel stops if it cannot switch. Set the threshold to `0` to disable protection. |
| Tunnel changes | Restart in place to keep the remote binding, or rerun selection before restarting. Editing an HTTP/HTTPS tunnel rebuilds its remote endpoint. When the hostname changes, cleanup preserves manual and shared DNS records. |
| Domains | Manage records through Cloudflare, Alibaba Cloud DNS or ESA, Tencent Cloud DNSPod, legacy DNSPod tokens and Huawei Cloud DNS. |
| Monitoring | HTTP/HTTPS checks use the cached node address when available. DNS is checked independently every 60 seconds by default, with configurable resolvers. Proxied domains can only be checked for resolution. Manual DNS and node checks do not trigger failover. UDP shows process status only. |
| Dashboard and alerts | Review seven days of traffic, TCP connection counts and process transfer rates. Subscribe to startup and selection events via ServerChan or PushPlus. |
| Client updates | Install, update or remove provider clients under **frpc 依赖下载**. GitHub downloads use direct connections by default. Use trusted HTTPS prefixes only if you choose a mirror in Settings. |

## Configuration and upgrades

Relative paths resolve from the working directory. Set these environment variables before starting the process.

| Variable | Default or purpose |
| --- | --- |
| `FRPC_ADDR` | `127.0.0.1:8050`. Change ports if this address is busy. |
| `FRPC_DIST_DIR` | `frontend/dist`. Check for `index.html` here if the console fails to load. |
| `FRPC_DB_PATH` | `data/frpc-go.sqlite`. Use one server instance per database. |
| `FRPC_OPENFRP_DIR`, `FRPC_SAKURAFRP_DIR`, `FRPC_LOLIAFRP_DIR` | `data/openfrp`, `data/sakurafrp` and `data/loliafrp`, respectively |
| `FRPC_LOLIAFRP_CLIENT_ID`, `FRPC_LOLIAFRP_CLIENT_SECRET` | OAuth2 application settings. Public clients only need the client ID. |
| `VITE_API_BASE_URL` | Frontend build-time setting. Release packages use same-origin `/api`. |

- **Console updates** — The server checks GitHub for stable releases on startup and every six hours. By default, a dialog lets you defer or install and restart. Under **设置 → 控制台更新**, you can check manually or enable automatic updates (off by default). Background updates restart the console even with the browser closed. This interrupts tunnels. Back up your data and review tunnel startup settings first.
- **Downloads and recovery** — Choose a direct connection, gh-proxy or a custom HTTPS prefix under **设置 → GitHub 下载**. Only packages use the mirror. Version and SHA-256 metadata require direct access to GitHub. Standard installations back up and replace the executable, `VERSION` and `frontend/dist`, preserving `data/`. To roll back, stop the server and restore these three items from `.frpc-go-backup-*`. You can delete old backups after verifying the upgrade.
- **Manual upgrade** — Use this method for source builds, custom web directories and read-only installations. Stop the server, back up `data/` and custom data paths, then replace the executable, `VERSION` and `frontend/dist` together. Keep the original data directory. Old development builds may require recreating scheduling rules.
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
