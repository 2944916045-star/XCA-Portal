# 后端更新与恢复

在运行 Docker 的 Linux 主机上，从仓库根目录执行。已有服务的日常命令是 `node deploy/scripts/deploy.mjs update -c "$APP" -m "$MIG"`。先选版本，再核对计划。没有新迁移时只需普通确认；相同摘要且当前服务健康时不更换容器。

## 首次接入

使用受信任的仓库检出，保留 `deploy/` 和[发布索引校验脚本](../scripts/ci/package-retention.mjs)。需要 Node.js 22 或更新的受支持版本、Docker Engine、Compose v2、Buildx、Cosign 和支持 `gh attestation verify` 的 GitHub CLI。Docker 服务端须为 Linux amd64 或 arm64，支持 `compose up --wait` 和 `run --pull never`。配置只读 GitHub 仓库、证明及包读取权限，按需登录 GHCR。不要把令牌放进命令、环境文件或日志。数据库容器内需要 `psql`、`pg_dump`、`pg_restore`，本地套接字须允许获批管理角色连接。

以下示例使用 Bash。将 `CONFIG_DIR`、`PG_CONTAINER`、`PG_ADMIN_ROLE`、`CA_CERT`、`PROXY_CIDRS` 和 `DIGEST` 设为审批通过的实际值。配置目录须在仓库外，按环境分开。`DIGEST` 是完整的 `sha256:` 加 64 位小写十六进制数，不是平台清单摘要或本地镜像 ID。

```bash
set -euo pipefail
set +x
umask 077
: "${CONFIG_DIR:?}" "${PG_CONTAINER:?}" "${PG_ADMIN_ROLE:?}" "${CA_CERT:?}" "${PROXY_CIDRS:?}" "${DIGEST:?}"
install -d -m 700 "$CONFIG_DIR"
APP="$CONFIG_DIR/api.env"
MIG="$CONFIG_DIR/migrate.env"
CLI=deploy/scripts/deploy.mjs
IMAGE_REF="ghcr.io/xaufe-ca/xca-portal-backend@$DIGEST"
cosign verify --certificate-identity 'https://github.com/XAUFE-CA/XCA-Portal/.github/workflows/quality.yml@refs/heads/main' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com "$IMAGE_REF"
gh attestation verify "oci://$IMAGE_REF" --repo XAUFE-CA/XCA-Portal \
  --cert-identity 'https://github.com/XAUFE-CA/XCA-Portal/.github/workflows/quality.yml@refs/heads/main' \
  --source-ref refs/heads/main --deny-self-hosted-runners
node "$CLI" init --env production -c "$APP" -m "$MIG" --image "$IMAGE_REF" \
  --proxy-secret-file "$CONFIG_DIR/proxy.env" --ca-cert-path "$CA_CERT" --trusted-proxy-cidrs "$PROXY_CIDRS"
node "$CLI" pg-init -c "$APP" -m "$MIG" --container "$PG_CONTAINER" --admin-user "$PG_ADMIN_ROLE" \
  --write-hba "$CONFIG_DIR/pg_hba.candidate"
```

只在首次建库时执行上述初始化。确认交互提示中的镜像仍为已核验的引用。按[首次部署手册](RUNBOOK-D1.md)配置网络、数据库证书、访问规则、SMTP、门户及代理。`pg-init` 只生成待审查的 HBA 文件，不直接应用。管理角色不是 `postgres` 时，将 `DEPLOY_PG_ADMIN_USER` 设为实际角色。证书私钥、代理共享密钥及 `XCACTL_DATABASE_URL` 均不进入运行配置。预览环境用 `--env staging` 和另一套独立配置。

首次启动或从旧实验结构接入不走 `update`。先完成[正式环境审批、恢复演练和版本检查](RUNBOOK-D4.2.md)，分步执行，失效即停止。以下启动命令仅适用于已获准初始化的新库，不能用于恢复中断任务。

```bash
node "$CLI" config -c "$APP" -m "$MIG" --require-digest
node "$CLI" pull -c "$APP" -m "$MIG" --require-digest
node "$CLI" verify-tls -c "$APP" -m "$MIG" --require-tls13 --require-pqc-kex
node "$CLI" backup -c "$APP" -m "$MIG" --container "$PG_CONTAINER" --admin-user "$PG_ADMIN_ROLE"
# 核对备份及审批后启动，up 会执行待用迁移。
node "$CLI" up -c "$APP" -m "$MIG" --require-digest
node "$CLI" check -c "$APP" -m "$MIG"
```

## 日常更新与自动化

`APP` 和 `MIG` 分别指向已有运行文件和迁移文件。Linux 要求当前用户持有普通文件，权限为 `0600`，直接父目录为 `0700`。迁移文件只含 `MIGRATE_DATABASE_URL`；旧版合并配置可省略 `-m`，但快照也会包含迁移凭据。每套环境只使用一个固定配置目录和项目名。

```bash
# 交互式选版并更新
node deploy/scripts/deploy.mjs update -c "$APP" -m "$MIG"

# 只读检查和预览
node "$CLI" check -c "$APP" -m "$MIG"
node "$CLI" status -c "$APP" --no-color
node "$CLI" history -c "$APP" --json
node "$CLI" plan -c "$APP" -m "$MIG" --release "sha-${COMMIT:0:12}"
node "$CLI" update -c "$APP" -m "$MIG" --digest "$DIGEST" --dry-run --json

# 以下是两种独立的选版方式，不要顺序执行
node "$CLI" update -c "$APP" -m "$MIG" --release "sha-${COMMIT:0:12}" --yes
node "$CLI" update -c "$APP" -m "$MIG" --digest "$DIGEST" --yes --json
```

- `COMMIT` 为发布提交的完整小写 Git 哈希。交互列表来自 GitHub Container Registry（GHCR）的单一 `sha-` 标签版本。选中后再校验；不接受 `latest`、任意分支、其他仓库或签名缺失的旧镜像。无终端、`--non-interactive` 或 `--json` 时不提示选版；更新、计划和回滚必须显式指定目标。自动应用须加 `--yes`。`--no-color` 或 `NO_COLOR` 关闭颜色。
- `plan`、`check`、`status`、`history` 和 `--dry-run` 不拉取镜像、不启动任务容器、不写配置、锁或部署记录。允许读取远程索引、签名证明和本机状态，外部工具可能更新本机信任缓存。`status` 供诊断，数据库不可用时查看 `databaseError`；门禁使用 `check`。`history` 不访问 Docker 或数据库。
- 实际更新先加锁。按[发布工作流](../.github/workflows/quality.yml)核验当前与目标 OCI 索引、Cosign 身份、OIDC 颁发者、GitHub SLSA 构建来源及提交。按提交读取迁移文件名与 Git 对象标识，禁止改写已用迁移、降级或超出已审查的 v18。升级至 v18 前按[创意大厅授权](../docs/architecture/backend-deployment.md#创意大厅授权)核对数据库运行角色。只按固定摘要拉取，最多三次，再核对平台、镜像 ID 和发布标签。此时取消只会留下审计记录和本机镜像缓存。
- 变更前保留运行配置，使用目标镜像验证数据库 TLS 1.3 与 PQC 密钥交换。没有待用迁移时保留旧 API 至替换，单实例仍可能短暂中断。新 API 启动最多等待 75 秒；回环 `/healthz`、`/readyz` 和门户匿名 `GET /api/v1/auth/session` 每次最多 4 秒，最多三轮。禁止重定向，要求访客身份为空且响应不缓存。不要公开内部探针、注入共享密钥或关闭认证。核对容器配置、镜像和数据库版本后，才原子写回 `XCA_BACKEND_IMAGE`。

### 迁移审批

有待用迁移一律按不兼容变更处理。先核对[正式升级限制](RUNBOOK-D4.2.md)，完成独立恢复演练和审批，暂停入口、旧实例、其他写入方及自动重启，保留部署主机经原门户入口进行访客核验的能力。不要提前移除受管 API。交互模式须另行输入完整目标摘要。自动化只能在独立审批通过后传入审核过的同一摘要，不可从候选自动生成批准值。

```bash
node "$CLI" update -c "$APP" -m "$MIG" --digest "$DIGEST" --yes \
  --approve-migration "$APPROVED_DIGEST" --json
```

CLI 停止旧 API，确认无其他数据库客户端，备份并复核版本，再运行一次现有 `migrate up`。业务约束和完整结构检查仍由迁移器执行。`--yes` 不能绕过审批、脏状态或管理员历史限制。若变更要求先恢复本次新生成的归档并再次审批，使用正式手册分步执行，不用无人值守更新。验收门户、授权、会话及新写入后由操作者恢复流量。

## 备份与部署记录

```bash
node "$CLI" backup -c "$APP" -m "$MIG"
node "$CLI" backup -c "$APP" -m "$MIG" --out "$BACKUP_DIR/$BACKUP_NAME.dump" --json
```

默认目录是运行配置同级的 `.xca-deploy-<COMPOSE_PROJECT_NAME>/`。每次变更保存 `<部署 ID>.json`，记录操作者、时间、阶段状态与耗时、摘要、结构版本、备份、结果、恢复建议及回滚状态。ID 含 UTC 时间和随机标识。`<部署 ID>.previous.env` 是含密钥的独立快照，禁止上传至 CI、工单或日志。记录不是防篡改审计，按制度另行加密归档。Windows 开发机须自行收紧 ACL。

`backups/<部署 ID>.dump` 是 PostgreSQL 自定义归档，另有 `.sha256`。检查文件权限、目录条目和全量解码，不覆盖已有文件。校验不代替在隔离实例恢复。无运行容器时历史中的运行摘要可为空。备份、快照和记录默认不删除。

可选配置只写入运行文件：

| 配置 | 作用 |
| --- | --- |
| `DEPLOY_PG_CONTAINER` | 可指定容器名或 ID；仍须与数据库主机在指定 Docker 网络中唯一匹配。也可用 `--container`。 |
| `DEPLOY_PG_ADMIN_USER`、`DEPLOY_PG_OS_USER` | 管理角色和容器用户，默认 `postgres`，命令行 `--admin-user`、`--os-user` 优先。 |
| `DEPLOY_MIN_FREE_MIB` | 配置与备份文件系统所需最少可用空间，默认 512 MiB。根据实际归档大小提高阈值，另查 Docker 数据盘容量。 |
| `DEPLOY_BACKUP_KEEP` | 经批准设为正整数后，仅保留最近指定数量的成功自动备份。失败任务、自选路径和校验冲突的归档保留。按数量轮换不能替代异地归档和按天留存。 |
| `DEPLOY_GITHUB_MIRROR` | 如 `https://cache.example.org/github`，使用 curl 匿名读取候选列表，不传 GitHub 凭据，不跟随跳转。 |
| `DEPLOY_GHCR_MIRROR` | 如 `cache.example.org/ghcr.io`，只用于按摘要获取镜像。切换前确认当前引用仍属于官方仓库或已配置镜像源。 |

镜像源不替代官方验证。仍须能访问 GitHub、GHCR 和签名信任服务；已删除的发布或无法验证的旧摘要会阻断操作。保留运行版本及候选回滚版本的包和证明。

## 回滚与中断恢复

从 `history --json` 取出经审批的 `previousDigest` 作为 `PREVIOUS_DIGEST`。确认旧程序也兼容当前数据语义、权限与门户版本。回滚复用验签、备份和探测，要求相同的完整迁移链、干净版本和可核实的当前容器；不运行 `migrate` 或 `restore`。

```bash
node "$CLI" rollback -c "$APP" -m "$MIG" --digest "$PREVIOUS_DIGEST" --dry-run
node "$CLI" rollback -c "$APP" -m "$MIG" --digest "$PREVIOUS_DIGEST" --yes --json
# 旧参数等价写法
node "$CLI" rollback -c "$APP" -m "$MIG" --image "ghcr.io/xaufe-ca/xca-portal-backend@$PREVIOUS_DIGEST"
```

- 验签、拉取或备份失败不继续迁移。若已停服，保持停写。迁移失败须核对 `failedStage`、`error`、原归档、当前结构和 `dirty`，禁止盲目重试、强制改号或自动补权。
- 容器启动或探测失败，仅在未跨迁移、原容器健康、原配置和镜像仍一致、数据库确认干净兼容时自动切回并重新探测。即使切回成功，本次更新仍返回失败。跨版本、结构不明、回滚失败或配置写回失败转人工，保持隔离，优先部署经批准的兼容修复版本。恢复备份须单独审批，仅在隔离实例按[恢复限制](RUNBOOK-D4.2.md#故障与恢复)演练和对账，不覆盖正式新写入。
- 非正常退出时先查 `status`、`history --json` 和记录目录内的 `lock`。核实主机、进程、容器、数据库连接及迁移均已结束，确认没有其他操作者后，由管理员留存并移走失效锁。不要按 PID 或时间自动解锁，不删除历史。锁只协调同一主机、同一目录和项目，不能防止外部 Compose 或跨主机操作。
- 对唯一未完成记录，人工恢复并核实运行配置、已签名镜像、干净数据库和代理链路一致后，使用原 ID 核销。`recover` 再次验签和探测，只写记录，不重放任务、修库或清锁。

```bash
node "$CLI" status -c "$APP" -m "$MIG"
node "$CLI" history -c "$APP" --json
node "$CLI" recover -c "$APP" -m "$MIG" --deployment-id "$DEPLOYMENT_ID" --dry-run
node "$CLI" recover -c "$APP" -m "$MIG" --deployment-id "$DEPLOYMENT_ID" --yes
node "$CLI" check -c "$APP" -m "$MIG"
```

退出码 `0` 表示成功或同摘要跳过，`1` 表示拒绝或执行失败，`2` 表示命令行解析或无法完成结构化结果，`3` 表示变更后需要人工恢复。结合 `status`、`failedStage`、`rollbackStatus` 和 `requiresRecovery` 判断，不按退出码自动重试。原有 `init`、`pki`、`pg-init`、`config`、`pull`、`up`、`migrate`、`down`、`restore`、`logs`、`verify-tls`、`xcactl` 与 `build` 保留手动语义，不提供完整的受管验证。特别是 `up` 会带起迁移依赖，不能代替回滚。`status` 现报告 API、数据库和部署锁，不再透传 Compose 表格。
