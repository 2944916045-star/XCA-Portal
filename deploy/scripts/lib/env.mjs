import { randomBytes } from "node:crypto";
import {
  chmodSync,
  existsSync,
  mkdirSync,
  readFileSync,
  renameSync,
  unlinkSync,
  writeFileSync,
} from "node:fs";
import { basename, dirname, join, resolve } from "node:path";
import { createInterface } from "node:readline/promises";
import {
  buildSanitizedDockerEnv,
  COMPOSE_MANAGED_KEYS,
  isProductionTarget,
  parseImageReference,
  parsePostgresURL,
  REQUIRED_KEYS,
  redactSecrets,
  validateEnv,
} from "./validate.mjs";

export {
  buildSanitizedDockerEnv,
  COMPOSE_MANAGED_KEYS,
  isProductionTarget,
  parseImageReference,
  parsePostgresURL,
  REQUIRED_KEYS,
  redactSecrets,
  validateEnv,
};

// Generates a 32-byte random Base64 key suitable for OTP_HMAC_KEY or RATE_LIMIT_HMAC_KEY.
// 生成适用于 OTP_HMAC_KEY 或 RATE_LIMIT_HMAC_KEY 的 32 字节随机 Base64 密钥。
export function generateBase64Secret() {
  return randomBytes(32).toString("base64");
}

// Generates a URL-safe random token for database passwords or proxy secrets.
// 生成适用于数据库密码或代理共享密钥的 URL 安全随机凭据。
export function generateUrlSafeSecret(bytes = 24) {
  return randomBytes(bytes).toString("hex");
}

// Sets restrictive POSIX permissions when supported; no-op on Windows.
// 在支持的 POSIX 平台上设置严格文件权限，Windows 下自动跳过。
export function restrictPermissions(targetPath, mode) {
  if (process.platform === "win32") return;
  chmodSync(targetPath, mode);
}

// Windows readers can briefly deny replacement. Retry only the same rename, never unlink the target.
// Windows 读者可能短暂阻止替换；仅重试同一次重命名，绝不先删除目标。
function replaceFile(source, target) {
  for (let delay = 10; ; delay *= 2) {
    try {
      renameSync(source, target);
      return;
    } catch (error) {
      if (process.platform !== "win32" || !["EPERM", "EBUSY"].includes(error.code) || delay > 160)
        throw error;
      Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, delay);
    }
  }
}

// Atomically writes a secret file with 0600 permissions so partial writes never corrupt config.
// 以 0600 权限原子写入敏感配置文件，避免中途失败留下残缺文件。
export function writeSecretFile(filePath, content) {
  const absPath = resolve(filePath);
  const parent = dirname(absPath);
  const createdParent = !existsSync(parent);
  mkdirSync(parent, { recursive: true });
  if (createdParent) restrictPermissions(parent, 0o700);

  const tmpPath = join(
    parent,
    `.${basename(absPath)}.tmp-${process.pid}-${randomBytes(6).toString("hex")}`,
  );
  try {
    writeFileSync(tmpPath, content, { encoding: "utf8", mode: 0o600, flag: "wx", flush: true });
    restrictPermissions(tmpPath, 0o600);
    replaceFile(tmpPath, absPath);
    restrictPermissions(absPath, 0o600);
  } catch (error) {
    try {
      if (existsSync(tmpPath)) unlinkSync(tmpPath);
    } catch {
      // Best-effort cleanup of temp secret file.
    }
    throw error;
  }
}

// Parses KEY=VALUE lines without invoking a shell or printing secret values.
// 解析 KEY=VALUE 配置行，不经过 shell 也不输出敏感值。
export function parseEnvFile(filePath, content = readFileSync(filePath, "utf8")) {
  const values = {};
  for (const [index, raw] of content.split(/\r?\n/).entries()) {
    const line = raw.trim();
    if (!line || line.startsWith("#")) continue;
    const separator = line.indexOf("=");
    if (separator <= 0) {
      throw new Error(`Invalid line ${index + 1} in ${filePath}`);
    }
    values[line.slice(0, separator).trim()] = line.slice(separator + 1);
  }
  return values;
}

function replacePlaceholderUrl(templateUrl, password) {
  return templateUrl.replace(":CHANGE_ME@", `:${password}@`);
}

function renderEnvLines(templateContent, values) {
  const written = new Set();
  const lines = templateContent.split(/\r?\n/).map((line) => {
    const trimmed = line.trim();
    if (!trimmed || trimmed.startsWith("#")) return line;
    const sep = line.indexOf("=");
    if (sep <= 0) return line;
    const key = line.slice(0, sep).trim();
    if (!(key in values)) return line;
    written.add(key);
    return `${key}=${values[key]}`;
  });
  for (const [key, value] of Object.entries(values)) {
    if (!written.has(key)) lines.push(`${key}=${value}`);
  }
  return `${lines.join("\n").replace(/\n+$/, "")}\n`;
}

function applySecretRotation(merged, options) {
  const needsNewOtp = !merged.OTP_HMAC_KEY || merged.OTP_HMAC_KEY.includes("CHANGE_ME");
  if (needsNewOtp) {
    merged.OTP_HMAC_KEY = generateBase64Secret();
    merged.OTP_HMAC_KEY_VERSION = merged.OTP_HMAC_KEY_VERSION || "1";
  } else if (options.rotateOtp) {
    const currentVersion = Number.parseInt(merged.OTP_HMAC_KEY_VERSION || "1", 10);
    const prevEntry = `${currentVersion}:${merged.OTP_HMAC_KEY}`;
    const existingPrev = (merged.OTP_PREVIOUS_HMAC_KEYS || "").trim();
    merged.OTP_PREVIOUS_HMAC_KEYS = existingPrev ? `${existingPrev},${prevEntry}` : prevEntry;
    merged.OTP_HMAC_KEY_VERSION = String(currentVersion + 1);
    merged.OTP_HMAC_KEY = generateBase64Secret();
  }
  const needsRateKey =
    !merged.RATE_LIMIT_HMAC_KEY || merged.RATE_LIMIT_HMAC_KEY.includes("CHANGE_ME");
  if (needsRateKey || options.rotateRateLimit) {
    let next = generateBase64Secret();
    while (next === merged.OTP_HMAC_KEY) next = generateBase64Secret();
    merged.RATE_LIMIT_HMAC_KEY = next;
  }
}

// Reads a secret from TTY without echoing characters or displaying any existing secret value.
// 在不回显明文字符且不显示既有密钥的前提下从终端读取敏感输入。
export function promptSecret(
  label,
  hasExistingSecret,
  { input = process.stdin, output = process.stdout } = {},
) {
  const hint = hasExistingSecret
    ? "already set; leave blank to keep"
    : "placeholder; leave blank to keep";
  output.write(`${label} [${hint}]: `);

  return new Promise((resolvePrompt, rejectPrompt) => {
    const canRaw = Boolean(input.isTTY && typeof input.setRawMode === "function");
    const prevRaw = Boolean(input.isRaw);
    if (canRaw) input.setRawMode(true);
    input.resume();
    let value = "";
    let settled = false;

    const cleanup = () => {
      input.off("data", onData);
      input.off("end", onEnd);
      input.off("error", onError);
      if (canRaw) input.setRawMode(prevRaw);
      input.pause();
    };
    const finish = (result) => {
      if (settled) return;
      settled = true;
      cleanup();
      output.write("\n");
      resolvePrompt(result.trim());
    };
    const onError = (err) => {
      if (settled) return;
      settled = true;
      cleanup();
      rejectPrompt(err);
    };
    const onEnd = () => finish(value);
    const onData = (chunk) => {
      const str = chunk.toString("utf8");
      for (const ch of str) {
        if (ch === "\u0003") {
          settled = true;
          cleanup();
          output.write("\n");
          rejectPrompt(new Error("Interactive input cancelled"));
          return;
        }
        if (ch === "\r" || ch === "\n") {
          finish(value);
          return;
        }
        if (ch === "\u007f" || ch === "\b") {
          value = value.slice(0, -1);
          continue;
        }
        value += ch;
      }
    };

    input.on("data", onData);
    input.on("end", onEnd);
    input.on("error", onError);
  });
}

async function promptInteractiveValues(merged, io = {}) {
  const input = io.input ?? process.stdin;
  const output = io.output ?? process.stdout;
  const askPlain = async (label, key) => {
    const rl = createInterface({ input, output });
    try {
      const current = merged[key] ?? "";
      const shown = current.includes("CHANGE_ME") ? "" : current;
      const answer = (await rl.question(`${label}${shown ? ` [${shown}]` : ""}: `)).trim();
      if (answer) merged[key] = answer;
    } finally {
      rl.close();
    }
  };
  await askPlain("Backend image reference (XCA_BACKEND_IMAGE)", "XCA_BACKEND_IMAGE");
  await askPlain(
    "Trusted proxy CIDRs (TRUSTED_PROXY_CIDRS, e.g. 172.28.0.1/32)",
    "TRUSTED_PROXY_CIDRS",
  );
  await askPlain("SMTP host (leave blank to keep placeholder)", "SMTP_HOST");
  await askPlain("SMTP port (465 implicit or 587 starttls)", "SMTP_PORT");
  await askPlain("SMTP TLS mode (implicit|starttls)", "SMTP_TLS_MODE");
  await askPlain("SMTP username (leave blank to keep placeholder)", "SMTP_USERNAME");
  const hasPassword = Boolean(merged.SMTP_PASSWORD && !merged.SMTP_PASSWORD.includes("CHANGE_ME"));
  const smtpPassword = await promptSecret("SMTP password", hasPassword, { input, output });
  if (smtpPassword) merged.SMTP_PASSWORD = smtpPassword;
  await askPlain("Sender address (MAIL_FROM)", "MAIL_FROM");
}

// Idempotently initializes or rotates deployment env files without silently overwriting existing secrets.
// 幂等初始化或轮换部署环境文件，绝不静默覆盖已有密钥与配置。
export async function initEnvironment(deployDir, options) {
  const envName = options.env || "staging";
  if (envName !== "staging" && envName !== "production") {
    throw new Error("--env must be staging or production");
  }
  const templatePath = resolve(deployDir, `.env.${envName}.example`);
  const templateText = readFileSync(templatePath, "utf8");
  const templateValues = parseEnvFile(templatePath);

  const envFile = resolve(options.envFile);
  const existing = existsSync(envFile) ? parseEnvFile(envFile) : {};
  const merged = { ...templateValues, ...existing };

  if (options.migrateEnvFile && existsSync(resolve(options.migrateEnvFile))) {
    Object.assign(merged, parseEnvFile(resolve(options.migrateEnvFile)));
  }

  if (merged.MIGRATE_DATABASE_URL.includes(":CHANGE_ME@")) {
    merged.MIGRATE_DATABASE_URL = replacePlaceholderUrl(
      merged.MIGRATE_DATABASE_URL,
      generateUrlSafeSecret(24),
    );
  }
  if (merged.API_DATABASE_URL.includes(":CHANGE_ME@")) {
    merged.API_DATABASE_URL = replacePlaceholderUrl(
      merged.API_DATABASE_URL,
      generateUrlSafeSecret(24),
    );
  }

  applySecretRotation(merged, options);

  if (options.image) merged.XCA_BACKEND_IMAGE = options.image;
  if (options.trustedProxyCidrs) merged.TRUSTED_PROXY_CIDRS = options.trustedProxyCidrs;
  if (options.caCertPath) merged.POSTGRES_CA_CERT_PATH = options.caCertPath;
  if (options.postgresNetwork) merged.POSTGRES_NETWORK = options.postgresNetwork;

  if (!options.nonInteractive && process.stdin.isTTY) {
    await promptInteractiveValues(merged);
  }

  if (options.migrateEnvFile) {
    const migratePath = resolve(options.migrateEnvFile);
    const migrateLine = `MIGRATE_DATABASE_URL=${merged.MIGRATE_DATABASE_URL}\n`;
    writeSecretFile(migratePath, migrateLine);
    const runtimeValues = { ...merged };
    delete runtimeValues.MIGRATE_DATABASE_URL;
    const filteredTemplate = templateText
      .split(/\r?\n/)
      .filter((line) => !line.trim().startsWith("MIGRATE_DATABASE_URL="))
      .join("\n");
    writeSecretFile(envFile, renderEnvLines(filteredTemplate, runtimeValues));
  } else {
    writeSecretFile(envFile, renderEnvLines(templateText, merged));
  }

  if (options.proxySecretFile) {
    const proxyPath = resolve(options.proxySecretFile);
    const current = existsSync(proxyPath) ? parseEnvFile(proxyPath) : {};
    if (!current.NUXT_BACKEND_PROXY_SECRET || options.rotateProxySecret) {
      const secret = generateUrlSafeSecret(32);
      writeSecretFile(
        proxyPath,
        `# Shared secret between EdgeOne Makers Nitro and BaoTa Nginx (do not pass to Go API)\nNUXT_BACKEND_PROXY_SECRET=${secret}\n`,
      );
    }
  }

  console.log(`Initialized ${envName} environment at ${envFile} (existing secrets preserved)`);
  if (options.migrateEnvFile) {
    console.log(`Separated migration credentials at ${resolve(options.migrateEnvFile)}`);
  }
  if (options.proxySecretFile) {
    console.log(`Proxy shared secret ready at ${resolve(options.proxySecretFile)}`);
  }
}

// Keep line endings and every other setting intact during rollout and rollback.
// 更新及回滚只改镜像，保留原换行符和其余配置。
export function updateImageReference(envFile, newImage) {
  const absPath = resolve(envFile);
  const content = readFileSync(absPath, "utf8");
  const entry = /^[ \t]*XCA_BACKEND_IMAGE=[^\r\n]*/m;
  if (!entry.test(content)) {
    throw new Error(`XCA_BACKEND_IMAGE entry not found in ${absPath}`);
  }
  writeSecretFile(
    absPath,
    content.replace(entry, () => `XCA_BACKEND_IMAGE=${newImage}`),
  );
}
