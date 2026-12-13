#!/usr/bin/env node
import { spawnSync } from "node:child_process";
import { randomBytes } from "node:crypto";
import { existsSync, unlinkSync } from "node:fs";
import { basename, dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import {
  buildSanitizedDockerEnv,
  initEnvironment,
  parseEnvFile,
  updateImageReference,
  validateEnv,
  writeSecretFile,
} from "./lib/env.mjs";
import { backupPKI, initPKI, renewPKI, restorePKI } from "./lib/pki.mjs";
import { backupDatabase, initPostgresDatabase, restoreDatabase } from "./lib/postgres.mjs";

const scriptDir = dirname(fileURLToPath(import.meta.url));
const deployDir = resolve(scriptDir, "..");
const repoRoot = resolve(deployDir, "..");
const composeFile = resolve(deployDir, "compose.yaml");
const backendDir = resolve(repoRoot, "backend");

const VALUE_FLAGS = new Map([
  ["--env", "env"],
  ["--tag", "tag"],
  ["--platform", "platform"],
  ["--goproxy", "goproxy"],
  ["--image", "image"],
  ["--dir", "dir"],
  ["--docker-dir", "dockerDir"],
  ["--docker-out-dir", "dockerOutDir"],
  ["--docker-in-dir", "dockerInDir"],
  ["--profile", "profile"],
  ["--san", "san"],
  ["--days", "days"],
  ["--ca-days", "caDays"],
  ["--out", "out"],
  ["--in", "in"],
  ["--sha256", "sha256"],
  ["--write-hba", "writeHba"],
  ["--container", "container"],
  ["--os-user", "osUser"],
  ["--admin-user", "adminUser"],
  ["--admin-database", "adminDatabase"],
  ["--backup-compose-file", "backupComposeFile"],
  ["--proxy-secret-file", "proxySecretFile"],
  ["--trusted-proxy-cidrs", "trustedProxyCidrs"],
  ["--ca-cert-path", "caCertPath"],
  ["--postgres-network", "postgresNetwork"],
  ["--tail", "tail"],
]);

const BOOLEAN_FLAGS = new Map([
  ["--push", "push"],
  ["--skip-cert-check", "skipCertCheck"],
  ["--non-interactive", "nonInteractive"],
  ["--rotate-otp", "rotateOtp"],
  ["--rotate-rate-limit", "rotateRateLimit"],
  ["--rotate-proxy-secret", "rotateProxySecret"],
  ["--force", "force"],
  ["--confirm", "confirm"],
  ["--follow", "follow"],
  ["--require-tls13", "requireTls13"],
  ["--require-pqc-kex", "requirePqcKex"],
  ["--require-pqc-full", "requirePqcFull"],
  ["--require-digest", "requireDigest"],
]);

// Runs a docker CLI command with all Compose-managed host environment variables stripped.
// 在清除全部受管宿主机环境变量的前提下执行 docker 命令，避免宿主机变量覆盖已验证配置。
export function runDocker(args, cwd = deployDir) {
  const env = buildSanitizedDockerEnv(process.env);
  const result = spawnSync("docker", args, {
    cwd,
    env,
    stdio: "inherit",
    windowsHide: true,
  });
  if (result.error) {
    throw new Error(`Failed to execute docker: ${result.error.message}`);
  }
  if (result.status !== 0) {
    process.exitCode = result.status ?? 1;
    throw new Error(`docker ${args[0]} exited with status ${result.status}`);
  }
}

export function composeBaseArgs(envFiles) {
  if (envFiles.length === 0) throw new Error("At least one --config-file is required");
  const args = ["compose", "--file", composeFile];
  for (const file of envFiles) args.push("--env-file", file);
  return args;
}

export function loadMergedEnv(envFiles) {
  if (envFiles.length === 0) throw new Error("At least one --config-file is required");
  const merged = {};
  for (const file of envFiles) Object.assign(merged, parseEnvFile(file));
  return merged;
}

function loadAndValidate(envFiles, checkCertFile, options = {}) {
  const merged = loadMergedEnv(envFiles);
  validateEnv(merged, checkCertFile, options);
  return merged;
}

// Performs a failure-safe rollback: tests and starts the candidate image before updating the persisted env file.
// 执行防不一致回滚：先用临时覆盖配置校验并启动目标镜像，确认就绪后再原子写回环境文件。
export function executeRollback(envFiles, options, dockerRunner = runDocker) {
  if (!options.envFile || !options.image) {
    throw new Error("rollback requires --config-file <file> and --image <previous-image>");
  }
  const merged = loadMergedEnv(envFiles);
  validateEnv({ ...merged, XCA_BACKEND_IMAGE: options.image }, !options.skipCertCheck, options);

  const absEnvFile = resolve(options.envFile);
  const overridePath = join(
    dirname(absEnvFile),
    `.${basename(absEnvFile)}.rollback-${process.pid}-${randomBytes(6).toString("hex")}`,
  );
  writeSecretFile(overridePath, `XCA_BACKEND_IMAGE=${options.image}\n`);
  try {
    dockerRunner([...composeBaseArgs([...envFiles, overridePath]), "up", "--detach", "--wait"]);
    updateImageReference(absEnvFile, options.image);
  } finally {
    try {
      if (existsSync(overridePath)) unlinkSync(overridePath);
    } catch {
      // Best-effort cleanup of temporary rollback override file.
    }
  }
}

export function parseFlags(argv) {
  const separator = argv.indexOf("--");
  const flagArgs = separator === -1 ? argv : argv.slice(0, separator);
  const passthrough = separator === -1 ? [] : argv.slice(separator + 1);
  const envFiles = [];
  const options = { tag: "xca-portal-backend:local", goproxy: process.env.GOPROXY ?? "" };

  for (let i = 0; i < flagArgs.length; i += 1) {
    const arg = flagArgs[i];
    if (
      arg === "--config-file" ||
      arg === "-c" ||
      arg === "--env-file" ||
      arg === "--migrate-file" ||
      arg === "-m" ||
      arg === "--migrate-env-file"
    ) {
      const next = flagArgs[++i];
      if (!next) throw new Error(`${arg} requires a file path`);
      envFiles.push(resolve(next));
      if (arg === "--migrate-file" || arg === "-m" || arg === "--migrate-env-file") {
        options.migrateEnvFile = resolve(next);
      } else {
        options.envFile = resolve(next);
      }
      continue;
    }
    const valueKey = VALUE_FLAGS.get(arg);
    if (valueKey) {
      const next = flagArgs[++i];
      if (!next) throw new Error(`${arg} requires a value`);
      options[valueKey] = next;
      continue;
    }
    const boolKey = BOOLEAN_FLAGS.get(arg);
    if (boolKey) {
      options[boolKey] = true;
      continue;
    }
    throw new Error(`Unknown option: ${arg}`);
  }
  return { envFiles, options, passthrough };
}

function printUsage() {
  console.error(
    [
      "Usage: node deploy/scripts/deploy.mjs <command> [options]",
      "",
      "Commands:",
      "  init       --env <staging|production> --config-file <file> [--migrate-file <file>] [--proxy-secret-file <file>] [--non-interactive] [--rotate-otp] [--rotate-rate-limit] [--rotate-proxy-secret]",
      "  pki        <init|renew|backup|restore> --dir <dir> [--profile ecdsa-p384|mldsa65-leaf|mldsa65-full] [--san <host>] [--days <n>] [--out <tar.gz>] [--in <tar.gz>] [--force]",
      "  pg-init    --config-file <file> [--migrate-file <file>] [--container <name>] [--os-user <user>] [--admin-user <role>] [--admin-database <database>] [--backup-compose-file <path>] [--write-hba <new-candidate-path>]",
      "  build      [--tag <image>] [--platform <linux/amd64,linux/arm64>] [--goproxy <url>] [--push]",
      "  pull       --config-file <file> [--migrate-file <file>] [--require-digest]",
      "  config     --config-file <file> [--migrate-file <file>] [--skip-cert-check] [--require-digest]",
      "  backup     --config-file <file> [--migrate-file <file>] --out <dump> [--container <name>] [--os-user <user>] [--admin-user <role>]",
      "  restore    --config-file <file> [--migrate-file <file>] --in <dump> [--sha256 <hex>] --confirm [--container <name>] [--os-user <user>] [--admin-user <role>]",
      "  migrate    --config-file <file> [--migrate-file <file>] [--require-digest]",
      "  up         --config-file <file> [--migrate-file <file>] [--require-digest]",
      "  down       --config-file <file> [--migrate-file <file>]",
      "  status     --config-file <file> [--migrate-file <file>]",
      "  logs       --config-file <file> [--migrate-file <file>] [--tail <n>] [--follow]",
      "  verify-tls --config-file <file> [--migrate-file <file>] [--require-tls13] [--require-pqc-kex] [--require-pqc-full]",
      "  rollback   --config-file <file> [--migrate-file <file>] --image <prev-image> [--require-digest]",
      "  xcactl     --config-file <file> [--migrate-file <file>] -- <xcactl args...>",
    ].join("\n"),
  );
}

function handleBuild(options) {
  const buildArgs = options.goproxy ? ["--build-arg", `GOPROXY=${options.goproxy}`] : [];
  if (options.platform) {
    const args = [
      "buildx",
      "build",
      "--platform",
      options.platform,
      ...buildArgs,
      "--tag",
      options.tag,
      options.push ? "--push" : "--load",
      ".",
    ];
    runDocker(args, backendDir);
    return;
  }
  runDocker(["build", ...buildArgs, "--tag", options.tag, "."], backendDir);
}

function handlePKI(subcommand, options) {
  switch (subcommand) {
    case "init":
      return initPKI(deployDir, options);
    case "renew":
      return renewPKI(options);
    case "backup":
      return backupPKI(options);
    case "restore":
      return restorePKI(options);
    default:
      throw new Error("Usage: deploy.mjs pki <init|renew|backup|restore> [options]");
  }
}

function handleComposeCommand(command, envFiles, options, passthrough) {
  switch (command) {
    case "pull":
      loadAndValidate(envFiles, !options.skipCertCheck, options);
      return runDocker([...composeBaseArgs(envFiles), "pull"]);
    case "config":
      loadAndValidate(envFiles, !options.skipCertCheck, options);
      return runDocker([...composeBaseArgs(envFiles), "config", "--quiet"]);
    case "migrate":
      loadAndValidate(envFiles, true, options);
      return runDocker([...composeBaseArgs(envFiles), "run", "--rm", "migrate"]);
    case "up":
      loadAndValidate(envFiles, true, options);
      return runDocker([...composeBaseArgs(envFiles), "up", "--detach", "--wait"]);
    case "down":
      return runDocker([...composeBaseArgs(envFiles), "down", "--remove-orphans"]);
    case "status":
      return runDocker([...composeBaseArgs(envFiles), "ps"]);
    case "logs": {
      const logArgs = [...composeBaseArgs(envFiles), "logs", "--tail", options.tail || "100"];
      if (options.follow) logArgs.push("--follow");
      logArgs.push("api");
      return runDocker(logArgs);
    }
    case "verify-tls": {
      loadAndValidate(envFiles, true, options);
      const probeArgs = [...composeBaseArgs(envFiles), "run", "--rm", "tls-probe"];
      if (options.requireTls13) probeArgs.push("--require-tls13");
      if (options.requirePqcKex) probeArgs.push("--require-pqc-kex");
      if (options.requirePqcFull) probeArgs.push("--require-pqc-full");
      return runDocker(probeArgs);
    }
    case "rollback":
      return executeRollback(envFiles, options);
    case "xcactl":
      if (passthrough.length === 0) throw new Error("Pass xcactl arguments after --");
      loadAndValidate(envFiles, true, { ...options, oidcOperator: passthrough[0] === "oidc" });
      return runDocker([...composeBaseArgs(envFiles), "run", "--rm", "xcactl", ...passthrough]);
    default:
      printUsage();
      throw new Error(`Unknown command: ${command}`);
  }
}

async function main() {
  const [command, ...rest] = process.argv.slice(2);
  if (!command || command === "-h" || command === "--help") {
    printUsage();
    return;
  }
  if (command === "pki") {
    const [subcommand, ...pkiRest] = rest;
    const { options } = parseFlags(pkiRest);
    handlePKI(subcommand, options);
    return;
  }
  const { envFiles, options, passthrough } = parseFlags(rest);
  switch (command) {
    case "init":
      if (!options.envFile) throw new Error("init requires --config-file <file>");
      return await initEnvironment(deployDir, options);
    case "pg-init":
      if (envFiles.length === 0) throw new Error("pg-init requires --config-file <file>");
      return initPostgresDatabase(deployDir, envFiles, options);
    case "backup":
      if (envFiles.length === 0 || !options.out) {
        throw new Error("backup requires --config-file <file> and --out <dump-path>");
      }
      return backupDatabase(envFiles, options);
    case "restore":
      if (envFiles.length === 0 || !options.in) {
        throw new Error("restore requires --config-file <file> and --in <dump-path> --confirm");
      }
      return restoreDatabase(envFiles, options);
    case "build":
      return handleBuild(options);
    default:
      return handleComposeCommand(command, envFiles, options, passthrough);
  }
}

const isMainModule =
  process.argv[1] && resolve(process.argv[1]) === resolve(fileURLToPath(import.meta.url));
if (isMainModule) {
  try {
    await main();
  } catch (error) {
    console.error(error instanceof Error ? error.message : String(error));
    process.exitCode ||= 1;
  }
}
