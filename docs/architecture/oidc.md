# OIDC 协议与应用接入

Status: adopted

门户是身份提供方，应用是独立的服务端机密客户端。使用成熟的 OIDC 客户端库，不在浏览器中兑换授权码。先按[运维说明](oidc-operations.md)取得本环境的 Issuer、Client ID 和凭据。选型与标准见[统一身份 ADR](../adr/0003-oidc-provider.md)。

## 发现与协议端点

以受信任配置中的 Issuer 为根，读取 `/.well-known/openid-configuration`，要求返回的 `issuer` 与配置逐字相等。OAuth 元数据另见 `/.well-known/oauth-authorization-server`。应用从发现文档取得以下地址，不采信回调传入的 Issuer、密钥地址或令牌地址。

| 路径（相对 Issuer） | 方法 | 用途 |
| --- | --- | --- |
| `/api/v1/oidc/authorize` | GET 或 POST | `response_type=code`，仅 `query` 回调 |
| `/api/v1/oidc/token` | POST | `grant_type=authorization_code`，客户端用 HTTP Basic 认证 |
| `/api/v1/oidc/userinfo` | GET 或 POST | 仅 `Authorization: Bearer`，返回 JSON |
| `/api/v1/oidc/jwks` | GET | 当前与保留的 RS256 公钥 |
| `/api/v1/oidc/revoke` | POST | HTTP Basic 与 `token`，可带 `token_type_hint=access_token` |
| `/api/v1/oidc/logout` | GET 或 POST | 发起当前设备退出，用户确认后才撤销 |

协议 POST 使用 `application/x-www-form-urlencoded`，不混用查询参数，不重复字段。协议响应不套用业务 API 包装。未核实客户端或回调时只在本地报错；可信回调上的协议错误携带 `error` 和相应 `state`。客户端认证失败为 401；限流为 429，遵循 `Retry-After`；服务异常不代表用户拒绝。不要把错误描述原样插入页面或日志。

## 发起和恢复登录

1. 在应用服务端为每次登录分别随机生成 `state`、`nonce`、`code_verifier`，绑定当前浏览器、预期 Issuer、回调和短期单次事务。前两者各用至少 128 位独立随机量，推荐无填充 Base64URL。校验码用 43 至 128 个 URL 非保留字符。发送 `code_challenge=BASE64URL(SHA256(ASCII(code_verifier)))`，无填充，`code_challenge_method=S256`。
2. 浏览器前往授权端点，携带 `client_id`、原样注册的 `redirect_uri`、`response_type=code`、空格分隔的 `scope`、上述 `state`、`nonce` 和挑战参数。禁止通配符、片段、查询、相对地址或自动补全回调。所有客户端必须请求 `openid`。不支持 `offline_access`、请求对象、动态注册或其他授权模式。
3. 可选 `prompt=none` 在需要交互时返回 `login_required` 或 `consent_required`；`login` 要求重新认证，`consent` 要求重新确认，后二者可组合。`max_age` 是非负十进制秒数（最多九位），零要求重新认证。重新认证不能切换原账户。应用收到 ID Token 后也须核对 `auth_time` 和本次要求。
4. 门户根据有效 Session 决定是否进入首页终端。优先 Passkey，邮件 OTP 只由用户明确发起。确认页展示当前账户、应用及本次请求的数据。已有同意覆盖请求时可复用；扩大范围重新确认。仅运维明确核准且从未授权过的第一方客户端可以预授权，不含邮箱。拒绝返回 `access_denied`，不扩大原授权。
5. 回调页无第三方资源、不缓存、不记录查询参数。应用先验证并消费浏览器绑定的 `state`，拒绝重复、过期、错误会话、同时出现 `code` 和 `error` 的响应。应用服务端用 Basic、授权码、同一个 `redirect_uri` 和 `code_verifier` 兑换。收到回调后重定向清除查询，不把令牌放入 URL、浏览器存储或日志。

授权码模式下，提供方按 [Core 第 3.1.2.1 节](https://openid.net/specs/openid-connect-core-1_0.html#AuthRequest)接受省略 `state` 或 `nonce`。按 [RFC 6749 第 3.1 节](https://www.rfc-editor.org/rfc/rfc6749#section-3.1)，空值视为省略，重复参数即使含空值也拒绝。表单解码后，`state` 允许空格至 `~` 的 ASCII 字符，`nonce` 为不含控制字符的 UTF-8 文本，各最多 512 字节。成功和错误回调只返回收到的有效 `state`，ID Token 只包含收到的非空 `nonce`，均不裁剪或规范化。字面加号须编码为 `%2B`。提供方接受短值不改变应用的随机性与核对要求。

### 重新认证

没有会话时仍走首页终端登录。有会话且指定 `login`、`max_age=0` 或认证时间超过限制时，在授权确认页验证当前账户。`none` 不得与其他提示组合，需要验证时直接返回 `login_required`。`login consent` 与 `consent login` 都要求先验证再确认。正数时限也在确认时检查。要求无提示授权的应用不能依赖另一次请求的重新认证结果。

验证沿用 Passkey 登录开关、账户凭据、用户验证和二次认证限流。邮件恢复只发往当前账户的邮箱，与登录共用请求、冷却、投递和失败次数限制。必须使用新验证码，不能使用近期 OTP 记录。两种方法都不替换门户会话，不更新门户认证时间、管理操作的近期 OTP 或其他客户端的 `sid`。

验证结果只在原授权请求、浏览器、账户和门户会话内有效。成功后两分钟内且原请求未过期才可提交。取消、会话变化、过期、重复提交均不能签发授权码。用户可以取消后另行切换账户，不能用新会话继续原请求。新认证的时间与方法随单次授权码传递，不能用同一结果满足另一个请求。

## 令牌与资料

授权码为随机值，60 秒内单次使用。提供方锁定客户端和当前认证主体，复核账户、会话、授权、回调与 PKCE 后在同一事务消费并签发。重复成功校验同一授权码将撤销该码已签发的访问令牌。不要并发兑换或在结果未知时重发，重新发起登录。

- ID Token 有效期 5 分钟。固定 RS256，只从可信 JWKS 按 `kid` 选公钥，未知标识刷新一次，验证失败则终止。验证签名、`iss`、`aud`（本客户端）、`exp`、`iat`、`nonce`、`sub`、`auth_time` 和 `sid`。`amr` 只在有记录时给出 `otp` 或 `passkey`，不推断多因素、硬件或用户验证强度。
- Access Token 是不透明随机值，有效期 5 分钟，仅供本提供方 UserInfo 使用。用 HTTP 头传递，不能替代 Portal Session 或 ID Token。不签发 Refresh Token。应用撤销访问令牌成功或令牌未知均返回 200，不泄露其他客户端的令牌状态。
- 应用只用 `(iss, sub)` 识别账户。`sub` 来自 `users.id`，不随邮箱、登录名、成员关系改变。UserInfo 的 `sub` 必须与已验证的 ID Token 完全一致。独立生成新的本地 Session，使用 Host-only、HttpOnly、安全 Cookie；限制期限并保留到 `sid` 的映射。

| Scope | UserInfo 数据 |
| --- | --- |
| `openid` | `sub` |
| `profile` | 登录名 `preferred_username`、显示名称 `name` |
| `email` | `email`，不声明 `email_verified` |

按本次授权码的范围返回，不按历次授权并集返回。不传角色、部门、邀请、成员历史、头像、简介、认证凭据。应用自行判断准入，不能把登录成功视为成员资格或管理员权限。

## 撤销与退出

- 应用本地退出只清理本地状态；需要时另调撤销端点，不退出门户。用户在个人中心撤销某应用会结束该账户在该应用的所有提供方会话并撤销相应授权，其他应用和门户保持登录。
- 浏览器顶层导航带 `client_id`、精确注册的 `post_logout_redirect_uri` 和独立随机 `state`。必须有关联的当前门户会话。不需要把令牌交给浏览器。门户显示确认页，确认后撤销该设备关联的全部应用会话。回调只返回原样的状态值，客户端须核对浏览器绑定并单次消费。回调不表示所有应用已退出。
- 退出端点支持 GET 查询和 POST 表单传递 `id_token_hint`。优先使用无提示方式或 POST，只有退出端点允许通过查询传此提示。禁止在 URL 传访问令牌、客户端凭据或 PKCE 校验码。提供方不要求退出 `state`，非空时按授权状态值规则原样回传。浏览器跳转至不含提示的确认页，应用不得保存提示到浏览器持久存储。
- 只接受本提供方签发的五分钟 ID Token，校验 RS256、可信密钥、签发者、唯一受众与显式客户端的一致性。仅作为退出提示时，签发后不足 24 小时的过期令牌可以使用，且原账户、授权、门户会话、客户端和原 `sid` 必须仍有效。不依赖可选的 `nonce` 识别会话。跨站 POST 缺少门户 Cookie 不能直接退出；确认时复核同一设备、主体、密钥与时限。超窗或密钥失效时用上述无提示方式，不能跳过确认。
- 全设备撤销须撤销该账户全部门户会话，不把单次退出解释为全局退出。账户停用同时终止全部授权；暂停成员资格不影响认证。未注册后通道或通知失败时，外部本地 Session 可能仍有效。
- 后通道接收表单 POST 的 `logout_token`。固定 `typ=logout+jwt`、RS256，验证签名、Issuer、本客户端受众、`iat`、`exp`、`sid`、唯一 `jti` 和 `events` 中的 `http://schemas.openid.net/event/backchannel-logout` 空对象，禁止 `nonce`。按 `(iss, jti)` 防重放，保留至有效期及允许的时钟误差结束；按 `(iss, client_id, sid)` 幂等撤销，不能凭账户注销无关设备。仅在处理成功或该会话已结束后返回 200 或 204。不得依赖浏览器 Cookie。

## 门户私有接口

以下接口不是客户端协议。`/api/v1/oidc/interaction` 与 `/decision` 接受同源 JSON POST，字段为 `kind`（`authorize` 或 `logout`）、`request`，提交时另带布尔 `allow`。请求句柄在片段中，另有 5 分钟的 HttpOnly 随机 Cookie；两者仅以摘要入库。刷新重新读取服务端状态，新交互替换旧浏览器绑定。登录前不绑定用户，登录后先在同一浏览器读取并绑定新会话才能允许。允许或退出需要 `X-XCA-Expected-User`，失配、过期与重复提交返回 409，依赖错误返回 503。成功读取返回 `login`、`reauth`、`consent` 或 `logout`；决定成功仅返回提供方构造的 `redirect_uri`，没有任意返回地址。

`/api/v1/oidc/reauth/` 下的四个同源 JSON POST 均需 `request`、交互 Cookie 和 `X-XCA-Expected-User`。`passkey/options` 返回 `flow_id` 和 `publicKey`，`passkey/verify` 另传 `flow_id` 和 `credential`。`otp/request` 返回 `flow_id` 和 `retry_after_seconds`，`otp/verify` 另传 `flow_id` 和六位字符串 `code`。验证成功返回 204，重新读取交互状态。验证失败返回 400，上下文失效返回 409。不得在响应丢失后自动重发验证码或验证请求。

`/api/v1/oidc/applications` 要求有效 Session 与 `X-XCA-Expected-User`。GET 返回 `user_id` 和 `applications`，含应用标识、名称、说明、已同意范围、授权时间和存续会话数。POST 仅接受 `client_id`，撤销成功 204，无该授权 404，主体不符 401。写操作在现有跨标签页协调内进行。协议关闭时没有这些可用端点。
