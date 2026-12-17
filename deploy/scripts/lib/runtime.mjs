import { readFileSync } from "node:fs";
import { join } from "node:path";
import { updateImageReference, writeSecretFile } from "./env.mjs";
import { privatePath } from "./journal.mjs";

function decode(text, label) {
  try {
    return JSON.parse(text);
  } catch {
    throw new Error(`Invalid ${label} JSON`);
  }
}

export function unchanged(ctx) {
  for (const [path, original] of ctx.files) {
    privatePath(path);
    if (readFileSync(path, "utf8") !== original)
      throw new Error("Configuration changed during deployment");
  }
}

export function compose(ctx, image, args, timeout = 30000) {
  unchanged(ctx);
  return ctx.run("docker", [...ctx.composeArgs, ...args], {
    timeout,
    env: { XCA_BACKEND_IMAGE: image },
  });
}

// The parsed Compose model, not the host shell, determines the expected container environment.
// 以 Compose 解析结果核对容器环境，不采信宿主机变量。
export function model(ctx, image) {
  const config = decode(compose(ctx, image, ["config", "--format", "json"]), "Compose");
  const { api, migrate } = config.services;
  const { env } = ctx;
  if (
    config.name !== env.COMPOSE_PROJECT_NAME ||
    api.image !== image ||
    migrate.image !== image ||
    api.environment.DATABASE_URL !== env.API_DATABASE_URL ||
    migrate.environment.DATABASE_URL !== env.MIGRATE_DATABASE_URL ||
    api.environment.APP_ENV !== "production" ||
    migrate.environment.APP_ENV !== "production" ||
    config.networks.postgres_net.name !== env.POSTGRES_NETWORK ||
    api.ports.length !== 1 ||
    api.ports[0].host_ip !== "127.0.0.1" ||
    String(api.ports[0].published) !== env.API_HOST_PORT ||
    api.volumes[0].source !== env.POSTGRES_CA_CERT_PATH ||
    migrate.volumes[0].source !== env.POSTGRES_CA_CERT_PATH ||
    migrate.command.join(" ") !== "/usr/local/bin/migrate up"
  ) {
    throw new Error("Compose project, network, CA, database, migration or image mismatch");
  }
  for (const [key, value] of Object.entries(api.environment)) {
    if (env[key] && env[key] !== value) throw new Error(`Compose interpolation mismatch: ${key}`);
  }
  return api;
}

function container(ctx) {
  const id = ctx.run("docker", [
    "ps",
    "--all",
    "--quiet",
    "--no-trunc",
    "--filter",
    `label=com.docker.compose.project=${ctx.env.COMPOSE_PROJECT_NAME}`,
    "--filter",
    "label=com.docker.compose.service=api",
  ]);
  if (!id) return null;
  if (!/^[a-f0-9]{64}$/.test(id))
    throw new Error("Expected exactly one API container in this project");
  const [item] = decode(ctx.run("docker", ["container", "inspect", id]), "container");
  return item;
}

export function verifyLocalImage(ctx, image, expectedId) {
  const [local] = decode(ctx.run("docker", ["image", "inspect", image]), "image");
  if (expectedId !== local.Id || !local.RepoDigests?.includes(image)) {
    throw new Error("Local image ID or repository digest mismatch");
  }
}

export function live(ctx, api = null, expectedId = null) {
  const item = container(ctx);
  if (!item) {
    if (api) throw new Error("No API container; use the initial deployment or maintenance runbook");
    return { status: "absent", digest: null };
  }
  const { Config, State, Image, HostConfig, NetworkSettings, Mounts } = item;
  const image = Config.Image;
  if (!api && !ctx.options.requireDigest) {
    const [local] = decode(ctx.run("docker", ["image", "inspect", Image]), "image");
    const digests = new Set(
      local.RepoDigests?.map((ref) => ref.split("@")[1]).filter((value) =>
        /^sha256:[a-f0-9]{64}$/.test(value),
      ),
    );
    const pinned = image.split("@")[1];
    const digest = pinned
      ? digests.has(pinned)
        ? pinned
        : null
      : digests.size === 1
        ? [...digests][0]
        : null;
    return {
      id: item.Id,
      imageId: Image,
      digest,
      status: State.Status,
      health: State.Health?.Status ?? "unknown",
    };
  }
  const digest = ctx.release.verifyImageName(ctx, image);
  verifyLocalImage(ctx, image, Image);
  if (expectedId && expectedId !== Image) throw new Error("Running image ID mismatch");
  if (api) {
    const ports = NetworkSettings.Ports?.["8080/tcp"];
    const mount = Mounts.find((value) => value.Destination === api.volumes[0].target);
    const actual = new Map(
      Config.Env.map((pair) => {
        const i = pair.indexOf("=");
        return [pair.slice(0, i), pair.slice(i + 1)];
      }),
    );
    if (
      image !== api.image ||
      !State.Running ||
      Config.User !== api.user ||
      !HostConfig.ReadonlyRootfs ||
      Config.Cmd?.join(" ") !== api.command.join(" ") ||
      !NetworkSettings.Networks[ctx.env.POSTGRES_NETWORK] ||
      ports?.length !== 1 ||
      ports[0].HostIp !== "127.0.0.1" ||
      ports[0].HostPort !== ctx.env.API_HOST_PORT ||
      !mount ||
      mount.RW ||
      mount.Source !== api.volumes[0].source ||
      Object.entries(api.environment).some(([key, value]) => actual.get(key) !== value)
    ) {
      throw new Error(
        "API not running with expected image, environment, CA, network or loopback binding",
      );
    }
  }
  return {
    id: item.Id,
    imageId: Image,
    image,
    digest,
    status: State.Status,
    health: State.Health?.Status ?? "unknown",
  };
}

async function probe(ctx, origin, path, key, expected) {
  try {
    const response = await ctx.fetch(new URL(path, origin), {
      redirect: "error",
      credentials: "omit",
      cache: "no-store",
      signal: AbortSignal.timeout(4000),
    });
    if (response.status !== 200) throw new Error(`HTTP ${response.status}`);
    if (key === "identity" && !/\bno-store\b/i.test(response.headers.get("cache-control") ?? "")) {
      throw new Error("missing no-store");
    }
    if ((await response.json())?.[key] !== expected) throw new Error("unexpected response");
  } catch (error) {
    const message = /^(HTTP \d{3}|missing no-store|unexpected response)$/.test(error.message)
      ? error.message
      : error.name;
    throw new Error(`${path} probe failed (${message})`);
  }
}

export async function verifyRuntime(ctx, api, imageId, version) {
  const loopback = `http://127.0.0.1:${ctx.env.API_HOST_PORT}`;
  for (let attempt = 1; attempt <= 3; attempt++) {
    const current = live(ctx, api, imageId);
    try {
      if (current.health !== "healthy") throw new Error(`API health: ${current.health}`);
      await probe(ctx, loopback, "/healthz", "status", "ok");
      await probe(ctx, loopback, "/readyz", "status", "ready");
      await probe(ctx, ctx.env.PUBLIC_ORIGIN, "/api/v1/auth/session", "identity", null);
    } catch (error) {
      if (attempt === 3) throw error;
      await ctx.pause(1000);
      continue;
    }
    assertSchema(ctx, version);
    const final = live(ctx, api, imageId);
    if (final.id !== current.id || final.health !== "healthy")
      throw new Error("API changed during verification");
    return final;
  }
}

export function assertSchema(ctx, expected) {
  const { version, dirty } = ctx.db.readSchema(ctx);
  if (dirty || version !== expected)
    throw new Error(
      `Unexpected database state: version=${version}, dirty=${dirty}, expected v${expected}`,
    );
}

export function snapshot(ctx) {
  unchanged(ctx);
  const path = join(ctx.root, `${ctx.record.id}.previous.env`);
  writeSecretFile(path, ctx.files.get(ctx.options.envFile));
  ctx.record.snapshot = path;
}

export function migrate(ctx) {
  const { previousSchema, targetSchema, plan } = ctx.record;
  assertSchema(ctx, previousSchema);
  ctx.db.checkMigration(ctx, previousSchema, plan.maintenance);
  compose(
    ctx,
    ctx.target.image,
    ["run", "--rm", "--no-deps", "--pull", "never", "-T", "migrate"],
    15 * 60 * 1000,
  );
  assertSchema(ctx, targetSchema);
  ctx.db.checkMigration(ctx, targetSchema, plan.maintenance);
}

// Running the dependency here would invoke migrate up again, including on rollback.
// 此处启动依赖会再次执行迁移，回滚时也不例外。
export function startApi(ctx, image) {
  compose(
    ctx,
    image,
    [
      "up",
      "--no-deps",
      "--no-build",
      "--pull",
      "never",
      "--detach",
      "--wait",
      "--wait-timeout",
      "75",
      "api",
    ],
    100000,
  );
}

export function commitImage(ctx) {
  unchanged(ctx);
  updateImageReference(ctx.options.envFile, ctx.target.image);
}
