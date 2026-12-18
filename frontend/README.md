# frpc 控制台前端

React 19 + TypeScript + Vite + Fluent UI React v9 构建的控制台界面。

完整的项目架构、Go 后端 API、主题系统与开发约定见仓库根目录的 [Agent.md](../Agent.md)。

## 后端地址配置

测试阶段前端使用固定的后端地址，配置在 `frontend/.env`：

```dotenv
VITE_API_BASE_URL=http://127.0.0.1:8050/api
```

也可以只写后端根地址，例如 `http://127.0.0.1:8050`，前端会自动补上 `/api`。
修改 `.env` 后需要重启 Vite 开发服务器；如果使用构建产物，需要重新执行
`npm run build`。Go 已开启 CORS，方便从其他开发端口访问 API。

## 开发

```bash
npm install
npm run dev
```

## 构建

```bash
npm run build   # tsc -b && vite build，产物位于 dist/
npm run lint
```

构建后的 `dist/` 由 Go 后端自动读取并托管，默认访问地址为
`http://127.0.0.1:8050/`。

## 约定

- API 地址来自 `.env`，不要在前端代码中写死后端域名或端口。
- 提供商账户、域名、规则、穿透、frpc 状态与日志来自 Go 后端；概览指标仍为演示数据。
- 提供商管理通过通用 `/api/provider-catalog`、`/api/provider-auth-requests`、`/api/providers` 接入服务商，不在前端写死 OpenFrp 路由。
- 点击提供商卡片进入全屏节点页，支持筛选、多选和复制节点地址。
- 规则管理通过 `GET /api/nodes` 聚合节点，可按服务商、在线状态和节点名称正则筛选后选择节点。
- `frp 管理` 集中展示不同服务商的官方客户端下载入口；当前不实现应用内下载或自动安装。
- 穿透创建时不需要选择 frp 提供商，规则在穿透卡片的 Combobox 中分配。
- 同一时间只允许一个 frpc 进程；日志页读取 `/api/process` 与 `/api/process/logs`。
- 顶层 `FluentProvider` 必须保持 `applyStylesToPortals={false}`，否则 Portal 会继承应用外壳样式并覆盖整页。
- UI 文案使用中文，代码标识符使用英文。
