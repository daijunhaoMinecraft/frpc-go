# frpc 控制台前端

React 19 + TypeScript + Vite + Fluent UI React v9 构建的控制台界面。

用户指南见[项目说明](../README.md)，项目架构、Go 后端 API、主题系统与开发约定见 [Agent.md](../Agent.md)。以下命令在 `frontend/` 下执行，使用 Node.js 24。

## 后端地址配置

默认使用同源 `/api`。如需单独运行 Vite 开发服务器，可复制 `.env.example` 为 `.env`，将地址设为本机 Go 服务。

```dotenv
VITE_API_BASE_URL=http://127.0.0.1:8050/api
```

也可以只写后端根地址，例如 `http://127.0.0.1:8050`，前端会自动补上 `/api`。
修改 `.env` 后需要重启 Vite 开发服务器；如果使用构建产物，需要重新执行
`npm run build`。开发时使用本机 5173 端口，并让 Vite 和 Go 使用相同主机名。登录凭据由浏览器通过 HttpOnly Cookie 发送，首次创建管理员需要 Go 启动终端中的初始化码。

## 开发

```bash
npm ci
npm run dev
```

## 构建

```bash
npm run lint
npm test
npm run build
```

构建后的 `dist/` 由 Go 后端自动读取并托管，默认访问地址为
`http://127.0.0.1:8050/`。Vite 在构建时读取根目录的 [VERSION](../VERSION) 作为「设置 → 关于」版本。GitHub Actions 构建时固定使用同源 `/api`，以便用户自行调整监听端口。

## 约定

- API 地址来自 `.env`，不要在前端代码中写死后端域名或端口。
- 服务商账户、域名、调度规则、隧道、仪表盘指标和日志均来自 Go 后端。
- 提供商管理通过通用 `/api/provider-catalog`、`/api/provider-auth-requests`、`/api/providers` 接入服务商，不在前端写死 OpenFrp 路由。
- 账户详情里的节点地址默认隐藏，可按需显示。
- 规则管理通过 `GET /api/nodes` 聚合节点，可按服务商、在线状态和节点名称正则筛选后选择节点。
- 「frpc 依赖下载」支持各服务商客户端的安装、更新和删除，启动隧道时会补装缺失的客户端。
- 新建和编辑隧道时可选择固定节点、规则调度或跟随其他隧道的节点。
- 每条运行中的隧道对应独立的 frpc 进程，日志页读取 `/api/process` 与 `/api/process/logs`。
- 顶层 `FluentProvider` 必须保持 `applyStylesToPortals={false}`，否则 Portal 会继承应用外壳样式并覆盖整页。
- UI 文案使用中文，代码标识符使用英文。
