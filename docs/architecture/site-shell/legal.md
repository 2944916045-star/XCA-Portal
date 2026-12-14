# 隐私政策与服务条款

Status: adopted

本文描述 `/privacy` 与 `/terms` 的内容来源、生效状态、源码职责与发布前核对项。站点框架见 [站点框架](README.md)，页脚见 [页脚](footer.md)。

## 路由与内容

| 路由 | 内容来源 |
| --- | --- |
| `/privacy` | [中文隐私政策](../../../content/pages/legal/privacy/zh-CN.md)与 [英文隐私政策](../../../content/pages/legal/privacy/en.md) |
| `/terms` | [中文服务条款](../../../content/pages/legal/terms/zh-CN.md)与 [英文服务条款](../../../content/pages/legal/terms/en.md) |

[正文构建脚本](../../../scripts/build/portal-documents.ts)校验 `document`、`locale`、`title`、`description`、`updated` 与 `status`。`status` 为 `draft` 时页面显示草案提示；为 `effective` 时对外声明生效。当前两份文本均为 `effective`，最后修订日期为 `2026-12-14`；文本不维护数字版本号，页面直接以该日期作为版本。

## 源码职责

| 位置 | 职责 |
| --- | --- |
| [privacy.vue](../../../app/pages/privacy.vue)、[terms.vue](../../../app/pages/terms.vue) | 路由组合 |
| [useLegalDocument.ts](../../../app/composables/useLegalDocument.ts) | 按语言查询、设置 SEO、处理 404 与错误文本 |
| [LegalDocument.vue](../../../app/components/legal/LegalDocument.vue) | 标题、修订日期、草案提示与 Markdown 正文 |
| [legal.css](../../../app/assets/css/legal.css) | 阅读宽度、标题、列表与表格样式 |

## 内容边界

隐私政策只描述当前实现能够证明的处理活动：公开浏览与运行日志、账户与认证、个人资料、成员与部门、角色分配与操作审计、浏览器存储、邮件投递、终端输入、统一身份授权与外部资源请求。正文使用两级编号：一级为 `1.`，二级为 `1.1`；中英文保持相同章节与编号。正文前的 TL;DR 通过 MDC 的 `ui-card` 映射到 Neoverse-UI 的 `UiCard`，使用实体材质及组件默认样式，默认展开，不参与正式条款编号；摘要与正文在同一内容文件维护，修改条款时同步核对两种语言。

服务条款覆盖公开页面、终端、邀请账户、个人中心、管理后台、成员与权限以及统一身份授权。统一身份描述为门户向经审核登记的接入应用提供 OIDC 授权，不把应用登录等同于成员资格或系统权限，也不宣称门户接受第三方 OIDC 账户登录。Passkey 与 OIDC 是否启用取决于部署配置；文本按能力与部署条件描述，启用时以界面显示为准。

当前约定：

- 个人信息请求、账户删除与资料更正处于 `me@shenshijun.space`；
- 尚无自助账户注销入口，当前通过电子邮件处理权利请求；
- 访问与网络安全日志保留不少于 6 个月，其他运行日志保留 30 天；
- 数据库备份保留 30 天并滚动轮换；
- 文章许可与页脚一致，采用 CC BY-NC-SA 4.0；
- 争议可以协商解决，协商不成时依法向有管辖权的人民法院提起诉讼，不指定特定法院或仲裁机构；
- Passkey 只保存公钥凭据、签名计数与状态，不接收指纹、面容或其他生物识别数据；
- 统一身份只向经审核登记的接入应用提供 `openid`、`profile` 与 `email` 范围，不返回角色、成员资格、部门或认证凭据；账户可在个人中心查看并撤销应用授权。

发布前仍需核对：

- 账户注销入口的上线时间与执行责任人；
- 日志轮换与备份策略是否按上述期限配置；
- 境外字体与资产请求的实际接收方、处理地点、合法依据与跨境处理安排；当前外部字体可能在首屏自动加载，尚不能据此认定已取得单独同意；
- 运营主体正式名称与联系方式是否变更；
- OIDC 启用环境的 Issuer、客户端、密钥、后通道退出与代理日志是否符合 [OIDC 运维说明](../oidc-operations.md)。

页脚已按 `status: effective` 加入隐私政策与服务条款入口。后续修改需同步中英文编号、`updated` 与[页脚浏览器回归](../../../tests/e2e/site/site-footer.spec.ts)；草案阶段必须把 `status` 改回 `draft` 并移除页脚入口。

## 验证

修改法律文本或页面后运行 `bun run format:check`、`bun run check:docs`、`bun run check:budgets`、`bun run typecheck` 与 `bun run build`。浏览器检查 `/privacy` 与 `/terms` 的中英文、简明摘要、修订日期、表格换行、404 与页脚入口。
