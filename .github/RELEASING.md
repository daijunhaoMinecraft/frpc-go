# 维护者发布指南

## 日常更新

平时在根目录 [CHANGELOG.md](../CHANGELOG.md) 的 `## [Unreleased]` 下写面向用户的变更。准备发布时，把条目放到新的二级标题下，并更新根目录 [VERSION](../VERSION)。例如，发布 `0.2.0` 时，`VERSION` 只有一行 `0.2.0`，更新日志可写成下面这样。

```markdown
## [Unreleased]

## [0.2.0]

### 新增

- 在这里说明用户能直接使用的新功能。

### 升级提示

- 在这里说明需要提前备份的数据或配置变化。

## [0.1.0]

保留之前的记录。
```

- 正式版如 `0.2.0`。预发布示例包括 `0.2.0-alpha.1`、`0.2.0-beta.1` 和 `0.2.0-rc.1`。不要加 `v` 前缀。预发布自动标记为 GitHub Pre-release。
- 标题也可以写作 `## [0.2.0] - 2026-12-31`。正文到下一个二级标题为止，子标题用 `###`。缺失、重复或为空都会阻止构建。
- 版本号只维护一份。Go 在编译时嵌入 `VERSION`，Vite 从同一个文件生成「设置 → 关于」的版本号。改完版本后重新构建前后端。

## 审批和权限

[PR 工作流](workflows/pr.yml) 使用 `pull_request`。维护者先检查变更，尤其留意工作流、构建脚本和新增依赖。批准运行检查与批准合并是两件事。新提交会取消同一 PR 旧的检查。

| 来源 | 审批入口 | 迁移仓库时需配置 |
| --- | --- | --- |
| 外部贡献者的 Fork | PR 页面批准工作流运行 | 在 Settings → Actions → General 将 Fork 工作流设置为所有外部贡献者都需要批准。[GitHub 说明](https://docs.github.com/en/actions/how-tos/manage-workflow-runs/approve-runs-from-forks) |
| 同仓库分支 | Actions 运行页审核 `pr-checks` | 在 Settings → Environments 创建 `pr-checks`，在 Required reviewers 中指定维护者。此环境无需任何密钥。[GitHub 说明](https://docs.github.com/en/actions/how-tos/deploy/configure-and-manage-deployments/manage-environments) |

这两项设置保存在 GitHub 仓库中，复制工作流不会复制审批规则。新增维护者时请同步更新 `pr-checks` 的审查人。分支保护和合并条件由仓库另行管理。

[共享构建](workflows/build.yml) 使用只读代码权限。在三个系统上执行 Go 模块校验、静态检查、测试和版本命令。前端只构建一次，所有交叉编译任务共用这份同源网页。每个压缩包作为独立的 `package-*` 构建产物保留 7 天。

## 自动发布

1. 将 `VERSION`、`CHANGELOG.md` 和对应的代码一起合入默认分支 `master`。单独编辑更新日志不会发布。首次把包含 `VERSION` 的变更推入 `master` 时也会触发发布。
2. [发布工作流](workflows/release.yml) 在该提交重新执行完整构建。PR 的产物不会进入发布流程。
3. 只有发布任务拥有 `contents: write`。它检查产物文件名与目标列表完全一致，生成 `SHA256SUMS`，然后用内置的 `GITHUB_TOKEN` 创建指向受测提交的 `v版本号` 标签及 [GitHub Release](https://github.com/daijunhaoMinecraft/frpc-go/releases)。无需个人令牌或手动推标签。
4. 发布后检查变更说明、全部架构的压缩包和校验文件。归档中含后端、`frontend/dist`、两份 README、许可证、版本号和更新日志。

**失败重试**　若构建中断且未创建标签，可在原运行页重试。若需要修复代码，修复进入 `master` 后，在 Actions → Release → Run workflow 选择 `master` 补发。若 GitHub 上留下同版本草稿，先检查草稿及已上传的文件。已有标签会阻止同名发布，已公开版本的修复应使用新版本号。

## 本地验证

使用 `go.mod` 指定的 Go 版本、Node.js 24 和 Python 3.11 或更高版本。示例使用 PowerShell 7，在仓库根目录执行。若系统使用 `python3` 作为命令名，请替换 `python`。

```powershell
python -B -m unittest discover -s .github/scripts
python .github/scripts/release.py prepare
go mod verify
go vet ./...
go test -count=1 ./...
$env:VITE_API_BASE_URL = '/api'
npm ci --prefix frontend
npm run lint --prefix frontend
npm test --prefix frontend
npm run build --prefix frontend
python .github/scripts/release.py build windows-amd64
```

`prepare` 会输出标签、目标、文件名列表，并将发布说明写入 `dist/notes.md`。将 `windows-amd64` 换成列表中的任一目标即可在 `dist/packages/` 生成对应压缩包。本地命令不会创建远端标签或 Release。新增架构时，在 [release.py](scripts/release.py) 中维护 `TARGETS` 并同时核对 SQLite 和各服务商的客户端支持范围。
