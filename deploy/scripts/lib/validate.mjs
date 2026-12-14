import { existsSync, readFileSync, statSync } from "node:fs";
import { isIP } from "node:net";

export const REQUIRED_KEYS = [
  "COMPOSE_PROJECT_NAME",
  "XCA_BACKEND_IMAGE",
  "API_HOST_PORT",
  "POSTGRES_CA_CERT_PATH",
  "MIGRATE_DATABASE_URL",
  "API_DATABASE_URL",
  "SMTP_HOST",
  "SMTP_PORT",
  "SMTP_TLS_MODE",
  "SMTP_USERNAME",
  "SMTP_PASSWORD",
  "MAIL_FROM",
  "OTP_HMAC_KEY",
  "RATE_LIMIT_HMAC_KEY",
  "PUBLIC_ORIGIN",
  "TRUSTED_PROXY_CIDRS",
];

// Every variable interpolated by deploy/compose.yaml plus Compose control vars.
// deploy/compose.yaml 插值使用的全部变量以及 Compose 控制变量，用于隔离宿主机环境覆盖。
export const COMPOSE_MANAGED_KEYS = [
  ...REQUIRED_KEYS,
  "APP_ENV",
  "DATABASE_URL",
  "POSTGRES_NETWORK",
  "XCACTL_DATABASE_URL",
  "MAIL_TRANSPORT",
  "SMTP_TIMEOUT",
  "OTP_HMAC_KEY_VERSION",
  "OTP_LIMIT_PER_IP",
  "OTP_LIMIT_PER_EMAIL",
  "OTP_DAILY_REQUEST_BUDGET",
  "OTP_DAILY_MAIL_BUDGET",
  "OTP_MONTHLY_MAIL_BUDGET",
  "OTP_PREVIOUS_HMAC_KEYS",
  "SESSION_TTL",
  "OIDC_ISSUER",
  "OIDC_KEY_ENCRYPTION_KEY",
  "PASSKEY_MANAGEMENT_ENABLED",
  "PASSKEY_AUTHENTICATION_ENABLED",
  "WEBAUTHN_RP_ID",
  "WEBAUTHN_RP_NAME",
  "PASSKEY_RECENT_OTP_WINDOW",
  "API_READ_TIMEOUT",
  "API_WRITE_TIMEOUT",
  "API_IDLE_TIMEOUT",
  "API_SHUTDOWN_TIMEOUT",
  "DEPENDENCY_TIMEOUT",
  "API_MAX_BODY_BYTES",
  "API_MEM_LIMIT",
  "API_MEM_RESERVATION",
  "API_CPUS",
  "API_PIDS_LIMIT",
  "LOG_MAX_SIZE",
  "LOG_MAX_FILE",
  "TZ",
  "COMPOSE_FILE",
  "COMPOSE_PROFILES",
  "COMPOSE_ENV_FILES",
];

// Removes all Compose-managed keys from a process env map so --env-file is strictly authoritative.
// 从进程环境变量中清除全部受管 Compose 变量，确保 --env-file 为唯一生效来源。
export function buildSanitizedDockerEnv(baseEnv = process.env) {
  const env = { ...baseEnv };
  for (const key of COMPOSE_MANAGED_KEYS) {
    delete env[key];
  }
  return env;
}

// Redacts PostgreSQL URL credentials and explicit secret strings from diagnostic text.
// 对诊断文本中的 PostgreSQL 凭据与敏感字符串执行脱敏替换。
export function redactSecrets(text, secrets = []) {
  let out = String(text ?? "");
  for (const secret of secrets) {
    if (!secret) continue;
    out = out.replaceAll(secret, "<REDACTED>");
    const encoded = encodeURIComponent(secret);
    if (encoded && encoded !== secret) out = out.replaceAll(encoded, "<REDACTED>");
  }
  return out.replaceAll(/(postgres(?:ql)?:\/\/)[^@\s/]*@/gi, "$1<REDACTED>@");
}

export function isProductionTarget(values, options = {}) {
  if (options.requireDigest) return true;
  if (options.env === "production") return true;
  const project = String(values.COMPOSE_PROJECT_NAME ?? "").toLowerCase();
  if (project.includes("production") || project.endsWith("-prod")) return true;
  return values.PUBLIC_ORIGIN === "https://portal.xcac.net";
}

function isValidPort(raw) {
  if (!/^\d+$/.test(String(raw ?? ""))) return false;
  const n = Number.parseInt(String(raw), 10);
  return n >= 1 && n <= 65535;
}

function isValidHostname(host, allowUnderscore = false) {
  if (!host) return false;
  if (isIP(host)) return true;
  const trimmed = host.endsWith(".") ? host.slice(0, -1) : host;
  if (!trimmed || trimmed.length > 253) return false;
  const labelRe = allowUnderscore
    ? /^[A-Za-z0-9](?:[A-Za-z0-9_-]{0,61}[A-Za-z0-9])?$/
    : /^[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?$/;
  return trimmed.split(".").every((label) => labelRe.test(label));
}

// Structurally validates an OCI image reference and rejects :latest or malformed digests.
// 结构化校验 OCI 镜像引用，拒绝 :latest 及非法摘要格式。
export function parseImageReference(raw) {
  const value = String(raw ?? "").trim();
  if (!value || /\s/.test(value) || value.includes("CHANGE_ME")) {
    throw new Error("XCA_BACKEND_IMAGE is empty, contains whitespace, or keeps CHANGE_ME");
  }
  const atIndex = value.indexOf("@");
  if (atIndex !== -1) {
    const namePart = value.slice(0, atIndex);
    const digest = value.slice(atIndex + 1);
    if (!/^[a-z0-9._/-]+(?::[A-Za-z0-9_.-]+)?$/.test(namePart)) {
      throw new Error("XCA_BACKEND_IMAGE has an invalid repository name");
    }
    if (!/^sha256:[0-9a-f]{64}$/.test(digest)) {
      throw new Error("XCA_BACKEND_IMAGE digest must be sha256:<64 lowercase hex characters>");
    }
    return { name: namePart, tag: null, digest, hasDigest: true };
  }
  const lastSlash = value.lastIndexOf("/");
  const lastColon = value.lastIndexOf(":");
  if (lastColon <= lastSlash) {
    throw new Error("XCA_BACKEND_IMAGE must specify an explicit tag or @sha256:<digest>");
  }
  const name = value.slice(0, lastColon);
  const tag = value.slice(lastColon + 1);
  if (!/^[a-z0-9._/-]+$/.test(name) || !/^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$/.test(tag)) {
    throw new Error("XCA_BACKEND_IMAGE has an invalid repository or tag");
  }
  if (tag.toLowerCase() === "latest") {
    throw new Error("XCA_BACKEND_IMAGE must not use mutable :latest tag");
  }
  return { name, tag, digest: null, hasDigest: false };
}

// Structurally parses and validates a production PostgreSQL connection URL without echoing secrets.
// 结构化解析并校验生产 PostgreSQL 连接串，报错信息不回显凭据。
export function parsePostgresURL(rawUrl, label, requireVerifyFull = true) {
  let parsed;
  try {
    parsed = new URL(String(rawUrl ?? ""));
  } catch {
    throw new Error(`${label} is not a valid PostgreSQL URL`);
  }
  if (parsed.protocol !== "postgres:" && parsed.protocol !== "postgresql:") {
    throw new Error(`${label} must use postgres:// or postgresql://`);
  }
  const host = parsed.hostname;
  if (!isValidHostname(host, true)) {
    throw new Error(`${label} has an invalid hostname`);
  }
  if (parsed.port && !isValidPort(parsed.port)) {
    throw new Error(`${label} has an invalid port`);
  }
  if (parsed.hash) {
    throw new Error(`${label} must not include a URL fragment`);
  }
  const dbName = parsed.pathname.replace(/^\/+/, "");
  const role = decodeURIComponent(parsed.username);
  const password = decodeURIComponent(parsed.password);
  if (!dbName || dbName.includes("/") || !role || !password) {
    throw new Error(`${label} must include username, password, and database name`);
  }
  if (password.includes("CHANGE_ME")) {
    throw new Error(`${label} still contains a CHANGE_ME password placeholder`);
  }
  const sslModes = parsed.searchParams.getAll("sslmode");
  if (parsed.searchParams.has("host") || parsed.searchParams.has("hostaddr")) {
    throw new Error(`${label} must not set host or hostaddr query overrides`);
  }
  if (requireVerifyFull) {
    if (sslModes.length !== 1 || sslModes[0] !== "verify-full") {
      throw new Error(`${label} must enforce sslmode=verify-full`);
    }
    const rootCert = parsed.searchParams.get("sslrootcert");
    if (!rootCert || !rootCert.startsWith("/")) {
      throw new Error(`${label} must set an absolute container sslrootcert path`);
    }
  }
  return { dbName, role, password, host, port: parsed.port || "5432" };
}

function parseIPv4Bits(ip) {
  const parts = ip.split(".").map((p) => Number.parseInt(p, 10));
  if (parts.length !== 4 || parts.some((n) => Number.isNaN(n) || n < 0 || n > 255)) return null;
  return (
    (BigInt(parts[0]) << 24n) |
    (BigInt(parts[1]) << 16n) |
    (BigInt(parts[2]) << 8n) |
    BigInt(parts[3])
  );
}

function parseIPv6Bits(ip) {
  const halves = ip.split("::");
  if (halves.length > 2) return null;
  const parseSide = (side) => {
    if (!side) return [];
    const tokens = side.split(":");
    const groups = [];
    for (const token of tokens) {
      if (token.includes(".")) {
        const v4 = parseIPv4Bits(token);
        if (v4 === null) return null;
        groups.push(Number((v4 >> 16n) & 0xffffn), Number(v4 & 0xffffn));
      } else if (/^[0-9a-fA-F]{1,4}$/.test(token)) {
        groups.push(Number.parseInt(token, 16));
      } else {
        return null;
      }
    }
    return groups;
  };
  const left = parseSide(halves[0]);
  const right = halves.length === 2 ? parseSide(halves[1]) : [];
  if (!left || !right) return null;
  const missing = 8 - left.length - right.length;
  if ((halves.length === 1 && missing !== 0) || (halves.length === 2 && missing < 1)) return null;
  const full = [...left, ...Array(missing).fill(0), ...right];
  let acc = 0n;
  for (const g of full) acc = (acc << 16n) | BigInt(g);
  return acc;
}

// Validates comma-separated canonical IPv4/IPv6 CIDRs and forbids /0 catch-all ranges.
// 校验以逗号分隔的标准 IPv4/IPv6 CIDR 网段，禁止 /0 全通网段与非规范主机位。
export function validateCidrList(raw) {
  const parts = String(raw ?? "")
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean);
  if (parts.length === 0) return ["TRUSTED_PROXY_CIDRS must specify at least one CIDR"];
  const errors = [];
  for (const cidr of parts) {
    const [ip, prefixStr, extra] = cidr.split("/");
    if (!ip || !prefixStr || extra !== undefined || !/^\d+$/.test(prefixStr)) {
      errors.push(`TRUSTED_PROXY_CIDRS contains invalid CIDR: ${cidr}`);
      continue;
    }
    const family = isIP(ip);
    const prefix = Number.parseInt(prefixStr, 10);
    const maxBits = family === 4 ? 32 : family === 6 ? 128 : 0;
    if (maxBits === 0 || prefix < 0 || prefix > maxBits) {
      errors.push(`TRUSTED_PROXY_CIDRS contains invalid CIDR: ${cidr}`);
      continue;
    }
    if (prefix === 0) {
      errors.push("TRUSTED_PROXY_CIDRS must not include 0.0.0.0/0 or ::/0");
      continue;
    }
    const addrBits = family === 4 ? parseIPv4Bits(ip) : parseIPv6Bits(ip);
    const hostBits = BigInt(maxBits - prefix);
    if (addrBits === null || (hostBits > 0n && (addrBits & ((1n << hostBits) - 1n)) !== 0n)) {
      errors.push(`TRUSTED_PROXY_CIDRS CIDR must be canonical masked network address: ${cidr}`);
    }
  }
  return errors;
}

function validateOrigin(raw, errors) {
  let u;
  try {
    u = new URL(String(raw ?? ""));
  } catch {
    errors.push("PUBLIC_ORIGIN is not a valid URL");
    return;
  }
  const hasExplicitPath = u.pathname !== "/" || String(raw).endsWith("/");
  if (
    u.protocol !== "https:" ||
    u.username ||
    u.password ||
    hasExplicitPath ||
    u.search ||
    u.hash ||
    !isValidHostname(u.hostname, false) ||
    u.hostname === "localhost" ||
    u.hostname.endsWith(".localhost") ||
    isIP(u.hostname)
  ) {
    errors.push("PUBLIC_ORIGIN must be an HTTPS origin with a public hostname and no path");
  }
}

function validatePasskeySettings(values, errors) {
  const flags = ["PASSKEY_MANAGEMENT_ENABLED", "PASSKEY_AUTHENTICATION_ENABLED"];
  for (const key of flags) {
    if (values[key] && values[key] !== "false" && values[key] !== "true") {
      errors.push(`${key} must be true or false`);
    }
  }
  if (
    !flags.some((key) => values[key] === "true") &&
    !values.WEBAUTHN_RP_ID &&
    !values.WEBAUTHN_RP_NAME
  )
    return;

  const id = values.WEBAUTHN_RP_ID ?? "";
  const host = URL.parse(values.PUBLIC_ORIGIN ?? "")?.hostname;
  if (
    !isValidHostname(id, false) ||
    id !== id.toLowerCase() ||
    (host !== id && !host?.endsWith(`.${id}`))
  ) {
    errors.push("WEBAUTHN_RP_ID must match the browser origin host or a valid parent domain");
  }
  const name = values.WEBAUTHN_RP_NAME ?? "";
  if (!name || Buffer.byteLength(name) > 128 || name !== name.trim() || /\p{Cc}/u.test(name)) {
    errors.push("WEBAUTHN_RP_NAME must be a nonempty name of at most 128 UTF-8 bytes");
  }
}

function decodeBase64Secret(raw) {
  if (!raw || !/^[A-Za-z0-9+/]+={0,2}$/.test(raw) || raw.length % 4 !== 0) return null;
  const buf = Buffer.from(raw, "base64");
  if (buf.length < 32) return null;
  if (buf.every((b) => b === buf[0])) return null;
  return buf;
}

function validateOidcSettings(values, errors) {
  const issuer = values.OIDC_ISSUER;
  const raw = values.OIDC_KEY_ENCRYPTION_KEY;
  if (!issuer && !raw) return;
  if (!issuer || issuer !== values.PUBLIC_ORIGIN || URL.parse(issuer)?.origin !== issuer) {
    errors.push("OIDC_ISSUER must exactly match the canonical PUBLIC_ORIGIN");
  }
  const key = decodeBase64Secret(raw);
  if (key?.length !== 32 || key.toString("base64") !== raw) {
    errors.push("OIDC_KEY_ENCRYPTION_KEY must be standard Base64 encoding 32 non-constant bytes");
    return;
  }
  const previous = (values.OTP_PREVIOUS_HMAC_KEYS || "").split(",").map((v) => v.split(":")[1]);
  const hmacKeys = [values.OTP_HMAC_KEY, values.RATE_LIMIT_HMAC_KEY, ...previous];
  if (hmacKeys.some((value) => value && Buffer.from(value, "base64").equals(key))) {
    errors.push("OIDC_KEY_ENCRYPTION_KEY must differ from all HMAC keys");
  }
}

function validateSmtp(values, errors) {
  const transport = values.MAIL_TRANSPORT || "smtp";
  if (transport !== "smtp") errors.push("MAIL_TRANSPORT must be smtp in deployment environments");
  const host = String(values.SMTP_HOST ?? "")
    .toLowerCase()
    .replace(/\.$/, "");
  if (
    !isValidHostname(host, false) ||
    host === "localhost" ||
    host.endsWith(".localhost") ||
    host.includes("mailpit") ||
    host === "127.0.0.1" ||
    host === "::1" ||
    host === "0.0.0.0"
  ) {
    errors.push("SMTP_HOST must be a valid non-loopback production mail host");
  }
  if (!isValidPort(values.SMTP_PORT)) {
    errors.push("SMTP_PORT must be a TCP port between 1 and 65535");
  }
  if (values.SMTP_TLS_MODE !== "implicit" && values.SMTP_TLS_MODE !== "starttls") {
    errors.push("SMTP_TLS_MODE must be implicit or starttls");
  }
  if (
    values.SMTP_TIMEOUT !== undefined &&
    !/^(?:[1-9]|[1-5][0-9]|60)s$/.test(values.SMTP_TIMEOUT)
  ) {
    errors.push("SMTP_TIMEOUT must be a whole number of seconds between 1s and 60s");
  }
  if (!/^[^\s@<>]+@[^\s@<>]+\.[^\s@<>]+$/.test(String(values.MAIL_FROM ?? ""))) {
    errors.push("MAIL_FROM must be a valid email address");
  }
}

function checkCertPath(certPath, checkCertFile, errors) {
  if (!certPath) return;
  const isPosixAbs = certPath.startsWith("/");
  const isWinAbs = /^[A-Za-z]:[\\/]/.test(certPath);
  if (!isPosixAbs && !isWinAbs) {
    errors.push("POSTGRES_CA_CERT_PATH must be an absolute file path");
    return;
  }
  if (certPath.split(/[\\/]/).includes("..")) {
    errors.push("POSTGRES_CA_CERT_PATH must not contain path traversal segments");
    return;
  }
  if (!checkCertFile) return;
  if (process.platform === "win32" && isPosixAbs) return;
  if (!existsSync(certPath)) {
    errors.push(`POSTGRES_CA_CERT_PATH does not exist: ${certPath}`);
    return;
  }
  if (!statSync(certPath).isFile()) {
    errors.push(`POSTGRES_CA_CERT_PATH must be a regular file: ${certPath}`);
    return;
  }
  const pem = readFileSync(certPath, "utf8");
  if (!pem.includes("-----BEGIN CERTIFICATE-----")) {
    errors.push(`POSTGRES_CA_CERT_PATH does not contain a PEM certificate: ${certPath}`);
  }
}

// Validates all required deployment variables with structured parsing and production digest enforcement.
// 使用结构化解析校验全部必填部署变量，并在生产环境强制不可变镜像摘要。
export function validateEnv(values, checkCertFile, options = {}) {
  const errors = [];
  for (const key of REQUIRED_KEYS) {
    const value = values[key] ?? "";
    if (!value) errors.push(`${key} is empty or missing`);
    else if (value.includes("CHANGE_ME"))
      errors.push(`${key} still contains a CHANGE_ME placeholder`);
  }
  if (
    values.COMPOSE_PROJECT_NAME &&
    !/^[a-z0-9][a-z0-9_-]{0,62}$/.test(values.COMPOSE_PROJECT_NAME)
  ) {
    errors.push("COMPOSE_PROJECT_NAME must be a lowercase alphanumeric/hyphen/underscore name");
  }
  if (values.XCA_BACKEND_IMAGE && !values.XCA_BACKEND_IMAGE.includes("CHANGE_ME")) {
    try {
      const parsed = parseImageReference(values.XCA_BACKEND_IMAGE);
      if (isProductionTarget(values, options) && !parsed.hasDigest) {
        errors.push(
          "XCA_BACKEND_IMAGE must pin an immutable @sha256:<digest> for production deployments",
        );
      }
    } catch (error) {
      errors.push(error instanceof Error ? error.message : String(error));
    }
  }
  if (values.API_HOST_PORT && !isValidPort(values.API_HOST_PORT)) {
    errors.push("API_HOST_PORT must be a numeric TCP port between 1 and 65535");
  }
  if (
    values.POSTGRES_NETWORK &&
    !/^[A-Za-z0-9][A-Za-z0-9_.-]{0,62}$/.test(values.POSTGRES_NETWORK)
  ) {
    errors.push("POSTGRES_NETWORK must be a valid Docker network name");
  }

  let migParsed = null;
  let apiParsed = null;
  for (const key of ["MIGRATE_DATABASE_URL", "API_DATABASE_URL"]) {
    if (!values[key] || values[key].includes("CHANGE_ME")) continue;
    try {
      const parsed = parsePostgresURL(values[key], key, true);
      if (key === "MIGRATE_DATABASE_URL") migParsed = parsed;
      else apiParsed = parsed;
    } catch (error) {
      errors.push(error instanceof Error ? error.message : String(error));
    }
  }
  if (migParsed && apiParsed) {
    if (migParsed.dbName !== apiParsed.dbName) {
      errors.push("MIGRATE_DATABASE_URL and API_DATABASE_URL must target the same database");
    }
    if (migParsed.role === apiParsed.role) {
      errors.push("MIGRATE_DATABASE_URL and API_DATABASE_URL must use distinct database roles");
    }
  }
  if (options.oidcOperator && !values.OIDC_ISSUER) {
    errors.push("xcactl oidc requires OIDC_ISSUER");
  }
  if (values.XCACTL_DATABASE_URL || options.oidcOperator) {
    try {
      const url = values.XCACTL_DATABASE_URL;
      const cli = parsePostgresURL(url, "XCACTL_DATABASE_URL", true);
      if (options.oidcOperator && apiParsed && migParsed) {
        const params = new URL(url).searchParams;
        if (
          cli.role === apiParsed.role ||
          cli.role === migParsed.role ||
          cli.host !== apiParsed.host ||
          cli.port !== apiParsed.port ||
          cli.dbName !== apiParsed.dbName ||
          [...params.keys()].some((key) => key !== "sslmode" && key !== "sslrootcert")
        ) {
          errors.push("OIDC XCACTL_DATABASE_URL requires a distinct role on the API database");
        }
      }
    } catch (error) {
      errors.push(error instanceof Error ? error.message : String(error));
    }
  }

  if (values.PUBLIC_ORIGIN) validateOrigin(values.PUBLIC_ORIGIN, errors);
  validatePasskeySettings(values, errors);
  validateOidcSettings(values, errors);
  if (values.TRUSTED_PROXY_CIDRS && !values.TRUSTED_PROXY_CIDRS.includes("CHANGE_ME")) {
    errors.push(...validateCidrList(values.TRUSTED_PROXY_CIDRS));
  }
  if (values.SMTP_HOST && values.SMTP_PORT && values.SMTP_TLS_MODE && values.MAIL_FROM) {
    validateSmtp(values, errors);
  }
  for (const [key, max] of [
    ["OTP_LIMIT_PER_IP", 1000],
    ["OTP_LIMIT_PER_EMAIL", 20],
    ["OTP_DAILY_REQUEST_BUDGET", 100000],
    ["OTP_DAILY_MAIL_BUDGET", 10000],
    ["OTP_MONTHLY_MAIL_BUDGET", 310000],
  ]) {
    const raw = values[key];
    if (raw !== undefined && (!/^[1-9][0-9]*$/.test(raw) || Number(raw) > max)) {
      errors.push(`${key} must be an integer between 1 and ${max}`);
    }
  }
  if (values.OTP_HMAC_KEY && !values.OTP_HMAC_KEY.includes("CHANGE_ME")) {
    if (!decodeBase64Secret(values.OTP_HMAC_KEY)) {
      errors.push("OTP_HMAC_KEY must be Base64 encoding at least 32 non-constant bytes");
    }
  }
  if (values.RATE_LIMIT_HMAC_KEY && !values.RATE_LIMIT_HMAC_KEY.includes("CHANGE_ME")) {
    if (!decodeBase64Secret(values.RATE_LIMIT_HMAC_KEY)) {
      errors.push("RATE_LIMIT_HMAC_KEY must be Base64 encoding at least 32 non-constant bytes");
    }
  }
  if (
    values.OTP_HMAC_KEY &&
    values.RATE_LIMIT_HMAC_KEY &&
    values.OTP_HMAC_KEY === values.RATE_LIMIT_HMAC_KEY
  ) {
    errors.push("OTP_HMAC_KEY and RATE_LIMIT_HMAC_KEY must differ");
  }
  checkCertPath(values.POSTGRES_CA_CERT_PATH, checkCertFile, errors);
  if (errors.length > 0) {
    throw new Error(`Environment validation failed:\n- ${errors.join("\n- ")}`);
  }
}
