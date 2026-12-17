import { afterEach, expect, test } from "bun:test";
import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync, mkdtempSync, readdirSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, posix, win32 } from "node:path";
import { composeBaseArgs, parseFlags } from "../../deploy/scripts/deploy.mjs";
import { runDeployment } from "../../deploy/scripts/lib/deployment.mjs";
import { parseEnvFile, writeSecretFile } from "../../deploy/scripts/lib/env.mjs";

const roots: string[] = [];
const OLD = `sha256:${"a".repeat(64)}`;
const NEW = `sha256:${"b".repeat(64)}`;
const REPO = "ghcr.io/xaufe-ca/xca-portal-backend@";
const tag = (digest: string) => `sha-${digest.slice(7, 19)}`;
const identity = (digest: string) => `sha256:${digest === OLD ? "1".repeat(64) : "2".repeat(64)}`;
const secrets = ["private-SMTP", "private-mig", "private-proxy", "private-token", "private-app"];
const cmd = ["--digest", NEW, "--yes"];
const maintenance = [...cmd, "--approve-migration", NEW];
const user = "65532:65532";
const id = "3".repeat(64);
const network = "isolated_net";
const dbUrl = (role: string) =>
  `postgresql://${role}:private-${role}@db:5432/portal?sslmode=verify-full&sslrootcert=/etc/xca/certs/postgres-ca.crt`;

afterEach(() => {
  for (const root of roots.splice(0)) rmSync(root, { force: true, recursive: true });
});

class Host {
  dir = mkdtempSync(join(tmpdir(), "xca cli "));
  config = join(this.dir, "app.env");
  migration = join(this.dir, "migrate.env");
  root = join(this.dir, ".xca-deploy-isolated");
  cert = join(this.dir, "ca.pem");
  output: string[] = [];
  changes: string[] = [];
  calls: string[] = [];
  current = OLD;
  absent = false;
  initial = 17;
  target = 17;
  schema = 17;
  dirty = false;
  failure = "";
  tty = false;
  answers: string[] = [];
  api = { APP_ENV: "production", DATABASE_URL: dbUrl("app"), SMTP_PASSWORD: secrets[0] };

  constructor() {
    roots.push(this.dir);
    writeSecretFile(this.cert, "-----BEGIN CERTIFICATE-----\nisolated\n-----END CERTIFICATE-----");
    const values = {
      COMPOSE_PROJECT_NAME: "isolated",
      POSTGRES_NETWORK: network,
      POSTGRES_CA_CERT_PATH: this.cert,
      XCA_BACKEND_IMAGE: REPO + OLD,
      API_DATABASE_URL: dbUrl("app"),
      API_HOST_PORT: "8081",
      SMTP_HOST: "smtp.example.org",
      SMTP_PORT: "465",
      SMTP_TLS_MODE: "implicit",
      SMTP_USERNAME: "isolated",
      SMTP_PASSWORD: secrets[0],
      MAIL_FROM: "user@example.org",
      PUBLIC_ORIGIN: "https://portal.example.org",
      TRUSTED_PROXY_CIDRS: "172.18.0.1/32",
      OTP_HMAC_KEY: Buffer.alloc(32, "abc").toString("base64"),
      RATE_LIMIT_HMAC_KEY: Buffer.alloc(32, "xyz").toString("base64"),
      DEPLOY_MIN_FREE_MIB: "1",
    };
    writeSecretFile(
      this.config,
      `${Object.entries(values)
        .map(([key, value]) => `${key}=${value}`)
        .join("\n")}\n`,
    );
    writeSecretFile(this.migration, `MIGRATE_DATABASE_URL=${dbUrl("mig")}\n`);
  }

  inspect() {
    const changed = this.failure === "runtime" && this.current === NEW;
    return JSON.stringify([
      {
        Id: id,
        Image: identity(this.current),
        State: { Status: "running", Running: true, Health: { Status: "healthy" } },
        Config: {
          User: user,
          Image: REPO + this.current,
          Cmd: ["/usr/local/bin/api"],
          Env: Object.entries(this.api).map(
            ([key, value]) => `${key}=${changed ? "wrong" : value}`,
          ),
        },
        Mounts: [{ Source: this.cert, Destination: "/etc/xca/certs/postgres-ca.crt", RW: false }],
        NetworkSettings: {
          Networks: { [network]: {} },
          Ports: { "8080/tcp": [{ HostIp: "127.0.0.1", HostPort: "8081" }] },
        },
        HostConfig: { ReadonlyRootfs: true },
      },
    ]);
  }

  model(image: string) {
    const volumes = [{ source: this.cert, target: "/etc/xca/certs/postgres-ca.crt" }];
    return JSON.stringify({
      name: "isolated",
      networks: { postgres_net: { name: network } },
      services: {
        api: {
          image,
          volumes,
          environment: this.api,
          command: ["/usr/local/bin/api"],
          user,
          ports: [{ host_ip: "127.0.0.1", published: "8081" }],
        },
        migrate: {
          image,
          volumes,
          environment: { APP_ENV: "production", DATABASE_URL: dbUrl("mig") },
          command: ["/usr/local/bin/migrate", "up"],
        },
      },
    });
  }

  docker(args: string[], image: string) {
    this.calls.push(args.join(" "));
    if (args[0] === "ps") return this.absent ? "" : id;
    if (args.includes("version")) return "v2";
    if (args[0] === "container") return this.inspect();
    if (args[0] === "image") {
      const ref = args[2] === identity(this.current) ? REPO + this.current : args[2];
      return JSON.stringify([{ Id: identity(ref.slice(REPO.length)), RepoDigests: [ref] }]);
    }
    if (args.includes("config")) return this.model(image);
    if (args.includes("stop")) this.changes.push("stop");
    else if (args.includes("tls-probe")) this.changes.push("tls-probe");
    else if (args.includes("up")) {
      this.current = image.slice(REPO.length);
      this.changes.push(this.current === NEW ? "candidate" : "previous");
      if (this.failure === "startup" && this.current === NEW)
        throw new Error("API failed to start");
      if (this.failure === "unknown") {
        this.dirty = true;
        throw new Error("unexpected exit");
      }
    } else if (args.at(-1) === "migrate") {
      this.changes.push("migrate");
      if (this.failure === "migration")
        throw new Error(
          `guard rejected ${dbUrl("mig")} private-app private-SMTP\nX-XCA-Proxy-Secret: private-proxy\nAuthorization: Bearer private-token`,
        );
      this.schema = this.target;
    } else throw new Error("Unexpected Docker operation");
    return "";
  }

  artifact(digest: string) {
    const size = digest === OLD ? this.initial : this.target;
    const migrations = Array.from(
      { length: size },
      (_, i) => `${String(i + 1).padStart(6, "0")}_schema.up.sql`,
    );
    return {
      digest,
      image: REPO + digest,
      release: tag(digest),
      revision: digest.slice(7, 47),
      migrations,
      blobs: migrations.map(
        (_, i) => `${this.failure === "rewrite" && digest === NEW ? "changed" : "sql"}-${i}`,
      ),
    };
  }

  async probe(url: URL, options: RequestInit) {
    this.calls.push(url.href);
    if (
      options.credentials !== "omit" ||
      options.redirect !== "error" ||
      !options.signal ||
      options.headers
    )
      throw new Error("Unsafe probe");
    if (url.pathname === "/readyz" && this.current === NEW && this.failure === "timeout")
      throw new DOMException("private-token", "TimeoutError");
    if (url.pathname === "/api/v1/auth/session") {
      return Response.json(
        { identity: this.failure === "session" && this.current === NEW ? {} : null },
        { headers: { "cache-control": "no-store" } },
      );
    }
    return Response.json({ status: url.pathname === "/healthz" ? "ok" : "ready" });
  }

  run(command: string, ...args: string[]) {
    const flags = parseFlags(["-c", this.config, "-m", this.migration, "--no-color", ...args]);
    return runDeployment(command, flags, composeBaseArgs, {
      tty: this.tty,
      ask: async () => this.answers.shift() ?? "",
      log: (line) => this.output.push(line),
      run: (_, argv, opts) => this.docker(argv, opts?.env?.XCA_BACKEND_IMAGE ?? ""),
      fetch: (url, opts) => this.probe(url, opts),
      pause: async () => {
        this.calls.push("retry");
      },
      db: {
        MAX_SCHEMA: 17,
        checkDatabase: () => {
          if (this.failure === "database") throw new Error("DB offline");
        },
        checkMigration: (_, version, stopped) => {
          if (stopped && !this.changes.includes("stop")) throw new Error("API still writing");
          if (this.schema !== version) throw new Error("schema changed");
        },
        readSchema: () => ({ version: this.schema, dirty: this.dirty }),
        backup: (_, path) => {
          this.changes.push("backup");
          if (this.failure === "backup") throw new Error("Archive verification failed");
          const sha256 = createHash("sha256").update("test dump").digest("hex");
          writeSecretFile(path, "test dump");
          writeSecretFile(`${path}.sha256`, `${sha256}  archive`);
          return { path, sha256, bytes: 9 };
        },
      },
      release: {
        checkRegistry: () => {
          if (this.failure === "network") throw new Error("Registry unreachable");
        },
        listReleases: () => [{ digest: NEW, release: tag(NEW) }],
        verifyImageName: (_, image) => image.slice(REPO.length),
        verifyRelease: (_, req) => {
          if (this.failure === "signature") throw new Error("Signature rejected");
          return this.artifact(req.digest ?? NEW);
        },
        pullRelease: async (_, artifact) => {
          this.changes.push("pull");
          if (this.failure === "pull") throw new Error("Pull failed");
          return identity(artifact.digest);
        },
      },
    });
  }
}

test("update stops writers before backup, migrates once, verifies both probes and the portal, then commits only the image", async () => {
  const host = new Host();
  host.initial = host.schema = 16;
  const original = readFileSync(host.config, "utf8");
  const result = await host.run("update", ...maintenance);
  expect(result).toMatchObject({
    status: "PASS",
    activeDigest: NEW,
    previousSchema: 16,
    targetSchema: 17,
    exitCode: 0,
  });
  expect(result.plan?.pending).toEqual(["000017_schema.up.sql"]);
  expect(host.changes).toEqual(["pull", "tls-probe", "stop", "backup", "migrate", "candidate"]);
  expect(host.calls).toContain("https://portal.example.org/api/v1/auth/session");
  expect(host.calls).toContain("http://127.0.0.1:8081/healthz");
  expect(host.calls).toContain("http://127.0.0.1:8081/readyz");
  expect(host.calls.find((s) => s.includes(" up "))).toContain("--no-deps");
  expect(readFileSync(host.config, "utf8")).toBe(original.replace(OLD, NEW));
  expect(readFileSync(result.snapshot ?? "", "utf8")).toBe(original);
  expect(result.backup?.path).toContain(result.id);
  expect(
    result.stages.every((step) => step.status === "PASS" && Number.isFinite(step.durationMs)),
  ).toBe(true);
  host.initial = 17;
  host.changes = [];
  expect((await host.run("update", ...cmd)).status).toBe("SKIPPED");
  expect(host.changes).toEqual([]);
});

test("plan and all dry runs perform only reads including when a maintenance approval is missing", async () => {
  const host = new Host();
  host.initial = host.schema = 16;
  const before = readdirSync(host.dir);
  for (const action of ["plan", "update"]) {
    const result = await host.run(action, "--dry-run", "--release", tag(NEW));
    expect(result.plan).toMatchObject({ maintenance: true, pending: ["000017_schema.up.sql"] });
    expect(result.exitCode).toBe(0);
  }
  expect((await host.run("backup", "--dry-run")).exitCode).toBe(0);
  host.target = 16;
  expect((await host.run("rollback", ...cmd, "--dry-run")).exitCode).toBe(0);
  expect(readdirSync(host.dir)).toEqual(before);
  expect(host.changes).toEqual([]);
});

test("interactive selection and normal confirmation are distinct from migration approval", async () => {
  const host = new Host();
  host.tty = true;
  host.answers = ["1", "n"];
  expect((await host.run("update")).exitCode).toBe(1);
  expect(host.changes).toEqual(["pull"]);
  host.answers = ["1", "y"];
  expect((await host.run("update")).activeDigest).toBe(NEW);
  expect(host.output.join(" ")).toContain(tag(NEW));
  expect(host.output.join(" ")).not.toContain("\x1b");
  const other = new Host();
  other.schema = other.initial = 16;
  expect((await other.run("update", ...cmd)).error).toContain("--approve-migration");
  expect(other.changes).toEqual(["pull"]);
});

for (const failure of ["network", "pull", "signature", "rewrite", "backup"]) {
  test(`${failure} prevents migration and replacement`, async () => {
    const host = new Host();
    host.failure = failure;
    const result = await host.run("update", ...cmd);
    expect(result.status).toBe("FAILED");
    expect(result.exitCode).toBe(1);
    expect(host.changes).not.toContain("migrate");
    expect(host.changes).not.toContain("candidate");
    expect(parseEnvFile(host.config).XCA_BACKEND_IMAGE).toBe(REPO + OLD);
    expect(existsSync(join(host.root, "lock"))).toBe(false);
  });
}

test("migration failure persists diagnostics without secrets and blocks blind retries", async () => {
  const host = new Host();
  host.initial = host.schema = 16;
  host.failure = "migration";
  const result = await host.run("update", ...maintenance);
  expect(result).toMatchObject({ status: "FAILED", exitCode: 3, requiresRecovery: true });
  expect(result.error).toContain("guard rejected");
  expect(host.changes.at(-1)).toBe("migrate");
  expect((await host.run("update", ...maintenance)).error).toContain(result.id);
  host.failure = "database";
  const history = await host.run("history", "--json");
  expect(history.history?.[0].backup).toEqual(result.backup);
  expect((await host.run("status")).databaseError).toContain("DB offline");
  for (const secret of secrets)
    expect(JSON.stringify(history) + host.output.join(" ")).not.toContain(secret);
});

for (const failure of ["startup", "timeout", "runtime", "session"]) {
  test(`${failure} restores the original verified API only on unchanged clean schema`, async () => {
    const host = new Host();
    host.failure = failure;
    const result = await host.run("update", ...cmd);
    expect(result).toMatchObject({
      exitCode: 1,
      activeDigest: OLD,
      rollbackStatus: "PASS",
      requiresRecovery: false,
    });
    expect(host.changes.slice(-2)).toEqual(["candidate", "previous"]);
    expect(parseEnvFile(host.config).XCA_BACKEND_IMAGE).toBe(REPO + OLD);
    if (failure === "timeout")
      expect(host.calls.filter((item) => item === "retry")).toHaveLength(2);
  });
}

test("incompatible, dirty or unknown schema prevents fallback, including after a successful migration", async () => {
  for (const failure of ["unknown", "startup"]) {
    const host = new Host();
    if (failure === "startup") host.initial = host.schema = 16;
    host.failure = failure;
    expect(await host.run("update", ...maintenance)).toMatchObject({
      exitCode: 3,
      rollbackStatus: "BLOCKED",
    });
    expect(host.changes).not.toContain("previous");
  }
  const host = new Host();
  host.dirty = true;
  expect((await host.run("update", ...cmd)).error).toContain("dirty");
  expect(host.changes).toEqual([]);
});

test("rollback --image checks compatibility, leaves the file untouched on failure and never runs migration", async () => {
  const host = new Host();
  const original = readFileSync(host.config, "utf8");
  host.target = 16;
  const rollback = () => host.run("rollback", "--image", REPO + NEW, "--yes");
  expect((await rollback()).error).toContain("Incompatible");
  expect(host.changes).toEqual([]);
  host.target = 17;
  host.failure = "startup";
  expect((await rollback()).exitCode).not.toBe(0);
  expect(readFileSync(host.config, "utf8")).toBe(original);
  host.failure = "";
  expect((await rollback()).activeDigest).toBe(NEW);
  expect(readFileSync(host.config, "utf8")).toBe(original.replace(OLD, NEW));
  expect(host.changes).not.toContain("migrate");
});

test("overlapping update is refused; an interrupted journal requires explicit reconciliation, not restart", async () => {
  const host = new Host();
  const [a, b] = await Promise.all([host.run("update", ...cmd), host.run("update", ...cmd)]);
  expect(a.exitCode).toBe(0);
  expect(b.error).toContain("locked");
  expect(host.changes.filter((s) => s === "candidate")).toHaveLength(1);
  const path = join(host.root, `${a.id}.json`);
  writeSecretFile(path, JSON.stringify({ ...a, status: "RUNNING", finishedAt: null }));
  const lock = join(host.root, "lock");
  writeSecretFile(lock, JSON.stringify({ pid: 123456789, id: a.id }));
  expect((await host.run("status")).unfinished).toEqual([a.id]);
  expect((await host.run("update", ...cmd)).error).toContain("locked");
  rmSync(lock);
  expect((await host.run("update", ...cmd)).error).toContain("Unfinished");
  expect((await host.run("recover", "--deployment-id", a.id, "--yes")).exitCode).toBe(0);
  expect((await host.run("status")).unfinished).toEqual([]);
  expect((await host.run("check")).exitCode).toBe(0);
});

test("backup after an approved shutdown keeps the configured digest policy without inventing a running image", async () => {
  const host = new Host();
  host.absent = true;
  const result = await host.run("backup", "--require-digest");
  expect(result).toMatchObject({ exitCode: 0, previousDigest: null });
  expect(readFileSync(result.backup?.path ?? "", "utf8")).toBe("test dump");
  expect((await host.run("update", ...cmd)).error).toContain("No API container");
  expect(host.changes).toEqual(["backup"]);
});

test("a CRLF runtime file preserves all lines and only updates a single unambiguous pin", async () => {
  const host = new Host();
  const crlf = readFileSync(host.config, "utf8").replaceAll("\n", "\r\n");
  writeSecretFile(host.config, `${crlf}XCA_BACKEND_IMAGE=${REPO}${OLD}\r\n`);
  expect((await host.run("update", ...cmd)).error).toContain("one XCA_BACKEND_IMAGE");
  expect(host.changes).toEqual([]);
  writeSecretFile(host.config, crlf);
  expect((await host.run("update", ...cmd)).exitCode).toBe(0);
  expect(readFileSync(host.config, "utf8")).toBe(crlf.replace(OLD, NEW));
});

test("configured retention rotates only successful managed dumps and keeps custom files", async () => {
  const host = new Host();
  const path = join(host.dir, "manual.dump");
  await host.run("backup", "--out", path);
  const previous = await host.run("backup");
  const latest = await host.run("backup");
  expect(existsSync(previous.backup?.path ?? "")).toBe(true);
  writeSecretFile(host.config, `${readFileSync(host.config, "utf8")}DEPLOY_BACKUP_KEEP=1\n`);
  const kept = await host.run("backup");
  expect(existsSync(kept.backup?.path ?? "")).toBe(true);
  expect(existsSync(latest.backup?.path ?? "")).toBe(false);
  expect(existsSync(path)).toBe(true);
  expect((await host.run("backup", "--out", path)).error).toContain("overwrite");
  const previousFile = kept.backup?.path ?? "";
  writeSecretFile(previousFile, "independent replacement");
  expect((await host.run("backup")).error).toContain("checksum conflict");
  expect(readFileSync(previousFile, "utf8")).toBe("independent replacement");
});

test("Windows and Linux paths remain single literal values and invalid targets cannot cause writes", async () => {
  for (const [file, platform] of [
    ["C:\\XCA App\\api.env", win32],
    ["/opt/xca config/api.env", posix],
  ] as const) {
    const parsed = parseFlags(
      [
        "--config-file",
        file,
        "--migrate-file",
        `${file}.mig`,
        ...cmd,
        "--json",
        "--dry-run",
        "--no-color",
      ],
      platform.resolve,
    );
    expect(parsed.envFiles).toEqual([file, `${file}.mig`]);
    expect(parsed.options).toMatchObject({
      digest: NEW,
      yes: true,
      json: true,
      dryRun: true,
      noColor: true,
    });
  }
  const host = new Host();
  for (const args of [
    [],
    ["--digest", "sha256:abc"],
    ["--release", "latest"],
    [...cmd, "--release", tag(NEW)],
    [...cmd, "--skip-cert-check"],
  ]) {
    expect((await host.run("update", ...args, "--json")).exitCode).not.toBe(0);
  }
  expect(host.changes).toEqual([]);
  expect(host.output).toEqual([]);
  expect(existsSync(host.root)).toBe(false);
  expect(() => parseFlags(["--digest", "--yes"])).toThrow("requires");
});

test("Node CLI emits one JSON document, refuses preview on legacy writes and reads history without external clients", () => {
  const host = new Host();
  const cli = (...args: string[]) =>
    spawnSync("node", ["deploy/scripts/deploy.mjs", ...args, "--json"], { encoding: "utf8" });
  const result = cli("history", "-c", host.config);
  expect(result.status).toBe(0);
  expect(JSON.parse(result.stdout)).toMatchObject({ status: "PASS", history: [] });
  expect(result.stderr).toBe("");
  expect(JSON.parse(cli("update", "--digest", "--yes").stdout)).toMatchObject({ exitCode: 2 });
  const invalid = cli("init", "--dry-run", "-c", join(host.dir, "unsafe.env"));
  expect(invalid.status).not.toBe(0);
  expect(existsSync(join(host.dir, "unsafe.env"))).toBe(false);
});
