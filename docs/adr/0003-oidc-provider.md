# 在门户同源提供 OIDC

Status: adopted

采用 [ZITADEL OIDC](https://github.com/zitadel/oidc/tree/v3.55.1/pkg/op) 的 Go 服务端协议处理器和 go-jose。Go 进程提供协议端点，Nitro 只转发。门户不作为客户端，不迁移 Passkey，不另建用户库。独立验收客户端使用不同的 [go-oidc](https://github.com/coreos/go-oidc) 实现。

## 取舍

| 方案 | 协议维护与集成 | 资源与运维 | 一致性与退出 |
| --- | --- | --- | --- |
| ZITADEL OIDC | 库处理协议解析、授权请求检查、客户端认证解析、PKCE 和响应。`op.Server` 接口标为实验性，固定依赖，升级时重跑负向测试 | 无新服务、连接池或跨进程回调。签名消耗 Go 进程的 CPU，数据库承担短期记录和投递队列 | 账户、会话、授权、兑换与审计可在原 PostgreSQL 事务内复核。门户负责客户端、密钥轮换和退出通知 |
| [Fosite](https://github.com/ory/fosite) | 可按处理器组合授权模式。需要适配请求存储、发现、用户资料和退出，防止组合意外启用额外能力 | 也是进程内方案。客户端和密钥管理仍由门户维护 | 可共享事务，需另外集成退出及其重试 |
| [Ory Hydra](https://www.ory.com/docs/oauth2-oidc/custom-login-consent/flow) | 独立服务提供客户端、令牌、密钥和退出能力，不要求另建用户库。需要保护管理接口并将登录和同意挑战接回门户 | 增加常驻进程、连接池、迁移、网络策略和故障演练。隔离签名权限更容易 | 不能与停用账户共享提交点，需要跨服务的撤销补偿、重试和对账 |

腾讯云主机还运行数据库与反向代理。优先减少常驻服务和跨服务撤销窗口，而非假设不同方案的吞吐量。Windows、WSL 与 Linux 共用 Go 模块、Bun 和隔离的 PostgreSQL 测试入口。若签名需要独立安全域或独立扩容，重新评估独立服务。

## 协议与信任边界

采用 [Core](https://openid.net/specs/openid-connect-core-1_0.html)、[Discovery](https://openid.net/specs/openid-connect-discovery-1_0.html)、[RFC 6749](https://www.rfc-editor.org/rfc/rfc6749)、[7636](https://www.rfc-editor.org/rfc/rfc7636)、[7009](https://www.rfc-editor.org/rfc/rfc7009)、[8414](https://www.rfc-editor.org/rfc/rfc8414)、[9700](https://www.rfc-editor.org/rfc/rfc9700)、[客户端发起退出](https://openid.net/specs/openid-connect-rpinitiated-1_0.html)和[后通道退出](https://openid.net/specs/openid-connect-backchannel-1_0.html)的受限配置。仅机密 Web 客户端、授权码和 PKCE S256，不开放注册、隐式授权、密码授权或刷新。实际能力及各方校验责任见[协议接口](../architecture/oidc.md)。

所有机密客户端都必须使用 S256，不按来源、客户端身份或测试环境例外处理。[RFC 9700 第 2.1.1 节](https://www.rfc-editor.org/rfc/rfc9700#section-2.1.1)建议机密客户端使用 PKCE，[第 4.8.2 节](https://www.rfc-editor.org/rfc/rfc9700#section-4.8.2)允许全局强制。[RFC 7636 第 5 节](https://www.rfc-editor.org/rfc/rfc7636#section-5)允许但不要求向后兼容。放宽会使不携带挑战的授权请求失去授权码与本次校验码的绑定。接受可选关联参数不替代这项绑定。

[Basic OP](https://openid.net/certification/connect_op_testing/) 中未发送挑战的正常授权不能完成，另有 `client_secret_post` 认证要求。保持现有策略，优先使用支持 S256 的官方模块，申请适配或等待可配置的计划。不以其他安全配置的测试替代 Basic OP。若要按登记允许无 PKCE 或扩展客户端认证方式，须另行评审授权码注入、降级和凭据暴露风险并获批准。

重新认证是单次授权请求的证明，不是门户重新登录。验证和使用都绑定同一账户、门户会话和浏览器；原会话的近期认证权限不变。客户端本地会话独立计时。按客户端发起退出规范第 2 节，仅在原设备与应用会话仍存续时接受签发不足一天的过期退出提示，保留明确确认，不放宽认证用途的有效期。

提供方开关负责初始装配，暂停和永久下线使用数据库状态。所有实例在签发事务内共享锁定同一状态行，状态转换串行，暂停与撤销会话、登记退出通知同事务完成。状态转换会等待在途签发，批量撤销的锁持有时间和退出积压需在下线窗口预留。不得通过删除密钥、配置或数据库状态模拟下线。

- Issuer 显式配置为门户来源。开发使用本机门户，自动化使用单独回环端口和临时库。预览与生产各使用经过核验的 HTTPS 门户来源、独立数据库、客户端、回调、密钥与备份。域名规划见[部署架构](../architecture/backend-deployment.md)。不假定任何新域名就绪。不得根据 Host 或代理头推导 Issuer。
- EdgeOne Makers、Nitro、回源代理和 Go 属于凭据传输边界。禁止缓存、请求正文和完整查询日志。浏览器只向门户发送 Host-only 会话 Cookie。客户端独立管理本地会话，不能访问门户 Cookie、凭据或数据库。受信任运维通道不等于后台角色。
- `users.id` 是公开稳定的 `sub`。同一 Issuer 下不同客户端可关联该账户，这是受信任应用间的隐私取舍。成员关系、管理权限、同意和应用准入互相独立。停用账户与暂停成员不同。
- 签名进程失陷、代理泄密、客户端不处理通知、缓存公钥与离线验证窗口仍是风险。撤销不等于离线 JWT 立即失效。恢复、投递失败与发布前核验见[运维说明](../architecture/oidc-operations.md)。
