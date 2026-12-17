# deploy 结构

修改本目录前读本文件。本目录维护 Go 后端的生产与预览环境容器部署配置、PostgreSQL 安全模板、宝塔 Nginx 模板及跨平台部署脚本，不存放真实凭据、私钥、证书或本地开发配置。

```text
deploy/
  AGENTS.md                  本文件：目录结构、文件职责与维护约束
  README.md                  部署操作手册索引、初始化、PQC PKI、回滚与运维命令
  UPDATE.md                  日常更新、变更审批、备份、回滚与中断恢复
  RUNBOOK-D1.md              D1 首次真实部署（Staging）11 步可执行手册
  RUNBOOK-D4.1.md            v11 历史操作手册，不用于现行发布
  RUNBOOK-D4.2.md            正式环境 v12 升级、全局管理员初始化与受控恢复
  compose.yaml               生产与预览共用的 Docker Compose 定义（api、migrate、xcactl、tls-probe）
  .env.staging.example       预览环境环境变量模板（xca_staging，不含真实凭据）
  .env.production.example    正式环境环境变量模板（portal.xcac.net，预留，不含真实凭据）
  postgres/
    compose.override.example.yaml  既有 PostgreSQL 18.4 的独立网络、关公网端口与 TLS 1.3/PQC 覆盖模板
    pg_hba.tls.conf.example        收敛至精确子网与角色的 hostssl + scram-sha-256 访问控制模板
    init-db.sql.template           幂等建库、保护 schema_migrations 与最小权限角色 SQL 模板
  nginx/
    api.xca.shenshijun.space.conf.template  宝塔 Nginx 过渡期预览 API 上游站点模板
    api.xcac.net.conf.template              宝塔 Nginx 正式统一 API 上游站点模板（预留）
  scripts/
    deploy.mjs               统一跨平台部署入口（剥离宿主机覆盖、防不一致回滚）
    lib/
      deployment.mjs         部署阶段、失败处理与人工核销
      plan.mjs               受管命令预检、发布选择与迁移审批
      release.mjs            GHCR、Cosign、发布证明与迁移链
      journal.mjs            互斥锁、本机记录与归档轮换
      runtime.mjs            Compose 配置、容器与健康检查
      terminal.mjs           终端、命令隔离与诊断脱敏
      database.mjs           PostgreSQL 身份、迁移前提与归档校验
      *.d.mts                测试使用的模块类型声明
      validate.mjs           结构化配置校验、不可变镜像摘要策略、CIDR 解析与日志脱敏
      env.mjs                原子写入、无回显密码交互、幂等初始化与密钥轮换
      pki.mjs                基于 OpenSSL 3.5 的私有 CA、PQC 证书签发、续期与校验备份恢复
      postgres.mjs           独立网络、分权建库、pg_hba、备份恢复及共用的审计与 OIDC 权限规则
```

## 约束

- 生产与预览环境共用 `compose.yaml`，通过独立 `COMPOSE_PROJECT_NAME`、环境变量文件、宿主机回环端口、数据库与 HMAC 密钥隔离。
- `compose.yaml` 保持 `APP_ENV=production`，两个 Passkey 开关默认关闭，可按独立环境文件显式启用。只复用外部 PostgreSQL 网络，不创建数据库或 Mailpit 容器。
- 宿主机端口映射固定绑定 `127.0.0.1`，不向公网网卡直接暴露 Go API；CA 私钥（`ca.key`）留在离线目录，严禁挂载至任何运行容器。
- 迁移任务与运行服务分别注入 `MIGRATE_DATABASE_URL` 与 `API_DATABASE_URL`；`api` 依赖 `migrate` 成功退出后才启动。
- [正式环境升级与全局管理员初始化](RUNBOOK-D4.2.md) 要求先停止旧版写入并备份。仅允许按手册用 v12 CLI 对停写的正式 v11 执行受控恢复，不混跑新旧服务。不得自动补权、清除审批记录或改写迁移版本。
- 真实环境变量文件放在仓库外受控目录（例如 `/etc/xca/`）并限制权限为 `0600`。
- OIDC 默认关闭。启用时独立保管加密密钥，仅在受控 `xcactl oidc` 操作中注入专用数据库凭据。初始化与恢复共用运行角色权限限制，详见 [OIDC 部署交接](README.md#6-oidc-部署交接)。
- 新增部署脚本或模板须同步更新本目录树及 [Go 后端部署](../docs/architecture/backend-deployment.md)。
