import { spawnSync } from "node:child_process";
import {
  closeSync,
  fstatSync,
  fsyncSync,
  linkSync,
  lstatSync,
  mkdirSync,
  mkdtempSync,
  openSync,
  rmSync,
  unlinkSync,
  writeFileSync,
} from "node:fs";
import { basename, dirname, join, resolve } from "node:path";
import { buildSanitizedDockerEnv, parsePostgresURL } from "./env.mjs";
import { digestFile, privatePath } from "./journal.mjs";

export const MAX_SCHEMA = 18;

export function assertSafeIdentifier(value, label) {
  if (typeof value !== "string" || !/^[a-z][a-z0-9_]{0,62}$/.test(value)) {
    throw new Error(`Unsafe PostgreSQL identifier for ${label}`);
  }
}

export function postgresAdmin({
  container,
  osUser = "postgres",
  adminUser = "postgres",
  adminDatabase = "postgres",
}) {
  assertSafeIdentifier(adminUser, "database admin role");
  assertSafeIdentifier(adminDatabase, "management database");
  if (!container || !/^[a-zA-Z0-9][a-zA-Z0-9_.-]*$/.test(container)) {
    throw new Error("A valid PostgreSQL container is required");
  }
  if (!/^[a-zA-Z0-9_][a-zA-Z0-9_.-]*$/.test(osUser)) {
    throw new Error("Invalid PostgreSQL OS user");
  }
  return { container, osUser, adminUser, adminDatabase };
}

export function adminExec(
  admin,
  command,
  { input = false, database = admin.adminDatabase, port, readOnly } = {},
) {
  const args = ["exec", "-u", admin.osUser];
  if (input) args.push("-i");
  if (readOnly)
    args.push("-e", "PGOPTIONS=-c default_transaction_read_only=on -c search_path=pg_catalog");
  args.push(admin.container, command);
  if (command === "psql" && database !== null) args.push("-X");
  if (database !== null) args.push("-U", admin.adminUser, "-d", database);
  if (port) args.push("-w", "-h", "/var/run/postgresql", "-p", port);
  return args;
}

function targetURL(env, key) {
  const target = parsePostgresURL(env[key], key);
  assertSafeIdentifier(target.dbName, "database");
  assertSafeIdentifier(target.role, "application role");
  if (new URL(env[key]).searchParams.size !== 2) {
    throw new Error(`${key} must contain only sslmode and sslrootcert parameters`);
  }
  return target;
}

function databaseTarget(env) {
  const target = targetURL(env, env.API_DATABASE_URL ? "API_DATABASE_URL" : "MIGRATE_DATABASE_URL");
  if (env.API_DATABASE_URL && env.MIGRATE_DATABASE_URL) {
    const migration = targetURL(env, "MIGRATE_DATABASE_URL");
    if (
      migration.host !== target.host ||
      migration.port !== target.port ||
      migration.dbName !== target.dbName ||
      migration.role === target.role
    ) {
      throw new Error(
        "Application and migration roles must be distinct and target the same PostgreSQL endpoint",
      );
    }
    target.migrationRole = migration.role;
  }
  return target;
}

function connection(
  ctx,
  container = ctx.options.container ?? ctx.env.DEPLOY_PG_CONTAINER,
  target = databaseTarget(ctx.env),
) {
  const admin = postgresAdmin({ ...ctx.options, container });
  const { dbName, role, migrationRole, port } = target;
  if (
    ["postgres", "template0", "template1", admin.adminDatabase].includes(dbName) ||
    [role, migrationRole].includes(admin.adminUser)
  ) {
    throw new Error(
      "PostgreSQL application database and roles must differ from management credentials",
    );
  }
  return { admin, database: dbName, port };
}

// Resolve aliases across the whole network before pinning exec to an immutable container ID.
// 在整张网络核对别名唯一性，再用不可变的容器 ID 执行管理命令。
export function discover(ctx, host) {
  const network = ctx.env.POSTGRES_NETWORK || "xca_net";
  if (!/^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,62}$/.test(network))
    throw new Error("Invalid PostgreSQL network");
  const members = JSON.parse(
    ctx.run("docker", ["network", "inspect", "--format", "{{json .Containers}}", network]),
  );
  const ids = Object.keys(members ?? {});
  if (!ids.length || ids.some((id) => !/^[0-9a-f]{64}$/.test(id))) {
    throw new Error("Cannot identify running containers on the PostgreSQL network");
  }
  const output = ctx.run("docker", [
    "inspect",
    "--type",
    "container",
    "--format",
    "{{json .NetworkSettings.Networks}}",
    ...ids,
  ]);
  const endpoints = output.split(/\r?\n/).map((line) => JSON.parse(line)[network]);
  if (endpoints.length !== ids.length || endpoints.some((item) => !item)) {
    throw new Error("PostgreSQL network membership changed during inspection");
  }
  const matches = ids.filter((id, index) => {
    const node = endpoints[index];
    return [
      members[id].Name,
      node.IPAddress,
      node.GlobalIPv6Address,
      ...(node.Aliases ?? []),
      ...(node.DNSNames ?? []),
    ].some((name) => name?.toLowerCase() === host.toLowerCase());
  });
  if (matches.length !== 1)
    throw new Error(
      "PostgreSQL hostname must resolve to exactly one container on the configured network",
    );
  const [id] = matches;
  const configured = ctx.options.container ?? ctx.env.DEPLOY_PG_CONTAINER;
  if (
    configured &&
    configured !== members[id].Name &&
    !(configured.length >= 12 && id.startsWith(configured))
  ) {
    throw new Error("Configured PostgreSQL container does not match the database host");
  }
  return id;
}

function query(ctx, sql, { admin, database, port } = connection(ctx)) {
  return ctx.run("docker", [
    ...adminExec(admin, "psql", { database, port, readOnly: true }),
    "-Atq",
    "-v",
    "ON_ERROR_STOP=1",
    "-c",
    sql,
  ]);
}

export function checkDatabase(ctx) {
  const db = databaseTarget(ctx.env);
  const id = discover(ctx, db.host);
  const target = connection(ctx, id, db);
  for (const tool of ["psql", "pg_dump", "pg_restore"]) {
    ctx.run("docker", [...adminExec(target.admin, tool, { database: null }), "--version"]);
  }
  const identity = query(
    ctx,
    `SELECT current_database(), current_setting('port'),
    current_setting('transaction_read_only'), inet_server_addr() IS NULL`,
    target,
  );
  if (identity !== `${target.database}|${target.port}|on|t`) {
    throw new Error(
      "PostgreSQL database, port or read-only socket connection does not match configuration",
    );
  }
  ctx.options.container = id;
}

// A pre-created version table is the only application relation permitted before the first migration.
// 首次迁移前只允许初始化模板预建的版本表及其索引。
function checkEmpty(ctx, present) {
  const empty = query(
    ctx,
    `SELECT NOT EXISTS (
      SELECT FROM pg_namespace WHERE nspname NOT LIKE 'pg\\_%' AND nspname NOT IN ('public','information_schema'))
    AND NOT EXISTS (SELECT FROM pg_class c WHERE c.relnamespace='public'::regnamespace
      AND c.relname <> 'schema_migrations' AND NOT EXISTS (
        SELECT FROM pg_index i WHERE i.indexrelid=c.oid AND i.indrelid=to_regclass('public.schema_migrations')))
    AND NOT EXISTS (SELECT FROM pg_proc WHERE pronamespace='public'::regnamespace)
    AND NOT EXISTS (SELECT FROM pg_type WHERE typnamespace='public'::regnamespace
      AND typname NOT IN ('schema_migrations','_schema_migrations'))
    AND NOT EXISTS (SELECT FROM pg_largeobject_metadata)
    AND ${present ? "NOT EXISTS (SELECT FROM public.schema_migrations)" : "to_regclass('public.schema_migrations') IS NULL"}`,
  );
  if (empty !== "t")
    throw new Error("Missing migration version on a nonempty or unrecognized database");
  return { version: 0, dirty: false };
}

export function readSchema(ctx) {
  const table = query(
    ctx,
    `SELECT CASE WHEN to_regclass('public.schema_migrations') IS NULL THEN 'absent'
    WHEN EXISTS (SELECT FROM pg_class c JOIN pg_attribute a ON a.attrelid=c.oid
      WHERE c.oid=to_regclass('public.schema_migrations') AND c.relkind='r'
        AND a.attnum>0 AND NOT a.attisdropped GROUP BY c.oid
      HAVING count(*)=2 AND bool_and(a.attnotnull AND (
        (a.attname='version' AND a.atttypid='bigint'::regtype) OR
        (a.attname='dirty' AND a.atttypid='boolean'::regtype)))) THEN 'present' ELSE 'invalid' END`,
  );
  if (table === "absent") return checkEmpty(ctx, false);
  if (table !== "present") throw new Error("Invalid PostgreSQL schema_migrations table");
  const row = query(ctx, "SELECT version, dirty::text FROM public.schema_migrations LIMIT 2");
  if (row === "") return checkEmpty(ctx, true);
  const match = /^([1-9]\d*)\|(true|false)$/.exec(row);
  if (!match || !Number.isSafeInteger(Number(match[1]))) {
    throw new Error("Expected one valid schema_migrations row");
  }
  return { version: Number(match[1]), dirty: match[2] === "true" };
}

// Check release landmarks here; the image's Go migration guard checks full fingerprints under lock.
// 此处排除旧实验结构，完整指纹由镜像中的 Go 迁移器在锁内核对。
function checkStructure(ctx, version) {
  const compatible = query(
    ctx,
    `WITH fields AS (
    SELECT c.relname, a.attname FROM pg_class c JOIN pg_attribute a ON a.attrelid=c.oid
    WHERE c.relnamespace='public'::regnamespace AND c.relkind='r' AND a.attnum>0 AND NOT a.attisdropped
  ) SELECT EXISTS (SELECT FROM fields WHERE relname='account_profiles' AND attname='version')
    AND (SELECT count(*) FROM fields WHERE relname='invitations'
      AND attname IN ('account_type','department_slugs','approval_assignment_id','roles','approval_access_id','approval_activity_id'))=${version >= 12 ? 6 : 3}
    AND (SELECT count(*) FROM fields WHERE (relname='account_profiles' AND attname IN ('college','major','class_name'))
      OR (relname='email_challenges' AND attname='profile_request'))=${version >= 13 ? 4 : 0}
    AND (to_regclass('public.activity_categories') IS NOT NULL)=${version >= 14}
    AND EXISTS (SELECT FROM fields WHERE relname='activities' AND attname='${version >= 14 ? "categories" : "category"}')
    AND (EXISTS (SELECT FROM pg_trigger WHERE tgrelid=to_regclass('public.activity_checkpoints')
      AND tgname='audit_activity_checkpoint_delete' AND tgenabled IN ('O','A')))=${version >= 15}
    AND (SELECT count(*) FROM fields WHERE (relname='users' AND attname='profile_setup_pending')
      OR (relname='account_profiles' AND attname='real_name'))=${version >= 16 ? 2 : 0}
    AND (EXISTS (SELECT FROM fields WHERE relname='activity_checkpoints' AND attname='deleted_at'))=${version >= 17}
    AND (${version < 18} OR (
      to_regclass('gallery.access') IS NOT NULL AND to_regclass('gallery.projects') IS NOT NULL
      AND to_regclass('gallery.reviews') IS NOT NULL))`,
  );
  if (compatible !== "t")
    throw new Error("Unrecognized PostgreSQL schema; review RUNBOOK-D4.2 before migrating");
}

function checkAdmins(ctx, version) {
  const counts = query(
    ctx,
    `SELECT count(*), count(*) FILTER (WHERE revoked_at IS NULL),
    (SELECT count(*) FROM (
      SELECT u.id FROM public.users u JOIN public.memberships m ON m.user_id=u.id
      JOIN public.role_assignments a ON a.user_id=u.id
      WHERE u.status='active' AND m.status='active' AND a.scope='global' AND a.revoked_at IS NULL
        AND a.role_id IN ('access_admin','activity_admin','membership_admin')
      GROUP BY u.id HAVING count(DISTINCT a.role_id)=3) complete)
    FROM public.role_assignments WHERE role_id='access_admin' AND scope='global'`,
  );
  if (!/^\d+\|\d+\|\d+$/.test(counts)) throw new Error("Invalid global administrator counts");
  const [history, open, full] = counts.split("|").map(BigInt);
  if (
    history < open ||
    open < full ||
    (history > 0n && full === 0n) ||
    (version >= 12 && open !== full)
  ) {
    throw new Error(
      "Global administrator history requires manual review under RUNBOOK-D4.2; no automatic repair",
    );
  }
}

export function checkMigration(ctx, version, stopped) {
  if (!Number.isInteger(version) || (version !== 0 && (version < 11 || version > MAX_SCHEMA))) {
    throw new Error("Unsupported migration starting version under RUNBOOK-D4.2");
  }
  const current = readSchema(ctx);
  if (current.dirty || current.version !== version)
    throw new Error("PostgreSQL migration version changed or is dirty");
  if (version !== 0) {
    checkStructure(ctx, version);
    checkAdmins(ctx, version);
  }
  if (
    stopped &&
    query(
      ctx,
      `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database()
    AND pid<>pg_backend_pid() AND (backend_type='client backend' OR backend_type IS NULL)`,
    ) !== "0"
  ) {
    throw new Error(
      "Other PostgreSQL clients may still be connected; stop all writers before migration",
    );
  }
}

// Only the TOC is text; binary archives flow directly through file descriptors and never enter logs.
// 仅归档目录以文本返回，二进制归档通过文件描述符传输，不进入日志。
export function runArchive(args, inputFd, outputFd) {
  const list = args.includes("--list");
  const result = spawnSync("docker", args, {
    env: buildSanitizedDockerEnv(),
    stdio: [inputFd ?? "ignore", outputFd ?? (list ? "pipe" : "ignore"), "ignore"],
    encoding: "utf8",
    windowsHide: true,
    timeout: 30 * 60 * 1000,
    maxBuffer: 16 * 1024 * 1024,
  });
  if (result.error || result.status !== 0) {
    throw new Error(`${args.includes("pg_dump") ? "pg_dump" : "pg_restore"} failed or timed out`);
  }
  return result.stdout ?? "";
}

export function verifyArchive(admin, path, run, expectedSha, restore) {
  const fd = openSync(path, "r");
  try {
    const file = fstatSync(fd);
    if (!file.isFile() || !file.size) throw new Error("Empty or invalid PostgreSQL archive");
    const sha256 = digestFile(fd);
    if (expectedSha && sha256 !== expectedSha.toLowerCase())
      throw new Error("Backup checksum mismatch");
    const args = adminExec(admin, "pg_restore", { input: true, database: null });
    for (const flags of [["--list"], ["--exit-on-error", "--file=/dev/null"]]) {
      const input = openSync(path, "r");
      try {
        const current = fstatSync(input);
        if (current.ino !== file.ino || current.dev !== file.dev)
          throw new Error("Backup archive replaced during verification");
        const output = run([...args, ...flags], input, null);
        if (flags[0] === "--list" && !/^\d+;\s+\d+\s+\d+\s+\S/m.test(output)) {
          throw new Error("Backup archive has no restorable TOC entries");
        }
      } finally {
        closeSync(input);
      }
    }
    if (fstatSync(fd).ctimeMs !== file.ctimeMs)
      throw new Error("Backup archive changed during verification");
    restore?.(fd);
    return { path, sha256, bytes: file.size };
  } finally {
    closeSync(fd);
  }
}

// Hard links publish complete files exclusively, even if a competing writer created a dangling symlink.
// 用硬链接独占发布完整文件，即使并发写入方创建了悬空符号链接也不会覆盖。
export function backup(ctx, outPath) {
  const { admin, database, port } = connection(ctx);
  const path = resolve(outPath);
  const sidecar = `${path}.sha256`;
  const parent = dirname(path);
  if (/[\r\n\\]/.test(basename(path)))
    throw new Error("Invalid backup filename for SHA-256 sidecar");
  mkdirSync(parent, { recursive: true, mode: 0o700 });
  privatePath(parent, true);
  if (lstatSync(path, { throwIfNoEntry: false }) || lstatSync(sidecar, { throwIfNoEntry: false })) {
    throw new Error("Refusing to overwrite an existing backup or SHA-256 sidecar");
  }
  const stage = mkdtempSync(join(parent, ".pg-dump-"));
  const archive = join(stage, "archive");
  const checksum = join(stage, "sha256");
  const run = ctx.runArchive ?? runArchive;
  try {
    const fd = openSync(archive, "wx", 0o600);
    try {
      run(
        [
          ...adminExec(admin, "pg_dump", { database, port }),
          "-Fc",
          "--no-owner",
          "--no-privileges",
        ],
        null,
        fd,
      );
      fsyncSync(fd);
    } finally {
      closeSync(fd);
    }
    privatePath(archive);
    const { bytes, sha256 } = verifyArchive(admin, archive, run);
    writeFileSync(checksum, `${sha256}  ${basename(path)}\n`, {
      flag: "wx",
      mode: 0o600,
      flush: true,
    });
    privatePath(checksum);
    linkSync(checksum, sidecar);
    try {
      linkSync(archive, path);
    } catch (error) {
      unlinkSync(sidecar);
      throw error;
    }
    return { path, bytes, sha256 };
  } finally {
    rmSync(stage, { recursive: true, force: true });
  }
}
