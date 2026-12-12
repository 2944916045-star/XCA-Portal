import { randomUUID } from "node:crypto";
import { expect, type Page, type Response, test } from "@playwright/test";
import type { components } from "../../../backend/api/openapi.generated";
import { sectionsButton } from "../support/account-center";
import { startAdmin } from "./admin-session";
import { activateAndAdmit, expectSecretGone, inspectNarrowResults } from "./invitation-activation";
import { logout, openQa } from "./support";

type Schema = components["schemas"];
const path = "/admin/invitations";
const api = `/api/v1${path}`;
const reason = "Approve portal access";

interface Delivery {
  id: string;
  login: string;
  email: string;
  token: string;
}

// Raw captures would retain the activation link and OTP even after the page clears them.
// 页面清除激活链接和验证码后，原始录制仍可能保留这些凭据。
test.use({ trace: "off", video: "off", screenshot: "off", reducedMotion: "reduce" });

async function directory(page: Page, narrow = false) {
  const origin = new URL(page.url()).origin;
  await page
    .context()
    .addCookies([{ name: "xca-locale", value: narrow ? "zh-CN" : "en", url: origin }]);
  if (narrow) {
    await page.setViewportSize({ width: 375, height: 812 });
    await page.goto("/account");
    await sectionsButton(page).press("Enter");
    await page.getByRole("dialog").locator(`a[href="${path}"]`).press("Enter");
    await expect(page.getByRole("dialog")).not.toBeVisible();
  } else {
    const document = await page.goto(path);
    expect(document?.headers()["cache-control"]).toContain("no-store");
    expect(document?.headers()["x-robots-tag"]).toContain("noindex");
    await expect(page.locator(`a[href="${path}"]`)).toBeVisible();
    await expect(page.locator('a[href="/admin/roles"]')).toHaveCount(0);
  }
  await expect(page.getByTestId("admin-invitations")).toBeVisible();
}

async function reviewCreation(page: Page) {
  const login = `invite-${randomUUID().slice(0, 12)}`;
  const email = `${login}@example.invalid`;
  await page.getByTestId("invitation-create").press("Enter");
  await page.getByTestId("invitation-email").fill(email);
  await page.getByTestId("invitation-login").fill(login);
  await page.getByTestId("invitation-display").fill("Portal Candidate");
  await page.getByTestId("invitation-ttl").fill("48");
  await page.getByTestId("invitation-reason").fill(reason);
  await page.getByTestId("invitation-review").press("Enter");
  await expect(page.getByTestId("invitation-confirm")).toBeEnabled();
  return { login, email };
}

async function confirmCreation(page: Page) {
  const response = (stage: string) =>
    page.waitForResponse((r) => new URL(r.url()).pathname === `${api}/step-up/${stage}`, {
      timeout: 15_000,
    });
  await Promise.all([
    response("options").then((reply) => expect(reply.status()).toBe(200)),
    response("verify").then((reply) => expect(reply.status()).toBe(204)),
    page.getByTestId("invitation-confirm").press("Enter"),
  ]);
}

async function create(page: Page, actor: string): Promise<Delivery> {
  await directory(page);
  const { login, email } = await reviewCreation(page);
  const [created] = await Promise.all([
    page.waitForResponse((r) => r.url().endsWith(api) && r.request().method() === "POST"),
    confirmCreation(page),
  ]);
  expect(created.status()).toBe(201);
  expect(created.headers()["cache-control"]).toContain("no-store");
  expect(created.request().headers()["x-xca-expected-user"]).toBe(actor);
  const { invitation, token }: Schema["InvitationCreated"] = await created.json();
  expect(invitation.creator_id).toBe(actor);
  expect(invitation.login_name).toBe(login);
  expect(invitation.masked_email).toBe("i…@example.invalid");
  expect(invitation.status).toBe("active");
  expect(invitation.reason).toBe(reason);
  expect(Date.parse(invitation.expires_at) - Date.parse(invitation.created_at)).toBe(
    48 * 3_600_000,
  );
  const secret = page.getByTestId("invitation-secret");
  const link = (await secret.innerText()).trim();
  expect(
    /^[\w-]{43}$/.test(token) && link === `${new URL(page.url()).origin}/#invite=${token}`,
  ).toBe(true);
  expect(await secret.isVisible()).toBe(true);
  expect(
    await page.evaluate(
      (value) =>
        JSON.stringify([location.href, history.state, localStorage, sessionStorage]).includes(
          value,
        ),
      token,
    ),
  ).toBe(false);
  return { id: invitation.id, login, email, token };
}

async function expectMasked(response: Response, { email, token }: Delivery) {
  expect(response.status()).toBe(200);
  expect(response.headers()["cache-control"]).toContain("no-store");
  const text = await response.text();
  expect(
    text.includes(email) || text.includes(token) || /"(email|token|display_name)"\s*:/.test(text),
  ).toBe(false);
}

async function inspectActive(page: Page, delivery: Delivery) {
  const row = page.getByTestId("invitation-row").filter({ hasText: delivery.login });
  await expect(row).toContainText("i…@example.invalid");
  await expect(page.getByTestId("invitation-copy")).toHaveCount(0);
  await expectSecretGone(page, delivery.token);
  const [detail] = await Promise.all([
    page.waitForResponse((r) => r.url().endsWith(`${api}/${delivery.id}`)),
    row.getByTestId("invitation-detail").press("Enter"),
  ]);
  await expectMasked(detail, delivery);
  await expect(page.getByTestId("invitation-revoke")).toBeVisible();
  await expectSecretGone(page, delivery.token);
}

async function checkCopyRefused(page: Page, token: string) {
  // Exercise the browser's clipboard failure path with no write to the system clipboard.
  // 让浏览器返回拒绝，验证失败提示且不写系统剪贴板。
  await page.evaluate(() => {
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: { writeText: () => Promise.reject(new DOMException("Denied", "NotAllowedError")) },
    });
  });
  await page.getByTestId("invitation-copy").press("Enter");
  await expect(page.getByTestId("invitation-copy-feedback")).toContainText(
    "Could not copy the link",
  );
  expect((await page.getByTestId("invitation-secret").innerText()).includes(token)).toBe(true);
  await page.evaluate(() => Reflect.deleteProperty(navigator, "clipboard"));
}

async function copyAndLeave(page: Page, delivery: Delivery) {
  await page.context().grantPermissions(["clipboard-read", "clipboard-write"], {
    origin: new URL(page.url()).origin,
  });
  await page.getByTestId("invitation-copy").press("Enter");
  await expect(page.getByTestId("invitation-copy-feedback")).toContainText(/copied/i);
  await expect(page.getByTestId("invitation-copy")).toBeEnabled();
  const link = await page.evaluate(async (token) => {
    const value = await navigator.clipboard.readText();
    if (value !== `${location.origin}/#invite=${token}`)
      throw new Error("Unexpected clipboard content");
    await navigator.clipboard.writeText("");
    return value;
  }, delivery.token);
  await page.locator('a[href="/admin/members"]').click();
  await expect(page.getByLabel("Search accounts")).toBeVisible();
  await expectSecretGone(page, delivery.token);
  const [list] = await Promise.all([
    page.waitForResponse(
      (r) => new URL(r.url()).pathname === api && r.request().method() === "GET",
    ),
    page.goBack(),
  ]);
  await expectMasked(list, delivery);
  await inspectActive(page, delivery);
  await page.reload();
  await expect(page.getByTestId("invitation-revoke")).toBeVisible();
  await expectSecretGone(page, delivery.token);
  return link;
}

test("@live-passkey a copied invitation activates only through an explicit terminal OTP before separate membership and department decisions", async ({
  browser,
  page,
  context,
  request,
}) => {
  const session = await startAdmin(page, context, request, "membership_admin");
  try {
    const delivery = await create(page, session.actor);
    await checkCopyRefused(page, delivery.token);
    const link = await copyAndLeave(page, delivery);
    await activateAndAdmit(browser, page, request, {
      login: delivery.login,
      email: delivery.email,
      link,
    });
  } finally {
    session.finish();
  }
});

async function loseCreation(page: Page, actor: string) {
  const { login, email } = await reviewCreation(page);
  let id = "";
  let token = "";
  let requestId = "";
  // Commit the real write, then drop its response before the browser can read the secret.
  // 真实写入提交后丢弃响应，不让浏览器收到邀请凭据。
  await page.route(
    (url) => url.pathname === api,
    async (route) => {
      const request = route.request();
      if (request.method() !== "POST") return route.continue();
      const body: Schema["InvitationCreateRequest"] = request.postDataJSON();
      requestId = body.request_id;
      const committed = await route.fetch();
      expect(committed.status()).toBe(201);
      const result: Schema["InvitationCreated"] = await committed.json();
      id = result.invitation.id;
      token = result.token;
      await route.abort("failed");
    },
  );
  const [read] = await Promise.all([
    page.waitForResponse((r) => {
      const url = new URL(r.url());
      return (
        r.request().method() === "GET" && url.pathname === api && url.searchParams.has("request_id")
      );
    }),
    confirmCreation(page),
  ]);
  expect(requestId).toMatch(/^[0-9a-f-]{36}$/);
  const query = new URL(read.url()).searchParams;
  expect(query.size).toBe(1);
  expect(query.get("request_id")).toBe(requestId);
  expect(read.request().headers()["x-xca-expected-user"]).toBe(actor);
  const delivery = { login, email, token, id };
  await expectMasked(read, delivery);
  const { invitations }: Schema["InvitationPage"] = await read.json();
  expect(invitations.map((entry) => entry.id)).toEqual([id]);
  await expect(page.getByTestId("invitation-recovery")).toContainText(login);
  await expectSecretGone(page, token);
  await inspectActive(page, delivery);
  return delivery;
}

async function revoke(page: Page, delivery: Delivery) {
  const reason = "Cancel undelivered invitation";
  await page.getByTestId("invitation-revoke").press("Enter");
  await page.getByTestId("invitation-reason").fill(reason);
  await page.getByTestId("invitation-review").press("Enter");
  const [options, removed] = await Promise.all([
    page.waitForResponse((r) => r.url().endsWith(`${api}/step-up/options`)),
    page.waitForResponse(
      (r) => r.url().endsWith(`${api}/${delivery.id}`) && r.request().method() === "DELETE",
    ),
    page.getByTestId("invitation-otp").press("Enter"),
  ]);
  expect(options.request().postDataJSON()).toEqual({
    method: "email_otp",
    target: { invitation_id: delivery.id, reason },
  });
  expect(removed.status()).toBe(204);
  expect(removed.headers()["cache-control"]).toContain("no-store");
  await expect(page.getByTestId("invitation-current-status")).toHaveText("已撤销");
  await expect(page.getByTestId("invitation-revoke")).toHaveCount(0);
  const [history] = await Promise.all([
    page.waitForResponse((r) => {
      const url = new URL(r.url());
      return (
        url.pathname === "/api/v1/admin/audit" &&
        url.searchParams.get("invitation_id") === delivery.id
      );
    }),
    page.getByTestId("invitation-history").press("Enter"),
  ]);
  await expectMasked(history, delivery);
  const { events }: Schema["AuditPage"] = await history.json();
  expect(events.map((entry) => entry.operation)).toEqual([
    "invitation.revoked",
    "invitation.created",
  ]);
  const records = page.getByRole("table");
  await expect(records).toContainText(delivery.id);
  await records.getByRole("link", { name: "撤销邀请", exact: true }).click();
  await expect(page.getByText("变更原因", { exact: true }).locator("+ dd")).toHaveText(reason);
  await expect(page.locator(`a[href="${path}?id=${delivery.id}"]`)).toBeVisible();
  await expectSecretGone(page, delivery.token);
}

test("@live-passkey narrow invitation recovery reads the committed request without replay and revokes with recent OTP", async ({
  page,
  context,
  request,
}) => {
  const session = await startAdmin(page, context, request, "membership_admin");
  try {
    await directory(page, true);
    const writes: string[] = [];
    page.on("request", (req) => {
      const url = new URL(req.url());
      if (
        (url.pathname === api && req.method() === "POST") ||
        (url.pathname.startsWith(`${api}/`) && req.method() === "DELETE")
      )
        writes.push(req.method());
    });
    const delivery = await loseCreation(page, session.actor);
    await revoke(page, delivery);
    await page.goto(path);
    await page.getByTestId("invitation-status").click();
    await page.getByRole("option", { name: "已撤销", exact: true }).click();
    const [filtered] = await Promise.all([
      page.waitForResponse((r) => new URL(r.url()).searchParams.get("status") === "revoked"),
      page.getByTestId("invitation-apply").press("Enter"),
    ]);
    await expectMasked(filtered, delivery);
    const row = page.getByTestId("invitation-row").filter({ hasText: delivery.login });
    await expect(row).toContainText("已撤销");
    await expect(row).toContainText("i…@example.invalid");
    await expectSecretGone(page, delivery.token);
    await expectSecretGone(page, delivery.email);
    expect(writes).toEqual(["POST", "DELETE"]);
    await inspectNarrowResults(page);
  } finally {
    session.finish();
  }
});

test("@live-passkey access administrators cannot browse or create invitations", async ({
  page,
  context,
  request,
}) => {
  const session = await startAdmin(page, context, request, "access_admin");
  try {
    let requests = 0;
    page.on("request", (r) => {
      if (new URL(r.url()).pathname.startsWith(api)) requests++;
    });
    await page.goto(path);
    await expect(page.getByRole("main")).toContainText(/访问被拒绝|Access denied/);
    await expect(page.locator('a[href="/admin/roles"]')).toBeVisible();
    await expect(page.locator(`a[href="${path}"]`)).toHaveCount(0);
    await expect(page.getByTestId("invitation-create")).toHaveCount(0);
    expect(requests).toBe(0);
    const denied = await context.request.get(api);
    expect(denied.status()).toBe(403);
    expect(denied.headers()["cache-control"]).toContain("no-store");
    const proof = await context.request.post(`${api}/step-up/options`, {
      headers: { Origin: new URL(page.url()).origin, "X-XCA-Expected-User": session.actor },
      data: {
        method: "email_otp",
        target: {
          email: "candidate@example.invalid",
          login_name: "candidate",
          display_name: "Portal Candidate",
          ttl_us: 3_600_000_000,
          reason,
          request_id: randomUUID(),
        },
      } satisfies Schema["InvitationStepUpRequest"],
    });
    expect(proof.status()).toBe(403);
  } finally {
    session.finish();
  }
});

for (const loss of ["permission revocation", "logout"] as const) {
  test(`@live-passkey ${loss} clears a displayed activation link and its directory`, async ({
    page,
    context,
    request,
  }) => {
    const session = await startAdmin(page, context, request, "membership_admin");
    let revoked = false;
    try {
      const peer = loss === "logout" ? await context.newPage() : undefined;
      if (peer) {
        await openQa(peer);
        await expect(peer.getByTestId("qa-status")).toHaveAttribute("data-status", "authenticated");
        await page.bringToFront();
      }
      const delivery = await create(page, session.actor);
      if (peer) {
        await logout(peer);
        await expect(page.getByTestId("account-center")).toHaveAttribute("data-status", "guest");
      } else {
        session.finish();
        revoked = true;
        await page.evaluate(() => window.dispatchEvent(new Event("focus")));
        await expect(page.getByRole("main")).toContainText("Access denied");
      }
      await expect(page.getByTestId("admin-invitations")).toHaveCount(0);
      await expect(page.getByTestId("account-admin-entry")).toHaveCount(0);
      await expectSecretGone(page, delivery.token);
      expect((await context.request.get(api)).status()).toBe(peer ? 401 : 403);
    } finally {
      if (!revoked) session.finish();
    }
  });
}
