import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { appendFileSync } from "node:fs";
import { resolve } from "node:path";
import { fileURLToPath } from "node:url";

const API = "https://api.github.com/orgs/XAUFE-CA/packages/container/xca-portal-backend/versions";
const IMAGE = "ghcr.io/xaufe-ca/xca-portal-backend";
const DIGEST = /^sha256:[0-9a-f]{64}$/;
const RELEASE_TAG = /^sha-[0-9a-f]{12}$/;
const KEEP_COUNT = 10;
const MIN_AGE = 30 * 24 * 60 * 60 * 1000;
export const CONFIRMATION = "delete reviewed backend versions";

function parseVersion(raw) {
  const tags = raw?.metadata?.container?.tags;
  const created = Date.parse(raw?.created_at);
  const updated = Date.parse(raw?.updated_at);
  if (
    !Number.isSafeInteger(raw?.id) ||
    raw.id <= 0 ||
    !DIGEST.test(raw?.name) ||
    !Number.isFinite(created) ||
    !Number.isFinite(updated) ||
    !Array.isArray(tags) ||
    !tags.every((tag) => typeof tag === "string")
  ) {
    throw new Error("Incomplete or unexpected package version metadata; refusing to plan deletion");
  }
  return { id: raw.id, digest: raw.name, tags, created, updated };
}

function releaseVersion(version) {
  return version.tags.length > 0 && version.tags.every((tag) => RELEASE_TAG.test(tag));
}

// Only tagged releases enter the plan; children and referrers are never cleanup targets.
// 只计划清理带发布标签的版本，子清单和附属产物始终不作为清理目标。
export function planRetention(rawVersions, protectedDigests, now = Date.now()) {
  const versions = rawVersions.map(parseVersion);
  if (new Set(versions.map(({ id }) => id)).size !== versions.length) {
    throw new Error("Duplicate package versions; re-run the audit with a stable version list");
  }
  const releases = versions
    .filter(releaseVersion)
    .sort((a, b) => b.created - a.created || b.id - a.id);
  const candidates = releases.slice(KEEP_COUNT).filter((version) => {
    const lastChange = Math.max(version.created, version.updated);
    return lastChange <= now - MIN_AGE && !protectedDigests.has(version.digest);
  });
  return { versions, candidates };
}

export function parseProtectedDigests(input = "") {
  const values = input
    .trim()
    .split(/[\s,]+/)
    .filter(Boolean);
  if (values.some((digest) => !DIGEST.test(digest))) {
    throw new Error("GHCR_PROTECTED_DIGESTS must contain only complete sha256 digests");
  }
  return new Set(values);
}

export function parseReviewedVersions(input = "") {
  const entries = input
    .trim()
    .split(/[\s,]+/)
    .filter(Boolean);
  if (entries.length < 1 || entries.length > 10) {
    throw new Error("Supply 1–10 reviewed VERSION_ID@sha256:DIGEST pairs");
  }
  const reviewed = new Map();
  for (const entry of entries) {
    const [rawId, digest, extra] = entry.split("@");
    const id = Number(rawId);
    if (
      !/^[1-9]\d*$/.test(rawId) ||
      !Number.isSafeInteger(id) ||
      !DIGEST.test(digest) ||
      extra !== undefined ||
      reviewed.has(id)
    ) {
      throw new Error("Malformed or duplicate reviewed version");
    }
    reviewed.set(id, digest);
  }
  return reviewed;
}

function hash(bytes) {
  return createHash("sha256").update(bytes).digest("hex");
}

// Validates the immutable payload and restricts deletion to a two-platform Buildx release index.
// 校验不可变原始内容，删除目标仅限包含两个发布平台的 Buildx 镜像索引。
export function assertReleaseIndex(bytes, digest) {
  const withoutTrailingLF = bytes.at(-1) === 10 ? bytes.subarray(0, bytes.length - 1) : bytes;
  if (
    !DIGEST.test(digest) ||
    (hash(bytes) !== digest.slice(7) && hash(withoutTrailingLF) !== digest.slice(7))
  ) {
    throw new Error("Registry manifest does not match the reviewed digest");
  }
  const index = JSON.parse(bytes.toString("utf8"));
  if (
    index.schemaVersion !== 2 ||
    index.mediaType !== "application/vnd.oci.image.index.v1+json" ||
    index.artifactType ||
    index.subject ||
    !Array.isArray(index.manifests)
  ) {
    throw new Error("Not a standalone OCI release index");
  }
  const platforms = new Map();
  const attestations = [];
  for (const manifest of index.manifests) {
    if (
      !DIGEST.test(manifest?.digest) ||
      manifest.mediaType !== "application/vnd.oci.image.manifest.v1+json"
    ) {
      throw new Error("Unexpected OCI index child descriptor");
    }
    const { os, architecture } = manifest.platform ?? {};
    if (manifest.annotations?.["vnd.docker.reference.type"] === "attestation-manifest") {
      if (os !== "unknown" || architecture !== "unknown")
        throw new Error("Unexpected attestation platform");
      attestations.push(manifest.annotations["vnd.docker.reference.digest"]);
      continue;
    }
    if (
      os !== "linux" ||
      !["amd64", "arm64"].includes(architecture) ||
      platforms.has(architecture)
    ) {
      throw new Error("Unexpected or duplicate release platform");
    }
    platforms.set(architecture, manifest.digest);
  }
  const platformDigests = [...platforms.values()];
  if (
    platforms.size !== 2 ||
    new Set(platformDigests).size !== 2 ||
    attestations.some((subject) => !platformDigests.includes(subject)) ||
    platformDigests.some((subject) => !attestations.includes(subject))
  ) {
    throw new Error("Missing verified release platforms or their BuildKit attestations");
  }
}

export async function applyReviewed({
  plan,
  protectedDigests,
  reviewed,
  confirmation,
  currentVersion,
  inspectIndex,
  deleteVersion,
}) {
  if (confirmation !== CONFIRMATION || protectedDigests.size === 0 || reviewed.size === 0) {
    throw new Error(
      "Explicit approval, reviewed versions and protected deployment digests are required",
    );
  }
  for (const digest of protectedDigests) {
    if (!plan.versions.some((version) => version.digest === digest)) {
      throw new Error("A protected deployment digest is missing from the active package list");
    }
  }
  const matches = new Map(plan.candidates.map((candidate) => [candidate.id, candidate]));
  for (const [id, digest] of reviewed) {
    if (matches.get(id)?.digest !== digest || protectedDigests.has(digest)) {
      throw new Error("One or more reviewed versions are no longer eligible");
    }
  }
  for (const digest of reviewed.values()) {
    assertReleaseIndex(await inspectIndex(digest), digest);
  }
  for (const [id, digest] of reviewed) {
    const current = parseVersion(await currentVersion(id));
    const previous = matches.get(id);
    if (
      current.id !== id ||
      current.digest !== digest ||
      !releaseVersion(current) ||
      current.updated !== previous.updated ||
      current.created !== previous.created ||
      current.tags.toSorted().join(",") !== previous.tags.toSorted().join(",")
    ) {
      throw new Error("A reviewed version changed; stop and re-run audit");
    }
    await deleteVersion(id);
  }
}

function writeSummary(body) {
  if (process.env.GITHUB_STEP_SUMMARY) appendFileSync(process.env.GITHUB_STEP_SUMMARY, body);
  console.log(body);
}

async function githubAPI(path, method = "GET") {
  const token = process.env.GH_TOKEN;
  if (!token) throw new Error("Missing workflow package token");
  const response = await fetch(API + path, {
    method,
    headers: {
      Accept: "application/vnd.github+json",
      Authorization: `Bearer ${token}`,
      "X-GitHub-Api-Version": "2022-11-28",
    },
    redirect: "error",
    signal: AbortSignal.timeout(15000),
  });
  if (method === "DELETE" && response.status === 204) return;
  if (!response.ok || method === "DELETE") {
    throw new Error(`GitHub Packages API request failed with HTTP ${response.status}`);
  }
  return response.json();
}

async function listVersions() {
  const versions = [];
  for (let page = 1; page <= 100; page++) {
    const rows = await githubAPI(`?state=active&per_page=100&page=${page}`);
    if (!Array.isArray(rows)) throw new Error("Unexpected package versions list");
    versions.push(...rows);
    if (rows.length < 100) return versions;
  }
  throw new Error("Package list exceeded the audit pagination limit");
}

async function main() {
  const mode = process.argv[2];
  if (mode !== "audit" && mode !== "apply") throw new Error("Expected audit or apply");
  const protectedDigests = parseProtectedDigests(process.env.GHCR_PROTECTED_DIGESTS);
  const plan = planRetention(await listVersions(), protectedDigests);
  const lines = [
    `### GHCR backend retention (${mode})`,
    "",
    "Keep the newest 10 releases; only consider releases unchanged for at least 30 days.",
    "Untagged and non-release versions are never candidates. Review deployed and rollback digests before approval.",
    "",
    `${plan.candidates.length} provisional candidates from ${plan.versions.length} versions.`,
    ...plan.candidates.slice(0, 100).map((v) => `- ${v.id}@${v.digest} (${v.tags.join(", ")})`),
  ];
  if (plan.candidates.length > 100) lines.push("- Further candidates omitted from this summary.");
  writeSummary(`${lines.join("\n")}\n`);
  if (mode === "audit") return;

  await applyReviewed({
    plan,
    protectedDigests,
    reviewed: parseReviewedVersions(process.env.GHCR_REVIEWED_VERSIONS),
    confirmation: process.env.GHCR_RETENTION_CONFIRMATION,
    currentVersion: (id) => githubAPI(`/${id}`),
    inspectIndex: (digest) =>
      execFileSync("docker", ["buildx", "imagetools", "inspect", "--raw", `${IMAGE}@${digest}`], {
        timeout: 30000,
        maxBuffer: 2 * 1024 * 1024,
      }),
    deleteVersion: async (id) => {
      await githubAPI(`/${id}`, "DELETE");
      writeSummary(`- Deleted reviewed backend version ${id}\n`);
    },
  });
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(fileURLToPath(import.meta.url))) {
  try {
    await main();
  } catch (error) {
    console.error(error instanceof Error ? error.message : String(error));
    process.exitCode = 1;
  }
}
