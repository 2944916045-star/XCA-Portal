# 正式环境升级与首位内容管理员初始化

Status: historical

**本手册由 [D4.2 正式环境操作手册](RUNBOOK-D4.2.md) 替代。下文仅保留原 v11 发布依据，不得用当前工具执行。** 当前迁移器不会停在 v11，独立的成员初始化命令不再适用。

本手册适用于已配置生产基础设施的 `xca_production`，不创建或重置数据库。正式 v10 先升级到 v11。新建空库通过 [部署入口](README.md) 迁移到 v11 并完成同版门户部署后，直接执行“受控入口”和“首位内容管理员”。已有有效成员关系或成员历史的环境不得执行成员初始化。

## 受控入口

先取得变更授权，在隔离副本演练迁移、备份恢复和权限核验。使用经过核验的同一发布版本的仓库、门户产物和 [后端镜像摘要](../docs/architecture/backend-deployment.md#容器镜像与-ghcr-供应链安全)。保留原摘要及受保护的配置备份。确认没有自动发布、并发运维任务或共用正式 Compose 项目名的其他服务。

在生产主机独立的 Bash 维护会话中按节执行。保留操作者身份与审批记录，禁止记录终端内容、个人信息和凭据。不要把命令输出传给 `tee`、工单、录屏或 CI。下列配置路径与 [正式模板](.env.production.example) 配套，迁移连接串单独保存。不要 `source` 配置文件，也不要注入 OIDC 运维配置。

```bash
set +x
set +o history
set -euo pipefail
umask 077
cd /opt/xca-portal
APP=/etc/xca/api-production.env
MIG=/etc/xca/api-production.migrate.env
PG_CONTAINER=postgresql_18_xca-postgresql_18_xca-1
PG_OS_USER=postgres
read -r -p '现有 PostgreSQL 管理角色：' PG_ADMIN_ROLE
[[ $PG_ADMIN_ROLE =~ ^[a-z][a-z0-9_]{0,62}$ ]]
[[ $(stat -c %a "$APP") == 600 && $(stat -c %a "$MIG") == 600 ]]
prod() {
  local action=$1
  shift
  node deploy/scripts/deploy.mjs "$action" --config-file "$APP" \
    --migrate-file "$MIG" --require-digest "$@"
}
xcactl() { prod xcactl -- "$@"; }
db_read() {
  docker exec -u "$PG_OS_USER" -e PGOPTIONS='-c default_transaction_read_only=on' \
    "$PG_CONTAINER" psql -X -w -At -v ON_ERROR_STOP=1 -U "$PG_ADMIN_ROLE" \
    -d xca_production -c "$1"
}
schema_version() {
  db_read "SELECT version::text || ':' || dirty::text FROM public.schema_migrations"
}
prod config
node --input-type=module - "$APP" "$MIG" <<'JS'
import { loadMergedEnv } from './deploy/scripts/deploy.mjs';
import { parsePostgresURL } from './deploy/scripts/lib/env.mjs';
const env = loadMergedEnv(process.argv.slice(2));
if (env.COMPOSE_PROJECT_NAME !== 'xca-portal-api-production' ||
    env.PUBLIC_ORIGIN !== 'https://portal.xcac.net' || env.API_HOST_PORT !== '8080' ||
    env.POSTGRES_NETWORK !== 'xca_net' || env.XCACTL_DATABASE_URL) {
  throw new Error('正式环境目标不符');
}
for (const [key, role] of [['API_DATABASE_URL', 'xca_prod_app'], ['MIGRATE_DATABASE_URL', 'xca_prod_migrator']]) {
  const db = parsePostgresURL(env[key], key);
  if (db.host !== 'postgresql_18_xca' || db.port !== '5432' || db.dbName !== 'xca_production' || db.role !== role) {
    throw new Error('正式数据库或角色不符');
  }
}
JS
schema_version
```

确认本地管理连接与容器网络指向同一实例。`db_read` 仅用于经授权的只读检查，不能代替业务命令。`xcactl` 函数通过受控部署入口执行容器内的同名命令。Compose 显式设置 `APP_ENV=production`，迁移使用 `xca_prod_migrator`，API 与常规 CLI 使用 `xca_prod_app`。命令失败、目标不符、迁移中断或版本不是 `10:false`、`11:false` 时停止。

## 正式 v10 升级到 v11

输入经核验的完整 `sha256:` 摘要。通过部署工具的原子写入函数只更新 `XCA_BACKEND_IMAGE`，不重新初始化密钥、数据库或网络。拉取与 TLS 检查不代表迁移成功。

```bash
[[ $(schema_version) == 10:false ]]
read -r -p '已审批的 v11 镜像摘要（sha256: 加 64 位小写十六进制）：' DIGEST
[[ $DIGEST =~ ^sha256:[0-9a-f]{64}$ ]]
IMAGE="ghcr.io/xaufe-ca/xca-portal-backend@$DIGEST"
node --input-type=module - "$APP" "$MIG" "$IMAGE" <<'JS'
import { loadMergedEnv } from './deploy/scripts/deploy.mjs';
import { updateImageReference } from './deploy/scripts/lib/env.mjs';
const [app, migration, image] = process.argv.slice(2);
updateImageReference(app, image);
if (loadMergedEnv([app, migration]).XCA_BACKEND_IMAGE !== image) throw new Error('镜像摘要被覆盖');
JS
prod config
prod pull
prod verify-tls --require-tls13 --require-pqc-kex
```

在入口暂停流量，等在途请求结束，停止其他实例和所有旧版 CLI，确认只有本项目的旧版 API 尚待停止。`prod down` 仅用于独占的正式 Compose 项目，不停止外部 PostgreSQL。核对状态，确认无旧版写入方后再备份。

```bash
prod down
prod status
[[ $(schema_version) == 10:false ]]
BACKUP_DIR=/etc/xca/backups
mkdir -p "$BACKUP_DIR"
DUMP="xca_production-pre-v11-$(date -u +%Y%m%dT%H%M%SZ).dump"
[[ ! -e $BACKUP_DIR/$DUMP && ! -e $BACKUP_DIR/$DUMP.sha256 ]]
prod backup --container "$PG_CONTAINER" --os-user "$PG_OS_USER" \
  --admin-user "$PG_ADMIN_ROLE" --out "$BACKUP_DIR/$DUMP"
(cd "$BACKUP_DIR" && sha256sum -c "$DUMP.sha256")
```

确认备份可恢复并按审批要求保管。迁移后先核对版本、历史邀请和目录，再启动 API。`up` 会再次执行 `migrate up`，没有待执行迁移时不重复应用。

```bash
prod migrate
[[ $(schema_version) == 11:false ]]
[[ $(db_read "SELECT count(*) FROM public.invitations WHERE account_type <> 'portal' OR cardinality(department_slugs) <> 0 OR approval_assignment_id IS NOT NULL") == 0 ]]
[[ $(db_read 'SELECT count(*) FROM public.roles') == 3 ]]
[[ $(db_read 'SELECT count(*) FROM public.permissions') == 17 ]]
prod up
prod status
curl -fsS http://127.0.0.1:8080/healthz
curl -fsS http://127.0.0.1:8080/readyz
```

确认 API 为 `healthy` 且两个健康检查均返回 `200`。按 [正式门户配置](README.md#5-宝塔-nginx-与-edgeone-makers-配置) 在 EdgeOne Makers 切换同版 Nuxt SSR 产物，刷新旧标签页，重新确认未提交的邀请。核验 [运行角色权限和代理限制](../docs/architecture/backend-deployment.md#邀请预设升级检查) 后，先仅对获批人员开放入口。已有管理员的环境核对成员和权限后恢复流量，无需重复初始化。

## 首位内容管理员

先执行“受控入口”，确认正在运行的 API、门户与 `xcactl` 属于同一 v11 发布。每次 CLI 写入均单独审批并核对结果。`OP` 是能关联运维身份的标签，`REASON` 是本次业务原因，不填写邮箱、验证码、邀请码、Cookie、密钥或其他私人信息。

```bash
[[ $(schema_version) == 11:false ]]
prod status
curl -fsS http://127.0.0.1:8080/readyz
read -r -p '运维操作者标识：' OP
```

### 激活目标账户并核对 UUID

已有有效目标账户时跳过邀请创建。否则使用经批准的受邀邮箱、登录名和显示名，确认终端、进程参数及容器访问受控。CLI 只签发普通邀请，不发送邮件。

```bash
read -r -s -p '受邀邮箱：' EMAIL; printf '\n'
read -r -p '登录名：' LOGIN
read -r -p '显示名：' DISPLAY_NAME
read -r -p '批准创建普通邀请的原因：' REASON
xcactl create --email "$EMAIL" --login "$LOGIN" --display-name "$DISPLAY_NAME" \
  --ttl 168h --operator "$OP" --reason "$REASON" --allow-production
unset EMAIL LOGIN DISPLAY_NAME REASON
```

1. 创建成功后仅显示一次邀请码。通过可信渠道单独交付并清理剪贴板，不将凭据写入命令、URL 查询参数、文件或日志。受邀人在 `https://portal.xcac.net/` 的首页终端运行 `login`，选择邀请激活，按提示输入邀请码、受邀邮箱和收到的 OTP。
2. 由本人在同一已登录浏览器打开 `https://portal.xcac.net/api/v1/auth/session`，核对登录名并取 `identity.user_id`。再打开 `https://portal.xcac.net/api/v1/account/me`，确认 `account.id` 一致。仅经可信渠道传递账户 UUID，不导出响应、请求头或 Cookie。
3. 运维人员按审批记录独立核实目标身份。`identity` 为空、身份不符或无法核实则停止。邀请 UUID、分配 UUID、会话凭据和登录名均不能用作 `--user-id`。

```bash
read -r -p '已核实的账户 UUID：' UUID
[[ $UUID =~ ^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$ ]]
```

### 初始化角色管理员

仅限历史上从未建立过 `access_admin` 的环境。目标已有有效角色管理员分配时跳过此步。若曾有分配但已无有效角色管理员，停止首次初始化，另按 [受控恢复条件](../docs/architecture/authorization.md#运维与升级) 处理。

```bash
read -r -p '批准首位角色管理员的原因：' REASON
xcactl rbac bootstrap --user-id "$UUID" --operator "$OP" --reason "$REASON" \
  --allow-production --confirm bootstrap
```

### 初始化首位成员

由本人刷新 `https://portal.xcac.net/api/v1/account/permissions`，核对 `user_id` 与有效角色 `access_admin`。确认环境没有任何成员关系、状态历史或成员及部门归属审计。仅有邀请审计不影响初始化。已有成员历史时必须使用正常成员管理流程，不得清空历史。

```bash
read -r -p '批准首位成员的原因：' REASON
xcactl membership bootstrap --user-id "$UUID" --operator "$OP" --reason "$REASON" \
  --allow-production --confirm bootstrap
```

由本人检查 `https://portal.xcac.net/api/v1/account/membership`。新成员应为 `active`，成员版本为 2，加入时间非空且无部门。命令不授予任何角色，不能用于恢复、转正其他成员或重复初始化。

### 按角色组授予

若已批准全部三项管理职责，可在角色管理员和成员初始化后使用角色组，一次事务补齐未授予的角色。只批准内容与活动管理时将 `full_admin` 改为 `operations_admin`。

```bash
read -r -p '批准角色组授权的原因：' REASON
xcactl rbac grant-bundle --user-id "$UUID" --bundle full_admin \
  --operator "$OP" --reason "$REASON" --allow-production --confirm grant-bundle
```

角色组不会创建新角色，也不会自动继承未来权限。已有角色不重复授予，全部满足时返回零项；结果不明时先检查分配记录和审计。

### 独立授予角色

核对目标有效成员资格后单独授予 `membership_admin`。已获授的角色不要重复授予。Web 不能自我委派。

```bash
read -r -p '批准授予内容管理员的原因：' REASON
xcactl rbac grant --user-id "$UUID" --role membership_admin \
  --operator "$OP" --reason "$REASON" --allow-production --confirm grant
```

仅在同一账户另获活动管理授权时执行下列命令。活动管理员不是邀请管理的前提。

```bash
read -r -p '批准授予活动管理员的原因：' REASON
xcactl rbac grant --user-id "$UUID" --role activity_admin \
  --operator "$OP" --reason "$REASON" --allow-production --confirm grant
```

刷新个人中心并核对有效角色与获批清单完全一致，确认能访问 `/admin/invitations`。在成员审计中核对同一关联 UUID 的 `membership.created` 和 `membership.status_changed`，来源为 CLI，操作者与原因相符。权限审计应分别包含 `role.bootstrap` 和实际执行的 `role.granted`。确认无误后恢复流量。不要在生产库演练重复初始化、撤销或失败分支。

## 故障与恢复

| 受控 CLI 诊断 | 处理 |
| --- | --- |
| `account_not_found`、`account_inactive`、`access_admin_required` | 核对环境、账户 UUID、启用状态与有效角色管理员分配，不改用邮箱或邀请 UUID |
| `membership_already_initialized` | 核对并发操作结果、成员历史和审计，改用正常成员管理流程 |
| `assignment_conflict: membership_missing` | 目标没有成员关系。仅在符合首次初始化条件时执行成员初始化 |
| `assignment_conflict: membership_inactive` | 按提示核对 `pending`、`suspended` 或 `left`，经内容管理员确认、恢复或重新加入后再评估授权 |
| `assignment_conflict: duplicate_assignment` | 检查现有分配及 `effective`，不要重发授予请求 |
| `assignment_conflict: account_inactive` | 核对目标账户状态，不能通过成员操作绕过账户停用 |
| `service_unavailable`、超时、输出失败或提交结果不明 | 先核对目标状态、分配和审计，再决定是否需要新的受控操作。不得自动重试 |

诊断仅供受控终端使用。HTTP 不公开冲突原因或审批细节。邀请凭据丢失时不能找回，先核实邀请状态，撤销仍有效的邀请后再创建。成员邀请因原始角色分配失效而无法激活时，重新授予同名角色也不能恢复旧审批。

迁移或健康检查失败时保持停写，检查迁移输出、`schema_version`、`prod status` 和 `prod logs --tail 100`。禁止跳过迁移、修改 `schema_migrations`、删除历史或直接用旧版 API 和 CLI 接管。`deploy.mjs down` 停止 Compose 项目，不降级数据库。`rollback` 切换镜像，也不降级数据库。

只要存在任何成员预设，包括已使用、已撤销或已过期的邀请，就禁止回退到 v10。保全升级后的邀请、授权、成员、部门及审计历史，优先使用兼容 v11 的修复版本。无成员预设也不自动降级，须另行审批、停写、备份并在隔离副本确认数据与版本兼容。不得用升级前备份直接覆盖生产新写入。
