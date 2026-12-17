import { spawnSync } from "node:child_process";
import { createInterface } from "node:readline/promises";
import { stripVTControlCharacters } from "node:util";
import { buildSanitizedDockerEnv, redactSecrets } from "./env.mjs";

function databaseSecrets(secrets, value) {
  const password = URL.parse(value)?.password;
  if (!password) return;
  secrets.push(password);
  try {
    secrets.push(decodeURIComponent(password));
  } catch {
    // Keep the encoded value when a malformed URL cannot be decoded.
    // URL 无法解码时仍移除编码后的值。
  }
}

export function diagnostic(error, env = {}) {
  const secrets = [];
  for (const source of [env, process.env]) {
    for (const [key, value] of Object.entries(source)) {
      if (
        !value ||
        !/(password|secret|token|hmac|encryption_key|database_url|authorization|proxy$)/i.test(key)
      )
        continue;
      secrets.push(value);
      if (key.endsWith("DATABASE_URL")) databaseSecrets(secrets, value);
      if (key === "OTP_PREVIOUS_HMAC_KEYS") {
        for (const item of value.split(",")) secrets.push(item.split(":")[1]);
      }
    }
  }
  const message = error instanceof Error ? error.message : String(error);
  return redactSecrets(stripVTControlCharacters(message), secrets)
    .replaceAll(/\b(?:Bearer|Basic)\s+\S+/gi, "<REDACTED>")
    .replaceAll(
      /(?:[\w-]*(?:password|secret|token|hmac_key|encryption_key|authorization|cookie))["']?\s*[:=]\s*[^\r\n]*/gi,
      "<REDACTED>",
    )
    .replaceAll(/(?:github_pat_|gh[pousr]_)[\w-]+/g, "<REDACTED>")
    .replaceAll(/(https?:\/\/)[^/\s@]+@/gi, "$1<REDACTED>@")
    .trim();
}

// Never relay raw command streams or arguments containing configuration and credentials.
// 不转发可能携带配置和凭据的原始命令输出与参数。
export function commandRunner(values) {
  const base = buildSanitizedDockerEnv();
  for (const name of Object.keys(base)) {
    if (
      /^(COMPOSE_|COSIGN_|SIGSTORE_|GH_DEBUG|GH_HOST|DOCKER_DEFAULT_PLATFORM|NUXT_BACKEND_PROXY_SECRET)/i.test(
        name,
      )
    )
      delete base[name];
  }
  return (file, args, { timeout = 30000, env = {}, cwd, raw = false } = {}) => {
    const result = spawnSync(file, args, {
      cwd,
      timeout,
      windowsHide: true,
      encoding: "utf8",
      killSignal: "SIGKILL",
      stdio: ["ignore", "pipe", "pipe"],
      maxBuffer: 8 * 1024 * 1024,
      env: { ...base, NO_COLOR: "1", GH_PROMPT_DISABLED: "1", ...env },
    });
    if (result.error || result.status !== 0) {
      const code = result.error?.code ?? result.signal ?? `exit ${result.status}`;
      const operation =
        args[0] === "compose"
          ? args.find((item) => ["config", "up", "stop", "run", "version"].includes(item))
          : args[0] === "exec"
            ? args.find((item) => ["psql", "pg_dump", "pg_restore"].includes(item))
            : args[0];
      const migration = operation === "run" && args.at(-1) === "migrate";
      const reason = migration ? diagnostic(result.stderr, values) : "";
      throw new Error(`${file} ${operation} (${code})${reason ? `: ${reason}` : ""}`);
    }
    return raw ? result.stdout : result.stdout.trim();
  };
}

async function question(prompt) {
  const rl = createInterface({ input: process.stdin, output: process.stdout });
  const controller = new AbortController();
  rl.once("SIGINT", () => controller.abort());
  rl.once("close", () => controller.abort());
  try {
    return (await rl.question(prompt, { signal: controller.signal })).trim();
  } finally {
    rl.close();
  }
}

export function terminal(options, io) {
  const tty = io.tty ?? Boolean(process.stdin.isTTY && process.stdout.isTTY);
  const interactive = tty && !options.nonInteractive && !options.json;
  const color = tty && !options.noColor && process.env.NO_COLOR === undefined;
  const log = (line) => {
    if (!options.json) (io.log ?? console.log)(line);
  };
  const codes = { RUNNING: 36, PASS: 32, FAILED: 31, SKIPPED: 33, PENDING: 90 };
  return {
    interactive,
    log,
    ask: io.ask ?? question,
    progress({ name, status, durationMs }) {
      const label = color ? `\x1b[${codes[status]}m${status}\x1b[0m` : status;
      log(`${label}  ${name}${durationMs == null ? "" : `  ${durationMs} ms`}`);
    },
  };
}

export function showPlan(ui, record) {
  const { plan, previousDigest, targetDigest, previousSchema, targetSchema } = record;
  ui.log(`镜像  ${record.previousRelease}  ${previousDigest} → ${record.release}  ${targetDigest}`);
  ui.log(
    `结构  v${previousSchema} → v${targetSchema}  ${plan.pending.join(", ") || "无待执行迁移"}`,
  );
  ui.log(`操作  ${plan.actions.join(" → ")}`);
  if (plan.backupPath) ui.log(`备份  ${plan.backupPath}`);
  ui.log(`风险  ${plan.risk}`);
  ui.log(`回滚  ${plan.rollback}`);
}

export function report(result, options) {
  if (options.json) return console.log(JSON.stringify(result));
  if (result.history) {
    for (const entry of result.history) {
      console.log(
        `${entry.id}  ${entry.command}  ${entry.status}  ${entry.previousDigest ?? "—"} → ${entry.targetDigest ?? "—"}  ${entry.rollbackStatus}`,
      );
    }
    if (!result.history.length) console.log("无部署记录");
  }
  if (result.lock) console.log(`锁  ${result.lock}`);
  if (result.unfinished?.length) console.log(`未完成  ${result.unfinished.join(", ")}`);
  if (result.backup) console.log(`备份  ${result.backup.path}  SHA-256 ${result.backup.sha256}`);
  if (result.rollbackStatus !== "SKIPPED") console.log(`回滚  ${result.rollbackStatus}`);
  if (result.error) console.error(`${result.failedStage}: ${result.error}`);
  if (result.rollbackError) console.error(`回滚失败：${result.rollbackError}`);
  if (result.advice) console.error(result.advice);
  console.log(`${result.status}  ${result.environment}  ${result.id}  ${result.durationMs} ms`);
}
