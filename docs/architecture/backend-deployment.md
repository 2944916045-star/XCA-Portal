# Go 后端部署

Status: adopted

本文描述 XCA-Portal 门户与 Go 认证后端的生产和预览环境部署架构、安全初始化、后量子密码学（PQC）评估、GHCR 供应链安全策略、EdgeOne Makers 与宝塔 Nginx 联调及域名切换约束。本地开发与配置项说明见 [Go 后端](backend.md)，运维命令见 [deploy/README.md](../../deploy/README.md)，首次部署清单见 [D1 首次部署操作手册](../../deploy/RUNBOOK-D1.md)，门禁规则见 [工程质量规则](engineering-quality.md)。

## 部署架构与域名规划

可选的[同源身份提供方](oidc-operations.md)要求先升级至 `000009_oidc_correlation` 并更新运行和运维角色权限，再按环境独立初始化签名密钥与客户端。两个标准发现路径和 `/api/v1/oidc/` 必须经同一门户来源转发，不能把内部回源域名当成 Issuer。

- 前端：Nuxt 4 与 Nitro 部署至 EdgeOne Makers，经 `server/api/v1/[...path].ts` 将 `/api/v1/` 同源转发至 `NUXT_BACKEND_API`，保留现有 OpenAPI 契约与 Host-only Session Cookie。
- 后端：Go 服务通过 Docker Compose 部署在腾讯云 Ubuntu 26.04 LTS（`x86_64`、4 核 4 GB、70 GB 磁盘）服务器，由既有宝塔 Nginx 终止公网 HTTPS 并反代至本机回环端口。
- 官方镜像：`ghcr.io/xaufe-ca/xca-portal-backend`（`linux/amd64` + `linux/arm64`），生产部署强制使用不可变 `@sha256:<digest>`，禁止依赖 `:latest`。
- 数据库：复用服务器既有 PostgreSQL 18.4 容器（`postgresql_18_xca-postgresql_18_xca-1`，数据目录 `/www/dk_project/dk_app/postgresql_18/postgresql_18_xca/postgresql`），经独立网络 `xca_net` 访问 `postgresql_18_xca:5432`，消除 `0.0.0.0:35432` 公网暴露并保留既有 `xca` 数据库。

| 用途 | 域名 | API 上游 / 回环端口 | 说明 |
| --- | --- | --- | --- |
| 过渡期预览门户 | `xca.shenshijun.space` | `api.xca.shenshijun.space` / `127.0.0.1:8081` | `xca_staging`，`NUXT_SITE_NOINDEX=true`；正式上线后永久 301 至 `portal.xcac.net`，旧预览 API 迁移后退役 |
| 正式门户 | `portal.xcac.net` | `api.xcac.net` / `127.0.0.1:8080` | `xca_production`；Passkey 以正式门户来源和 RP ID 验收 |
| 统一生产 API 入口 | `api.xcac.net` | 宝塔 Nginx 按精确前缀分流 | 开放 `/api/v1/` 供门户使用，为后续其他学社服务保留独立 `location` 扩展空间，不引入额外 API Gateway |
| 学社根域名 | `xcac.net` | — | 用途暂未确定，不作为门户生产 `PUBLIC_ORIGIN` |

域名切换约束：由于生产会话 Cookie 为 Host-only 的 `__Host-xca_session`，从 `xca.shenshijun.space` 切换至 `portal.xcac.net` 时旧会话不会跨域名携带，用户须在新域名重新认证；切换时须同步更新 EdgeOne Makers 环境变量、宝塔 Nginx 站点与 Go `PUBLIC_ORIGIN`，待正式站点验收完成后再启用旧域名 301。

正式 RP ID 取 `portal.xcac.net`，不取 API 主机，也不扩大到父域 `xcac.net`。凭据绑定创建时的 RP ID，`localhost` 与旧预览域名的凭据不能通过 301 迁移，须在正式门户重新登记。以后改 RP ID 前须确认该值下的现有凭据及重新登记方案。

## 与本地开发的差异

| 项目 | 本地开发 | 预览与正式环境 |
| --- | --- | --- |
| 依赖入口 | `backend/compose.yaml` 启动本地 PostgreSQL 与 Mailpit | `deploy/compose.yaml` 接入独立外部网络 `xca_net` 与真实 SMTP |
| 数据库传输 | `sslmode=disable` | 强制 TLS 1.3 + `X25519MLKEM768` + `sslmode=verify-full` + 已验证证书链（`api`、`migrate`、`xcactl` 一致执行） |
| 邮件 | Mailpit，`SMTP_TLS_MODE=none` | 真实邮件服务商，`implicit` 或 `starttls`，需要凭据 |
| 来源与暴露 | `http://localhost:4100`；`127.0.0.1:8080` | HTTPS 公网来源；容器内 `0.0.0.0:8080`，宿主机仅映射 `127.0.0.1:8081` 或 `8080` |
| 代理链 | `TRUSTED_PROXY_CIDRS` 为回环地址 | 宿主机 Nginx 所在 Docker 网桥网关精确 `/32` 网段，禁止 `0.0.0.0/0` 与 `::/0` |
| 密钥与 PKI | 本机 `backend/.env` | 仓库外 `/etc/xca/`（`0600` 原子写入）与统一 `/etc/xca/pki/` 目录 |

## 容器镜像与 GHCR 供应链安全

[backend/Dockerfile](../../backend/Dockerfile) 采用多阶段构建与白名单 [backend/.dockerignore](../../backend/.dockerignore)：

- 固定与 [go.mod](../../backend/go.mod) 版本一致的 Go Alpine 构建镜像及 `gcr.io/distroless/static-debian13:nonroot` 运行镜像的多架构 OCI 摘要，静态编译 `api`、`migrate`、`xcactl`（`0:0`、`0555`、`USER 65532:65532`、`STOPSIGNAL SIGTERM`），写入完整 OCI 标签（`title`、`description`、`url`、`source`、`vendor`、`licenses=MIT`、`version`、`revision`、`created`）。
- CI 集成在 [.github/workflows/quality.yml](../../.github/workflows/quality.yml)，不建立职责重复的工作流：
  - `backend-scope` 仅在 Docker 构建上下文或容器验收输入发生变更时自动构建镜像。Go 测试、门户及通用工作流改动不触发镜像构建；Compose、镜像验收脚本或漏洞扫描规则变更只验证，不发布。
  - 手动运行 Quality 默认不构建镜像。需要验证镜像或修改了工作流中的镜像构建步骤时，开启 `verify_backend_image`；确需补发时，在 `main` 最新提交上开启 `publish_backend_image`。
  - `backend-container-verify` 在 PR 与 `main` 阶段（仅 `contents: read`）**仅构建一次**双架构 OCI 镜像布局（`outputs: type=oci,tar=false`，内置 `sbom: true` 与 `provenance: mode=max`），经 [oci-layout.mjs](../../scripts/ci/oci-layout.mjs) 校验全部索引/清单/层/证明摘要后，使用 `skopeo` 直接从该布局加载 `linux/amd64` 与 `linux/arm64` 至本地 Docker 并核对 `RootFS` DiffID 一致性，随后由 [verify-backend-container.mjs](../../scripts/ci/verify-backend-container.mjs) 在双架构（`arm64` 经 QEMU）上校验标签、非 root、无 shell、四入口、文件系统与 Compose 解析；使用 Trivy 扫描双架构镜像并阻断未获批准的 `CRITICAL`/`HIGH` 漏洞；生成双架构 SPDX SBOM 并留存证据；在 `main` 分支将通过全部验收的 OCI 布局打包并记录 SHA-256 移交发布作业。
  - `backend-image-publish` 仅在 `main` 最新提交（反过期检查比对 `origin/main`）发生镜像构建输入变更或明确请求手动发布，且通过 `backend`、`integration`、`auth-browser` 与 `backend-container-verify` 后运行，**不再二次构建镜像**。作业先核对下载的 OCI 布局归档校验和及预期索引摘要，再以最小权限（`packages: write`、`id-token: write`、`attestations: write`）使用 `skopeo copy --all --preserve-digests` 将同一 OCI 布局原样推送至 `ghcr.io/xaufe-ca/xca-portal-backend:sha-<12位SHA>`（不推送 `:latest`），通过 `skopeo inspect --raw` 与 `oci-layout.mjs verify-published` 强制核验远端摘要与已验收摘要逐字节一致，确认一致后才附加 `actions/attest-build-provenance` SLSA 证明与无密钥 Sigstore Cosign 签名并执行 `cosign verify`。
  - 所有第三方供应链 Action 均固定至 40 位不可变提交 SHA；漏洞例外统一登记于 [.trivyignore.yaml](../../.trivyignore.yaml)（默认为空，必须写明 CVE、原因与影响范围及到期日）。

## 后量子密码学（PQC）分级与实测结论

针对本仓库实际工具链（`PostgreSQL 18.4` 链接 `OpenSSL 3.5.6`，`Go 1.27.4/1.27.5` 与 `pgx/v5.13.0`）复核结果如下：

| 等级 | 名称 | 实测状态 | 说明 |
| --- | --- | --- | --- |
| 等级 1 | 传统 TLS | 服务端与客户端双向拒绝 | PostgreSQL 强制 TLS 1.3 + `X25519MLKEM768`；Go `internal/pgtls` 在 `APP_ENV=production` 对 `api`、`migrate`、`xcactl` 同样强制 TLS 1.3、`X25519MLKEM768` 与已验证证书链 |
| 等级 2 | 混合后量子密钥交换（默认） | 实测通过 | TLS 1.3 + `X25519MLKEM768` + `TLS_AES_256_GCM_SHA384` + ECDSA P-384 私有 CA 与服务端证书 |
| 等级 2（过渡） | 混合密钥交换 + ML-DSA 叶认证 | 实测通过 | ECDSA P-384 CA 签发 `ML-DSA-65` 服务端叶证书；握手认证使用 ML-DSA-65，证书链签名仍为 ECDSA-SHA384 |
| 等级 3 | 完整 PQC 密钥交换与认证 | 仍受上游阻塞 | 复核 Go 1.27.5 `crypto/tls/common.go` 确认 `go.dev/issue/82536` 仍在 `signature_algorithms_cert` 中省略 `ML-DSA`，故保留等级 2 基线与 `mldsa65-full` 预留配置 |

`api --tls-probe` 复用 `internal/pgtls.ClassifyLevel` 与生产 DSN 校验：未建立有效 `VerifiedChains` 时恒判定为 `unverified` 并报错，绝不误判为等级 3。

## PostgreSQL 18.4 隔离、权限与备份恢复

- 网络与访问控制：[compose.override.example.yaml](../../deploy/postgres/compose.override.example.yaml) 将既有 PostgreSQL 18.4 持久化接入 `xca_net`、清除 `0.0.0.0:35432` 公网映射并挂载 `/etc/xca/pki/postgres-tls/`；[pg_hba.tls.conf.example](../../deploy/postgres/pg_hba.tls.conf.example) 拒绝一切 TCP 明文连接并将 `hostssl` 收敛到精确 `xca_net` 子网、目标数据库与对应角色，结尾以 `hostssl all all 0.0.0.0/0 reject` 兜底，不再泛信任全部 RFC 1918 私网段。
- 最小权限与 `schema_migrations` 保护：[init-db.sql.template](../../deploy/postgres/init-db.sql.template) 在设置 `ALTER DEFAULT PRIVILEGES` **之前**预先创建 `public.schema_migrations`（属主为迁移角色）并撤销 `PUBLIC` 与运行角色的全部权限，避免首次迁移触发默认权限向运行角色授予迁移表写权限。
- 容器管理：初始化、备份与恢复独立配置容器 OS 用户和数据库管理角色；初始化显式连接管理数据库，备份与恢复连接业务目标库。HBA 仅生成新候选文件，现用规则由运维人员合并并审核，详见 [D1 操作手册](../../deploy/RUNBOOK-D1.md)。
- 逻辑备份与恢复：`deploy.mjs backup` 对 `pg_dump -Fc` 执行 `pg_restore --list` 完整性校验、原子写入 `0600` 文件并生成 `.sha256`；`deploy.mjs restore --confirm` 先核对校验和与归档 TOC，恢复后立即执行权限修复 SQL，将所有 `public` 对象属主迁回迁移角色、重授业务表 DML 并再次撤销 `schema_migrations` 写权限。

### 创意大厅授权

生产与预览环境分别停写并备份数据库。新库使用当前环境的配置执行 `deploy.mjs pg-init`。已有正式库按[升级手册](../../deploy/RUNBOOK-D4.2.md#迁移至-v18)核对运行角色，再用新连接执行迁移。初始化为数据库设置 `gallery.app_role`，供迁移 `000018` 授权。已执行迁移的环境可重新执行 `pg-init` 补齐权限。运行角色只读授权表，可以读取和新增投稿、更新作品状态、读取和追加审核记录。回退该迁移会删除三张表，须先备份。

旧版创意大厅可能记录为 v3、v6、v11 或 v14。停写并备份后执行升级。迁移器按结构区分旧版创意大厅 v11 与正式邀请预设 v11，以及旧版创意大厅 v14 与正式活动分类 v14。两种同号的旧版分别从共享的 v10 和 v13 继续，依次执行后续正式迁移至 v18。已有作品、审核记录和授权原表保留。如遇 v12 的全局管理员检查阻止升级，按[正式环境操作手册](../../deploy/RUNBOOK-D4.2.md)处理后重试。不要手动修改迁移版本或先回退。

由迁移角色在目标数据库执行以下语句。将示例登录名分别换成已核实的门户账号，核对每条语句都返回了预期的用户 ID。两个标记默认均关闭。成员或审核员均可投稿，审核操作仅向审核员开放。

```sql
INSERT INTO gallery.access (user_id, is_member)
SELECT id, true FROM public.users WHERE login_name = 'member-name'
ON CONFLICT (user_id) DO UPDATE SET is_member = true
RETURNING user_id, is_member, can_review;

INSERT INTO gallery.access (user_id, can_review)
SELECT id, true FROM public.users WHERE login_name = 'reviewer-name'
ON CONFLICT (user_id) DO UPDATE SET can_review = true
RETURNING user_id, is_member, can_review;
```

撤销某项权限时按用户 ID 将对应列更新为 `false`，保留历史投稿和审核记录。上线前分别用成员、审核员和游客验证投稿、通过和下架流程。

## D2 数据库升级检查

升级前使用迁移角色只读检查 `schema_migrations`，并在数据库副本验证合并后的 `000004`。正常轨迹是 v3 升到 v4；全新实例可按现有流程初始化。迁移器在原有串行锁内检查 `account_profiles.version bigint NOT NULL`，缺少该列的旧实验 v4 不允许升级或回退。这不是全量结构核验；旧实验库须先备份并在副本确认恢复或兼容方案，不要手改迁移版本。

资料写接口要求 `version`，前端与 Go API 需协调切换。切换后让旧版标签页刷新，再编辑个人资料；至少验收一次正常保存和一次版本冲突。验证之前不要继续部署。

## D3 数据库升级检查

先备份并核对 D2 版本 4，再在数据库副本演练升级到 D3 版本 5。迁移器在版本 5 还核对当前 schema 的四张授权表与 Step-up 用途约束；缺少这些对象的旧资料实验版不被当作 D3。若已试用编号 6 的草案，不用新版工具强制回退或改号，先验证兼容备份和历史数据。迁移后先升级 Go API，再更新前端。D3 不自动授予管理角色；初始化、补充管理员及紧急恢复须通过[受控运维流程](authorization.md#运维与升级)。同时验收实际 PostgreSQL 运行角色对新增表的读写、代理可信来源与私人响应不缓存，不在正式环境练习撤销或恢复。

v4 → v5 期间原有认证字段仍可读取，这不代表旧版 Go 能处理后续版本的邀请预设。回退数据库到 4 会丢失 D3 授权历史及 D3 二次认证证明，须保留备份并先移除使用该接口及字段的部署。

## D4 数据库升级检查

D4 顺序执行 `000006_admin_audit` 和 `000007_invitation_audit`。先备份，在隔离副本演练正式 v5 → v6 → v7 与逐级回退。旧 RBAC 草案也使用过编号 6，编号相同不代表结构兼容。迁移器在串行锁内核对版本对应的表结构、目录内容、证明用途、索引与触发器。实验 v5、草案 v6 或不完整的 v7 均不得强制改号，应从兼容备份恢复。

迁移角色拥有审计表与触发器。API 和 `xcactl` 使用不拥有表、无建表权限、不能切换到属主的运行角色。审计由业务变更触发，运行角色只需要对审计表执行 `SELECT`。在迁移、重新初始化授权和备份恢复后，分别以实际运行角色核对 `SELECT` 可用，`INSERT`、`UPDATE`、`DELETE`、`TRUNCATE` 不可用，并验证业务操作能追加审计。不要用数据库属主代替运行账户验收。此设计不防数据库超级用户篡改。

升级期间停止邀请、激活和管理写入。先升级数据库，再切换配套的后端、`xcactl` 和门户。v7 的目录为两种角色、十二项权限。回退前必须停写、核实备份可恢复并按保留要求保全审计记录。v7 回退至 v6 会移除邀请审计、请求标识和邀请二次认证证明，不删除邀请或其他审计。继续退回 v5 会删除剩余 D4 审计、成员并发版本和成员管理证明。D2 成员与部门历史、D3 角色历史仍保留。不得根据历史业务数据推测操作者或原因。

## 邀请预设升级检查

D4.2 使用迁移 `000012`，不改写 [活动迁移](activities.md#领域模型受限事务与迁移) 或 `000011`。v11 的 `account_type`、`department_slugs` 和 `approval_assignment_id` 继续表示账户类型、部门和内容管理员原始分配。v11 以前的邀请仍是普通邀请。

v12 在 `invitations` 增加 `roles text[] NOT NULL DEFAULT '{}'`，全部旧邀请保留原有预设且角色集合为空。带角色的成员邀请另存 `approval_access_id`、`approval_activity_id`。数据库在签发时取得两条分配，禁止改写预设或审批依据，使用时复核。`rbac_full_admin` 和 `invitation_full_admin` 是只接受 Passkey 的二次认证用途。

1. 按 [正式环境操作手册](../../deploy/RUNBOOK-D4.2.md) 在隔离副本演练。停写、备份并只读核对全部角色管理员历史和有效全局管理员。若存在启用账户上未撤销的角色管理员分配而没有有效全局管理员，迁移在标记 v12 为 `dirty` 前拒绝继续。由获批人员使用本次发布的 CLI 在停写的正式 v11 受控恢复并核对，不启动旧版 Web。
2. 迁移保留有效全局管理员，结束仍不完整的角色管理员分配，包括停用账户的分配。逐条记录撤销审计，不补授缺失角色，不创建成员或首位管理员，不删除历史。确认 [三种角色与十七项权限](authorization.md#权限矩阵)、原有邀请、角色分配和审计符合预期。
3. 切换同版 Go API、CLI 和门户。核对运行角色审计只读、Passkey 来源、跨域隔离、代理不记录正文与私人响应不缓存。旧版不识别角色预设和全局管理员条件，不能混跑或直接换回。

[迁移回退条件](../../backend/migrations/000012_role_approvals.down.sql) 覆盖全部带角色的邀请、角色管理员的 Web 授予或撤销记录及两种专用证明。任一记录存在时不得退至 v11。任何成员邀请都会阻止回退至 v10，已使用、撤销或过期的记录同样计算。

已有 v12 数据库从 v13 继续升级，不重复撤销角色或修改邀请。即使没有阻止回退的记录，也不能假定旧版兼容新授权或审计。保持停写，优先部署兼容当前结构的修复版本。不得强制改号、删除记录或用旧备份覆盖新写入。

## 个人资料升级检查

停用旧 API 并备份后应用[迁移 000013](../../backend/migrations/000013_activity_rotation_and_profile.up.sql)。同一事务将[签到换码间隔](activities.md#运维与回退交接)下限降至 8 秒，并增加学籍字段和资料验证码用途标记。旧账户沿用登录邮箱，学院、专业和班级初始为空。继续按版本顺序应用[活动分类与节点删除迁移](activities.md#运维与回退交接)、[成员档案迁移](../../backend/migrations/000016_profile_setup.up.sql)和[签到节点历史迁移](../../backend/migrations/000017_checkpoint_history.up.sql)，再应用[创意大厅迁移](#创意大厅授权)，确认版本为 18 且 `dirty=false`。核对运行角色能更新登录邮箱、用户名和档案状态、保存资料、处理验证码、维护分类名称和删除已关闭签到的节点，再启动同版 API 并切换门户。旧版 API 会显示已删除的节点，不得混跑。旧标签页需刷新后再编辑。

升级不将旧展示名当作真实姓名，也不要求存量账户补填。用新的成员邀请核对[首次填写成员档案](accounts.md#首次填写成员档案)和重新登录行为。存在待填写标记或已保存的真实姓名时不能回退到 v15，不得通过清空数据绕过限制。

在隔离环境核对本人资料、学院专业对应关系、换绑前后邮箱验证和新邮箱登录。存在不足 15 秒的签到节点或场次（包括已关闭场次），或任一账户已填写学院、专业或班级时，禁止[回退至 v12](../../backend/migrations/000013_activity_rotation_and_profile.down.sql)。允许回退时只清理资料用途的验证码，保留当前登录邮箱，不恢复旧邮箱。

仅包含换码调整的开发版 v13 和分步迁移的开发版 v14 不属于正式迁移链。迁移器会拒绝这两种结构。保留原库和备份，另建隔离库执行正式迁移，核对并迁入需保留的业务数据，禁止直接改写版本号。

## 部署工具安全、Nitro 与宝塔 Nginx 联调

- [后端更新与恢复](../../deploy/UPDATE.md)：[部署入口](../../deploy/scripts/deploy.mjs) 隔离宿主机受管变量，按主分支工作流核验签名、构建来源和迁移链。变更前互斥、备份；变更结构须独立审批并停写。新容器、数据库与门户探测均通过后才原子写回镜像。`rollback` 只切换迁移链一致的镜像，不恢复数据。部署记录独立于业务数据库。交互输入 `SMTP_PASSWORD` 不回显，也不展示既有密码。
- EdgeOne Makers 使用 [SSR 部署配置](../../deploy/README.md#5-宝塔-nginx-与-edgeone-makers-配置)。[Nitro 代理](../../server/utils/backend-proxy.ts) 校验 `/api/v1/` 同源目标、只转发白名单请求头、注入私有共享密钥；受信任时仅采纳经 `isIP()` 校验的 `eo-connecting-ip`。正式 [Nginx 模板](../../deploy/nginx/api.xcac.net.conf.template) 保留浏览器 Origin、阻断健康检查、剥离共享密钥与多余代理头、禁止响应缓存。[EdgeOne 回源请求头文档](https://edgeone.ai/document/zh/54211) 不证明 Makers 会覆盖客户端提供的同名头。在真实入口确认信任链之前，保持 `NUXT_TRUST_EDGEONE_IP=false`。
- 日志与留存：Go 日志输出 JSON 到标准错误且不记录凭据与正文；Compose 配置 `json-file` 轮换上限。部署方负责落实数据库备份保留 30 天及长期归档；部署 CLI 默认不删除历史备份，按数量轮换不能代替按天留存。宿主机与 Nginx 访问及网络安全日志保留不少于 6 个月、其他运行日志保留 30 天。
