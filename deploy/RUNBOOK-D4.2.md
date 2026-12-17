# 正式环境升级、全局管理员初始化与恢复

Status: adopted

本手册替代 [D4.1 手册](RUNBOOK-D4.1.md)。适用于已配置正式基础设施的 `xca_production`，不创建、重置或降级数据库。只使用同一 D4.2 发布的仓库、门户产物和经 [供应链核验](../docs/architecture/backend-deployment.md#容器镜像与-ghcr-供应链安全) 的后端镜像摘要。不得直接在正式环境演练。

| 目标 | 执行路径 |
| --- | --- |
| 正式 v11 至 v17 升至 v18 | 只读预检 → 停写与备份 → 选定发布镜像 → 必要时离线恢复 → 迁移与上线 → 权限验收 |
| 首次部署 | 先按 [部署入口](README.md) 配置独立空库、部署变量与代理。只读预检 → 确认空库与备份 → 选定发布镜像 → 迁移与上线 → 首位全局管理员 → 权限验收 |
| 已在 v18，需要受控恢复 | 只读预检 → 停写与备份 → 核实当前 v18 镜像 → 受控恢复 → 启动同版服务 → 权限验收 |
| 正常增授角色 | 只读预检，核实同版 v18 和可用备份，按 [日常授权](#日常授权) 另行审批。不执行初始化或恢复 |

## 只读预检

先核准目标主机、Docker 上下文、版本、维护窗口和操作者，在隔离副本演练迁移与恢复。保留原镜像摘要、门户版本及受保护的配置和密钥备份。确认没有并行发布、其他项目共用正式 Compose 项目名或未经盘点的写入方。

以下代码在正式主机独立的 Bash 维护会话中分段执行。审批记录关联到主机登录审计，记录版本、摘要、变更单、操作者、聚合计数和审计关联 UUID，不保存终端全文。关闭录屏、回显跟踪与历史，不经共享终端、CI 或 `tee` 操作。不加载 OIDC 运维变量，不 `source` 环境文件。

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
[[ $PG_ADMIN_ROLE != xca_prod_app && $PG_ADMIN_ROLE != xca_prod_migrator ]]
for f in "$APP" "$MIG"; do
  [[ -f $f && ! -L $f && -O $f && $(stat -c %a "$f") == 600 ]]
done
prod() {
  local action=$1
  shift
  node deploy/scripts/deploy.mjs "$action" --config-file "$APP" \
    --migrate-file "$MIG" --require-digest "$@"
}
xcactl() { prod xcactl -- "$@"; }
db_read() {
  docker exec -u "$PG_OS_USER" -e PGOPTIONS='-c default_transaction_read_only=on' \
    "$PG_CONTAINER" psql -X -w -Atq -v ON_ERROR_STOP=1 -U "$PG_ADMIN_ROLE" \
    -d xca_production -c "$1"
}
schema_version() {
  local present
  present=$(db_read "SELECT to_regclass('public.schema_migrations') IS NOT NULL") || return 1
  case "$present" in
    t) db_read "SELECT version::text || ':' || dirty::text FROM public.schema_migrations" ;;
    f) return 0 ;;
    *) return 1 ;;
  esac
}
check_start() {
  local actual
  actual=$(schema_version)
  [[ $actual == "$START" ]]
}
docker context show
prod config
node --input-type=module - "$APP" "$MIG" <<'JS'
import { loadMergedEnv } from './deploy/scripts/deploy.mjs';
import { parsePostgresURL } from './deploy/scripts/lib/env.mjs';
const [app, migration] = process.argv.slice(2);
const env = loadMergedEnv([app, migration]);
if (env.COMPOSE_PROJECT_NAME !== 'xca-portal-api-production' ||
    env.PUBLIC_ORIGIN !== 'https://portal.xcac.net' || env.API_HOST_PORT !== '8080' ||
    env.POSTGRES_NETWORK !== 'xca_net' || env.XCACTL_DATABASE_URL ||
    env.XCA_BACKEND_IMAGE !== loadMergedEnv([app]).XCA_BACKEND_IMAGE ||
    loadMergedEnv([app]).MIGRATE_DATABASE_URL ||
    Object.keys(loadMergedEnv([migration])).join() !== 'MIGRATE_DATABASE_URL') {
  throw new Error('正式环境目标或配置分工不符');
}
for (const [key, role] of [['API_DATABASE_URL', 'xca_prod_app'], ['MIGRATE_DATABASE_URL', 'xca_prod_migrator']]) {
  const db = parsePostgresURL(env[key], key);
  const q = new URL(env[key]).searchParams;
  if (db.host !== 'postgresql_18_xca' || db.port !== '5432' || db.dbName !== 'xca_production' ||
      db.role !== role || q.size !== 2 || q.get('sslrootcert') !== '/etc/xca/certs/postgres-ca.crt') {
    throw new Error('正式数据库或角色不符');
  }
}
console.log(env.XCA_BACKEND_IMAGE);
JS
prod status
START=$(schema_version)
case "$START" in
  11:false|12:false|13:false|14:false|15:false|16:false|17:false|18:false) printf '版本与中断状态：%s\n' "$START" ;;
  '')
    [[ $(db_read "SELECT count(*) FROM pg_tables WHERE schemaname='public' AND tablename<>'schema_migrations'") == 0 ]]
    printf '版本表为空，仅限确认为新建的空库\n' ;;
  *) printf '版本异常，停止\n' >&2; exit 1 ;;
esac
```

旧版创意大厅 v11 缺少正式邀请预设，旧版创意大厅 v14 缺少正式活动分类。先在隔离副本按[创意大厅升级说明](../docs/architecture/backend-deployment.md#创意大厅授权)核实结构与升级路径。

核对 [正式模板](.env.production.example)、生产主机、实际运行摘要及网络。容器内管理连接和 `xca_net` 必须指向同一 PostgreSQL 实例。`prod config` 只校验配置，不证明运行中的镜像版本或数据库结构。`db_read` 只做授权范围内的只读核对。不要用迁移角色运行 API 或 `xcactl`。

### 只读核对全局管理员

以下函数适用于干净的正式 v11 至 v18。统计所有 `access_admin` 历史、当前未撤销数、启用账户的未撤销数及同时满足三项全局分配和有效账户、成员资格的人数。判断恢复资格看历史与完整人数，不能只看角色目录或单项分配。空库只定义函数，不查询业务表。

```bash
FULL_SQL="SELECT u.id FROM public.users u
  JOIN public.memberships m ON m.user_id=u.id
  JOIN public.role_assignments a ON a.user_id=u.id
  WHERE u.status='active' AND m.status='active' AND a.scope='global'
    AND a.revoked_at IS NULL AND a.role_id IN ('access_admin','activity_admin','membership_admin')
  GROUP BY u.id HAVING count(DISTINCT a.role_id)=3"
check_admins() {
  local row
  row=$(db_read "SELECT count(*), count(*) FILTER (WHERE a.revoked_at IS NULL),
    count(*) FILTER (WHERE a.revoked_at IS NULL AND u.status='active'),
    (SELECT count(*) FROM ($FULL_SQL) f)
    FROM public.role_assignments a JOIN public.users u ON u.id=a.user_id
    WHERE a.role_id='access_admin' AND a.scope='global'")
  [[ $row =~ ^[0-9]+\|[0-9]+\|[0-9]+\|[0-9]+$ ]]
  IFS='|' read -r HISTORY OPEN ENABLED FULL <<< "$row"
  printf '历史=%s 未撤销=%s 启用且未撤销=%s 有效全局管理员=%s\n' "$HISTORY" "$OPEN" "$ENABLED" "$FULL"
}
read_target() {
  read -r -p '经独立身份核验且获批的账户 UUID：' UUID
  [[ $UUID =~ ^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$ ]]
  MEMBER=$(db_read "SELECT coalesce(m.status,'none') FROM public.users u
    LEFT JOIN public.memberships m ON m.user_id=u.id WHERE u.id='$UUID' AND u.status='active'")
  [[ $MEMBER == active || $MEMBER == none ]]
  printf '成员状态：%s\n' "$MEMBER"
}
check_target() {
  [[ $(db_read "SELECT count(*) FROM ($FULL_SQL) f WHERE f.id='$UUID'") == 1 ]]
  check_admins
}
if [[ -n $START ]]; then check_admins; fi
```

| 只读结果 | 决定 |
| --- | --- |
| `FULL > 0` | 禁止初始化或恢复。核实至少一位完整管理员可登录并持有对应 RP 的 Passkey。v12 迁移会结束其余不完整的角色管理员分配，不补权 |
| `HISTORY > 0` 且 `FULL = 0` | 取得独立的恢复审批。v11 按本手册先离线恢复再迁移。`ENABLED > 0` 时迁移器也会在将 v12 标记为 `dirty` 前拒绝升级 |
| `HISTORY = 0` | 不能恢复。迁移后由获批人员首次初始化，不能通过授予角色组代替 |

**到此停止。** 在审批人确认目标、摘要、备份恢复演练、角色变更范围和必要的恢复人选前，不修改配置、不停服务、不执行 `up`、`migrate` 或任何 CLI 写入。预检不保留锁，停写后须重新核对。命令失败、目标不符、结果异常或缺少审批时均停止，不跳过断言。

## 停写与备份

暂停公网和内部入口，等待在途请求完成。停止其他实例、后台写入、运维任务及所有旧版 CLI，禁止自动重启。确认仅剩本项目的 API 待停止。`prod down` 会移除同一项目的孤立容器，不适用于共用项目名的环境，不移除外部 PostgreSQL。首次空库部署无服务可停，仍须确认没有写入方。

```bash
read -r -p '已获停写与备份审批，输入 xca_production：' CONFIRM
[[ $CONFIRM == xca_production ]]
if [[ -n $START ]]; then prod down; fi
prod status
check_start
[[ $(db_read "SELECT count(*) FROM pg_stat_activity WHERE datname=current_database()
  AND pid<>pg_backend_pid() AND backend_type='client backend'") == 0 ]]
if [[ -n $START ]]; then check_admins; fi
BACKUP_DIR=/etc/xca/backups
mkdir -p "$BACKUP_DIR"
[[ ! -L $BACKUP_DIR && -O $BACKUP_DIR && $(stat -c %a "$BACKUP_DIR") == 700 ]]
DUMP="xca_production-pre-d42-$(date -u +%Y%m%dT%H%M%SZ).dump"
[[ ! -e $BACKUP_DIR/$DUMP && ! -e $BACKUP_DIR/$DUMP.sha256 ]]
prod backup --container "$PG_CONTAINER" --os-user "$PG_OS_USER" \
  --admin-user "$PG_ADMIN_ROLE" --out "$BACKUP_DIR/$DUMP"
(cd "$BACKUP_DIR" && sha256sum -c "$DUMP.sha256")
```

将备份、校验值和版本记录按审批要求隔离保管。归档目录和校验和通过不等于恢复成功。先验证可在独立实例恢复并核对原权限、成员及历史，再授权后续变更。预检人数变化须重新审批。

## 选定发布镜像

正式升级和首次部署使用核验过的 v18 镜像。已在 v18 做应急恢复时沿用核实过的当前摘要，不切换版本。只更新镜像引用，不运行初始化脚本，不更换密钥、数据库或网络。

```bash
read -r -p '已核验且获批的 D4.2 镜像摘要（含 sha256:）：' DIGEST
[[ $DIGEST =~ ^sha256:[0-9a-f]{64}$ ]]
IMAGE="ghcr.io/xaufe-ca/xca-portal-backend@$DIGEST"
node --input-type=module - "$APP" "$MIG" "$IMAGE" "$START" <<'JS'
import { loadMergedEnv } from './deploy/scripts/deploy.mjs';
import { updateImageReference } from './deploy/scripts/lib/env.mjs';
const [app, migration, image, start] = process.argv.slice(2);
const current = () => loadMergedEnv([app, migration]).XCA_BACKEND_IMAGE;
if (start !== '18:false' && current() !== image) updateImageReference(app, image);
if (current() !== image) throw new Error('镜像摘要不符');
JS
prod config
prod pull
prod verify-tls --require-tls13 --require-pqc-kex
check_start
```

Compose 将 `APP_ENV` 固定为 `production`。`xcactl` 使用 `xca_prod_app`，没有启动 API 或自动迁移的依赖。`prod migrate` 才使用 `xca_prod_migrator`。TLS 探测成功不代表迁移成功。

## 受控恢复

仅适用于已有角色管理员历史但有效全局管理员为零的停写库。升级前只允许此处使用本次发布的 CLI 离线恢复，不能启动旧版 Web 补授。v18 应急恢复也使用同一命令。没有历史或已有完整管理员时跳过本节。

依据独立审批记录核实目标账户 UUID，不能使用邀请 UUID、登录名或角色分配 UUID。目标必须是启用账户，无成员关系或已有有效成员资格。不能借恢复清除 `pending`、`suspended`、`left` 或账户停用。无合格人选时保持停写并升级处理，不能直接写库。`OP` 对应可追溯主机身份，原因填写变更依据，不含私人资料、邮箱或凭据。

```bash
[[ $START == 11:false || $START == 12:false || $START == 13:false || $START == 14:false || $START == 15:false || $START == 16:false || $START == 17:false || $START == 18:false ]]
check_start
check_admins
(( HISTORY > 0 && FULL == 0 ))
read_target
read -r -p '运维操作者标识：' OP
read -r -p '批准恢复全部三项角色的原因：' REASON
xcactl rbac recover --user-id "$UUID" --operator "$OP" --reason "$REASON" \
  --allow-production --confirm recover
check_start
check_target
(( FULL == 1 ))
```

恢复先撤销目标不完整的旧 `access_admin` 分配并记 `role.revoked`，再按需建立成员关系、补授缺失的普通角色，最后新建角色管理员分配。既有普通角色不重复授予。核对新分配的 `role.recover` 与本次其他事件在同一事务，不能仅凭命令退出码继续。以下只读查询不输出原因和账户资料。

```bash
db_read "SELECT e.correlation_id, e.actor_source, e.operation, e.role_id, e.after_state
  FROM public.audit_events e WHERE e.correlation_id IN (
    SELECT a.correlation_id FROM public.audit_events a JOIN public.role_assignments r
      ON r.id=a.role_assignment_id WHERE a.operation='role.recover'
      AND r.user_id='$UUID' AND r.role_id='access_admin' AND r.revoked_at IS NULL)
  ORDER BY e.occurred_at, e.id"
```

核实已审批的目标具有三项分配，保留关联 UUID。恢复已经是独立提交的写入，不能用恢复前备份直接覆盖。若为 v18 应急恢复，跳过迁移，转到 [启动与切换](#启动与切换)。

## 迁移至 v18

仅限正式 v11 至 v17 或按模板建好的新空库。`migrate up` 会执行全部待用迁移。已有数据库在迁移前再次只读核对完整授权，保留邀请、分配和审计基数。旧版有授权历史却仍无完整管理员时不得继续。按[个人资料升级检查](../docs/architecture/backend-deployment.md#个人资料升级检查)排除非正式 v13、v14 结构，核对[活动分类与签到节点](../docs/architecture/activities.md#运维与回退交接)升级和回退条件。停写并备份后，核对新连接的 `gallery.app_role`。新库由 `pg-init` 设置。已有正式库若未设置，由获批的数据库管理员执行 `ALTER DATABASE xca_production SET gallery.app_role TO 'xca_prod_app'`，再以新连接核对。

```bash
[[ $START == 11:false || $START == 12:false || $START == 13:false || $START == 14:false || $START == 15:false || $START == 16:false || $START == 17:false || -z $START ]]
check_start
invitation_counts() {
  db_read "SELECT count(*), count(*) FILTER (WHERE account_type='member'),
    count(approval_assignment_id), coalesce(sum(cardinality(department_slugs)),0) FROM public.invitations"
}
closure_count() {
  db_read "SELECT count(*) FROM public.audit_events e JOIN public.role_assignments r
    ON r.id=e.role_assignment_id WHERE e.operation='role.revoked' AND e.role_id='access_admin'
    AND e.actor_source='cli' AND e.operator='migration-v12' AND r.revoked_at IS NOT NULL"
}
EXPECT_FULL=0
EXPECT_OPEN=0
EXPECT_CLOSED=0
if [[ -n $START ]]; then
  check_admins
  (( HISTORY == 0 || FULL > 0 ))
  EXPECT_FULL=$FULL
  EXPECT_OPEN=$OPEN
  if [[ $START == 11:false ]]; then
    EXPECT_CLOSED=$((OPEN - FULL))
    EXPECT_OPEN=$FULL
  fi
  BEFORE_CLOSED=$(closure_count)
  BEFORE_INVITES=$(invitation_counts)
  BEFORE_GRANTS=$(db_read 'SELECT count(*) FROM public.role_assignments')
fi
[[ $(db_read "SELECT current_setting('gallery.app_role', true)") == xca_prod_app ]]
read -r -p '备份恢复及角色预检已通过，输入 migrate-000018：' CONFIRM
[[ $CONFIRM == migrate-000018 ]]
prod migrate
[[ $(schema_version) == 18:false ]]
[[ $(db_read "SELECT has_schema_privilege('xca_prod_app','gallery','USAGE')
  AND has_table_privilege('xca_prod_app','gallery.access','SELECT')
  AND NOT has_table_privilege('xca_prod_app','gallery.access','INSERT,UPDATE,DELETE,TRUNCATE')
  AND has_table_privilege('xca_prod_app','gallery.projects','INSERT')
  AND has_table_privilege('xca_prod_app','gallery.reviews','INSERT')") == t ]]
check_admins
(( FULL == EXPECT_FULL && OPEN == EXPECT_OPEN ))
[[ $(db_read "SELECT count(*) FROM public.roles WHERE requires_active_member
  AND web_delegable=(id<>'access_admin') AND id IN ('membership_admin','activity_admin','access_admin')") == 3 ]]
[[ $(db_read 'SELECT count(*) FROM public.permissions') == 17 ]]
if [[ $START == 11:false || -z $START ]]; then
  [[ $(db_read 'SELECT count(*) FROM public.invitations WHERE cardinality(roles)<>0 OR approval_access_id IS NOT NULL OR approval_activity_id IS NOT NULL') == 0 ]]
fi
if [[ -n $START ]]; then
  [[ $(invitation_counts) == "$BEFORE_INVITES" ]]
  [[ $(db_read 'SELECT count(*) FROM public.role_assignments') == "$BEFORE_GRANTS" ]]
  [[ $(closure_count) == $((BEFORE_CLOSED + EXPECT_CLOSED)) ]]
fi
```

[迁移 000012](../backend/migrations/000012_role_approvals.up.sql) 不补权，保留完整全局管理员并撤销其余未结束的角色管理员分配，包括停用账户的分配。按 `migration-v12` 核对逐项撤销审计。原邀请的成员审批与部门不变，角色集合均为空。计数核对不能替代在隔离副本比对历史明细。

## 启动与切换

确认 `18:false` 后再启动。旧 API 会显示已删除的签到节点，不得与新版混跑。`prod up` 会再次执行 `migrate up`，没有待执行迁移时不重复应用。首次启用 OIDC 的环境先按 [OIDC 部署交接](README.md#6-oidc-部署交接) 完成独立准备，不给日常 CLI 注入专用凭据。

```bash
[[ $(schema_version) == 18:false ]]
prod up
prod status
curl -fsS http://127.0.0.1:8080/healthz
curl -fsS http://127.0.0.1:8080/readyz
[[ $(schema_version) == 18:false ]]
check_admins
```

确认正式 API 使用批准的摘要、状态为 `healthy` 且两个探针均返回 `200`。在 EdgeOne Makers 切换 [同版 Nuxt SSR 与正式代理配置](README.md#5-宝塔-nginx-与-edgeone-makers-配置)。保持公共入口关闭，只对获批人员开放。刷新旧标签页，废弃旧确认窗口与未提交证明。

用实际运行角色核对 [审计只读与迁移权限隔离](../docs/architecture/backend-deployment.md#d4-数据库升级检查)。确认角色目录不能增删，角色分配不能删除或改写授予历史，运行角色不拥有业务表，不可修改版本表。核对代理不缓存私人响应、不记录正文、凭据或邀请链接。

正式来源为 `https://portal.xcac.net`。上线前核对经批准的 `PASSKEY_MANAGEMENT_ENABLED=true`、`WEBAUTHN_RP_ID=portal.xcac.net` 和 `WEBAUTHN_RP_NAME=XCA`，让管理员在正式 RP 登记可用凭据。管理开关与登录开关独立。关闭管理、没有可用凭据或来源不符时不能用预览凭据或近期 OTP 代替全局管理员操作的 Passkey。

## 首位全局管理员

仅限 `18:false` 且从未建立过角色管理员分配。已完成受控恢复或已有全局管理员时跳过。若已有独立核实的启用账户，跳过邀请创建。否则先签发普通邀请，不发邮件，不包含成员、部门或角色。确认进程参数和容器访问受控后操作。

```bash
[[ $(schema_version) == 18:false ]]
check_admins
(( HISTORY == 0 ))
read -r -p '运维操作者标识：' OP
read -r -s -p '受邀邮箱：' EMAIL; printf '\n'
read -r -p '登录名：' LOGIN
read -r -p '显示名：' DISPLAY_NAME
read -r -p '批准普通邀请的原因：' REASON
xcactl create --email "$EMAIL" --login "$LOGIN" --display-name "$DISPLAY_NAME" \
  --ttl 168h --operator "$OP" --reason "$REASON" --allow-production
unset EMAIL LOGIN DISPLAY_NAME REASON
```

1. 邀请码仅显示一次。通过可信渠道交付并清理剪贴板，不写入查询参数、命令、文件或日志。受邀人到 `https://portal.xcac.net/` 首页终端运行 `login`，选择邀请激活，输入邀请码、受邀邮箱及 OTP。
2. 本人在同一浏览器核实 `/api/v1/auth/session` 的登录名与 `identity.user_id`，再核实 `/api/v1/account/me` 的 `account.id` 相同。仅经受控渠道传递账户 UUID，不导出响应或 Cookie。
3. 运维人员独立核实身份和授予全部三项职责的审批。无成员记录时命令在同一事务内创建 `pending`、确认 `active`，再授予角色。已有 `active` 关系直接复用。没有独立的成员初始化步骤。

```bash
[[ $(schema_version) == 18:false ]]
check_admins
(( HISTORY == 0 ))
read_target
read -r -p '运维操作者标识：' OP
read -r -p '批准首位全局管理员的原因：' REASON
xcactl rbac bootstrap --user-id "$UUID" --operator "$OP" --reason "$REASON" \
  --allow-production --confirm bootstrap
check_target
(( FULL == 1 ))
```

## 日常授权

已有全局管理员时，优先通过 Web 向其他有效成员授权。`xcactl revoke` 不能撤销任何带角色的邀请，须由全局管理员在 Web 撤销。Web 授予 `full_admin` 或创建、撤销全局管理员邀请只接受 Passkey，混合批次也不能降级。

需要第二位全局管理员时，先核实其身份、有效成员资格、职责审批与可用认证方式。未激活邀请不计入管理员人数。

以下仅供另行批准的日常 CLI 授权，确认使用当前正式 v18 配置及镜像。`grant-bundle` 不能创建成员或替代恢复。不要在生产环境重复执行以验证幂等性。

```bash
[[ $(schema_version) == 18:false ]]
check_admins
(( FULL > 0 ))
read_target
[[ $MEMBER == active ]]
read -r -p '运维操作者标识：' OP
read -r -p '批准授予全局管理员的原因：' REASON
xcactl rbac grant-bundle --user-id "$UUID" --bundle full_admin \
  --operator "$OP" --reason "$REASON" --allow-production --confirm grant-bundle
check_target
```

仅批准内容和活动两项时使用 `--bundle operations_admin`，不执行上例的全局管理员授予或 `check_target`，改为按批准清单核实。只批准一项时使用 `rbac grant --role membership_admin` 或 `rbac grant --role activity_admin`，保留相同的账户、操作者、原因和生产标志，确认参数改为 `--confirm grant`。禁止单授 `access_admin`。已具备整个角色组时新增分配为零，不补写审计。

## 权限验收

1. `check_admins` 必须显示至少一位完整全局管理员，且 `OPEN` 等于 `FULL`。本人重新读取 `/api/v1/account/membership` 和 `/api/v1/account/permissions`，核对主体、`active` 状态、三项角色与 [权限矩阵](../docs/architecture/authorization.md#权限矩阵)。核实可访问角色、邀请和两个审计域。仅内容管理员不得出现带角色的邀请选项。
2. 新建成员应为版本 2、加入时间非空且无部门。按关联 UUID 核对 `membership.created`、`membership.status_changed` 和每项实际新增普通角色的 `role.granted`。角色管理员的初始化和恢复分别记 `role.bootstrap`、`role.recover`。日常角色组按新增分配逐条记 `role.granted`。核对操作者、原因与获批目标，已有分配不重记。
3. 在隔离环境用真实浏览器按 [邀请和激活](../docs/architecture/admin.md#邀请和激活) 验证全局管理员邀请、Passkey、激活角色与关联审计，确认旧邀请不会产生新角色。生产只核对获批操作，不为验收创建额外授权或尝试撤销最后一位管理员。
4. 全部符合审批结果后再恢复流量和计划任务。留存版本、健康状态、计数、备份校验值和审计关联记录，关闭维护会话。

## 故障与恢复

使用 [部署 CLI](UPDATE.md) 时，先查 `status`、`history --json` 与原部署 ID。若已停服、迁移失败、库版本不明或留有锁，保持入口停写，不得重复运行 `up`、`migrate` 或自动恢复备份。按本节核对数据和权限，人工验收后才可用 `recover --deployment-id` 核销中断记录。该命令不修复数据库。

- `last_full_admin`：停止撤销、停用或成员状态转换。经批准建立另一位全局管理员并确认实际生效后，重新审查原变更。不能用暂停再恢复或补回普通角色恢复最高权限。
- `assignment_conflict`：核对历史、启用状态、成员状态和实际分配。无成员记录不符合日常授予条件。不得绕过 `pending`、`suspended` 或 `left`。HTTP 不公开受控 CLI 的详细诊断。
- 证明失效、邀请审批撤销或凭据丢失：核对邀请状态和审计，撤销仍有效的原邀请后重新审批。重新授予同名角色不能恢复旧审批。不要重发写请求或记录凭据。
- 超时、输出丢失、事务结果不明：只读核对版本、目标、每条分配和关联审计，不自动重试。迁移或健康检查失败保持停写，按需在受控会话检查 `schema_version`、`prod status` 和 `prod logs --tail 100`。`dirty`、结构不符或无法核实版本时不得执行恢复命令、改号、跳过迁移或启动旧程序。
- `prod down` 只停止项目，`rollback` 只切换镜像。存在带角色的邀请、Web 授予或撤销角色管理员的历史、`invitation_full_admin` 或 `rbac_full_admin` 证明记录时，[v12 回退](../backend/migrations/000012_role_approvals.down.sql) 不允许退至 v11。已过期、撤销、使用的记录仍计入。没有上述记录也不能直接换回旧版，旧版不执行完整角色条件。存在成员邀请时同样不得退至 v10。
- 有签到节点或场次使用 8 至 14 秒换码间隔时，不允许退回 v12，已关闭的场次也计入。不得清除或修改历史以绕过限制。
- [个人资料回退限制](../docs/architecture/backend-deployment.md#个人资料升级检查) 保护成员档案状态、真实姓名和已填写的学院、专业及班级，回退不恢复原邮箱。
- 回退 v18 会删除创意大厅作品、审核记录和授权。先保全三张表并验证备份。
- [活动回退限制](../docs/architecture/activities.md#运维与回退交接) 保护多分类关联、分类变更和节点删除审计。
- 优先使用兼容 v18 的修复版本。保全变更后的数据库、邀请、审批、角色、成员、审计和配置。`restore --confirm` 会清理目标对象，只在另行批准的隔离实例按 [恢复说明](README.md#4-镜像发布tlspqc-校验与运维) 校验备份、恢复并核对属主和运行权限。核对新写入、会话与撤销记录，防止重新启用旧凭据或已撤销权限。另行审批数据处置和切换，禁止直接覆盖正式新写入。数据库属主与主机管理员仍须独立管控，应用审计不能防止特权人员篡改。
