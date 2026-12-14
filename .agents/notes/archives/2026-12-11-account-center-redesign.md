# 个人中心改版与顶栏入口调整（2026-12-12 归档）

Status: historical

更新日期：2026-12-12。改动已随 `56ca15b` 交付并归档；现行行为以 [账号、成员与个人中心](../../../docs/architecture/accounts.md#个人中心) 与 [站点导航与偏好控件](../../../docs/architecture/site-shell/navigation.md) 为准，本文保留设计结论与当时的未验证项作为历史依据。

日期：2026-12-11

## 结论

- 顶栏偏好控件不再承载登录与个人中心入口，登录只在首页终端内完成。
- 主导航在会话确认后于末尾追加「个人中心」标签；未登录、会话未确认或服务异常时都不渲染，服务端首屏同样不渲染。
- 标签入场使用共享出现动效（`nv-appear` + `data-neoverse-motion="fade"`），顶栏尺寸动效通过新增的 `data-xca-account` 根属性触发，既有标签滑动到位；会话结束后标签移除，尺寸动效同样收拢。
- `/account` 改为身份卡片 + 栏目面板：身份卡片领起各栏目，概览按账号信息、学社归属、账号安全分块，资料表单把头像选择器与字段并排。

## 依据

- `app/features/auth/` 分层禁止依赖 `vue`，会话状态 composable 因此放在 `app/composables/useAuthStatus.ts`。
- 个人中心路由不放进 `SITE.routes`：终端 `xca open` 以该清单生成可用页面，加入后会改变终端行为（`app/features/terminal/commands/commands.test.ts` 会失败）。路由改用 `ACCOUNT_ROUTE` 常量。
- 概览不再显示显示名称，名称只在身份卡片出现；`tests/e2e/site/account-center.spec.ts` 中两处名称断言改到 `account-identity`，跨账号隔离的不变量不变。
- 概览底部的三个快捷入口与上方 Tab 功能重复，已移除；相关用例改为直接点 Tab（`profileTab`、`organizationTab`、新增的 `securityTab`），键盘激活用例仍按 Enter 触发。

## 未验证

- 本机执行 `bun run build` 与 `nuxt dev` 会被宿主批量删除保护拦截（清理 `node_modules/.cache/nuxt/.nuxt/dist` 与 `node_modules/.cache/vite/client/deps` 时报 `SAFE_DELETE_BULK_CONFIRM_REQUIRED`），因此浏览器回归与截图验收未执行。
- 待验证项：标签出现时尺寸动效与共享出现动效的叠加效果、概览两栏在 52rem 断点下的换行、窄视口是否出现横向溢出。
- 已执行并通过：`bun run check:fast`、`bun run format:check`、`bun run lint`（无 error）、`bun run typecheck`、`bun run test`。
