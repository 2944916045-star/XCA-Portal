import { afterEach, expect, test } from "bun:test";
import { mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { PassThrough } from "node:stream";
import { executeRollback } from "../../deploy/scripts/deploy.mjs";
import {
  buildSanitizedDockerEnv,
  initEnvironment,
  parseEnvFile,
  parseImageReference,
  promptSecret,
  redactSecrets,
  validateEnv,
} from "../../deploy/scripts/lib/env.mjs";
import { validateCidrList } from "../../deploy/scripts/lib/validate.mjs";

const DEPLOY_DIR = resolve("deploy");
const DIGEST_A = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";
const DIGEST_B = "sha256:fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210";

const tempDirs: string[] = [];

function makeTempDir(): string {
  const dir = mkdtempSync(join(tmpdir(), "xca-deploy-env-test-"));
  tempDirs.push(dir);
  return dir;
}

function makeValidValues(certPath: string, overrides: Record<string, string> = {}) {
  return {
    COMPOSE_PROJECT_NAME: "xca-portal-api-staging",
    XCA_BACKEND_IMAGE: `ghcr.io/xaufe-ca/xca-portal-backend@${DIGEST_A}`,
    API_HOST_PORT: "8081",
    POSTGRES_NETWORK: "xca_net",
    POSTGRES_CA_CERT_PATH: certPath,
    MIGRATE_DATABASE_URL:
      "postgres://xca_staging_migrator:migSecret123@postgresql_18_xca:5432/xca_staging?sslmode=verify-full&sslrootcert=/etc/xca/certs/postgres-ca.crt",
    API_DATABASE_URL:
      "postgres://xca_staging_app:appSecret123@postgresql_18_xca:5432/xca_staging?sslmode=verify-full&sslrootcert=/etc/xca/certs/postgres-ca.crt",
    MAIL_TRANSPORT: "smtp",
    SMTP_HOST: "smtp.example.org",
    SMTP_PORT: "465",
    SMTP_TLS_MODE: "implicit",
    SMTP_USERNAME: "mailer@example.org",
    SMTP_PASSWORD: "smtp-secret-value",
    MAIL_FROM: "no-reply@xca.shenshijun.space",
    OTP_HMAC_KEY: "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=",
    RATE_LIMIT_HMAC_KEY: "ZmVkY2JhOTg3NjU0MzIxMGZlZGNiYTk4NzY1NDMyMTA=",
    PUBLIC_ORIGIN: "https://xca.shenshijun.space",
    TRUSTED_PROXY_CIDRS: "172.28.0.1/32",
    ...overrides,
  };
}

afterEach(() => {
  while (tempDirs.length > 0) {
    const dir = tempDirs.pop();
    if (dir) rmSync(dir, { recursive: true, force: true });
  }
});

test("validateEnv accepts valid config and enforces immutable digest on production", () => {
  const dir = makeTempDir();
  const cert = join(dir, "ca.crt");
  writeFileSync(cert, "-----BEGIN CERTIFICATE-----\nDEMO\n-----END CERTIFICATE-----\n");

  expect(() => validateEnv(makeValidValues(cert), true)).not.toThrow();
  expect(() =>
    validateEnv(
      makeValidValues(cert, {
        COMPOSE_PROJECT_NAME: "xca-portal-api-production",
        PUBLIC_ORIGIN: "https://portal.xcac.net",
        XCA_BACKEND_IMAGE: "ghcr.io/xaufe-ca/xca-portal-backend:sha-1234567890ab",
      }),
      true,
    ),
  ).toThrow(/immutable @sha256:<digest>/);

  expect(() => parseImageReference("ghcr.io/xaufe-ca/xca-portal-backend:latest")).toThrow(
    /:latest/,
  );
});

test("deployment Passkey opt-in requires RP metadata for the browser host", () => {
  const values = makeValidValues("", {
    PUBLIC_ORIGIN: "https://portal.xcac.net",
    PASSKEY_MANAGEMENT_ENABLED: "true",
    PASSKEY_AUTHENTICATION_ENABLED: "false",
    WEBAUTHN_RP_ID: "portal.xcac.net",
    WEBAUTHN_RP_NAME: "XCA",
  });
  const validate = (changes: Record<string, string>) =>
    validateEnv({ ...values, ...changes, POSTGRES_CA_CERT_PATH: "/etc/xca/pg.crt" }, false);
  expect(() => validate({})).not.toThrow();
  expect(() => validate({ WEBAUTHN_RP_ID: "api.xcac.net" })).toThrow(/WEBAUTHN_RP_ID/);
  expect(() => validate({ WEBAUTHN_RP_NAME: "" })).toThrow(/WEBAUTHN_RP_NAME/);
  expect(() => validate({ PASSKEY_AUTHENTICATION_ENABLED: "TRUE" })).toThrow(
    /PASSKEY_AUTHENTICATION_ENABLED/,
  );
});

test("OIDC requires the canonical portal origin and an isolated encryption key", () => {
  const base = makeValidValues("/etc/xca/pg.crt");
  const key = Buffer.from("0123456789abCDef0123456789abCDef").toString("base64");
  const oidc = { OIDC_ISSUER: base.PUBLIC_ORIGIN, OIDC_KEY_ENCRYPTION_KEY: key };
  const validate = (changes: Record<string, string>) =>
    validateEnv({ ...base, ...oidc, ...changes }, false);
  expect(() => validate({})).not.toThrow();
  for (const issuer of ["", "https://api.xcac.net", `${base.PUBLIC_ORIGIN}/`]) {
    expect(() => validate({ OIDC_ISSUER: issuer })).toThrow(/OIDC_ISSUER/);
  }
  for (const bad of ["", "invalid", Buffer.alloc(33, "ab").toString("base64"), base.OTP_HMAC_KEY]) {
    expect(() => validate({ OIDC_KEY_ENCRYPTION_KEY: bad })).toThrow(/OIDC_KEY_ENCRYPTION_KEY/);
  }
  expect(() => validate({ OTP_PREVIOUS_HMAC_KEYS: `1:${key}` })).toThrow(/OIDC_KEY_ENCRYPTION_KEY/);
  expect(buildSanitizedDockerEnv({ ...oidc, PATH: "/bin" })).toEqual({ PATH: "/bin" });
});

test("OIDC CLI must not reuse API or migration privileges or target another database", () => {
  const base = makeValidValues("/etc/xca/pg.crt");
  const operator = base.API_DATABASE_URL.replace("xca_staging_app:", "oidc_operator:");
  const validate = (url: string) =>
    validateEnv(
      {
        ...base,
        OIDC_ISSUER: base.PUBLIC_ORIGIN,
        OIDC_KEY_ENCRYPTION_KEY: Buffer.alloc(32, "ab").toString("base64"),
        XCACTL_DATABASE_URL: url,
      },
      false,
      { oidcOperator: true },
    );
  expect(() => validate(operator)).not.toThrow();
  for (const bad of [
    "",
    base.API_DATABASE_URL,
    base.MIGRATE_DATABASE_URL,
    operator.replace("/xca_staging?", "/other?"),
    `${operator}&user=xca_staging_migrator`,
  ]) {
    expect(() => validate(bad)).toThrow(/XCACTL_DATABASE_URL/);
  }
});

test("deployment validates and controls the independent SMTP timeout", () => {
  const values = makeValidValues("/etc/xca/pg.crt");
  expect(() => validateEnv(values, false)).not.toThrow();
  for (const timeout of ["1s", "15s", "60s"]) {
    expect(() => validateEnv({ ...values, SMTP_TIMEOUT: timeout }, false)).not.toThrow();
  }
  for (const timeout of ["", "0s", "61s", "01s", "1.5s", "private-invalid-value"]) {
    expect(() => validateEnv({ ...values, SMTP_TIMEOUT: timeout }, false)).toThrow(/SMTP_TIMEOUT/);
  }
  expect(buildSanitizedDockerEnv({ SMTP_TIMEOUT: "3s", PATH: "/usr/bin" })).toEqual({
    PATH: "/usr/bin",
  });
});

test("deployment bounds OTP limits and ignores host overrides", () => {
  const values = makeValidValues("/etc/xca/pg.crt");
  expect(() =>
    validateEnv(
      {
        ...values,
        OTP_DAILY_REQUEST_BUDGET: "800",
        OTP_DAILY_MAIL_BUDGET: "40",
        OTP_MONTHLY_MAIL_BUDGET: "400",
        OTP_LIMIT_PER_EMAIL: "2",
      },
      false,
    ),
  ).not.toThrow();
  expect(() => validateEnv({ ...values, OTP_DAILY_MAIL_BUDGET: "0" }, false)).toThrow(
    /OTP_DAILY_MAIL_BUDGET/,
  );
  expect(() => validateEnv({ ...values, OTP_LIMIT_PER_IP: "1001" }, false)).toThrow(
    /OTP_LIMIT_PER_IP/,
  );
  expect(() => validateEnv({ ...values, OTP_MONTHLY_MAIL_BUDGET: "310001" }, false)).toThrow(
    /OTP_MONTHLY_MAIL_BUDGET/,
  );
  expect(() => validateEnv({ ...values, OTP_DAILY_REQUEST_BUDGET: "100001" }, false)).toThrow(
    /OTP_DAILY_REQUEST_BUDGET/,
  );
  expect(
    buildSanitizedDockerEnv({
      OTP_DAILY_MAIL_BUDGET: "999",
      OTP_MONTHLY_MAIL_BUDGET: "9999",
      OTP_DAILY_REQUEST_BUDGET: "999",
      PATH: "/usr/bin",
    }),
  ).toEqual({
    PATH: "/usr/bin",
  });
});

test("validateEnv rejects malformed Postgres URLs, origins, ports, and CIDRs", () => {
  const dir = makeTempDir();
  const cert = join(dir, "ca.crt");
  writeFileSync(cert, "-----BEGIN CERTIFICATE-----\nDEMO\n-----END CERTIFICATE-----\n");

  expect(() =>
    validateEnv(
      makeValidValues(cert, {
        API_DATABASE_URL:
          "postgres://xca_staging_app:pass@postgresql_18_xca:5432/xca_staging?sslmode=require",
      }),
      true,
    ),
  ).toThrow(/sslmode=verify-full/);

  expect(() =>
    validateEnv(
      makeValidValues(cert, {
        API_DATABASE_URL:
          "postgres://xca_staging_migrator:pass@postgresql_18_xca:5432/xca_staging?sslmode=verify-full&sslrootcert=/etc/xca/certs/postgres-ca.crt",
      }),
      true,
    ),
  ).toThrow(/distinct database roles/);

  expect(() =>
    validateEnv(makeValidValues(cert, { PUBLIC_ORIGIN: "https://portal.xcac.net/extra" }), true),
  ).toThrow(/PUBLIC_ORIGIN/);

  expect(() => validateEnv(makeValidValues(cert, { API_HOST_PORT: "70000" }), true)).toThrow(
    /API_HOST_PORT/,
  );

  expect(validateCidrList("0.0.0.0/0")).not.toHaveLength(0);
  expect(validateCidrList("::/0")).not.toHaveLength(0);
  expect(validateCidrList("172.28.0.5/24")).not.toHaveLength(0);
  expect(validateCidrList("172.28.0.0/24, 2001:db8::/32")).toEqual([]);
});

test("redactSecrets strips database passwords and secrets from diagnostic text", () => {
  const raw =
    "failed dialing postgres://app:TopSecret%21@postgresql_18_xca:5432/db with TopSecret!";
  const redacted = redactSecrets(raw, ["TopSecret!"]);
  expect(redacted).not.toContain("TopSecret");
  expect(redacted).toContain("<REDACTED>");
});

test("promptSecret does not echo typed password or reveal existing password", async () => {
  const input = new PassThrough();
  const chunks: string[] = [];
  const output = new PassThrough();
  output.on("data", (c: Buffer) => chunks.push(c.toString("utf8")));

  const pending = promptSecret("SMTP password", true, { input, output });
  input.write("MySuperSecret123\r");
  const result = await pending;

  expect(result).toBe("MySuperSecret123");
  const printed = chunks.join("");
  expect(printed).toContain("already set; leave blank to keep");
  expect(printed).not.toContain("MySuperSecret123");
});

test("initEnvironment is idempotent and supports explicit OTP rotation", async () => {
  const dir = makeTempDir();
  const envFile = join(dir, "staging.env");
  const migrateFile = join(dir, "staging.migrate.env");
  const proxyFile = join(dir, "staging.proxy.env");

  await initEnvironment(DEPLOY_DIR, {
    env: "staging",
    envFile,
    migrateEnvFile: migrateFile,
    proxySecretFile: proxyFile,
    nonInteractive: true,
  });
  const first = { ...parseEnvFile(envFile), ...parseEnvFile(migrateFile) };
  const firstProxy = parseEnvFile(proxyFile);

  await initEnvironment(DEPLOY_DIR, {
    env: "staging",
    envFile,
    migrateEnvFile: migrateFile,
    proxySecretFile: proxyFile,
    nonInteractive: true,
  });
  const second = { ...parseEnvFile(envFile), ...parseEnvFile(migrateFile) };
  expect(second.OTP_HMAC_KEY).toBe(first.OTP_HMAC_KEY);
  expect(second.RATE_LIMIT_HMAC_KEY).toBe(first.RATE_LIMIT_HMAC_KEY);
  expect(second.API_DATABASE_URL).toBe(first.API_DATABASE_URL);
  expect(second.MIGRATE_DATABASE_URL).toBe(first.MIGRATE_DATABASE_URL);
  expect(parseEnvFile(proxyFile).NUXT_BACKEND_PROXY_SECRET).toBe(
    firstProxy.NUXT_BACKEND_PROXY_SECRET,
  );

  await initEnvironment(DEPLOY_DIR, {
    env: "staging",
    envFile,
    migrateEnvFile: migrateFile,
    nonInteractive: true,
    rotateOtp: true,
  });
  const rotated = parseEnvFile(envFile);
  expect(rotated.OTP_HMAC_KEY_VERSION).toBe("2");
  expect(rotated.OTP_PREVIOUS_HMAC_KEYS).toBe(`1:${first.OTP_HMAC_KEY}`);
  expect(rotated.OTP_HMAC_KEY).not.toBe(first.OTP_HMAC_KEY);
});

test("buildSanitizedDockerEnv strips host overrides for Compose-managed keys", () => {
  const sanitized = buildSanitizedDockerEnv({
    PATH: "/usr/bin",
    PUBLIC_ORIGIN: "http://evil.invalid",
    XCA_BACKEND_IMAGE: "evil:latest",
    API_DATABASE_URL: "postgres://evil:evil@evil/db",
    COMPOSE_FILE: "/evil/compose.yaml",
  });
  expect(sanitized.PATH).toBe("/usr/bin");
  expect(sanitized.PUBLIC_ORIGIN).toBeUndefined();
  expect(sanitized.XCA_BACKEND_IMAGE).toBeUndefined();
  expect(sanitized.API_DATABASE_URL).toBeUndefined();
  expect(sanitized.COMPOSE_FILE).toBeUndefined();
});

test("executeRollback leaves env file untouched on docker failure and updates only on success", () => {
  const dir = makeTempDir();
  const cert = join(dir, "ca.crt");
  writeFileSync(cert, "-----BEGIN CERTIFICATE-----\nDEMO\n-----END CERTIFICATE-----\n");
  const envFile = join(dir, "staging.env");
  const initial = makeValidValues(cert);
  writeFileSync(
    envFile,
    `${Object.entries(initial)
      .map(([k, v]) => `${k}=${v}`)
      .join("\n")}\n`,
  );
  const beforeContent = readFileSync(envFile, "utf8");

  expect(() =>
    executeRollback(
      [envFile],
      { envFile, image: `ghcr.io/xaufe-ca/xca-portal-backend@${DIGEST_B}` },
      () => {
        throw new Error("simulated container healthcheck failure");
      },
    ),
  ).toThrow(/simulated container healthcheck failure/);
  expect(readFileSync(envFile, "utf8")).toBe(beforeContent);
  expect(readdirSync(dir).some((f) => f.includes(".rollback-"))).toBe(false);

  let capturedArgs: string[] = [];
  executeRollback(
    [envFile],
    { envFile, image: `ghcr.io/xaufe-ca/xca-portal-backend@${DIGEST_B}` },
    (args) => {
      capturedArgs = args;
    },
  );
  expect(capturedArgs).toContain("up");
  expect(capturedArgs).toContain("--wait");
  expect(parseEnvFile(envFile).XCA_BACKEND_IMAGE).toBe(
    `ghcr.io/xaufe-ca/xca-portal-backend@${DIGEST_B}`,
  );
  expect(readdirSync(dir).some((f) => f.includes(".rollback-"))).toBe(false);
});
