# D1 首次部署操作手册（Staging）

本手册面向 XCA-Portal 首次真实服务器部署（预览环境 `xca.shenshijun.space`），严格遵循最小权限、不可变镜像摘要、PostgreSQL TLS 1.3 + `X25519MLKEM768` 与不破坏既有宝塔数据的边界。命令默认在腾讯云 Ubuntu 26.04 LTS（`x86_64`）以具备 Docker 与 `/etc/xca` 权限的受控运维账号执行。

> 第 1–9 步以过渡期 Staging 为例。D1-10F5 的真实 HTTPS Passkey 验收必须使用 `portal.xcac.net` / `api.xcac.net`，按正式模板使用独立数据库、凭据、端口与 API 站点，不把正式域名绑到旧预览实例。涉及实际服务器、DNS 与 Makers 部署操作前，须先取得变更授权。

## 1. 检查服务器资源、工具链、端口与 Docker 网络

```sh
uname -m && lsb_release -ds && free -h && df -h / /www /etc
docker version && docker compose version && node -v
ss -tulnp | grep -E ':(80|443|8080|8081|35432|5432)\b' || true
docker ps --format 'table {{.Names}}\t{{.Image}}\t{{.Ports}}\t{{.Networks}}'
docker network ls
```

- 预期输出：`x86_64`、Docker Engine 含 Compose v2、Node.js >= 22；`127.0.0.1:8081` 未被占用；确认 `postgresql_18_xca-postgresql_18_xca-1` 当前位于 `baota_net`，记录现有端口映射（预期 `0.0.0.0:35432->5432/tcp`）。
- 失败处理：若 `127.0.0.1:8081` 已被占用，立即中止并查明进程，不终止无关服务或擅改端口。

## 2. 验证 GHCR 镜像拉取、Digest、签名及目标架构

从 GitHub Actions `backend-image-publish` 产物 `ghcr-release.json` 获取不可变摘要 `IMAGE_REF="ghcr.io/xaufe-ca/xca-portal-backend@sha256:<digest>"`：

```sh
export IMAGE_REF="ghcr.io/xaufe-ca/xca-portal-backend@sha256:<digest>"

# 如镜像仓库为私有，先使用最小只读 read:packages PAT 登录 GHCR
# echo "$GHCR_READ_TOKEN" | docker login ghcr.io -u <github-user> --password-stdin

# 校验无密钥 Sigstore Cosign 签名与 GitHub OIDC 发布来源
cosign verify \
  --certificate-identity-regexp '^https://github\.com/XAUFE-CA/XCA-Portal/\.github/workflows/quality\.yml@refs/heads/main$' \
  --certificate-oidc-issuer 'https://token.actions.githubusercontent.com' \
  "$IMAGE_REF"

# 校验 GitHub SLSA 构建来源证明，受管更新要求安装 gh 并通过此项验证
gh attestation verify "oci://${IMAGE_REF}" --repo XAUFE-CA/XCA-Portal

# 拉取并确认目标架构与非 root 用户
docker pull --platform linux/amd64 "$IMAGE_REF"
docker image inspect "$IMAGE_REF" --format 'arch={{.Architecture}} user={{.Config.User}} digest={{index .RepoDigests 0}}'
```

- 预期输出：`cosign verify` 通过；`arch=amd64 user=65532:65532` 且摘要与 `IMAGE_REF` 完全一致。
- 失败处理：签名校验失败、架构不符或摘要不匹配时立即停止部署，禁止回退到 `:latest` 或跳过校验。

## 3. 初始化部署配置、密钥与 PKI

在服务器拉取仓库代码至受控目录（例如 `/opt/xca-portal`），创建仓库外 `/etc/xca` 受控目录：

```sh
sudo install -d -m 0700 -o "$USER" -g "$USER" /etc/xca /etc/xca/backups
cd /opt/xca-portal

# 生成离线私有 CA 与 PostgreSQL 服务端证书（默认等级 2：ecdsa-p384 + X25519MLKEM768）
node deploy/scripts/deploy.mjs pki init \
  --dir /etc/xca/pki \
  --profile ecdsa-p384 \
  --san postgresql_18_xca \
  --days 90

# 确保 PostgreSQL 容器 UID 999 可只读访问 server.key，且 ca.key 严格留在离线目录
sudo chown 999:999 /etc/xca/pki/postgres-tls/server.key
sudo chmod 0600 /etc/xca/pki/postgres-tls/server.key /etc/xca/pki/ca-private/ca.key
sudo chmod 0644 /etc/xca/pki/ca/postgres-ca.crt /etc/xca/pki/postgres-tls/server.crt

# 备份初始 PKI（含 SHA-256 校验文件，权限 0600）
node deploy/scripts/deploy.mjs pki backup --dir /etc/xca/pki --out /etc/xca/backups/pki-initial.tar.gz

# 交互式初始化 Staging 环境（SMTP 密码输入无回显；服务商未定前留空保留占位）
node deploy/scripts/deploy.mjs init --env staging \
  --config-file /etc/xca/api-staging.env \
  --migrate-file /etc/xca/api-staging.migrate.env \
  --proxy-secret-file /etc/xca/api-staging.proxy.env \
  --ca-cert-path /etc/xca/pki/ca/postgres-ca.crt \
  --image "$IMAGE_REF"
```

- 预期输出：生成 `/etc/xca/api-staging.env`、`api-staging.migrate.env`、`api-staging.proxy.env`（全部 `0600`）与 `/etc/xca/pki/` 证书材料；重复执行不覆盖已有密钥。
- 恢复边界：`ca-private/ca.key` 严禁挂载至任何容器；若需回退 PKI，使用 `pki restore --in /etc/xca/backups/pki-initial.tar.gz --dir /etc/xca/pki --force`。

## 4. 备份并配置现有 PostgreSQL

变更既有 PostgreSQL 18.4 前，完整备份原有 Compose 配置并确认既有 `xca` 数据库与数据目录无损：

```sh
PG_DIR="/www/dk_project/dk_app/postgresql_18/postgresql_18_xca"
PG_CONTAINER="postgresql_18_xca-postgresql_18_xca-1"
PG_OS_USER=postgres
PG_ADMIN_ROLE='<实例现有数据库管理角色>'
PG_ADMIN_DATABASE=postgres

# 核对既有数据库列表与 TLS 当前状态
docker exec -u "$PG_OS_USER" "$PG_CONTAINER" psql -X -U "$PG_ADMIN_ROLE" \
  -d "$PG_ADMIN_DATABASE" -c '\l' -c 'SHOW ssl;'

# 对既有 xca 数据库做只读逻辑备份，绝不修改原数据目录
docker exec -u "$PG_OS_USER" "$PG_CONTAINER" pg_dump -U "$PG_ADMIN_ROLE" \
  -Fc -d xca > /etc/xca/backups/legacy-xca-pre-d1.dump
chmod 0600 /etc/xca/backups/legacy-xca-pre-d1.dump
sha256sum /etc/xca/backups/legacy-xca-pre-d1.dump > /etc/xca/backups/legacy-xca-pre-d1.dump.sha256

# 复制覆盖模板并核对服务名与路径（不触碰原有 postgresql 数据卷目录）
cp /opt/xca-portal/deploy/postgres/compose.override.example.yaml /etc/xca/postgres-override.yaml
```

- 预期输出：原 `xca` 数据库备份非空且有 `.sha256`；`/www/dk_project/dk_app/postgresql_18/postgresql_18_xca/postgresql` 原封不动。
- 宝塔兼容：容器操作系统用户通常为 `postgres`，实例可能没有同名数据库角色。按现有实例填写三项参数；不要因此创建额外超级用户或将本地认证改为 `trust`。
- 恢复边界：若后续 PostgreSQL 启动异常，直接用备份的原 `docker-compose.yml`（不带 `-f /etc/xca/postgres-override.yaml`）执行 `docker compose up -d` 即可恢复原配置，数据卷不受影响。

## 5. 创建预览数据库及独立权限角色

```sh
cd /opt/xca-portal
node deploy/scripts/deploy.mjs pg-init \
  --config-file /etc/xca/api-staging.env \
  --migrate-file /etc/xca/api-staging.migrate.env \
  --container "$PG_CONTAINER" --os-user "$PG_OS_USER" \
  --admin-user "$PG_ADMIN_ROLE" --admin-database "$PG_ADMIN_DATABASE" \
  --backup-compose-file /www/dk_project/dk_app/postgresql_18/postgresql_18_xca/docker-compose.yml \
  --write-hba "/etc/xca/pg_hba.xca.$(date +%s).candidate.conf"
```

- 预期输出：创建专用网络 `xca_net`、独立数据库 `xca_staging`、`xca_staging_migrator`（DDL 属主）、`xca_staging_app`（仅业务表 DML，无 `schema_migrations` 权限），并生成收敛到 `xca_net` 精确子网的 HBA 候选文件。命令不会覆盖已有文件、启用 HBA 或重载数据库。
- 共享实例先用 `SHOW hba_file`、`SHOW ident_file` 确认实际路径并备份。按 PostgreSQL 首条匹配的顺序合入 XCA 条目，保留既有管理访问和 `baota_net` 旧业务规则；不能整份替换，也不要把放行条目放到拒绝兜底之后。若使用不同身份的 `peer` 管理连接，先核对现有 `pg_ident.conf` 的精确映射；候选中的 `xca_container_admin` 映射不会自动安装。经授权后把已合并并审核的文件放入覆盖模板所指路径，再执行第 6 步。已配置 TLS/PQC 的 Staging 不因升级应用镜像而重跑此步骤。

## 6. 配置 TLS/PQC 与数据库网络隔离

```sh
# 查出 xca_net 网桥网关，写入 api-staging.env 的 TRUSTED_PROXY_CIDRS（精确 /32）
XCA_GW="$(docker network inspect xca_net --format '{{(index .IPAM.Config 0).Gateway}}')"
echo "xca_net gateway: ${XCA_GW}/32"

# 应用 PostgreSQL TLS 1.3 + X25519MLKEM768 + 去公网端口覆盖配置
cd /www/dk_project/dk_app/postgresql_18/postgresql_18_xca
docker compose -f docker-compose.yml -f /etc/xca/postgres-override.yaml config --quiet
docker compose -f docker-compose.yml -f /etc/xca/postgres-override.yaml up -d

# 确认公网 35432 映射已消失、TLS 1.3 与 X25519MLKEM768 生效、既有 xca 库仍在
ss -tulnp | grep ':35432\b' || echo "OK: 35432 not exposed"
docker exec -u "$PG_OS_USER" "$PG_CONTAINER" psql -X -U "$PG_ADMIN_ROLE" -d "$PG_ADMIN_DATABASE" \
  -c "SHOW ssl; SHOW ssl_min_protocol_version; SHOW ssl_groups;" -c '\l'
```

- 预期输出：`ssl=on`、`ssl_min_protocol_version=TLSv1.3`、`ssl_groups=X25519MLKEM768`、`35432` 不再监听公网，原 `xca` 与新 `xca_staging` 均正常列出。
- 更新 `/etc/xca/api-staging.env` 中的 `TRUSTED_PROXY_CIDRS=<宿主机 Nginx 出口网关 IP>/32`（可用 `docker network inspect xca_net` 网关确认，并经第 11 步实测校准）。

## 7. 配置 SMTP 服务及真实邮件投递

Staging 已完成真实邮件投递验收。新建环境时，在 `/etc/xca/api-staging.env` 填写实际服务商参数，使用远端 TLS SMTP：

- `MAIL_TRANSPORT=smtp`
- `SMTP_HOST=<服务商真实 SMTP 主机>`
- `SMTP_PORT=465`（`SMTP_TLS_MODE=implicit`）或 `587`（`SMTP_TLS_MODE=starttls`）
- `SMTP_TIMEOUT=15s`（可选，允许 1 至 60 整秒）。只限制从 DNS 解析到 SMTP 服务确认收件的耗时，与 HTTP 和数据库的 `DEPENDENCY_TIMEOUT` 分开。
- `SMTP_USERNAME=<真实发件账号>`
- `SMTP_PASSWORD=<真实发件授权码 / 密码>`（推荐再次执行 `deploy.mjs init --env staging --config-file /etc/xca/api-staging.env` 通过无回显交互写入）
- `MAIL_FROM=<与发件域 SPF/DKIM/DMARC 对齐的发件地址>`

核对云服务器安全组已放行出站 TCP `465` / `587` 端口，并在第 11 步通过真实邀请与 OTP 发送验证实际投递。
邮件确认写库使用独立的依赖超时，投递不自动重试。诊断日志只记录失败阶段和原因分类，不包含邮件内容或 SMTP 原始响应。

## 8. 执行数据库迁移并启动 Go API 容器

```sh
cd /opt/xca-portal

# 1. 校验结构化环境配置与 Compose 解析（自动剥离宿主机环境变量覆盖）
node deploy/scripts/deploy.mjs config \
  --config-file /etc/xca/api-staging.env \
  --migrate-file /etc/xca/api-staging.migrate.env \
  --require-digest

# 2. 在容器内验证真实 pgx TLS 1.3 + X25519MLKEM768 + verify-full 握手
node deploy/scripts/deploy.mjs verify-tls \
  --config-file /etc/xca/api-staging.env \
  --migrate-file /etc/xca/api-staging.migrate.env \
  --require-tls13 --require-pqc-kex

# 3. 迁移前对空库/既有库做逻辑备份（带完整性与 SHA-256 校验）
node deploy/scripts/deploy.mjs backup \
  --config-file /etc/xca/api-staging.env \
  --migrate-file /etc/xca/api-staging.migrate.env \
  --container "$PG_CONTAINER" --os-user "$PG_OS_USER" --admin-user "$PG_ADMIN_ROLE" \
  --out /etc/xca/backups/xca_staging-pre-d1.dump

# 4. 启动服务（migrate 成功退出后才启动 api，并等待 /readyz healthy）
node deploy/scripts/deploy.mjs up \
  --config-file /etc/xca/api-staging.env \
  --migrate-file /etc/xca/api-staging.migrate.env \
  --require-digest

# 5. 检查本机回环健康状态与进程日志
node deploy/scripts/deploy.mjs status --config-file /etc/xca/api-staging.env --migrate-file /etc/xca/api-staging.migrate.env
curl -sf http://127.0.0.1:8081/healthz && curl -sf http://127.0.0.1:8081/readyz
```

- 预期输出：`verify-tls` 输出 `"pqc_level": "level_2_hybrid_kex"`；`migrate` 退出码 `0`；`api` 容器 `healthy`；`/healthz` 与 `/readyz` 返回 `200`。
- 失败处理：若 `migrate` 失败，Compose 阻断新 `api` 启动。保持停写，检查迁移输出、权限和数据库状态，禁止跳过迁移直接启动。`rollback` 不是数据库回退，不得让旧版程序处理成员邀请，见 [升级与恢复限制](RUNBOOK-D4.2.md#故障与恢复)。

## 9. 配置宝塔 Nginx、DNS 与 HTTPS

1. 为 `api.xca.shenshijun.space` 配置指向腾讯云服务器的 DNS A 记录，并通过宝塔面板申请有效公网 HTTPS 证书（Let's Encrypt）。
2. 复制 `/opt/xca-portal/deploy/nginx/api.xca.shenshijun.space.conf.template` 到宝塔独立站点配置，替换：
   - `__TLS_CERT_PATH__`、`__TLS_KEY_PATH__`
   - `__XCA_PROXY_SECRET__`（取自 `/etc/xca/api-staging.proxy.env` 的 `NUXT_BACKEND_PROXY_SECRET`）
   - `__ACCESS_LOG__`、`__ERROR_LOG__`
3. 校验并平滑重载 Nginx：

```sh
nginx -t && nginx -s reload
```

- 预期输出：未携带共享密钥直连 `https://api.xca.shenshijun.space/api/v1/auth/session` 返回 `403`；访问 `/healthz` 或 `/readyz` 返回 `404`；响应带 `X-Robots-Tag: noindex, nofollow, noarchive`。

## 10. 部署 EdgeOne Makers 前端

按 [SSR 部署与环境变量](README.md#5-宝塔-nginx-与-edgeone-makers-配置)配置正式门户。部署时确认构建命令为 `npm run build`（`nuxt build`）而不是 `npm run generate`，且静态资源与 Nitro 服务端函数同时发布。禁止将预览或 Go 服务的私有凭据写入浏览器配置。

先由 GHCR 摘要发布包含 Passkey 能力接口的 Go 镜像，再部署兼容该接口的门户。验证能力接口结果与 Go 开关一致。初次接入可先关闭验证页，完成 OTP 与代理检查后，显式开放需要验证的管理、登录开关及验证页；真实验收结束后按上线决策关闭验证页或回退相关 Go 开关。

## D1-12：升级现有 Staging

已使用签名摘要、数据库结构与当前镜像一致的环境，优先按[后端更新与恢复](UPDATE.md)执行 `plan` 和 `update`。下面的分步命令用于首次接入或维护窗口内的人工演练，不能与受管更新并行。

沿用第 8 节的配置校验、备份、TLS 检查和健康检查，不重复初始化 PostgreSQL 或修改生效的 HBA。只选择可验证的新后端镜像摘要，保留既有来源、RP ID、密钥和证书。`up` 会执行全部待用迁移。升级到 v12 前先停写、备份并核对有效全局管理员，按 [正式环境操作手册](RUNBOOK-D4.2.md) 的版本限制处理旧分配，再迁移并切换同版服务和门户。预览环境只使用预览配置。

用已授权的测试账号检查双标签页、Passkey 登录、主动邮件回退和最后一把 Passkey 的邮箱恢复。分别核定 `OTP_DAILY_REQUEST_BUDGET`（默认 3000 次申请／UTC 日）、`OTP_DAILY_MAIL_BUDGET`（默认 100 次投递预占／UTC 日）和 `OTP_MONTHLY_MAIL_BUDGET`（默认 3000 次／UTC 月）。这些上限只记录门户自身的投递预占；月中升级时按服务商剩余额度设置月上限，不能假设旧用量为零。升级当天保守计入旧版日申请计数，不在同一数据库并行运行新旧发送进程。维持限流，检查汇总日志与警告，不批量发信验收。按下节检查实时代理、Cookie、缓存和数据库角色；未确认之前不得把本地验证等同于在线通过。

## 11. 完成真实环境安全、认证及功能验收

按序核对以下真实验收项（任何一项失败均不得宣布上线）：

1. **SSR 与静态资源**：在目标域名访问 `/` 与 `/about`，确认初始 HTML 已包含正文，静态资源与 `/api/documents/about` 可访问；本次发布若包含法律文本，再核对 `/privacy` 与 `/terms` 的正文与 `/api/documents/{privacy,terms}`。预览项目另核对 `robots.txt` 与 `X-Robots-Tag`。
2. **边缘入口与代理**：无共享密钥访问上游 `/api/v1/auth/session` 返回 `403`，健康检查返回 `404`；正式门户的同源 Session 查询保留上游状态与 `no-store`，来自其他 Origin 的认证写请求被拒绝。
3. **EdgeOne 客户端来源（D1-11B 待验收）**：保持 `NUXT_TRUST_EDGEONE_IP=false`。由部署方在获授权的隔离入口确认 Makers 的供应商覆盖保证，再核对不同客户端、平台备用入口及 Nitro → Nginx → Go 链路的一致性。在不能证明外部请求不能影响受信任值时，不启用信任，也不放宽限流。
4. **数据库最小权限实测**：用被验收环境的运行角色（如 `xca_prod_app`）连接，确认不能查询或修改 `public.schema_migrations`，也不能执行 `CREATE TABLE` 等 DDL。
5. **1A 账户激活与登录**：
   - 使用被验收环境的配置和受控邮箱执行 `deploy.mjs xcactl ... create --allow-production`（见 [运维命令](README.md#4-镜像发布tlspqc-校验与运维)）；一次性令牌仅显示在终端。
   - 在将要验收的门户域名通过终端发起邀请激活，确认真实 SMTP 投递 6 位 OTP 邮件成功。
   - 完成验证码登录，核对浏览器 Cookie 为 `__Host-xca_session`（`Secure`、`HttpOnly`、`SameSite=Lax`、`Path=/`、无 `Domain`），认证响应含 `Cache-Control: no-store`。
   - 验证刷新保持登录与退出登录后会话失效。
   - CLI 邀请不创建成员或角色。首次授权须另按 [全局管理员初始化流程](RUNBOOK-D4.2.md#首位全局管理员) 审批并执行，禁止在预览环境使用正式环境命令或凭据。
6. **备份与恢复核验**：执行一次 `deploy.mjs backup` 确认备份校验通过，留存初始部署审计记录与当前运行镜像 Digest。
7. **正式 HTTPS Passkey**：使用获授权的测试账户与真实平台或硬件认证器，检查关闭时验证页返回 `404`，开启时验证页按开关显示注册、登录或管理。检查 WebAuthn Origin 为 `https://portal.xcac.net`、RP ID 为 `portal.xcac.net`；完成 OTP 后注册，退出后通过可发现凭据登录，刷新确认会话、重新 OTP 后撤销凭据并退出。核对挑战失效、近期 OTP、Host-only Secure Cookie 与禁用缓存。使用同一正式 RP 测试复用凭据，不将 localhost 虚拟认证器视为此步证据。
8. **域名切换**：正式 HTTPS 验收通过后，在旧门户的接入层仅匹配主机 `xca.shenshijun.space`，将普通公开页面永久 `301` 至 `https://portal.xcac.net`，保留旧主机的 HTTPS 证书。核对首页及深链并避免循环。不重定向 `api.xcac.net`、协议端点、确认页或带授权参数的请求。旧域名的会话与凭据不跨域，用户须重新认证。启用统一身份前另按 [OIDC 部署交接](README.md#6-oidc-部署交接) 核验。
