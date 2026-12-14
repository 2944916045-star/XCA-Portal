# D5-Conformance：官方模块证据（2026-12-13）

本地隔离验收，不是认证提交。以套件 /api/info 和 /api/log 为准，每个模块取最后一次完整执行，保留同名早期实例。运行 ID 供比对脱敏摘录，不是公共链接。没有保存可还原凭据的原始日志、配置、请求或响应。

## 范围与配置

OpenID Foundation Conformance Suite 报告版本 5.3.5，源码 `dd82c6d92fab7251432e03aeb01686e490c3dcf1`，镜像摘要 `sha256:1681aeab62bec2dc556a6d8a10d1daa3b28354c3406d57950152ce2f4b092b4f`。本次核查的官方主分支为此提交；[发布标签 v5.3.5](https://gitlab.com/openid/conformance-suite/-/releases/release-v5.3.5) 更早，未查到更新的适配版或可为全计划启用 S256 的选项。未验证托管实例版本。参考 [OP 指南](https://openid.net/certification/connect_op_testing/)、[退出指南](https://openid.net/certification/connect_op_logout_testing/) 和 [Basic OP 要求](https://openid.net/wordpress-content/uploads/2018/06/OpenID-Connect-Conformance-Profiles.pdf)。

矩阵全行共用以上版本。Variant 默认 server_metadata=discovery、client_registration=static_client、client_auth_type=client_secret_basic、response_type=code、response_mode=default。两个独立静态机密客户端，分别精确登记套件回调。不向计划重复传入固定的 Variant。例外见下：

- B：[oidcc-basic-certification-test-plan](https://gitlab.com/openid/conformance-suite/-/blob/dd82c6d92fab7251432e03aeb01686e490c3dcf1/src/main/java/net/openid/conformance/openid/OIDCCBasicTestPlan.java)，JsclR14BGFD5O，静态登记实际列出 35 项。授权 POST 按相同计划和 Variant 使用官方 WebRunner 重测，最终计划 YpHcg3GImx1Oi。认证方式测试 server-client-secret-post 固定 client_auth_type=client_secret_post，而不是授权 POST。
- C：[oidcc-config-certification-test-plan](https://gitlab.com/openid/conformance-suite/-/blob/dd82c6d92fab7251432e03aeb01686e490c3dcf1/src/main/java/net/openid/conformance/openid/OIDCCConfigTestPlan.java)，diw0ZEsa6hzBF，仅 discovery、static_client。
- R：[oidcc-rp-initiated-logout-certification-test-plan](https://gitlab.com/openid/conformance-suite/-/blob/dd82c6d92fab7251432e03aeb01686e490c3dcf1/src/main/java/net/openid/conformance/openid/OIDCCRpInitiatedLogoutTestPlan.java)，i5DS152l5z7pc。L：[oidcc-backchannel-rp-initiated-logout-certification-test-plan](https://gitlab.com/openid/conformance-suite/-/blob/dd82c6d92fab7251432e03aeb01686e490c3dcf1/src/main/java/net/openid/conformance/openid/OIDCCBackchannelRpInitiatedLogoutTestPlan.java)，bj97TIIsqnGoq。两项发现仅 discovery、static_client、code。
- E：[oidcc-test-plan](https://gitlab.com/openid/conformance-suite/-/blob/dd82c6d92fab7251432e03aeb01686e490c3dcf1/src/main/java/net/openid/conformance/openid/OIDCCTestPlan.java)，eMALK7JF9nRNa，只选密钥轮换、回调追加查询，属补测而非认证计划。没有借用动态登记、Implicit、FAPI 等不同前提的测试结果。

## 正向证据 P

首个完成实例 dRuxVEmZYCJJjX4 与回调错误说明修正后的 wgu4JAsZpFkLiF1 均为 FINISHED / PASSED，各 46 条 SUCCESS。隔离 TLS、真实 Go、PostgreSQL、Nuxt、Mailpit 和 Chromium；前者通过后才扩测。官方日志顺序如下：

1. GetDynamicServerConfiguration、FetchServerKeys 均为 GET 200，ValidateJwksStructure、GetStaticClientConfiguration、EnsureServerConfigurationSupportsClientSecretBasic 成功。JWKS 在授权之前取得。
2. 未修改的授权请求含 43 字符 S256 挑战及各 10 字符的 state、nonce。隔离邀请账户从门户选择邀请，发送邮件 202，输入真实验证码并验证 200，在授权页明确同意，decision 200。CheckStateInAuthorizationResponse 和 ExtractAuthorizationCodeFromAuthorizationResponse 成功。
3. AddBasicAuthClientSecretToRequest 成功，AddCodeVerifierToTokenEndpointRequest 事件含 128 字符 verifier。CallTokenEndpointAndReturnFullResponse 记录 POST /api/v1/oidc/token 和 200 OK，CheckTokenEndpointHttpStatus200 成功；两次通过后数据库共两条已消费授权码。未将 verifier 事件本身算作成功断言。
4. ValidateIdToken、ValidateIdTokenStandardClaims、ValidateIdTokenNonce、ValidateIdTokenSignature、CheckForSubjectInIdToken 成功，随后 CallProtectedResource 的 GET /api/v1/oidc/userinfo 返回 200。独立轮换模块在 CONFIGURED 后实际轮换再开始，从 1 把增至 2 把公钥，22 条 SUCCESS；该模块不验证新密钥签发。

## 首个断言与适用性

- K：CheckIfAuthorizationEndpointError。36 项得到 invalid_request；初始授权无 code_challenge，强制 S256 在授权前拒绝。N：同样未带 PKCE，prompt=none 收到 invalid_request 而非交互错误，CheckErrorFromAuthorizationEndpointIsOneThatRequiredAUserInterface 失败。37 项均未到各自后续断言，不能排除后续其他差异。[默认请求](https://gitlab.com/openid/conformance-suite/-/blob/dd82c6d92fab7251432e03aeb01686e490c3dcf1/src/main/java/net/openid/conformance/openid/AbstractOIDCCServerTest.java#L513-545)与[专用 S256 请求](https://gitlab.com/openid/conformance-suite/-/blob/dd82c6d92fab7251432e03aeb01686e490c3dcf1/src/main/java/net/openid/conformance/openid/OIDCCEnsureRequestWithValidPkceSucceeds.java#L15-28)不同；[退出基类](https://gitlab.com/openid/conformance-suite/-/blob/dd82c6d92fab7251432e03aeb01686e490c3dcf1/src/main/java/net/openid/conformance/openid/AbstractOIDCCRpInitiatedLogout.java#L35-100)也先发普通授权。10 个 RP 和 1 个后通道流程均未发起实际退出。保留 [RFC 9700 §4.8.2](https://www.rfc-editor.org/rfc/rfc9700#section-4.8.2) 允许的强制策略，未修改请求、断言或按来源放行。后续覆盖 BLOCKED，不改 FAILED。
- C：GetStaticClientConfiguration。计划[单独选取 POST 客户端](https://gitlab.com/openid/conformance-suite/-/blob/dd82c6d92fab7251432e03aeb01686e490c3dcf1/src/main/java/net/openid/conformance/openid/OIDCCServerTestClientSecretPost.java)，本期仅支持 Basic，缺少这样的真实登记，尚未发送授权请求。完整 Basic 认证存在能力缺口，不能复用 Basic 凭据冒充或改列不适用。
- U：ExpectRedirectUriErrorPage。分别检查未登记地址、请求对象携带回调、回调追加查询：三次均为本地 HTTP 400、无 Location、无回调，页面显示 invalid_request 和 Invalid redirect_uri，不反射地址。分别向官方占位上传实际浏览器截图，三条日志均含 img，三张 PNG 的 SHA-256 均为 `9bb90794972e7f907f9901e217ee61568b756a713d5121c1e786bfa00cbb8e2b`。仍为 REVIEW，未获官方审核。
- S：发现未声明 address、phone，套件自动跳过对应及组合 scope。J：不支持请求对象，可信回调收到 request_not_supported，[套件自动跳过](https://gitlab.com/openid/conformance-suite/-/blob/dd82c6d92fab7251432e03aeb01686e490c3dcf1/src/main/java/net/openid/conformance/openid/AbstractOIDCCRequestObjectServerTest.java#L37-44)。无失败断言，均非通过。没有把失败改列 NOT APPLICABLE。Core 指 OIDC Core 1.0；RP、BC 分别指 RP-Initiated Logout 1.0、Back-Channel Logout 1.0。

## 最终复测矩阵

D5-Fix 独立模块基线 5 PASS / 40 FAIL / 3 REVIEW / 3 SKIPPED；本次按计划分组 6 PASS / 38 FAIL / 3 REVIEW / 4 SKIPPED。有效 PKCE 转为通过，未签名请求对象转为自动跳过。旧记录未保留逐次运行 ID，不能为其补造原始断言。本次保留 result 和 status 两列语义：INTERRUPTED / FAILED 是失败，不是跳过。

| 计划 | 官方模块 | 适用性与依据 | status / result | 首因或证据 | 实例 |
| --- | --- | --- | --- | --- | --- |
| B | `oidcc-server` | 适用 · Core §3.1.2 | INTERRUPTED / FAILED | K | `lPBWGWAMs4IqibX` |
| B | `oidcc-response-type-missing` | 适用 · Core §3.1.2.1 | FINISHED / PASSED | 缺少响应类型 | `sJUFaXzC8jKV6Uw` |
| B | `oidcc-userinfo-get` | 适用 · Core §5.3 | INTERRUPTED / FAILED | K | `HCx44RqUlH6JKJc` |
| B | `oidcc-userinfo-post-header` | 适用 · Core §5.3 | INTERRUPTED / FAILED | K | `xj1Vheo53qpL3Zs` |
| B | `oidcc-userinfo-post-body` | 计划内，未实现 · RFC 6750 §2.2 | INTERRUPTED / FAILED | K → 仅 Header | `ujBLLvD6qGNJWiz` |
| B | `oidcc-ensure-request-without-nonce-succeeds-for-code-flow` | 适用 · Core §3.1.2 | INTERRUPTED / FAILED | K | `cLYvblf5oYX5OLQ` |
| B | `oidcc-scope-profile` | 适用 · Core §5.4 | INTERRUPTED / FAILED | K | `q2BVgZgUZD7raQn` |
| B | `oidcc-scope-email` | 适用 · Core §5.4 | INTERRUPTED / FAILED | K | `wR1zfqEpuR106rp` |
| B | `oidcc-scope-address` | 条件未满足 · Core §5.4 | FINISHED / SKIPPED | S | `wqYioC4MEquOxXE` |
| B | `oidcc-scope-phone` | 条件未满足 · Core §5.4 | FINISHED / SKIPPED | S | `nCV2wcXZwBtgfht` |
| B | `oidcc-scope-all` | 条件未满足 · Core §5.4 | FINISHED / SKIPPED | S | `MpUo2a8F2fu4Osd` |
| B | `oidcc-alternate-happy-flow` | 适用 · Core §3.1.2 | INTERRUPTED / FAILED | K | `KIUf8BVdj9musXK` |
| B | `oidcc-display-page` | 适用 · Core §3.1.2 | INTERRUPTED / FAILED | K | `QheIV883AovJpvt` |
| B | `oidcc-display-popup` | 适用 · Core §3.1.2 | INTERRUPTED / FAILED | K | `mIAaFgbrXQX9x0h` |
| B | `oidcc-prompt-login` | 适用 · Core §3.1.2 | INTERRUPTED / FAILED | K | `w6EVtNpZiucqyea` |
| B | `oidcc-prompt-none-not-logged-in` | 适用 · Core §3.1.2.6 | FINISHED / FAILED | N | `GU4r5Gim19UIa56` |
| B | `oidcc-prompt-none-logged-in` | 适用 · Core §3.1.2 | INTERRUPTED / FAILED | K | `TaKYSfjSQAF20IA` |
| B | `oidcc-max-age-1` | 适用 · Core §3.1.2 | INTERRUPTED / FAILED | K | `zVfh3FiVForXTWe` |
| B | `oidcc-max-age-10000` | 适用 · Core §3.1.2 | INTERRUPTED / FAILED | K | `K2dFV7R8nw99xrG` |
| B | `oidcc-ensure-request-with-unknown-parameter-succeeds` | 适用 · Core §3.1.2 | INTERRUPTED / FAILED | K | `MOrIIPtOHQI8M8b` |
| B | `oidcc-id-token-hint` | 适用 · Core §3.1.2 | INTERRUPTED / FAILED | K | `rQylempufM6aQpO` |
| B | `oidcc-login-hint` | 适用 · Core §3.1.2 | INTERRUPTED / FAILED | K | `Nf8vnKj5TMcX2cA` |
| B | `oidcc-ui-locales` | 适用 · Core §3.1.2 | INTERRUPTED / FAILED | K | `1hB0ciT4hpY8IHW` |
| B | `oidcc-claims-locales` | 适用 · Core §3.1.2 | INTERRUPTED / FAILED | K | `1LXe26YwPvkwvnw` |
| B | `oidcc-ensure-request-with-acr-values-succeeds` | 适用 · Core §3.1.2 | INTERRUPTED / FAILED | K | `8tDbSdTMXYGt7pO` |
| B | `oidcc-codereuse` | 适用 · RFC 6749 §4.1.2 | INTERRUPTED / FAILED | K | `cTre22NDdhelGdB` |
| B | `oidcc-codereuse-30seconds` | 适用 · RFC 6749 §4.1.2 | INTERRUPTED / FAILED | K | `TqQOWDmIbgUVlZm` |
| B | `oidcc-ensure-registered-redirect-uri` | 适用 · Core §3.1.2.1 | FINISHED / REVIEW | U | `kAs06OfvrXiyumZ` |
| B | `oidcc-ensure-post-request-succeeds` | 适用 · Core §3.1.2 | INTERRUPTED / FAILED | K | `OtmdNZhDRWJ0KCw` |
| B | `oidcc-server-client-secret-post` | 认证要求 · Basic §3.1 | INTERRUPTED / FAILED | C | `kYj0yKkZ0RrgC7u` |
| B | `oidcc-unsigned-request-object-supported-correctly-or-rejected-as-unsupported` | 适用拒绝路径 · Core §6.1 | FINISHED / SKIPPED | J | `syyDkfIPd2vsoFL` |
| B | `oidcc-claims-essential` | 适用 · Core §5.5 | INTERRUPTED / FAILED | K | `q3OSerW7gz7AFNg` |
| B | `oidcc-ensure-request-object-with-redirect-uri` | 适用 · Core §3.1.2.1 | FINISHED / REVIEW | U | `NDh840rrKTVoNIj` |
| B | `oidcc-refresh-token` | 计划内，未实现 · Core §12 | INTERRUPTED / FAILED | K → 不签发刷新令牌 | `jHYHpdaDzMlUi6k` |
| B | `oidcc-ensure-request-with-valid-pkce-succeeds` | 适用 · RFC 7636 §4 | FINISHED / PASSED | P | `wgu4JAsZpFkLiF1` |
| C | `oidcc-discovery-endpoint-verification` | 适用 · Discovery §4 | FINISHED / PASSED | 发现 | `LDdEpNJzdSEz9WN` |
| R | `oidcc-rp-initiated-logout-discovery-endpoint-verification` | 适用 · RP §2.1 | FINISHED / PASSED | 发现 | `bkjaWGXDIkCul6b` |
| R | `oidcc-rp-initiated-logout` | 适用 · RP §2 | INTERRUPTED / FAILED | K → 退出未达 | `4LXLYbT3TVKx3Jc` |
| R | `oidcc-rp-initiated-logout-bad-post-logout-redirect-uri` | 适用 · RP §2 | INTERRUPTED / FAILED | K → 退出未达 | `nh07tMy8REotkBv` |
| R | `oidcc-rp-initiated-logout-modified-id-token-hint` | 适用 · RP §2 | INTERRUPTED / FAILED | K → 退出未达 | `UQmm25mZtHahmuz` |
| R | `oidcc-rp-initiated-logout-no-id-token-hint` | 适用 · RP §2 | INTERRUPTED / FAILED | K → 退出未达 | `vlvrobKNJUaaCgc` |
| R | `oidcc-rp-initiated-logout-no-params` | 适用 · RP §2 | INTERRUPTED / FAILED | K → 退出未达 | `yCJxmWzHncxMmPZ` |
| R | `oidcc-rp-initiated-logout-no-post-logout-redirect-uri` | 适用 · RP §2 | INTERRUPTED / FAILED | K → 退出未达 | `Q3DHTX7uMsWgeXZ` |
| R | `oidcc-rp-initiated-logout-no-state` | 适用 · RP §2 | INTERRUPTED / FAILED | K → 退出未达 | `C4P6RysrLF7msCO` |
| R | `oidcc-rp-initiated-logout-only-state` | 适用 · RP §2 | INTERRUPTED / FAILED | K → 退出未达 | `arkkAyL6vExjYSD` |
| R | `oidcc-rp-initiated-logout-query-added-to-post-logout-redirect-uri` | 适用 · RP §2 | INTERRUPTED / FAILED | K → 退出未达 | `xDa5WU0WWrNFI96` |
| R | `oidcc-rp-initiated-logout-bad-id-token-hint` | 适用 · RP §2 | INTERRUPTED / FAILED | K → 退出未达 | `OlXpcY28LIrMnGJ` |
| L | `oidcc-backchannel-logout-discovery-endpoint-verification` | 适用 · BC §2.1 | FINISHED / PASSED | 发现 | `83zKFjnHwBL8DUP` |
| L | `oidcc-backchannel-rp-initiated-logout` | 适用 · BC §2 | INTERRUPTED / FAILED | K → 退出未达 | `YstuQ2h74iD9h6s` |
| E | `oidcc-server-rotate-keys` | 适用 · Core §10.1.1 | FINISHED / PASSED | 轮换 | `MdmaODCztaCPLgs` |
| E | `oidcc-redirect-uri-query-added` | 适用 · Core §3.1.2.1 | FINISHED / REVIEW | U | `SbGdZ7E0VCXiQ3L` |

## 同名早期实例（不重复计数）

首次正向尝试在回调脚本完成之前关闭浏览器；重新用独立邀请账户并等待套件完成。首次未登记回调通用错误缺少字段说明，补充固定说明后再次上传。短时密集执行触发 429，保留限流，分组重测。授权 POST 的页面操作和空任务 WebRunner（HYQ81wevpXUs7）曾未及时完成回调；独立 WebRunner 及最终计划内使用官方等待回调命令均取得相同失败。WARNING 不计作通过。

| 模块 | 实例 | status / result | 断言或事件 |
| --- | --- | --- | --- |
| oidcc-ui-locales | `059dKsaVkWo6mQ5` | INTERRUPTED / FAILED | FetchServerKeys，HTTP 429 |
| oidcc-claims-locales | `GqtwZ68K3IoN1Yi` | INTERRUPTED / FAILED | GetDynamicServerConfiguration，HTTP 429 |
| oidcc-ensure-request-with-acr-values-succeeds | `eysSpFZiQi0HoiC` | INTERRUPTED / FAILED | GetDynamicServerConfiguration，HTTP 429 |
| oidcc-ensure-registered-redirect-uri | `nN30W9P8nYNJ7LC` | FINISHED / REVIEW | ExpectRedirectUriErrorPage |
| oidcc-ensure-post-request-succeeds | `yUaED3M4h3hE4Sa` | INTERRUPTED / null | 未产生最终判定 |
| oidcc-ensure-post-request-succeeds | `5PblxVIviI0B216` | FINISHED / WARNING | ExpectRedirectUriHasBeenCalled |
| oidcc-ensure-post-request-succeeds | `T0qVdXpPHx9RGEx` | INTERRUPTED / FAILED | CheckIfAuthorizationEndpointError |
| oidcc-ensure-post-request-succeeds | `Nm5KuNDKbYtS81J` | FINISHED / WARNING | ExpectRedirectUriHasBeenCalled |
| oidcc-claims-essential | `p3WMJKN4TCBW7My` | INTERRUPTED / FAILED | FetchServerKeys，HTTP 429 |
| oidcc-ensure-request-with-valid-pkce-succeeds | `Cl2hDjMK7acywy1` | INTERRUPTED / null | 未产生最终判定 |
| oidcc-ensure-request-with-valid-pkce-succeeds | `dRuxVEmZYCJJjX4` | FINISHED / PASSED | Token HTTP 200 |
