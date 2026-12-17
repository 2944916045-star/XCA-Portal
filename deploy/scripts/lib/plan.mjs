import { readFileSync } from "node:fs";
import { dirname } from "node:path";
import { parseEnvFile, validateEnv } from "./env.mjs";
import { backupPath, checkSpace, inspectJournal, journalPath, privatePath } from "./journal.mjs";
import { live, model, verifyRuntime } from "./runtime.mjs";
import { diagnostic, showPlan } from "./terminal.mjs";
import { parseImageReference } from "./validate.mjs";

const targetCommands = ["update", "plan", "rollback"];
const common = [
  "envFile",
  "migrateEnvFile",
  "dryRun",
  "yes",
  "nonInteractive",
  "noColor",
  "json",
  "container",
  "adminUser",
  "osUser",
  "requireDigest",
];

export function validateOptions(ctx) {
  const { command, options, envFiles } = ctx;
  const extra = {
    update: ["approveMigration"],
    rollback: ["image"],
    recover: ["deploymentId"],
    backup: ["out", "adminDatabase"],
  };
  const allowed = new Set([...common, ...(extra[command] ?? [])]);
  if (targetCommands.includes(command)) {
    allowed.add("digest");
    allowed.add("release");
  }
  if (Object.keys(options).some((key) => !allowed.has(key)))
    throw new Error(`Unsupported option for ${command}`);
  if (
    !options.envFile ||
    envFiles.length !== (options.migrateEnvFile ? 2 : 1) ||
    options.envFile === options.migrateEnvFile
  ) {
    throw new Error("Specify one --config-file and optionally one distinct --migrate-file");
  }
  if ([options.digest, options.release, options.image].filter(Boolean).length > 1)
    throw new Error("Specify exactly one target");
  if (options.digest && !/^sha256:[a-f0-9]{64}$/.test(options.digest))
    throw new Error("Expected --digest sha256:<64 lowercase hex characters>");
  if (options.release && !/^sha-[a-f0-9]{12}$/.test(options.release))
    throw new Error("Expected --release sha-<12 lowercase hex characters>");
  if (
    targetCommands.includes(command) &&
    !ctx.ui.interactive &&
    !(options.digest || options.release || options.image)
  ) {
    throw new Error("Non-interactive mode requires --digest or --release");
  }
  if (command === "recover" && !options.deploymentId)
    throw new Error("Specify --deployment-id for a reviewed interruption");
}

function integer(raw, fallback) {
  if (!raw) return fallback;
  if (!/^[1-9]\d{0,7}$/.test(raw))
    throw new Error("Invalid disk or backup retention setting; expected a positive integer");
  return Number(raw);
}

export function loadSettings(ctx) {
  validateOptions(ctx);
  const { options, env, record } = ctx;
  for (const file of ctx.envFiles) {
    privatePath(dirname(file), true);
    privatePath(file);
    const contents = readFileSync(file, "utf8");
    const values = parseEnvFile(file, contents);
    if (
      file === options.envFile &&
      targetCommands.includes(ctx.command) &&
      (contents.match(/^\s*XCA_BACKEND_IMAGE\s*=/gm)?.length !== 1 ||
        !/^\s*XCA_BACKEND_IMAGE=/m.test(contents))
    ) {
      throw new Error("Expected one XCA_BACKEND_IMAGE= entry in the runtime configuration");
    }
    if (file === options.migrateEnvFile && Object.keys(values).join() !== "MIGRATE_DATABASE_URL") {
      throw new Error("--migrate-file must contain only MIGRATE_DATABASE_URL");
    }
    if (options.migrateEnvFile && file === options.envFile && values.MIGRATE_DATABASE_URL)
      throw new Error("Duplicate migration credentials");
    ctx.files.set(file, contents);
    Object.assign(env, values);
  }
  env.POSTGRES_NETWORK ||= "xca_net";
  ctx.root = journalPath(options.envFile, env.COMPOSE_PROJECT_NAME);
  record.environment = env.COMPOSE_PROJECT_NAME;
  options.container ??= env.DEPLOY_PG_CONTAINER || undefined;
  options.adminUser ??= env.DEPLOY_PG_ADMIN_USER || undefined;
  options.osUser ??= env.DEPLOY_PG_OS_USER || undefined;
  ctx.minBytes = integer(env.DEPLOY_MIN_FREE_MIB, 512) * 1024 * 1024;
  ctx.keep = integer(env.DEPLOY_BACKUP_KEEP, null);
  ctx.ui.log(`${record.environment}  ${record.id}  ${ctx.command}`);
  if (targetCommands.includes(ctx.command)) {
    ctx.ui.progress({
      name: record.stages
        .slice(1)
        .map((item) => item.name)
        .join(" → "),
      status: "PENDING",
    });
  }
}

export function inspectHistory(ctx) {
  const { command, record } = ctx;
  ctx.journal = inspectJournal(ctx.root);
  const { history, unfinished, lock } = ctx.journal;
  if (command === "history" || command === "status") {
    Object.assign(record, { unfinished, lock });
    if (command === "history") record.history = history;
    return;
  }
  if (!ctx.unlock && lock) throw new Error(`Deployment locked: ${lock}`);
  if (command === "recover") {
    if (unfinished.length !== 1 || unfinished[0] !== ctx.options.deploymentId)
      throw new Error("Expected the exact unfinished deployment ID");
    ctx.interrupted = history.find((item) => item.id === unfinished[0]);
  } else if (unfinished.length) {
    throw new Error(
      `Unfinished deployment: ${unfinished.join(", ")}; inspect status and history before recover`,
    );
  }
}

function describe(ctx, current) {
  ctx.record.container = current;
  ctx.record.previousDigest = current.digest;
  ctx.ui.log(`API  ${current.status}  ${current.health ?? "—"}  ${current.digest ?? "—"}`);
}

function database(ctx) {
  ctx.db.checkDatabase(ctx);
  const schema = ctx.db.readSchema(ctx);
  ctx.record.previousSchema = schema.version;
  ctx.record.dirty = schema.dirty;
  ctx.ui.log(`PostgreSQL  v${schema.version}  dirty=${schema.dirty}`);
  if (schema.dirty && ctx.command !== "status")
    throw new Error(`Database migration dirty at v${schema.version}; do not force or retry`);
}

export async function preflight(ctx) {
  const { command, env, record } = ctx;
  if (command === "history") return;
  if (command === "status") {
    describe(ctx, live(ctx));
    try {
      database(ctx);
    } catch (error) {
      record.databaseError = diagnostic(error, env);
      ctx.ui.log(`PostgreSQL  未确认  ${record.databaseError}`);
    }
    return;
  }
  checkSpace(dirname(ctx.options.envFile), ctx.minBytes);
  ctx.run("docker", ["version", "--format", "{{.Server.Version}}"]);
  if (command === "backup") {
    database(ctx);
    describe(ctx, live(ctx));
    if (ctx.options.requireDigest && !parseImageReference(env.XCA_BACKEND_IMAGE).hasDigest) {
      throw new Error("Backup configuration requires an immutable image digest");
    }
    record.backupPath = backupPath(ctx);
    ctx.ui.log(`备份  ${record.backupPath}`);
    return;
  }
  validateEnv(env, true, { requireDigest: true });
  if (
    env.XCACTL_DATABASE_URL ||
    env.NUXT_BACKEND_PROXY_SECRET ||
    Object.keys(env).some((key) => key.startsWith("COMPOSE_") && key !== "COMPOSE_PROJECT_NAME")
  ) {
    throw new Error("Do not include operator credentials, proxy secrets or Compose overrides");
  }
  ctx.run("docker", ["compose", "version"]);
  ctx.release.verifyImageName(ctx, env.XCA_BACKEND_IMAGE);
  await ctx.release.checkRegistry(ctx);
  database(ctx);
  ctx.db.checkMigration(ctx, record.previousSchema, false);
  ctx.previousModel = model(ctx, env.XCA_BACKEND_IMAGE);
  const current = live(ctx, ctx.previousModel);
  describe(ctx, current);
  if (command !== "rollback" && current.health !== "healthy")
    throw new Error("Current API unhealthy; inspect status before changing the deployment");
  if (command === "check" || command === "recover") {
    await verifyRuntime(ctx, ctx.previousModel, current.imageId, record.previousSchema);
  }
}

async function selection(ctx) {
  const { options, ui, release } = ctx;
  if (options.image) return { digest: release.verifyImageName(ctx, options.image) };
  if (options.digest || options.release)
    return { digest: options.digest, release: options.release };
  const choices = await release.listReleases(ctx);
  if (!choices.length) throw new Error("No eligible published backend releases");
  for (const [i, item] of choices.entries()) ui.log(`${i + 1}. ${item.release}  ${item.digest}`);
  const index = await ui.ask("选择发布序号：");
  if (!/^[1-9]\d*$/.test(index) || !choices[Number(index) - 1])
    throw new Error("Invalid release selection");
  return choices[Number(index) - 1];
}

export async function resolveArtifacts(ctx) {
  const { record, release } = ctx;
  const request = targetCommands.includes(ctx.command)
    ? await selection(ctx)
    : { digest: record.previousDigest };
  const target = await release.verifyRelease(ctx, request);
  ctx.target = target;
  Object.assign(record, {
    targetDigest: target.digest,
    targetSchema: target.migrations.length,
    release: target.release,
    revision: target.revision,
  });
  const same = target.digest === record.previousDigest;
  const previous = same
    ? target
    : await release.verifyRelease(ctx, { digest: record.previousDigest });
  record.previousRelease = previous.release;
  record.previousRevision = previous.revision;
  if (
    previous.migrations.length !== record.previousSchema ||
    record.targetSchema < record.previousSchema ||
    record.targetSchema > ctx.db.MAX_SCHEMA ||
    previous.blobs.some(
      (hash, index) =>
        hash !== target.blobs[index] || previous.migrations[index] !== target.migrations[index],
    )
  ) {
    throw new Error(
      "Incompatible or unreviewed migration chain; do not downgrade or rewrite migration history",
    );
  }
  if (ctx.command === "rollback" && record.targetSchema !== record.previousSchema)
    throw new Error("Rollback cannot change the database schema");
  if (ctx.options.approveMigration && ctx.options.approveMigration !== target.digest)
    throw new Error("Migration approval does not match the verified target");
  if (same) {
    if (record.container.health !== "healthy")
      throw new Error("Same digest but API is not healthy");
    ctx.ui.log(`当前版本  ${target.release}  ${target.digest}`);
    return;
  }
  ctx.targetModel = model(ctx, target.image);
  if (!ctx.preview) ctx.imageId = await release.pullRelease(ctx, target);
}

export async function confirmPlan(ctx) {
  const { record, ui, options } = ctx;
  const same = record.previousDigest === record.targetDigest;
  const pending = ctx.target.migrations.slice(record.previousSchema);
  const maintenance = pending.length > 0;
  const actions = maintenance ? ["停写并核对连接", "备份", "迁移"] : ["备份", "核对结构"];
  record.plan = {
    pending,
    maintenance,
    backupPath: same ? null : backupPath(ctx),
    actions: same ? ["同一摘要，不变更"] : [...actions, "切换 API", "健康检查", "写回配置"],
    risk: same
      ? "无变更"
      : maintenance
        ? "须先隔离流量及其他写入方；从备份前停服至验收结束"
        : "替换单实例期间可能短暂中断",
    rollback: maintenance
      ? "迁移后禁止自动回滚，须人工恢复"
      : "仅限相同迁移链和干净版本，不回退数据库",
  };
  showPlan(ui, record);
  if (ctx.preview || same) return;
  if (!options.yes && (!ui.interactive || (await ui.ask("确认执行？[y/N] ")).toLowerCase() !== "y"))
    throw new Error("Deployment not confirmed; automation requires --yes");
  if (maintenance && !options.approveMigration) {
    if (
      !ui.interactive ||
      (await ui.ask("确认迁移审批、恢复演练和入口停写，输入完整目标摘要：")) !== record.targetDigest
    ) {
      throw new Error(
        "Maintenance requires separate --approve-migration <verified digest>; --yes is insufficient",
      );
    }
  }
}
