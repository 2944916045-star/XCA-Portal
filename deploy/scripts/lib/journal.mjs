import { createHash, randomUUID } from "node:crypto";
import {
  closeSync,
  existsSync,
  lstatSync,
  mkdirSync,
  openSync,
  readdirSync,
  readFileSync,
  readSync,
  statfsSync,
  unlinkSync,
  writeFileSync,
} from "node:fs";
import { hostname, userInfo } from "node:os";
import { dirname, join, resolve } from "node:path";
import { writeSecretFile } from "./env.mjs";

const idPattern = /^\d{4}-\d\d-\d\dT\d\d-\d\d-\d\d-\d{3}Z-[a-f0-9-]{36}$/;

export function privatePath(path, directory = false) {
  const info = lstatSync(path);
  const mode = directory ? 0o700 : 0o600;
  if (directory ? !info.isDirectory() : !info.isFile() || info.nlink !== 1) {
    throw new Error(
      `Expected private ${directory ? "directory" : "file"}, not a symlink or hard link: ${path}`,
    );
  }
  if (
    process.platform !== "win32" &&
    (info.uid !== process.getuid() || (info.mode & 0o7777) !== mode)
  ) {
    throw new Error(`Expected owner-only ${mode.toString(8)} permissions: ${path}`);
  }
}

export function journalPath(envFile, project) {
  if (!/^[a-z0-9][a-z0-9_-]{0,62}$/.test(project ?? ""))
    throw new Error("Invalid COMPOSE_PROJECT_NAME");
  return join(dirname(envFile), `.xca-deploy-${project}`);
}

export function newRecord(command, environment) {
  const startedAt = new Date().toISOString();
  return {
    id: `${startedAt.replaceAll(/[:.]/g, "-")}-${randomUUID()}`,
    command,
    environment,
    operator: userInfo().username,
    startedAt,
    finishedAt: null,
    status: "RUNNING",
    rollbackStatus: "SKIPPED",
    previousDigest: null,
    targetDigest: null,
    previousSchema: null,
    targetSchema: null,
    backup: null,
    stages: [],
    requiresRecovery: false,
    exitCode: 0,
  };
}

function parseFile(path) {
  privatePath(path);
  try {
    return JSON.parse(readFileSync(path, "utf8"));
  } catch {
    throw new Error(`Unreadable deployment metadata: ${path}`);
  }
}

export function inspectJournal(root) {
  if (!existsSync(root)) return { history: [], unfinished: [], lock: null };
  privatePath(root, true);
  const lock = join(root, "lock");
  const history = readdirSync(root)
    .filter((name) => name.endsWith(".json"))
    .sort()
    .reverse()
    .map((name) => {
      const record = parseFile(join(root, name));
      if (
        !idPattern.test(record.id) ||
        `${record.id}.json` !== name ||
        !["PASS", "SKIPPED", "RUNNING", "FAILED"].includes(record.status)
      ) {
        throw new Error(`Invalid deployment record: ${name}`);
      }
      return record;
    });
  const unfinished = history
    .filter((item) => item.status === "RUNNING" || item.requiresRecovery)
    .map((item) => item.id);
  return { history, unfinished, lock: existsSync(lock) ? lock : null };
}

export function saveRecord(root, record) {
  writeSecretFile(join(root, `${record.id}.json`), `${JSON.stringify(record, null, 2)}\n`);
}

// Never reclaim a stale PID automatically: the container or a migration may still be running.
// 不按旧进程号自动接管锁，容器或迁移仍可能运行。
export function acquire(root, id) {
  mkdirSync(root, { recursive: true, mode: 0o700 });
  privatePath(root, true);
  const path = join(root, "lock");
  try {
    writeFileSync(path, JSON.stringify({ id, host: hostname(), pid: process.pid }), {
      flag: "wx",
      mode: 0o600,
      flush: true,
    });
  } catch (error) {
    if (error.code === "EEXIST") throw new Error(`Deployment locked: ${path}`);
    throw error;
  }
  return () => {
    if (parseFile(path).id !== id) throw new Error("Deployment lock ownership changed");
    unlinkSync(path);
  };
}

export function checkSpace(path, minBytes) {
  let directory = path;
  while (!existsSync(directory)) {
    const parent = dirname(directory);
    if (parent === directory) throw new Error("Backup filesystem is unavailable");
    directory = parent;
  }
  const { bsize, bavail } = statfsSync(directory);
  if (bsize * bavail < minBytes)
    throw new Error(`Insufficient disk space at ${directory} (minimum ${minBytes} bytes)`);
}

export function backupPath(ctx) {
  const automatic = join(ctx.root, "backups", `${ctx.record.id}.dump`);
  const file = ctx.options.out ? resolve(ctx.options.out) : automatic;
  if ([file, `${file}.sha256`].some((path) => lstatSync(path, { throwIfNoEntry: false }))) {
    throw new Error("Refusing to overwrite an existing backup or checksum");
  }
  if (existsSync(dirname(file))) privatePath(dirname(file), true);
  checkSpace(dirname(file), ctx.minBytes);
  return file;
}

// Positional reads keep the descriptor at byte zero for subsequent restore.
// 按偏移读取，不改变恢复命令使用的文件描述符位置。
export function digestFile(fd) {
  const hash = createHash("sha256");
  const buffer = Buffer.allocUnsafe(1024 * 1024);
  let offset = 0;
  for (;;) {
    const n = readSync(fd, buffer, 0, buffer.length, offset);
    if (!n) break;
    hash.update(buffer.subarray(0, n));
    offset += n;
  }
  return hash.digest("hex");
}

// Only prune successful, automatically named archives. Failed attempts remain recovery evidence.
// 只轮换成功任务的自动命名归档，失败任务的备份留作恢复依据。
export function rotate(ctx) {
  if (!ctx.keep || !ctx.record.backup || ctx.options.out) return;
  const directory = join(ctx.root, "backups");
  privatePath(directory, true);
  const backups = ctx.journal.history.filter(
    (item) => item.status === "PASS" && item.backup?.path === join(directory, `${item.id}.dump`),
  );
  for (const { backup } of backups.slice(ctx.keep - 1)) {
    const hash = `${backup.path}.sha256`;
    if (!existsSync(backup.path) || !existsSync(hash)) continue;
    privatePath(backup.path);
    privatePath(hash);
    const fd = openSync(backup.path, "r");
    try {
      if (
        readFileSync(hash, "utf8").split(/\s/)[0] !== backup.sha256 ||
        digestFile(fd) !== backup.sha256
      ) {
        throw new Error("Retention checksum conflict; preserve old backups");
      }
    } finally {
      closeSync(fd);
    }
    unlinkSync(backup.path);
    unlinkSync(hash);
  }
}
