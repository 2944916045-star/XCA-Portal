import { spawn, spawnSync } from "node:child_process";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const backend = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const modes = new Set(["up", "upgrade", "down"]);
const delay = (ms) => new Promise((done) => setTimeout(done, ms));

// The Go processes read only the process environment, so load the file here.
// Go 进程只读取进程环境，因此在这里载入文件。
async function readEnv(path) {
  const file = Bun.file(path);
  if (!(await file.exists())) {
    throw new Error(
      "缺少 backend/.env，请先复制 backend/.env.example 为 backend/.env 并填写配置。",
    );
  }
  const values = {};
  for (const raw of (await file.text()).split(/\r?\n/)) {
    const line = raw.trim();
    if (!line || line.startsWith("#")) continue;
    const separator = line.indexOf("=");
    if (separator <= 0) throw new Error(`backend/.env 行格式无效：${line}`);
    values[line.slice(0, separator)] = line.slice(separator + 1);
  }
  return values;
}

function listenAddress(env) {
  const value = env.API_LISTEN_ADDR || "127.0.0.1:8080";
  const match = /^\[([^\]]+)\]:(\d+)$/.exec(value) || /^([^:]+):(\d+)$/.exec(value);
  if (!match) throw new Error(`API_LISTEN_ADDR 格式无效：${value}`);
  return { host: match[1], port: Number(match[2]) };
}

function apiURL(host, port) {
  const target =
    host === "0.0.0.0" ? "127.0.0.1" : host === "::" || host === "0:0:0:0:0:0:0:0" ? "::1" : host;
  return `http://${target.includes(":") ? `[${target}]` : target}:${port}`;
}

async function isBackendApi(host, port) {
  try {
    const response = await fetch(`${apiURL(host, port)}/healthz`, {
      signal: AbortSignal.timeout(1500),
    });
    if (response.status !== 200) return false;
    const body = await response.json();
    return body?.status === "ok";
  } catch {
    return false;
  }
}

function windowsListenerPid(port) {
  const result = spawnSync("netstat", ["-ano", "-p", "tcp"], {
    encoding: "utf8",
    windowsHide: true,
  });
  if (result.status !== 0) return null;
  for (const row of (result.stdout ?? "").split(/\r?\n/)) {
    const columns = row.trim().split(/\s+/);
    if (columns.length < 5 || columns[0]?.toUpperCase() !== "TCP") continue;
    if (!columns[1]?.endsWith(`:${port}`)) continue;
    if (!["0.0.0.0:0", "[::]:0", "*:*"].includes(columns[2])) continue;
    const pid = Number.parseInt(columns.at(-1), 10);
    if (Number.isInteger(pid) && pid > 0) return pid;
  }
  return null;
}

function unixListenerPid(port) {
  const ss = spawnSync("ss", ["-ltnp", `sport = :${port}`], { encoding: "utf8" });
  if (ss.status === 0) {
    const match = /pid=(\d+)/.exec(ss.stdout);
    return match ? Number(match[1]) : null;
  }
  const lsof = spawnSync("lsof", [`-tiTCP:${port}`, "-sTCP:LISTEN"], { encoding: "utf8" });
  const pid = Number.parseInt(lsof.stdout?.trim().split(/\s+/)[0] ?? "", 10);
  return Number.isInteger(pid) && pid > 0 ? pid : null;
}

// Windows and Linux report the owning PID through different tools.
// Windows 与 Linux 通过不同工具读取监听端口的进程。
function listenerPid(port) {
  return process.platform === "win32" ? windowsListenerPid(port) : unixListenerPid(port);
}

function stopProcess(pid) {
  if (process.platform === "win32") {
    const result = spawnSync("taskkill", ["/PID", String(pid), "/T", "/F"], {
      stdio: "ignore",
      windowsHide: true,
    });
    if (result.status !== 0) throw new Error(`无法结束占用端口的进程 ${pid}`);
    return;
  }
  process.kill(pid, "SIGTERM");
}

async function waitForPortFree(port) {
  for (let attempt = 0; attempt < 50; attempt += 1) {
    if (listenerPid(port) === null) return;
    await delay(100);
  }
  throw new Error(`停止旧 API 后端口 ${port} 仍被占用`);
}

// Only a healthy API using the configured address may be replaced.
// 只允许替换配置地址上健康运行的本项目 API。
async function existingBackend(env) {
  const { host, port } = listenAddress(env);
  const pid = listenerPid(port);
  if (!pid) return null;
  if (!(await isBackendApi(host, port))) {
    throw new Error(
      `端口 ${port} 已被其他进程占用（PID ${pid}）；不会终止无关进程，也不会改用其他端口。`,
    );
  }
  return { host, port, pid };
}

async function main() {
  const mode = process.argv[2] ?? "up";
  if (!modes.has(mode)) {
    throw new Error("Usage: bun tools/dev.mjs [up|upgrade|down]");
  }
  const env = { ...process.env, ...(await readEnv(resolve(backend, ".env"))) };
  const run = (command, args) => {
    console.log(`[backend] ${command} ${args.join(" ")}`);
    const child = spawn(command, args, { cwd: backend, env, stdio: "inherit" });
    // Forward terminal interrupts so Compose and the API stop with this process.
    // 转发终端中断，使 Compose 与 API 随本进程停止。
    const stop = () => child.kill();
    for (const signal of ["SIGINT", "SIGTERM"]) process.on(signal, stop);
    return new Promise((fulfill, reject) => {
      const settle = () => {
        for (const signal of ["SIGINT", "SIGTERM"]) process.off(signal, stop);
      };
      child.on("error", (error) => {
        settle();
        reject(error);
      });
      child.on("close", (code) => {
        settle();
        if (code === 0) fulfill();
        else reject(new Error(`${command} ${args.join(" ")} exited with ${code}`));
      });
    });
  };

  if (mode === "down") {
    await run("docker", ["compose", "--env-file", ".env", "down"]);
    return;
  }

  const current = await existingBackend(env);
  if (mode === "up" && current) {
    console.log(
      `[backend] API 已在 ${current.host}:${current.port} 运行（PID ${current.pid}），直接复用。`,
    );
    console.log("[backend] 应用新迁移并重启请运行：bun run backend:upgrade");
    return;
  }

  await run("docker", ["compose", "--env-file", ".env", "up", "-d", "--wait"]);
  await run("go", ["run", "./cmd/migrate", "up"]);

  if (current) {
    console.log(`[backend] 停止现有 API（PID ${current.pid}，端口 ${current.port}）`);
    stopProcess(current.pid);
    await waitForPortFree(current.port);
  }

  await run("go", ["run", "./cmd/api"]);
}

await main();
