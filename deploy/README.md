# Go 后端安全部署操作手册

已完成首次部署的环境，日常执行 `node deploy/scripts/deploy.mjs update -c "$APP" -m "$MIG"`。选版、审批、备份、回滚和中断处理见[后端更新与恢复](UPDATE.md)。首次安装仍需配置数据库、证书和反向代理。

本手册提供 XCA-Portal Go 认证后端与周边基础设施（PostgreSQL 18.4、私有 PKI/PQC、宝塔 Nginx 与 EdgeOne Makers）的初始化、发布、验证与回滚命令。首次真实部署的 11 步可执行清单见 [D1 首次部署操作手册](RUNBOOK-D1.md)，架构背景、供应链策略与 PQC 评估结论见 [Go 后端部署](../docs/architecture/backend-deployment.md)，后端配置说明见 [Go 后端](../docs/architecture/backend.md)。

正式门户使用 `portal.xcac.net`，由 EdgeOne Makers 同源代理至 `api.xcac.net`。`xca.shenshijun.space` 是过渡域名，正式 HTTPS 验收后再配置永久重定向。涉及实际云服务器、DNS、既有 PostgreSQL 配置、宝塔 Nginx 或真实凭据的操作，须先完成变更评审与授权。

正式 v11 至 v17 升至 v18、升级前只读核对与受控恢复、首个账户激活、全局管理员初始化及角色组授权见 [D4.2 正式环境操作手册](RUNBOOK-D4.2.md)。下列预览示例不替代正式环境的停写、备份和版本核对。`up` 会执行全部待用迁移，不能用于探测升级条件。

## 服务器受控目录规范

仓库内的 `deploy/` 仅存放无敏感信息的模板与工具，运行期密钥与证书存放在服务器仓库外目录：

| 路径 | 用途 | 权限要求 |
| --- | --- | --- |
| `/etc/xca/api-staging.env` | 预览环境运行与部署变量 | `0600`，仅部署用户可读 |
| `/etc/xca/api-staging.migrate.env` | 可选：拆分存放的 `MIGRATE_DATABASE_URL` | `0600`，仅发布阶段传入 |
| `/etc/xca/api-staging.oidc-ops.env` | OIDC 运维专用 `XCACTL_DATABASE_URL` | `0600`，仅运行 `xcactl oidc` 时传入 |
| `/etc/xca/api-staging.proxy.env` | EdgeOne Nitro 与 Nginx 共享的 `NUXT_BACKEND_PROXY_SECRET` | `0600`，不传入 Go 容器 |
| `/etc/xca/api-production.env` | 正式环境运行与部署变量 | `0600`，仅部署用户可读 |
| `/etc/xca/api-production.migrate.env` | 正式环境 `MIGRATE_DATABASE_URL` | `0600`，仅供受控部署入口读取 |
| `/etc/xca/pki/ca-private/ca.key` | 私有 CA 私钥（离线保存） | `0600`，**严禁挂载到容器** |
| `/etc/xca/pki/ca/postgres-ca.crt` | 私有 CA 公开证书（挂载至 Go 容器 `/etc/xca/certs/postgres-ca.crt:ro`） | `0644` |
| `/etc/xca/pki/postgres-tls/` | PostgreSQL 服务端证书 `server.crt`、`server.key` 与 `pg_hba.conf` | 目录 `0750`，`server.key` `0600` 属主 UID `999` |

## 1. 初始化环境与密钥

[deploy.mjs](scripts/deploy.mjs) 仅使用 Node 内置模块，兼容 Windows Docker Desktop、WSL 与 Linux。初始化具有幂等性，重复执行不会静默覆盖已有密钥、密码或配置：

```sh
# 交互式初始化 Staging（拆分迁移凭据与代理共享密钥）
node deploy/scripts/deploy.mjs init --env staging \
  --config-file /etc/xca/api-staging.env \
  --migrate-file /etc/xca/api-staging.migrate.env \
  --proxy-secret-file /etc/xca/api-staging.proxy.env \
  --ca-cert-path /etc/xca/pki/ca/postgres-ca.crt

# 非交互式自动化初始化（适合 CI 或隔离演练）
node deploy/scripts/deploy.mjs init --env staging --non-interactive \
  --config-file /etc/xca/api-staging.env \
  --migrate-file /etc/xca/api-staging.migrate.env \
  --proxy-secret-file /etc/xca/api-staging.proxy.env \
  --ca-cert-path /etc/xca/pki/ca/postgres-ca.crt \
  --trusted-proxy-cidrs 172.28.0.1/32
```

密钥轮换（显式触发，`--rotate-otp` 自动将旧版本迁入 `OTP_PREVIOUS_HMAC_KEYS` 并递增版本号）：

```sh
node deploy/scripts/deploy.mjs init --env staging --non-interactive --rotate-otp --config-file /etc/xca/api-staging.env
node deploy/scripts/deploy.mjs init --env staging --non-interactive --rotate-rate-limit --config-file /etc/xca/api-staging.env
node deploy/scripts/deploy.mjs init --env staging --non-interactive --rotate-proxy-secret --config-file /etc/xca/api-staging.env --proxy-secret-file /etc/xca/api-staging.proxy.env
```

SMTP 服务商尚未确定前，保留 `SMTP_*` 的 `CHANGE_ME` 占位，不虚构凭据；确定后填入真实服务商主机、端口（`465` 对应 `implicit` 或 `587` 对应 `starttls`）、凭据与发件地址。

## 2. 私有 PKI 与 PQC 证书管理

使用 `postgres:18.4` 内置 OpenSSL 3.5.6 生成并校验私有 CA 与数据库服务端证书（SAN 为 `DNS:postgresql_18_xca`）：

| Profile | 算法组合 | 实际安全等级 |
| --- | --- | --- |
| `ecdsa-p384`（默认） | ECDSA P-384 CA + ECDSA P-384 服务端证书 + `X25519MLKEM768` | 等级 2：混合后量子密钥交换 |
| `mldsa65-leaf` | ECDSA P-384 CA + ML-DSA-65 服务端叶证书 + `X25519MLKEM768` | 等级 2 过渡：混合密钥交换 + ML-DSA 握手认证 |
| `mldsa65-full` | ML-DSA-65 CA + ML-DSA-65 服务端叶证书 + `X25519MLKEM768` | 等级 3：Go 1.27 客户端受 `go.dev/issue/82536` 阻塞，暂作预留 |

```sh
# 幂等初始化（已有证书时不覆盖）
node deploy/scripts/deploy.mjs pki init --dir /etc/xca/pki --profile ecdsa-p384 --san postgresql_18_xca --days 90

# 服务端证书续期（自动备份旧叶证书后由既有 CA 续签）
node deploy/scripts/deploy.mjs pki renew --dir /etc/xca/pki --days 90

# PKI 备份与恢复
node deploy/scripts/deploy.mjs pki backup --dir /etc/xca/pki --out /etc/xca/backups/pki.tar.gz
node deploy/scripts/deploy.mjs pki restore --in /etc/xca/backups/pki.tar.gz --dir /etc/xca/pki --force
```

## 3. PostgreSQL 18.4 安全初始化与配置变更

1. 先执行逻辑备份并备份原有宝塔 Compose 文件（`/www/dk_project/dk_app/postgresql_18/postgresql_18_xca/docker-compose.yml`），严禁触碰原有持久化目录 `/www/dk_project/dk_app/postgresql_18/postgresql_18_xca/postgresql` 与既有 `xca` 数据库。
2. 幂等创建独立网络 `xca_net`、独立数据库 `xca_staging` 及分离的迁移角色（DDL）与运行角色（仅业务表 DML）：

```sh
node deploy/scripts/deploy.mjs pg-init \
  --config-file /etc/xca/api-staging.env \
  --migrate-file /etc/xca/api-staging.migrate.env \
  --container postgresql_18_xca-postgresql_18_xca-1 \
  --os-user postgres --admin-user "$PG_ADMIN_ROLE" --admin-database postgres \
  --backup-compose-file /www/dk_project/dk_app/postgresql_18/postgresql_18_xca/docker-compose.yml \
  --write-hba "/etc/xca/pg_hba.xca.$(date +%s).candidate.conf"
```

3. 审核 [compose.override.example.yaml](postgres/compose.override.example.yaml) 与 [pg_hba.tls.conf.example](postgres/pg_hba.tls.conf.example)。HBA 输出只写新候选文件，不覆盖或启用现用文件；共享实例须保留旧业务和管理规则，再经授权应用合并后的配置。具体核对见 [D1 操作手册](RUNBOOK-D1.md#5-创建预览数据库及独立权限角色)。

容器 OS 用户和数据库角色分别由 `--os-user` 与 `--admin-user` 指定，默认均为 `postgres`；宝塔实例的 `PG_ADMIN_ROLE` 按实例现有角色填写。初始化通过 `--admin-database` 显式连接管理数据库（默认 `postgres`）。备份与恢复也接收两个用户参数，连接目标业务数据库，不假定存在同名数据库。

## 4. 镜像发布、TLS/PQC 校验与运维

```sh
# 校验配置与 Compose 解析
node deploy/scripts/deploy.mjs config --config-file /etc/xca/api-staging.env --migrate-file /etc/xca/api-staging.migrate.env

# 构建或拉取镜像
node deploy/scripts/deploy.mjs build --tag ghcr.io/xaufe-ca/xca-portal-backend:<tag> --platform linux/amd64,linux/arm64 --push
node deploy/scripts/deploy.mjs pull --config-file /etc/xca/api-staging.env --migrate-file /etc/xca/api-staging.migrate.env

# 逻辑备份与恢复演练
node deploy/scripts/deploy.mjs backup --config-file /etc/xca/api-staging.env --migrate-file /etc/xca/api-staging.migrate.env --out /etc/xca/backups/xca_staging.dump
node deploy/scripts/deploy.mjs restore --config-file /etc/xca/api-staging.env --migrate-file /etc/xca/api-staging.migrate.env --in /etc/xca/backups/xca_staging.dump --confirm

# 启动（先执行 migrate up，失败则阻断 api；成功后等待 /readyz 变为 healthy）
node deploy/scripts/deploy.mjs up --config-file /etc/xca/api-staging.env --migrate-file /etc/xca/api-staging.migrate.env

# 在容器内直接验证实际 Go pgx TLS 1.3 与 PQC 密钥交换协商
node deploy/scripts/deploy.mjs verify-tls --config-file /etc/xca/api-staging.env --migrate-file /etc/xca/api-staging.migrate.env --require-tls13 --require-pqc-kex

# 状态、日志与普通门户账户邀请
node deploy/scripts/deploy.mjs status --config-file /etc/xca/api-staging.env --migrate-file /etc/xca/api-staging.migrate.env
node deploy/scripts/deploy.mjs logs --config-file /etc/xca/api-staging.env --migrate-file /etc/xca/api-staging.migrate.env --tail 100
node deploy/scripts/deploy.mjs xcactl --config-file /etc/xca/api-staging.env --migrate-file /etc/xca/api-staging.migrate.env -- create --allow-production --email member@example.com --login member-name --display-name Member --ttl 168h --operator shift-a --reason "Approved application"
```

`rollback --image` 仍可指定固定摘要，现与 `rollback --digest` 共用验签、迁移链比对、备份及健康检查。回滚不执行迁移、不回退数据库。停写并确认目标镜像兼容现有结构、个人资料与验证码用途、签到换码间隔、全部邀请与授权规则后才可执行，见[升级与恢复限制](RUNBOOK-D4.2.md#故障与恢复)。

## 5. 宝塔 Nginx 与 EdgeOne Makers 配置

- 宝塔 Nginx：使用 [正式 API 模板](nginx/api.xcac.net.conf.template)，过渡实例使用 [预览 API 模板](nginx/api.xca.shenshijun.space.conf.template)。站点仅通过 HTTPS 开放 `/api/v1/`，拒绝明文请求与健康探针，禁用缓存，校验并剥离共享代理密钥。`log_format` 与 `map` 放在 `http` 上下文。`__ERROR_LOG__` 只记录脱敏后的 4xx 和 5xx 请求，站点不写可能含完整请求的原始错误日志。使用状态码与 Go 安全日志排障。
- EdgeOne Makers：从仓库根选择 Nuxt SSR 构建，使用 [edgeone.json](../edgeone.json)：`nodeVersion` 固定 24.18.0（平台预装版本），`installCommand` 用锁定版本 Bun 执行 `--frozen-lockfile --linker hoisted`，`buildCommand` 为 `npm run build`（只调用已安装的 `nuxt build`，不使用 npm 安装依赖）。不要使用 `nuxt generate`、纯静态预设，或仅上传 `.output/public`；由 Makers 的 Nuxt 适配流程接收服务端构建及静态资源。本地与 CI 的标准入口是 `node .output/server/index.mjs`。
- 构建时只需 Node、Bun、锁文件与源码；有 Git 提交信息时可输出公开页脚版本，无 Git 时可选 `GITHUB_SHA`。浏览器认证无需 `NUXT_PUBLIC_*`，浏览器只访问当前门户的 `/api/v1/`。
- 服务端运行时配置见 [门户环境变量示例](../.env.example)。在 Makers 正式环境私有配置中设置 `NUXT_BACKEND_API=https://api.xcac.net`、`NUXT_BACKEND_PROXY_SECRET`（与正式 Nginx 一致）、`NUXT_SITE_NOINDEX=false`。只有确认平台覆盖访客提供的 `eo-connecting-ip` 后才设置 `NUXT_TRUST_EDGEONE_IP=true`；上线前验证真实来源与限流分桶。运行时变量不写入构建命令、客户端或构建产物。
- Passkey 验证：Go 保持 `APP_ENV=production` 与原有 HTTPS、SMTP、数据库 TLS 及代理限制。使用 [正式 Go 模板](.env.production.example)，设置 `PUBLIC_ORIGIN=https://portal.xcac.net`、`WEBAUTHN_RP_ID=portal.xcac.net`、`WEBAUTHN_RP_NAME=XCA`；管理与登录按验收范围各自设为 `true`，并在 Nitro 私有运行时设置 `NUXT_PASSKEY_QA=true`。结束后可关闭验证入口；如需停止 Passkey 认证或管理，同时关闭对应 Go 开关。两边未显式启用时默认关闭；旧域名、预览和 localhost 的凭据不会迁移至正式 RP。

## 6. OIDC 部署交接

默认将 `OIDC_ISSUER`、`OIDC_KEY_ENCRYPTION_KEY` 同时留空。启用前须获授权，在隔离副本演练备份、迁移至 v9 和恢复。预览与正式环境分别使用独立的客户端、密钥、数据库和回调地址。暂停与永久下线遵循[运维规程](../docs/architecture/oidc-operations.md)，不能直接清空运行配置。

- 在受控运行配置中将 `OIDC_ISSUER` 设为与 `PUBLIC_ORIGIN` 完全相同的 HTTPS 门户来源，不含路径、尾斜杠或默认端口。不得改为回源 API 地址。不要跨环境重定向协议、确认页或带授权参数的请求。
- `OIDC_KEY_ENCRYPTION_KEY` 使用密钥管理系统独立生成的 32 字节随机数，按标准 Base64 编码。不得复用任何当前或历史 HMAC 密钥。仅 `api` 与 `xcactl` 接收此配置。加密密钥与数据库分开备份，恢复时须匹配原 Issuer 和密钥。`rotate-key` 轮换签名密钥，不更换加密密钥。
- 由数据库管理员为每个环境单独创建无成员关系、无建库建表和角色管理权限的登录角色。按 [HBA 模板](postgres/pg_hba.tls.conf.example) 在拒绝规则前仅放行对应数据库、运维角色和实际容器子网的 `hostssl` 连接。迁移完成后在目标库执行以下预览环境授权示例。恢复不导入原授权，恢复后须重新审核并授予运维权限。

```sql
GRANT CONNECT ON DATABASE xca_staging TO xca_staging_oidc_ops;
GRANT USAGE ON SCHEMA public TO xca_staging_oidc_ops;
GRANT SELECT, INSERT, UPDATE ON public.oidc_clients, public.oidc_keys TO xca_staging_oidc_ops;
GRANT SELECT, UPDATE (state) ON public.oidc_provider TO xca_staging_oidc_ops;
GRANT SELECT (created_at, failed_at, delivered_at) ON public.oidc_outbox TO xca_staging_oidc_ops;
```

将运维角色的 `XCACTL_DATABASE_URL` 写到独立受控文件，仅在执行 `xcactl oidc` 时最后传入。与 API 使用相同数据库主机、端口和库名，连接参数仅含 `sslmode=verify-full` 与容器内 `sslrootcert` 路径。禁止借用迁移角色，禁止将运维凭据写入运行配置。

首次启用时先执行 `migrate`，再通过受控终端创建签名密钥，之后才启动 API。两个环境均按 `APP_ENV=production` 校验。以下为预览环境初始化示例，操作者和原因按实际审批填写：

```sh
node deploy/scripts/deploy.mjs xcactl \
  --config-file /etc/xca/api-staging.env \
  --migrate-file /etc/xca/api-staging.migrate.env \
  --config-file /etc/xca/api-staging.oidc-ops.env \
  -- oidc rotate-key --operator shift-a --reason "Approved issuer initialization" \
  --confirm rotate-key --allow-production
```

上线与恢复前核对以下条件：

- 停止应用和运维连接，直至恢复及权限修复成功。运行角色对 `audit_events` 只读，对 `oidc_audit` 无权限。对客户端和签名密钥表只允许读取及为行锁所需的不可变标识列更新权限，不得新增、删除或修改配置。只有触发器能写入新的退出通知。使用实际角色验证这些限制与审计追加，不用数据库属主代验。
- 将门户的 `/.well-known/openid-configuration` 和 `/.well-known/oauth-authorization-server` 交给 Nitro，分别转至 `/api/v1/oidc/` 下的同名资源。仅 `token`、`userinfo`、`revoke` 传递 `Authorization`，三者均不传 Cookie。核实代理原样返回重定向状态与 `Location`，不跟随跳转。确认 `/auth/consent` 与 `/auth/logout` 禁止缓存、发送来源地址和被嵌入。
- 在 EdgeOne、宝塔及所有日志采集处禁用协议与确认页缓存，不记录完整请求、查询参数、正文、凭据头、`Referer` 或 `Location`。核实错误页、调试、链路追踪和安全防护日志也遵守该限制。核对后通道退出目标的 HTTPS、证书、出站访问与失败重试，按 [OIDC 运维说明](../docs/architecture/oidc-operations.md) 演练恢复和应急撤销。

## GHCR 后端镜像保留

[GHCR backend retention](../.github/workflows/package-retention.yml) 每周一 03:17 UTC 在 `main` 生成只读报告，只检查 `ghcr.io/xaufe-ca/xca-portal-backend`。保留最近 10 个发布版本及最近 30 天有变动的版本；只考虑带 `sha-<12 位提交哈希>` 标签的发布，不清理无标签子清单、签名、证明和其他标签版本。

人工清理前，在仓库变量 `GHCR_PROTECTED_DIGESTS` 写入所有环境实际部署和需要回滚的完整 `sha256:…` 摘要（空格、换行或逗号分隔），逐条核对最新报告。部署按摘要固定，仅从 GHCR 版本列表无法判断实例使用了哪个摘要；无法核对所有部署及回滚摘要时，保持只读。

先在仓库 Settings → Environments 中创建 `ghcr-retention`，限制为 `main`，添加 Required reviewers 并禁止管理员绕过审批。有两位或更多维护者时，启用 Prevent self-review。确认审批规则已保存、仓库对该 GHCR 包有 Admin 访问后，再设置仓库变量 `GHCR_RETENTION_APPLY_ENABLED=true`。没有 Required reviewers 时不要启用删除。

在 Actions 中手动运行工作流，勾选 `apply`，填入报告中已复核的 `VERSION_ID@sha256:DIGEST`（每次最多 10 个），并输入 `delete reviewed backend versions`。审查者在运行详情页点击 **Review deployments**，选中 `ghcr-retention` 后点击 **Approve and deploy** 或 **Reject**。这是 GitHub 的环境审批按钮，不会部署应用。批准后，任务重新读取元数据并校验 OCI 清单及平台和证明；任何不匹配都会停止，已成功删除的版本会逐项记录。定时任务从不删除。
