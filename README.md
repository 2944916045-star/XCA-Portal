<div align="center">

<h1>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/XAUFE-CA/.github/main/profile/assets/xca-banner-dark.webp">
    <source media="(prefers-color-scheme: light)" srcset="https://raw.githubusercontent.com/XAUFE-CA/.github/main/profile/assets/xca-banner-light.webp">
    <img src="https://raw.githubusercontent.com/XAUFE-CA/.github/main/profile/assets/xca-banner-light.webp" alt="XCA 计算机学社横幅，真诚、包容、和谐、热爱。技术交流、知识分享与项目实践。" width="100%">
  </picture>
  XCA-Portal
</h1>

西安财经大学计算机学社（XCA）官方门户。

<p align="center">
  <a href="https://nuxt.com"><img alt="Nuxt" src="https://img.shields.io/badge/Nuxt-framework-3dd6a6?style=flat&amp;labelColor=132134&amp;logo=nuxt&amp;logoColor=f4f8fc"></a>
  <a href="https://vuejs.org"><img alt="Vue" src="https://img.shields.io/badge/Vue-interface-3dd6a6?style=flat&amp;labelColor=132134&amp;logo=vue.js&amp;logoColor=f4f8fc"></a>
  <a href="https://www.typescriptlang.org"><img alt="TypeScript" src="https://img.shields.io/badge/TypeScript-language-8c9bff?style=flat&amp;labelColor=132134&amp;logo=typescript&amp;logoColor=f4f8fc"></a>
  <a href="https://bun.sh"><img alt="Bun" src="https://img.shields.io/badge/Bun-runtime-38bdf8?style=flat&amp;labelColor=132134&amp;logo=bun&amp;logoColor=f4f8fc"></a>
  <a href="https://biomejs.dev"><img alt="Biome" src="https://img.shields.io/badge/Biome-tooling-60a5fa?style=flat&amp;labelColor=132134&amp;logo=biome&amp;logoColor=f4f8fc"></a>
</p>

</div>

## 关于

XCA-Portal 是西安财经大学计算机学社的门户项目，为了解学社、获取信息与参与交流提供入口。

## 技术栈

| 类别 | 技术 |
| --- | --- |
| 应用框架 | [Nuxt](https://nuxt.com)、[Vue](https://vuejs.org) |
| 开发语言 | [TypeScript](https://www.typescriptlang.org)、[Go](https://go.dev) |
| 认证后端基础设施 | [Go](https://go.dev)、[PostgreSQL](https://www.postgresql.org) |
| 正文渲染 | Markdown、[MDC](https://github.com/nuxt-content/mdc) |
| 界面组件 | [Neoverse-UI](https://github.com/SSJ-ZYJ/Neoverse-UI) |
| 开发工具 | [Bun](https://bun.sh)、[Biome](https://biomejs.dev)、[Prettier](https://prettier.io)、[Playwright](https://playwright.dev) |

## 开发

安装 [Bun](https://bun.sh) 和 [Go](https://go.dev)，按 [工程说明](docs/architecture/engineering-quality.md#共享-ui-依赖) 准备环境。

启动门户前端服务：

```sh
bun install
bun run dev
```

创意大厅默认连接门户 Go API。登录后从 `/showcase` 进入“提交作品”。学社成员和审核员均可投稿，并在“我的投稿”查看进度。审核员在同页处理投稿。首次运行需应用数据库迁移并 [分配投稿和审核权限](docs/architecture/backend-deployment.md#创意大厅授权)。仅预览界面时可显式设置 `NUXT_PUBLIC_VIBE_LOCAL_REVIEW=true`，此时投稿和缩略图只保存在当前浏览器。

启动门户后端服务：

> 请先配置好环境变量：
>
> 1. 进入 `backend/` 目录：`cd ./backend`
> 2. 复制 `.env.example` 为 `.env`：`cp .env.example .env`（PowerShell 执行 `Copy-Item .env.example .env`）
> 3. 编辑 `.env` 文件，填写数据库密码、密钥和其他配置项。

```sh
bun run backend:dev
```

应用新迁移并重启后端（只停止本项目监听 `API_LISTEN_ADDR` 的 API）。含旧角色管理员分配的数据库须先备份并按 [邀请预设升级检查](docs/architecture/backend-deployment.md#邀请预设升级检查) 核对全局管理员，不能用重启替代恢复。

```sh
bun run backend:upgrade
```

停止本地 PostgreSQL 与 Mailpit 容器（数据卷将保留）：

```sh
bun run backend:down
```

配置项、密钥生成与检查命令见 [Go 后端](docs/architecture/backend.md)。生产部署见 [Go 后端部署](docs/architecture/backend-deployment.md) 与 [正式环境升级、全局管理员初始化与恢复](deploy/RUNBOOK-D4.2.md)。

普通邀请只激活门户账户。内容管理员可在 [邀请管理](docs/architecture/admin.md#邀请和激活) 中审批成员资格与所属部门。只有全局管理员可为成员预设 [管理角色或角色组](docs/architecture/authorization.md#角色组)，激活时须再次通过授权检查。

## 检查与构建

| 命令 | 用途 |
| --- | --- |
| `bun run check` | 检查与生产构建 |
| `bun run test` | 单元测试 |
| `bun run build` | 生产构建 |
| `bun run preview` | 预览构建产物 |

详细的环境、检查与维护说明见 [工程质量规则](docs/architecture/engineering-quality.md)。

## 参与贡献

| 事项 | 入口 |
| --- | --- |
| 参与贡献 | [贡献指南](https://github.com/XAUFE-CA/.github/blob/main/CONTRIBUTING.md) |
| 开发与协作 | [组织协作规范](https://github.com/XAUFE-CA/.github/blob/main/COLLABORATION.md) |
| 社区交流 | [行为准则](https://github.com/XAUFE-CA/.github/blob/main/CODE_OF_CONDUCT.md) |
| 安全漏洞报告 | [安全说明](https://github.com/XAUFE-CA/.github/blob/main/SECURITY.md) |

## 许可

本仓库代码以 MIT 发布（见 [LICENSE](./LICENSE)），文字内容以 [CC BY-NC-SA 4.0](https://creativecommons.org/licenses/by-nc-sa/4.0/) 发布，复用与改编须署名 XAUFE-CA（XCA 计算机学社）并注明修改。自托管字体遵循上游 SIL OFL 1.1（见 [字体许可证](public/fonts/OFL.txt)）。
