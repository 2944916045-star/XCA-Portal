import { spawnSync } from "node:child_process";
import { createHash, randomBytes } from "node:crypto";
import {
  copyFileSync,
  existsSync,
  mkdirSync,
  readFileSync,
  renameSync,
  unlinkSync,
  writeFileSync,
} from "node:fs";
import { basename, dirname, join, resolve } from "node:path";
import { parseEnvFile, parsePostgresURL, redactSecrets, restrictPermissions } from "./env.mjs";

function assertSafeIdentifier(value, label) {
  if (!/^[a-z][a-z0-9_]{0,62}$/.test(value)) {
    throw new Error(`Unsafe PostgreSQL identifier for ${label}: ${value}`);
  }
}

function escapeSqlLiteral(value) {
  return value.replaceAll("'", "''");
}

function runDockerExec(args, input = undefined, binaryStdout = false, secrets = []) {
  const res = spawnSync("docker", args, {
    input,
    encoding: binaryStdout ? undefined : "utf8",
    windowsHide: true,
    maxBuffer: 64 * 1024 * 1024,
  });
  if (res.error || res.status !== 0) {
    const rawErr = (binaryStdout ? res.stderr?.toString("utf8") : res.stderr) || res.error?.message;
    throw new Error(`docker ${args[0]} failed: ${redactSecrets(rawErr, secrets)}`);
  }
  return res.stdout;
}

function writeBinarySecretAtomic(outPath, buffer) {
  const absPath = resolve(outPath);
  const parent = dirname(absPath);
  const created = !existsSync(parent);
  mkdirSync(parent, { recursive: true });
  if (created) restrictPermissions(parent, 0o700);
  const tmpPath = join(
    parent,
    `.${basename(absPath)}.tmp-${process.pid}-${randomBytes(6).toString("hex")}`,
  );
  try {
    writeFileSync(tmpPath, buffer, { mode: 0o600 });
    restrictPermissions(tmpPath, 0o600);
    renameSync(tmpPath, absPath);
    restrictPermissions(absPath, 0o600);
  } catch (error) {
    try {
      if (existsSync(tmpPath)) unlinkSync(tmpPath);
    } catch {
      // Best-effort temp cleanup.
    }
    throw error;
  }
}

// Inspects the IPv4 subnet assigned to a Docker network for tight pg_hba.conf scoping.
// 查询 Docker 网络实际分配的 IPv4 子网，用于收敛 pg_hba.conf 访问来源。
export function inspectNetworkSubnet(networkName) {
  const res = spawnSync(
    "docker",
    ["network", "inspect", "--format", "{{(index .IPAM.Config 0).Subnet}}", networkName],
    { encoding: "utf8", windowsHide: true },
  );
  if (res.error || res.status !== 0) return "";
  return res.stdout.trim();
}

// Renders a tightly scoped pg_hba.conf replacing template placeholders with the actual DB, roles, and subnet.
// 使用实际数据库、角色与 Docker 子网渲染收敛后的 pg_hba.conf。
export function renderPgHba(templateContent, { dbName, migratorRole, appRole, xcaSubnet }) {
  assertSafeIdentifier(dbName, "database");
  assertSafeIdentifier(migratorRole, "migrator role");
  assertSafeIdentifier(appRole, "app role");
  if (!xcaSubnet || !/^[0-9a-fA-F:.]+\/\d{1,3}$/.test(xcaSubnet)) {
    throw new Error(`Invalid Docker network subnet for pg_hba.conf: ${xcaSubnet}`);
  }
  return templateContent
    .replaceAll("__DB_NAME__", dbName)
    .replaceAll("__MIGRATOR_ROLE__", migratorRole)
    .replaceAll("__APP_ROLE__", appRole)
    .replaceAll("__XCA_NET_SUBNET__", xcaSubnet);
}

// Builds post-restore SQL that reassigns all public objects to the migrator role and enforces least-privilege app grants.
// 生成恢复后权限修复 SQL：将 public 下对象归属迁回迁移角色、重授业务表 DML 并撤销 schema_migrations 权限。
export function buildPostRestorePrivilegeSql(dbName, migratorRole, appRole) {
  assertSafeIdentifier(dbName, "database");
  assertSafeIdentifier(migratorRole, "migrator role");
  assertSafeIdentifier(appRole, "app role");
  return [
    "\\set ON_ERROR_STOP on",
    `ALTER DATABASE "${dbName}" OWNER TO "${migratorRole}";`,
    `REVOKE ALL ON DATABASE "${dbName}" FROM PUBLIC;`,
    `GRANT CONNECT, TEMP ON DATABASE "${dbName}" TO "${migratorRole}";`,
    `GRANT CONNECT ON DATABASE "${dbName}" TO "${appRole}";`,
    `REVOKE CREATE ON SCHEMA public FROM PUBLIC;`,
    `REVOKE ALL ON SCHEMA public FROM "${appRole}";`,
    `GRANT USAGE, CREATE ON SCHEMA public TO "${migratorRole}";`,
    `GRANT USAGE ON SCHEMA public TO "${appRole}";`,
    "DO $$",
    "DECLARE obj record;",
    "BEGIN",
    "  FOR obj IN SELECT tablename FROM pg_tables WHERE schemaname = 'public' LOOP",
    `    EXECUTE format('ALTER TABLE public.%I OWNER TO %I', obj.tablename, '${migratorRole}');`,
    "  END LOOP;",
    "  FOR obj IN SELECT sequencename FROM pg_sequences WHERE schemaname = 'public' LOOP",
    `    EXECUTE format('ALTER SEQUENCE public.%I OWNER TO %I', obj.sequencename, '${migratorRole}');`,
    "  END LOOP;",
    "  FOR obj IN SELECT viewname FROM pg_views WHERE schemaname = 'public' LOOP",
    `    EXECUTE format('ALTER VIEW public.%I OWNER TO %I', obj.viewname, '${migratorRole}');`,
    "  END LOOP;",
    "END $$;",
    `GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO "${appRole}";`,
    `GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO "${appRole}";`,
    "DO $$",
    "BEGIN",
    "  IF to_regclass('gallery.projects') IS NOT NULL THEN",
    `    ALTER SCHEMA gallery OWNER TO "${migratorRole}";`,
    `    ALTER TABLE gallery.projects OWNER TO "${migratorRole}";`,
    `    ALTER TABLE gallery.access OWNER TO "${migratorRole}";`,
    `    ALTER TABLE gallery.reviews OWNER TO "${migratorRole}";`,
    `    GRANT USAGE ON SCHEMA gallery TO "${appRole}";`,
    `    GRANT SELECT ON gallery.access TO "${appRole}";`,
    `    GRANT SELECT, INSERT, UPDATE (status) ON gallery.projects TO "${appRole}";`,
    `    GRANT SELECT, INSERT ON gallery.reviews TO "${appRole}";`,
    "  END IF;",
    "  IF to_regclass('public.schema_migrations') IS NOT NULL THEN",
    `    EXECUTE format('ALTER TABLE public.schema_migrations OWNER TO %I', '${migratorRole}');`,
    `    EXECUTE format('REVOKE ALL ON TABLE public.schema_migrations FROM PUBLIC, %I', '${appRole}');`,
    `    EXECUTE format('GRANT ALL ON TABLE public.schema_migrations TO %I', '${migratorRole}');`,
    "  END IF;",
    "END $$;",
    `ALTER DEFAULT PRIVILEGES FOR ROLE "${migratorRole}" IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO "${appRole}";`,
    `ALTER DEFAULT PRIVILEGES FOR ROLE "${migratorRole}" IN SCHEMA public GRANT USAGE, SELECT ON SEQUENCES TO "${appRole}";`,
  ].join("\n");
}

// Ensures the dedicated XCA Docker network exists without disrupting existing networks.
// 确保独立的 XCA Docker 网络存在，且不影响既有网络配置。
export function ensureNetwork(networkName) {
  const inspect = spawnSync("docker", ["network", "inspect", networkName], {
    encoding: "utf8",
    windowsHide: true,
  });
  if (inspect.status === 0) {
    console.log(`Docker network ${networkName} already exists`);
    return inspectNetworkSubnet(networkName);
  }
  runDockerExec(["network", "create", "--driver", "bridge", networkName]);
  console.log(`Created dedicated Docker network ${networkName}`);
  return inspectNetworkSubnet(networkName);
}

function loadDatabaseRoles(envFiles) {
  const merged = {};
  for (const file of envFiles) Object.assign(merged, parseEnvFile(file));
  if (!merged.MIGRATE_DATABASE_URL || !merged.API_DATABASE_URL) {
    throw new Error("Both MIGRATE_DATABASE_URL and API_DATABASE_URL are required");
  }
  const migrator = parsePostgresURL(merged.MIGRATE_DATABASE_URL, "MIGRATE_DATABASE_URL", true);
  const app = parsePostgresURL(merged.API_DATABASE_URL, "API_DATABASE_URL", true);
  if (migrator.dbName !== app.dbName) {
    throw new Error("MIGRATE_DATABASE_URL and API_DATABASE_URL must target the same database");
  }
  if (migrator.role === app.role) {
    throw new Error("Migration role and runtime app role must be distinct");
  }
  assertSafeIdentifier(migrator.dbName, "database");
  assertSafeIdentifier(migrator.role, "migrator role");
  assertSafeIdentifier(app.role, "app role");
  return { merged, migrator, app };
}

// Idempotently provisions an isolated database and least-privilege migrator/app roles on an existing PostgreSQL container.
// 在既有 PostgreSQL 容器上幂等初始化独立数据库及分离的迁移/运行角色，不破坏既有数据库。
export function initPostgresDatabase(deployDir, envFiles, options) {
  const { merged, migrator, app } = loadDatabaseRoles(envFiles);
  const network = merged.POSTGRES_NETWORK || "xca_net";
  const subnet = ensureNetwork(network);

  if (options.backupComposeFile) {
    const src = resolve(options.backupComposeFile);
    if (!existsSync(src)) throw new Error(`Compose file to backup not found: ${src}`);
    const stamp = new Date().toISOString().replaceAll(/[:.]/g, "-");
    const dst = `${src}.bak-${stamp}`;
    copyFileSync(src, dst);
    console.log(`Backed up PostgreSQL compose configuration to ${dst}`);
  }

  const container = options.container || "postgresql_18_xca-postgresql_18_xca-1";
  const adminUser = options.adminUser || "postgres";
  const template = readFileSync(resolve(deployDir, "postgres/init-db.sql.template"), "utf8");
  const sql = template
    .replaceAll("__DB_NAME__", migrator.dbName)
    .replaceAll("__MIGRATOR_ROLE__", migrator.role)
    .replaceAll("__MIGRATOR_PASSWORD__", escapeSqlLiteral(migrator.password))
    .replaceAll("__APP_ROLE__", app.role)
    .replaceAll("__APP_PASSWORD__", escapeSqlLiteral(app.password));

  runDockerExec(
    ["exec", "-u", adminUser, "-i", container, "psql", "-U", adminUser, "-v", "ON_ERROR_STOP=1"],
    sql,
    false,
    [migrator.password, app.password],
  );

  if (options.writeHba) {
    if (!subnet) throw new Error(`Unable to determine subnet for Docker network ${network}`);
    const hbaTemplate = readFileSync(
      resolve(deployDir, "postgres/pg_hba.tls.conf.example"),
      "utf8",
    );
    const rendered = renderPgHba(hbaTemplate, {
      dbName: migrator.dbName,
      migratorRole: migrator.role,
      appRole: app.role,
      xcaSubnet: subnet,
    });
    const hbaPath = resolve(options.writeHba);
    mkdirSync(dirname(hbaPath), { recursive: true });
    writeFileSync(hbaPath, rendered, { encoding: "utf8", mode: 0o640 });
    restrictPermissions(hbaPath, 0o640);
    console.log(`Scoped pg_hba.conf written to ${hbaPath} (subnet=${subnet})`);
  }

  console.log(
    `Provisioned database ${migrator.dbName} with separated roles (${migrator.role} DDL, ${app.role} DML-only) in ${container}`,
  );
}

// Creates a verified custom-format logical dump with 0600 permissions and SHA-256 sidecar.
// 生成经过 pg_restore --list 完整性校验的逻辑备份（0600 权限）与 SHA-256 校验文件。
export function backupDatabase(envFiles, options) {
  const merged = {};
  for (const file of envFiles) Object.assign(merged, parseEnvFile(file));
  const target = parsePostgresURL(
    merged.MIGRATE_DATABASE_URL || merged.API_DATABASE_URL,
    "DATABASE_URL",
    true,
  );
  const container = options.container || "postgresql_18_xca-postgresql_18_xca-1";
  const adminUser = options.adminUser || "postgres";
  const outPath = resolve(options.out);

  const dump = runDockerExec(
    [
      "exec",
      "-u",
      adminUser,
      container,
      "pg_dump",
      "-U",
      adminUser,
      "-Fc",
      "--no-owner",
      "--no-privileges",
      target.dbName,
    ],
    undefined,
    true,
    [target.password],
  );
  if (!dump || dump.length === 0) {
    throw new Error(`pg_dump produced an empty archive for ${target.dbName}`);
  }
  const toc = runDockerExec(
    ["exec", "-u", adminUser, "-i", container, "pg_restore", "--list"],
    dump,
  );
  const entries = toc
    .split(/\r?\n/)
    .filter((line) => line.trim() && !line.trim().startsWith(";")).length;
  if (entries === 0) {
    throw new Error(`Backup archive integrity verification failed: empty TOC for ${target.dbName}`);
  }

  writeBinarySecretAtomic(outPath, dump);
  const sha256 = createHash("sha256").update(dump).digest("hex");
  writeBinarySecretAtomic(
    `${outPath}.sha256`,
    Buffer.from(`${sha256}  ${basename(outPath)}\n`, "utf8"),
  );
  console.log(
    `Backup verified (${entries} TOC entries) and written to ${outPath} (${dump.length} bytes, sha256=${sha256})`,
  );
}

// Verifies archive integrity and checksum before restoring, then reconciles ownership and least-privilege grants.
// 恢复前先验证校验和与归档完整性，恢复后立即修复对象属主、默认权限与业务角色最小权限。
export function restoreDatabase(envFiles, options) {
  if (!options.confirm) {
    throw new Error("Database restore is destructive; pass --confirm to proceed");
  }
  const { migrator, app } = loadDatabaseRoles(envFiles);
  const container = options.container || "postgresql_18_xca-postgresql_18_xca-1";
  const adminUser = options.adminUser || "postgres";
  const inPath = resolve(options.in);
  if (!existsSync(inPath)) throw new Error(`Backup dump file not found: ${inPath}`);

  const dumpBytes = readFileSync(inPath);
  const actualSha = createHash("sha256").update(dumpBytes).digest("hex");
  const expectedSha =
    options.sha256 ||
    (existsSync(`${inPath}.sha256`)
      ? readFileSync(`${inPath}.sha256`, "utf8").trim().split(/\s+/)[0]
      : "");
  if (expectedSha && actualSha !== expectedSha.toLowerCase()) {
    throw new Error(
      `Backup checksum mismatch for ${inPath}: expected ${expectedSha}, got ${actualSha}`,
    );
  }

  // Verify dump archive integrity before touching the live database.
  const toc = runDockerExec(
    ["exec", "-u", adminUser, "-i", container, "pg_restore", "--list"],
    dumpBytes,
  );
  if (!toc.split(/\r?\n/).some((line) => line.trim() && !line.trim().startsWith(";"))) {
    throw new Error(`Backup archive ${inPath} contains no restorable TOC entries`);
  }

  runDockerExec(
    [
      "exec",
      "-u",
      adminUser,
      "-i",
      container,
      "pg_restore",
      "-U",
      adminUser,
      "-d",
      migrator.dbName,
      "--clean",
      "--if-exists",
      "--no-owner",
      "--no-privileges",
      "--exit-on-error",
    ],
    dumpBytes,
    false,
    [migrator.password, app.password],
  );

  const postSql = buildPostRestorePrivilegeSql(migrator.dbName, migrator.role, app.role);
  runDockerExec(
    [
      "exec",
      "-u",
      adminUser,
      "-i",
      container,
      "psql",
      "-U",
      adminUser,
      "-d",
      migrator.dbName,
      "-v",
      "ON_ERROR_STOP=1",
    ],
    postSql,
    false,
    [migrator.password, app.password],
  );
  console.log(
    `Restored ${inPath} into ${migrator.dbName} on ${container} and reconciled ownership (${migrator.role}) and least-privilege grants (${app.role})`,
  );
}
