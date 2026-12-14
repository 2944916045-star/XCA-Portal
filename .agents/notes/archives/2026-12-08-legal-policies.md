# 隐私政策与服务条款编写计划（2026-12-14 归档）

Status: historical

更新日期：2026-12-14。法律文本已按最后修订日期更新并生效，页脚加入隐私政策与服务条款入口。草案正文在 `content/pages/legal/`，现行发布核对见 [法律文本](../../../docs/architecture/site-shell/legal.md)。

## 2026-12-14 结项

- 隐私政策与服务条款均更新为 `updated: 2026-12-14`、`status: effective`，以最后修订日期作为版本，中英文同步。
- 隐私政策补充个人资料、成员与部门、角色分配与操作审计、Passkey 凭据、统一身份授权、OIDC 协议记录与退出通知的保存期限。
- 服务条款补充个人中心资料编辑、成员与权限边界、应用授权与撤销、接入应用责任。
- 页脚在许可行与备案号之间加入隐私政策与服务条款入口，相关浏览器回归同步更新。

## 已完成

- 新增 `legal` 内容集合，校验文档类型、语言、标题、描述、更新日期、版本与草案状态。
- 正文统一使用 x.x 两级编号，中英文章节数与编号一致。
- 新增 `/privacy` 与 `/terms` 路由，共用 [LegalDocument.vue](../../../app/components/legal/LegalDocument.vue) 渲染双语 Markdown。
- 认证条款以无密码为基线：不处理账户密码，当前使用邮箱 OTP，并为 Passkey、OIDC 或其他无密码方式保留说明义务。
- 个人信息请求与账户删除联系方式定为 `me@shenshijun.space`，并以中文正文为基准同步英文。
- 访问与网络安全日志定为不少于 6 个月，其他运行日志 30 天，数据库备份 30 天滚动保留。
- 文章许可与页脚同步为 CC BY-NC-SA 4.0。
- 争议解决只保留友好协商，不指定法院或仲裁机构。

## 事实依据

| 事项 | 依据 |
| --- | --- |
| 账户、邀请、验证码、会话与限流字段 | `backend/migrations/000001_auth.up.sql`、`backend/migrations/000002_passkeys.up.sql` |
| 会话期限、验证码期限、限流窗口与日志排除项 | [Go 后端](../../../docs/architecture/backend.md) |
| 浏览器存储键与认证操作标识 | `app/composables/useSiteTheme.ts`、`app/composables/useSiteLocale.ts`、`app/features/auth/session/client.ts`、`app/features/intro/core/intro-session.ts`、`app/features/terminal/core/persistence.ts`、`public/intro-gate.js` |
| 外部字体与横幅请求 | `nuxt.config.ts`、`node_modules/@neoverse-ui/tailwind/dist/index.css`、`content/pages/about/*.md` |
| 终端输入、历史与剪贴板 | `app/features/terminal/core/session.ts`、`app/features/terminal/commands/session/auth.ts`、`app/features/context-menu/presentation/actions/clipboard.ts` |
| 个人资料、成员、部门与角色字段 | `backend/migrations/000004_account_membership.up.sql`、`backend/migrations/000005_rbac.up.sql` |
| 操作审计与邀请审计 | `backend/migrations/000006_admin_audit.up.sql`、`backend/migrations/000007_invitation_audit.up.sql` |
| OIDC 授权、会话、令牌、退出队列与审计 | `backend/migrations/000008_oidc.up.sql`、`backend/migrations/000009_oidc_correlation.up.sql`、[OIDC 协议](../../../docs/architecture/oidc.md)、[OIDC 运维](../../../docs/architecture/oidc-operations.md) |
| 个人信息保存期限 | 《个人信息保护法》第十九条，保存期限为实现处理目的所必要的最短时间 |
| 网络日志期限 | 《网络安全法》第二十三条，网络日志留存不少于六个月 |

## 保留事项

- 账户注销入口尚未实现，当前只保留邮件请求路径。
- 仓库没有日志轮换与备份保留实现，期限作为部署要求写入文档。
- OIDC 与 Passkey 在生产环境是否启用由部署配置决定；启用前仍需按 [OIDC 运维说明](../../../docs/architecture/oidc-operations.md) 与部署手册核验。
- 境外字体与资产请求的跨境处理安排、运营主体正式名称与联系方式仍需在发布前核对。
