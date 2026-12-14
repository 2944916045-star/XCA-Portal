import { afterEach, expect, test } from "bun:test";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { parseFlags } from "../../deploy/scripts/deploy.mjs";
import {
  buildPostRestorePrivilegeSql,
  renderPgHba,
  writePgHbaCandidate,
} from "../../deploy/scripts/lib/postgres.mjs";

const tempDirs: string[] = [];

afterEach(() => {
  while (tempDirs.length > 0) {
    const dir = tempDirs.pop();
    if (dir) rmSync(dir, { recursive: true, force: true });
  }
});

test("domain and PKI paths are consistent across templates", () => {
  const stagingEnv = readFileSync(resolve("deploy/.env.staging.example"), "utf8");
  const prodEnv = readFileSync(resolve("deploy/.env.production.example"), "utf8");
  const pgOverride = readFileSync(resolve("deploy/postgres/compose.override.example.yaml"), "utf8");
  const prodNginx = readFileSync(resolve("deploy/nginx/api.xcac.net.conf.template"), "utf8");

  expect(stagingEnv).toContain("PUBLIC_ORIGIN=https://xca.shenshijun.space");
  expect(stagingEnv).toContain("POSTGRES_CA_CERT_PATH=/etc/xca/pki/ca/postgres-ca.crt");
  expect(prodEnv).toContain("PUBLIC_ORIGIN=https://portal.xcac.net");
  expect(prodEnv).toContain("POSTGRES_CA_CERT_PATH=/etc/xca/pki/ca/postgres-ca.crt");
  expect(pgOverride).toContain("/etc/xca/pki/postgres-tls/server.crt");
  expect(pgOverride).toContain("/etc/xca/pki/postgres-tls/server.key");
  expect(pgOverride).toContain("/etc/xca/pki/postgres-tls/pg_hba.conf");
  expect(prodNginx).toContain("https://portal.xcac.net");
  expect(prodNginx).toContain('proxy_set_header X-XCA-Proxy-Secret "";');
  expect(prodNginx).toContain("location = /healthz { return 404; }");
});

test("PostgreSQL templates protect schema_migrations before default privileges and scope pg_hba", () => {
  const initSql = readFileSync(resolve("deploy/postgres/init-db.sql.template"), "utf8");
  const createIndex = initSql.indexOf("CREATE TABLE IF NOT EXISTS public.schema_migrations");
  const revokeIndex = initSql.indexOf(
    'REVOKE ALL ON TABLE public.schema_migrations FROM PUBLIC, "__APP_ROLE__"',
  );
  const defaultPrivIndex = initSql.indexOf("ALTER DEFAULT PRIVILEGES");
  expect(createIndex).toBeGreaterThan(-1);
  expect(revokeIndex).toBeGreaterThan(createIndex);
  expect(defaultPrivIndex).toBeGreaterThan(revokeIndex);

  const hbaTemplate = readFileSync(resolve("deploy/postgres/pg_hba.tls.conf.example"), "utf8");
  expect(hbaTemplate).toContain(
    "hostnossl all           all                 0.0.0.0/0               reject",
  );
  expect(hbaTemplate).not.toContain("172.16.0.0/12");
  expect(hbaTemplate).not.toContain("10.0.0.0/8");
  expect(hbaTemplate).not.toContain("192.168.0.0/16");

  const rendered = renderPgHba(hbaTemplate, {
    dbName: "xca_staging",
    migratorRole: "xca_staging_migrator",
    appRole: "xca_staging_app",
    xcaSubnet: "172.28.0.0/16",
  });
  expect(rendered).toContain("hostssl xca_staging     xca_staging_migrator   172.28.0.0/16");
  expect(rendered).toContain("hostssl xca_staging     xca_staging_app        172.28.0.0/16");
  expect(rendered).toMatch(/^local\s+all\s+postgres\s+peer$/m);

  const postSql = buildPostRestorePrivilegeSql(
    "xca_staging",
    "xca_staging_migrator",
    "xca_staging_app",
  );
  expect(postSql).toContain("ALTER TABLE public.%I OWNER TO %I");
  expect(postSql).toContain("REVOKE ALL ON TABLE public.schema_migrations");
  expect(postSql).toContain("REVOKE ALL ON TABLE public.activity_audit_events");
  expect(postSql).toContain(
    'GRANT SELECT ON TABLE public.activity_audit_events TO "xca_staging_app"',
  );
});

test("deployment flags and peer mapping distinguish the OS user and database role", () => {
  const { options } = parseFlags([
    "--container",
    "pg-test",
    "--os-user",
    "postgres",
    "--admin-user",
    "db_admin",
    "--admin-database",
    "maintenance",
  ]);
  expect(options).toMatchObject({
    container: "pg-test",
    osUser: "postgres",
    adminUser: "db_admin",
    adminDatabase: "maintenance",
  });
  const template = readFileSync(resolve("deploy/postgres/pg_hba.tls.conf.example"), "utf8");
  const rendered = renderPgHba(template, {
    dbName: "xca_staging",
    migratorRole: "xca_staging_migrator",
    appRole: "xca_staging_app",
    xcaSubnet: "172.28.0.0/16",
    adminUser: "db_admin",
    osUser: "postgres",
  });
  expect(rendered).toMatch(/^local\s+all\s+db_admin\s+peer map=xca_container_admin$/m);
  expect(rendered).not.toMatch(/^local\s+all\s+postgres\b/m);
});

test("HBA candidate creation never overwrites an existing shared-instance configuration", () => {
  const dir = mkdtempSync(join(tmpdir(), "xca-hba-check-"));
  tempDirs.push(dir);
  const active = join(dir, "pg_hba.conf");
  const candidate = join(dir, "xca.candidate.conf");
  const oldRules = "hostssl legacy legacy_app 172.18.0.0/16 scram-sha-256\n";
  const newRules = "hostssl xca_staging xca_app 172.21.0.0/16 scram-sha-256\n";
  writeFileSync(active, oldRules);
  expect(() => writePgHbaCandidate(active, newRules)).toThrow("Refusing to overwrite");
  expect(readFileSync(active, "utf8")).toBe(oldRules);
  writePgHbaCandidate(candidate, newRules);
  expect(readFileSync(candidate, "utf8")).toBe(newRules);
});

test("compose.yaml and Dockerfile enforce production runtime security constraints", () => {
  const dir = mkdtempSync(join(tmpdir(), "xca-sec-check-"));
  tempDirs.push(dir);
  expect(dir.length).toBeGreaterThan(0);

  const compose = readFileSync(resolve("deploy/compose.yaml"), "utf8");
  expect(compose).toContain('APP_ENV: "production"');
  expect(compose).toContain("127.0.0.1:${API_HOST_PORT:?Set API_HOST_PORT}:8080");
  expect(compose).toContain("condition: service_completed_successfully");
  expect(compose).toContain("read_only: true");
  expect(compose).toContain("no-new-privileges:true");

  const dockerfile = readFileSync(resolve("backend/Dockerfile"), "utf8");
  expect(dockerfile).toContain('org.opencontainers.image.licenses="MIT"');
  expect(dockerfile).toContain(
    'org.opencontainers.image.source="https://github.com/XAUFE-CA/XCA-Portal"',
  );
  expect(dockerfile).toContain("USER 65532:65532");
  expect(dockerfile).toContain("STOPSIGNAL SIGTERM");
});

test("quality.yml gates GHCR publish on main with pinned supply-chain actions and no :latest", () => {
  const workflow = readFileSync(resolve(".github/workflows/quality.yml"), "utf8");
  const trivyIgnore = readFileSync(resolve(".trivyignore.yaml"), "utf8");

  expect(workflow).toContain("backend-container-verify:");
  expect(workflow).toContain("backend-image-publish:");
  expect(workflow).toContain("ghcr.io/xaufe-ca/xca-portal-backend");
  expect(workflow).toContain("platforms: linux/amd64,linux/arm64");
  expect(workflow).toContain("provenance: mode=max");
  expect(workflow).toContain("sbom: true");
  expect(workflow).toContain("cosign sign --yes");
  expect(workflow).toContain("cosign verify");
  expect(workflow).not.toContain("xca-portal-backend:latest");
  expect(trivyIgnore).toContain("vulnerabilities: []");

  const thirdPartyActions = [
    "docker/setup-qemu-action@",
    "docker/setup-buildx-action@",
    "docker/login-action@",
    "docker/build-push-action@",
    "aquasecurity/trivy-action@",
    "sigstore/cosign-installer@",
    "actions/attest-build-provenance@",
    "anchore/sbom-action@",
  ];
  for (const prefix of thirdPartyActions) {
    const pattern = new RegExp(`${prefix.replace("/", "\\/")}[0-9a-f]{40}\\b`);
    expect(workflow).toMatch(pattern);
  }

  // Verify zero-rebuild OCI promotion: build once in verify, promote by preserved digest in publish.
  const publishStart = workflow.indexOf("  backend-image-publish:");
  const verifySection = workflow.slice(
    workflow.indexOf("  backend-container-verify:"),
    publishStart,
  );
  const publishSection = workflow.slice(
    publishStart,
    workflow.indexOf("  # Frontend gates include"),
  );
  expect(verifySection).toContain("outputs: type=oci,tar=false,dest=");
  expect(verifySection).toContain("node scripts/ci/oci-layout.mjs verify");
  expect(verifySection).toContain("node scripts/ci/oci-layout.mjs verify-loaded");
  expect(publishSection).not.toContain("docker/build-push-action");
  expect(publishSection).toContain("skopeo copy");
  expect(publishSection).toContain("--all");
  expect(publishSection).toContain("--preserve-digests");
  expect(publishSection).toContain("node scripts/ci/oci-layout.mjs verify-published");
  expect(publishSection.indexOf("verify-published")).toBeLessThan(
    publishSection.indexOf("cosign sign --yes"),
  );
});
