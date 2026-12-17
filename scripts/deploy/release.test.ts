import { expect, test } from "bun:test";
import { createHash } from "node:crypto";
import {
  checkRegistry,
  listReleases,
  pullRelease,
  type ReleaseContext,
  verifyImageName,
  verifyRelease,
} from "../../deploy/scripts/lib/release.mjs";

const repo = "XAUFE-CA/XCA-Portal";
const source = `https://github.com/${repo}`;
const branch = "refs/heads/main";
const workflow = ".github/workflows/quality.yml";
const identity = `${source}/${workflow}@${branch}`;
const issuer = "https://token.actions.githubusercontent.com";
const official = "ghcr.io/xaufe-ca/xca-portal-backend";
const revision = `0123456789ab${"c".repeat(28)}`;
const release = "sha-0123456789ab";
const oldRelease = "sha-cccccccccccc";
const oldDigest = `sha256:${"e".repeat(64)}`;
const imageId = `sha256:${"f".repeat(64)}`;
const root = "1".repeat(40);
const backend = "2".repeat(40);
const migrations = "3".repeat(40);
const mirror = "cache.example.org/ghcr.io";
const cache = "https://api-cache.example.org/github";
const mirrored = `${mirror}/xaufe-ca/xca-portal-backend`;

function index() {
  const child = (n: number) => `sha256:${String(n).repeat(64)}`;
  const mediaType = "application/vnd.oci.image.manifest.v1+json";
  const manifests = ["amd64", "arm64"].flatMap((architecture, i) => [
    { mediaType, digest: child(i), platform: { os: "linux", architecture } },
    {
      mediaType,
      digest: child(i + 2),
      platform: { os: "unknown", architecture: "unknown" },
      annotations: {
        "vnd.docker.reference.type": "attestation-manifest",
        "vnd.docker.reference.digest": child(i),
      },
    },
  ]);
  return JSON.stringify({
    schemaVersion: 2,
    mediaType: "application/vnd.oci.image.index.v1+json",
    manifests,
  });
}

const raw = `${index()}\n`;
const digest = `sha256:${createHash("sha256").update(raw).digest("hex")}`;
const image = `${official}@${digest}`;
const artifact = {
  release,
  digest,
  revision,
  image,
  migrations: ["000001_auth.up.sql", "000002_passkeys.up.sql"],
  blobs: ["a".repeat(40), "b".repeat(40)],
};

function provenance() {
  const certificate = {
    sourceRepositoryDigest: revision,
    sourceRepositoryURI: source,
    sourceRepositoryRef: branch,
    subjectAlternativeName: identity,
    buildSignerDigest: revision,
    issuer,
  };
  const subject = { name: official, digest: { sha256: digest.slice(7) } };
  const dependency = { uri: `git+${source}@${branch}`, digest: { gitCommit: revision } };
  const buildDefinition = {
    buildType: "https://actions.github.io/buildtypes/workflow/v1",
    externalParameters: { workflow: { repository: source, ref: branch, path: workflow } },
    resolvedDependencies: [dependency],
  };
  const statement = {
    predicateType: "https://slsa.dev/provenance/v1",
    subject: [subject],
    predicate: { buildDefinition },
  };
  return { verificationResult: { signature: { certificate }, statement } };
}

function version(name: string, tags: string[], created = "2026-10-01T00:00:00Z") {
  return { name, created_at: created, metadata: { container: { tags } } };
}

function blob(path: string, sha: string) {
  return { path, sha, mode: "100644", type: "blob" };
}

function directory(path: string, sha: string) {
  return { path, sha, mode: "040000", type: "tree" };
}

function registry() {
  const first = blob("000001_auth.up.sql", "a".repeat(40));
  const second = blob("000002_passkeys.up.sql", "b".repeat(40));
  const files = [second, blob("migrations.go", root), first, blob("000001_auth.down.sql", backend)];
  const commit = { sha: revision, tree: { sha: root } };
  const tree = { sha: migrations, truncated: false, tree: files };
  const git: Record<string, unknown> = {
    [`commits/${revision}`]: commit,
    [`trees/${root}`]: { sha: root, truncated: false, tree: [directory("backend", backend)] },
    [`trees/${backend}`]: {
      sha: backend,
      truncated: false,
      tree: [directory("migrations", migrations)],
    },
    [`trees/${migrations}`]: tree,
  };
  const signature = {
    critical: {
      type: "https://sigstore.dev/cosign/sign/v1",
      image: { "docker-manifest-digest": digest },
    },
  };
  const proof = provenance();
  const labels = {
    "org.opencontainers.image.source": source,
    "org.opencontainers.image.version": release,
    "org.opencontainers.image.revision": revision,
  };
  const local = {
    Id: imageId,
    RepoDigests: [image],
    Config: { User: "65532:65532", Labels: labels },
    Os: "linux",
    Architecture: "amd64",
  };
  return {
    git,
    commit,
    tree,
    first,
    second,
    signature,
    proof,
    local,
    labels,
    proofs: [proof],
    pages: [[version(digest, [release])]],
    platform: "linux/amd64",
    raw,
    failures: 0,
    pulls: 0,
    pauses: [] as number[],
  };
}

function* changed<T>(factory: () => T, changes: Array<(value: T) => void>) {
  for (const change of changes) {
    const value = factory();
    change(value);
    yield value;
  }
}

type Call = { file: string; args: string[]; opts: Parameters<ReleaseContext["run"]>[2] };

interface DockerFixture {
  platform: string;
  raw: string;
  pulls: number;
  failures: number;
  local: unknown;
}

interface SigningFixture {
  signature: unknown;
  proofs: unknown[];
}

function docker(data: DockerFixture, args: string[], opts: Call["opts"]) {
  if (args[0] === "version") return data.platform;
  if (args[0] === "buildx") return opts?.raw ? data.raw : data.raw.trim();
  if (args[0] === "pull") {
    data.pulls++;
    if (data.pulls <= data.failures) throw new Error("Registry unavailable");
    return "";
  }
  if (args[0] === "image" && args[1] === "inspect") return JSON.stringify([data.local]);
  throw new Error("Unexpected Docker request");
}

function verify(data: SigningFixture, file: string, args: string[]) {
  const flag = (key: string) => args.includes(key) && args[args.indexOf(key) + 1];
  if (file === "cosign") {
    if (args[0] === "version") return "v3";
    if (
      args.at(-1) !== image ||
      flag("--certificate-identity") !== identity ||
      flag("--certificate-oidc-issuer") !== issuer
    ) {
      throw new Error("Untrusted Cosign request");
    }
    return JSON.stringify([data.signature]);
  }
  if (args.at(-1) === "--help") return "";
  if (
    args[2] !== `oci://${image}` ||
    flag("--repo") !== repo ||
    flag("--cert-identity") !== identity ||
    flag("--cert-oidc-issuer") !== issuer ||
    flag("--source-ref") !== branch ||
    flag("--hostname") !== "github.com"
  ) {
    throw new Error("Untrusted provenance request");
  }
  return JSON.stringify(data.proofs);
}

function fixture(env: Record<string, string> = {}, data = registry()) {
  const calls: Call[] = [];
  const ctx: ReleaseContext = {
    env: { XCA_BACKEND_IMAGE: image, ...env },
    async pause(ms) {
      data.pauses.push(ms);
    },
    run(file, args, opts) {
      calls.push({ file, args, opts });
      const last = args.at(-1) ?? "";
      const flag = (key: string) => args.includes(key) && args[args.indexOf(key) + 1];
      if (file === "docker") return docker(data, args, opts);
      if (file === "cosign" || (file === "gh" && args[0] === "attestation")) {
        return verify(data, file, args);
      }
      if (file === "gh" && args[0] === "api" && flag("--hostname") === "github.com") {
        if (last === `repos/${repo}`) return "{}";
        const prefix = `repos/${repo}/git/`;
        if (last.startsWith(prefix)) return JSON.stringify(data.git[last.slice(prefix.length)]);
      }
      if (
        (file === "curl" || file === "gh") &&
        last.includes("/packages/container/xca-portal-backend/versions?")
      ) {
        const page = Number(new URL(last, "https://api.github.com/").searchParams.get("page"));
        return JSON.stringify(data.pages[page - 1] ?? []);
      }
      throw new Error(`Unexpected command: ${file} ${args.join(" ")}`);
    },
  };
  return { data, ctx, calls };
}

test("only digest-pinned official or explicitly configured backend paths are accepted", () => {
  const { ctx } = fixture({ DEPLOY_GHCR_MIRROR: mirror });
  const pinnedMirror = `${mirrored}@${digest}`;
  expect(verifyImageName(ctx, pinnedMirror)).toBe(digest);
  expect(verifyImageName(ctx, image)).toBe(digest);
  expect(() => verifyImageName(fixture().ctx, pinnedMirror)).toThrow();
  for (const bad of [
    ` ${image}`,
    `${image}\n`,
    `${official}:latest`,
    `${official}:${release}@${digest}`,
    `${mirror}/other/backend@${digest}`,
    `${image}.bad`,
    `${official}@${digest.toUpperCase()}`,
  ]) {
    expect(() => verifyImageName(ctx, bad)).toThrow();
  }
  for (const prefix of [
    "host",
    "https://host.example",
    "user:pass@host.example",
    "host.example/../ghcr.io",
  ]) {
    expect(() => verifyImageName(fixture({ DEPLOY_GHCR_MIRROR: prefix }).ctx, image)).toThrow(
      "DEPLOY_GHCR_MIRROR",
    );
  }
});

test("bad selectors cannot cause a registry request, including values coerced by regular expressions", () => {
  const { ctx, calls } = fixture();
  for (const bad of [
    {},
    { release: "latest" },
    { digest: image },
    { release: "sha-123" },
    { digest: "" },
    { release: "latest", digest },
  ]) {
    expect(() => verifyRelease(ctx, bad)).toThrow();
  }
  for (const bad of [[release], null, 123]) {
    expect(() => Reflect.apply(verifyRelease, undefined, [ctx, { release: bad }])).toThrow();
  }
  expect(() => Reflect.apply(verifyImageName, undefined, [ctx, [image]])).toThrow();
  expect(calls).toEqual([]);
});

test("preflight probes both registries without pulling and rejects bad network or incompatible content", () => {
  const { data, ctx, calls } = fixture({ DEPLOY_GHCR_MIRROR: mirror });
  checkRegistry(ctx);
  expect(calls.filter((call) => call.args[0] === "buildx").map((call) => call.args.at(-1))).toEqual(
    [image, `${mirrored}@${digest}`],
  );
  data.raw = data.raw.trim();
  expect(() => checkRegistry(ctx)).toThrow("digest");
  data.platform = "linux/s390x";
  expect(() => checkRegistry(ctx)).toThrow("linux/amd64");
  expect(data.pulls).toBe(0);
  const offline = fixture();
  const run = offline.ctx.run;
  offline.ctx.run = (file, args, opts) => {
    if (args[0] === "api") throw new Error("GitHub timed out");
    return run(file, args, opts);
  };
  expect(() => checkRegistry(offline.ctx)).toThrow("GitHub timed out");
});

test("discovery orders paginated releases and ignores untagged manifests and aliases", () => {
  const { ctx, data } = fixture();
  data.pages = [
    [version(oldDigest, [oldRelease]), ...Array.from({ length: 99 }, () => version(oldDigest, []))],
    [
      version(digest, [release], "2026-11-03T00:00:00Z"),
      version(oldDigest, ["latest"]),
      version(oldDigest, [oldRelease, "dev"]),
    ],
  ];
  expect(listReleases(ctx)).toEqual([
    { release, digest },
    { release: oldRelease, digest: oldDigest },
  ]);
  data.pages = [[version(digest, [release]), version(oldDigest, [release])]];
  expect(() => listReleases(ctx)).toThrow("ambiguous");
  data.pages = [[version("bad", [release])]];
  expect(() => listReleases(ctx)).toThrow("Invalid");
  expect(data.pulls).toBe(0);
});

test("anonymous discovery cannot redirect verification to a mirror or substitute its digest", () => {
  const { ctx, data, calls } = fixture({ DEPLOY_GHCR_MIRROR: mirror, DEPLOY_GITHUB_MIRROR: cache });
  const [candidate] = listReleases(ctx);
  if (!candidate) throw new Error("Expected candidate");
  const verified = verifyRelease(ctx, candidate);
  expect(verified).toEqual({ ...artifact, image: `${mirrored}@${digest}` });
  const requests = calls.filter((call) => call.file === "curl");
  expect(requests).toHaveLength(1);
  expect(requests[0]?.args.at(-1)).toStartWith(`${cache}/orgs/`);
  expect(requests[0]?.opts?.env).toMatchObject({ GH_TOKEN: "", GITHUB_TOKEN: "" });
  expect(requests[0]?.args[0]).toBe("--disable");
  expect(calls.find((call) => call.args[0] === "buildx")?.args.at(-1)).toBe(
    `${official}:${release}`,
  );
  data.raw = index();
  expect(() => verifyRelease(ctx, candidate)).toThrow("digest");
  expect(data.pulls).toBe(0);
  for (const base of [
    "http://mirror.example",
    "https://secret@mirror.example",
    `${cache}?token=sensitive`,
    `${cache}/..`,
  ]) {
    expect(() => listReleases(fixture({ DEPLOY_GITHUB_MIRROR: base }).ctx)).toThrow(
      "DEPLOY_GITHUB_MIRROR",
    );
  }
});

test("tag and digest selectors independently produce the same ordered, immutable migration prefix", () => {
  const { ctx, data } = fixture();
  expect(verifyRelease(ctx, { release })).toEqual(artifact);
  expect(verifyRelease(ctx, { digest })).toEqual(artifact);
  expect(() => verifyRelease(ctx, { release: oldRelease })).toThrow("tag");
  data.raw = JSON.stringify({ mediaType: "application/vnd.oci.image.manifest.v1+json" });
  expect(() => verifyRelease(ctx, { release })).toThrow("index");
  expect(data.pulls).toBe(0);
});

test("a missing or failed Cosign image signature cannot be replaced by an attestation", () => {
  const { data, ctx, calls } = fixture();
  data.signature.critical.type = "https://slsa.dev/provenance/v1";
  expect(() => verifyRelease(ctx, { digest })).toThrow("Cosign");
  data.signature.critical.type = "cosign container image signature";
  data.signature.critical.image["docker-manifest-digest"] = oldDigest;
  expect(() => verifyRelease(ctx, { digest })).toThrow("Cosign");
  ctx.run = () => {
    throw new Error("signature verification failed");
  };
  expect(() => verifyRelease(ctx, { digest })).toThrow("signature verification failed");
  ctx.run = () => "not-json-secret";
  expect(() => verifyRelease(ctx, { digest })).toThrow(/^Invalid Cosign JSON$/);
  expect(calls.some((call) => call.file === "gh")).toBe(false);
  expect(data.pulls).toBe(0);
});

test("only the signed SLSA subject and the exact certified Git commit can authorize Git reads", () => {
  const changes = changed(
    () => provenance().verificationResult,
    [
      ({ signature }) => {
        signature.certificate.issuer = "https://other.example";
      },
      ({ signature }) => {
        signature.certificate.sourceRepositoryRef = "refs/heads/other";
      },
      ({ signature }) => {
        signature.certificate.sourceRepositoryURI = "https://github.com/user/fork";
      },
      ({ signature }) => {
        signature.certificate.subjectAlternativeName += "/other";
      },
      ({ signature }) => {
        signature.certificate.sourceRepositoryDigest = "";
      },
      ({ statement }) => {
        statement.predicateType = "https://example.org/not-slsa";
      },
      ({ statement }) => {
        statement.subject = [{ name: mirrored, digest: { sha256: digest.slice(7) } }];
      },
      ({ statement }) => {
        statement.subject = [{ name: official, digest: { sha256: oldDigest.slice(7) } }];
      },
      ({ statement }) => {
        statement.predicate.buildDefinition.externalParameters.workflow.ref = "refs/heads/dev";
      },
      ({ statement }) => {
        statement.predicate.buildDefinition.resolvedDependencies = [
          { uri: `git+${source}@${branch}`, digest: { gitCommit: root } },
        ];
      },
    ],
  );
  for (const result of changes) {
    const { ctx, data, calls } = fixture();
    data.proof.verificationResult = result;
    expect(() => verifyRelease(ctx, { digest })).toThrow("SLSA");
    expect(calls.some((call) => call.args[0] === "api")).toBe(false);
  }
  const { ctx, data } = fixture();
  data.proofs = [];
  expect(() => verifyRelease(ctx, { digest })).toThrow("Missing GitHub SLSA");
});

test("an incomplete, redirected or non-linear migration tree fails closed", () => {
  const changes = changed(registry, [
    (data) => {
      data.commit.sha = backend;
    },
    (data) => {
      data.tree.sha = backend;
    },
    (data) => {
      data.tree.truncated = true;
    },
    (data) => {
      data.first.mode = "120000";
    },
    (data) => {
      data.first.sha = "invalid";
    },
    (data) => {
      data.second.path = "003_next.up.sql";
    },
    (data) => {
      data.second.path = "000003_gap.up.sql";
    },
    (data) => {
      data.second.path = "000001_duplicate.up.sql";
    },
    (data) => {
      data.tree.tree = [];
    },
  ]);
  for (const data of changes) {
    const { ctx } = fixture({}, data);
    expect(() => verifyRelease(ctx, { digest })).toThrow(/Git|migration/);
    expect(data.pulls).toBe(0);
  }
});

test("pull retries only transport failures and returns the inspected ARM image ID", async () => {
  const { ctx, data, calls } = fixture({ DEPLOY_GHCR_MIRROR: mirror });
  const pinned = `${mirrored}@${digest}`;
  data.local.RepoDigests = [image, pinned];
  data.local.Architecture = "arm64";
  data.platform = "linux/arm64";
  data.failures = 2;
  expect(await pullRelease(ctx, { ...artifact, image: pinned })).toBe(imageId);
  expect(data.pulls).toBe(3);
  expect(data.pauses).toHaveLength(2);
  for (const { args } of calls.filter((call) => call.args[0] === "pull")) {
    expect(args).toEqual(["pull", "--platform", "linux/arm64", pinned]);
  }
  const offline = fixture();
  offline.data.failures = 4;
  await expect(pullRelease(offline.ctx, artifact)).rejects.toThrow("Registry unavailable");
  expect(offline.data.pulls).toBe(3);
  expect(offline.data.pauses).toHaveLength(2);
  expect(offline.calls.some((call) => call.args[0] === "image")).toBe(false);
});

test("mismatched pins are never pulled and inspect failures never trigger another pull", async () => {
  const fixtureWithoutPull = fixture();
  await expect(
    pullRelease(fixtureWithoutPull.ctx, { ...artifact, digest: oldDigest }),
  ).rejects.toThrow();
  expect(fixtureWithoutPull.data.pulls).toBe(0);
  const changes = changed(registry, [
    (data) => {
      data.local.Id = "missing";
    },
    (data) => {
      data.local.RepoDigests = [`${mirrored}@${digest}`];
    },
    (data) => {
      data.local.Architecture = "arm64";
    },
    (data) => {
      data.local.Os = "windows";
    },
    (data) => {
      data.local.Config.User = "0:0";
    },
    (data) => {
      data.labels["org.opencontainers.image.source"] = "https://github.com/fork/repo";
    },
    (data) => {
      data.labels["org.opencontainers.image.version"] = oldRelease;
    },
    (data) => {
      data.labels["org.opencontainers.image.revision"] =
        `${revision.slice(0, 12)}${"1".repeat(28)}`;
    },
  ]);
  for (const data of changes) {
    const { ctx } = fixture({}, data);
    await expect(pullRelease(ctx, artifact)).rejects.toThrow("Pulled backend");
    expect(data.pulls).toBe(1);
    expect(data.pauses).toEqual([]);
  }
});
