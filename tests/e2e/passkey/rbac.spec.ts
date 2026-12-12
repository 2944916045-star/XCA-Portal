import { execFileSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import { expect, type Page, test } from "@playwright/test";
import type { AssignmentRequest } from "../../../app/features/authorization/assignments";
import type * as BrowserFixture from "./rbac-workflow";
import {
  account,
  dbExec,
  dbScalar,
  installVirtualAuthenticator,
  openQa,
  otpLogin,
  registerPasskey,
  resetPasskeyState,
} from "./support";

const entry = "/__playwright__/rbac-workflow.js";

async function installWorkflow(page: Page) {
  const path = fileURLToPath(new URL("./rbac-workflow.ts", import.meta.url));
  const body = execFileSync("bun", ["build", path, "--target=browser", "--format=esm"], {
    encoding: "utf8",
  });
  await page.route(`**${entry}`, (route) =>
    route.fulfill({ contentType: "application/javascript", body }),
  );
}

function change(page: Page, request: AssignmentRequest, method: "passkey" | "email_otp") {
  return page.evaluate(
    async ({ entry, request, method }) => {
      // Playwright must load the fixture inside the page rather than its Node worker.
      // Playwright 必须在页面而非 Node 工作进程中载入测试入口。
      const workflow: typeof BrowserFixture = await import(entry);
      return workflow.change(request, method);
    },
    { entry, request, method },
  );
}

test("@live-passkey account role delegation verifies a browser Passkey through Nitro", async ({
  page,
  context,
  request,
}) => {
  resetPasskeyState();
  await installVirtualAuthenticator(context);
  const operator = account("third");
  await page.emulateMedia({ reducedMotion: "reduce" });
  await openQa(page);
  await otpLogin(page, request, operator, true);
  const before = await context.request.get("/api/v1/rbac/roles");
  expect(before.status()).toBe(403);

  await page.goto("/account");
  await expect(page.getByTestId("account-permissions")).toContainText(
    /没有管理角色|No management roles/,
  );
  await page.getByRole("link", { name: /账号安全|Security/ }).click();
  await registerPasskey(page);
  const id = dbScalar("SELECT gen_random_uuid()::text");
  const me = await (await context.request.get("/api/v1/account/me")).json();
  expect(me.account.id).toMatch(/^[0-9a-f-]{36}$/);
  expect(id).toMatch(/^[0-9a-f-]{36}$/);
  dbExec(`INSERT INTO users(id,email,login_name,display_name)
    VALUES ('${id}','rbac-browser@example.invalid','rbac-browser-member','Fixture');
    INSERT INTO memberships(user_id,status,joined_at) VALUES ('${id}','active',now());
    INSERT INTO role_assignments(user_id,role_id,scope,grant_source,grant_operator,grant_reason)
    VALUES ('${me.account.id}','access_admin','global','cli_bootstrap','browser fixture','initial setup');`);

  await page.goto("/account");
  await expect(page.getByTestId("account-permissions")).toContainText(
    /权限管理员|Access administrator/,
  );
  await expect(page.getByTestId("account-permissions")).toContainText(
    /权限审计记录|access audit records/,
  );
  await installWorkflow(page);
  const [applied, outcome] = await Promise.all([
    page.waitForResponse(
      (res) =>
        new URL(res.url()).pathname === "/api/v1/rbac/assignments" &&
        res.request().method() === "POST",
    ),
    change(page, { action: "grant", userId: id, reason: "isolated browser fixture" }, "passkey"),
  ]);
  expect(applied.status()).toBe(201);
  expect(applied.headers()["cache-control"]).toBe("no-store");
  const row = await applied.json();
  expect(outcome).toEqual({ status: "applied", assignmentId: row.id });
  expect(row.user_id).toBe(id);
  expect(row.role).toBe("membership_admin");
  expect(row.granted_by).toBe(me.account.id);

  let writes = 0;
  await page.route(`**/api/v1/rbac/assignments/${row.id}`, async (route) => {
    writes++;
    const committed = await route.fetch();
    expect(committed.status()).toBe(200);
    await route.abort("failed");
  });
  const lost = await change(
    page,
    { action: "revoke", userId: id, assignmentId: row.id, reason: "fixture term ended" },
    "email_otp",
  );
  expect(lost).toEqual({
    status: "uncertain",
    observation: { state: "revoked", assignmentId: row.id },
  });
  expect(writes).toBe(1);
  const history = await context.request.get(`/api/v1/rbac/assignments?user_id=${id}`);
  expect(history.status()).toBe(200);
  expect((await history.json()).assignments).toMatchObject([
    {
      id: row.id,
      revoked_by: me.account.id,
      revoke_source: "web",
      revoke_reason: "fixture term ended",
    },
  ]);
  resetPasskeyState();
});
