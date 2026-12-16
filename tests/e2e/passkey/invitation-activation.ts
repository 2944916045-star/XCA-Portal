import { type APIRequestContext, type Browser, expect, type Page, test } from "@playwright/test";
import type { components } from "../../../backend/api/openapi.generated";
import { useBriefEntry } from "../support/entry";

interface Recipient {
  login: string;
  email: string;
  link: string;
  preapproved?: boolean;
  full?: boolean;
}

export async function expectSecretGone(page: Page, token: string) {
  const exposed = await page.evaluate((value) => {
    const storage = JSON.stringify([history.state, localStorage, sessionStorage]);
    const fields = document.querySelectorAll<HTMLInputElement | HTMLTextAreaElement>(
      "input,textarea",
    );
    return (
      location.href.includes(value) ||
      storage.includes(value) ||
      document.body.textContent?.includes(value) ||
      Array.from(fields).some((el) => el.value.includes(value))
    );
  }, token);
  expect(exposed, "The invitation must not survive in the page, URL, history or storage").toBe(
    false,
  );
}

export async function inspectNarrowResults(page: Page) {
  const link = page.getByTestId("invitation-detail").first();
  await expect(page.locator(".site-navigation--dock")).toBeVisible();
  await page.getByTestId("invitation-refresh").press("Tab");
  await expect(link).toBeFocused();
  const reachable = await link.evaluate((el) => {
    const box = el.getBoundingClientRect();
    const hit = document.elementFromPoint(box.x + box.width / 2, box.y + box.height / 2);
    return el.contains(hit) && document.documentElement.scrollWidth <= innerWidth;
  });
  expect(reachable, "Keyboard focus must not land behind the Dock or header").toBe(true);
  await link.evaluate((el) => el.scrollIntoView({ block: "center", behavior: "instant" }));
  const screenshot = test.info().outputPath("invitations-narrow-masked.png");
  await page.screenshot({ animations: "disabled", path: screenshot });
  await test
    .info()
    .attach("invitations-narrow-masked", { path: screenshot, contentType: "image/png" });
}

async function verificationCode(request: APIRequestContext, email: string) {
  const mailpit = process.env.XCA_PASSKEY_MAILPIT_URL;
  if (!mailpit) throw new Error("Missing isolated Mailpit address");
  let code = "";
  // Each invitation has a fresh recipient, so an older message cannot satisfy this challenge.
  // 每次邀请都使用新收件人，旧邮件不能满足本次验证。
  await expect
    .poll(
      async () => {
        const inbox = await request.get(`${mailpit}/api/v1/messages`);
        expect(inbox.ok()).toBe(true);
        const { messages }: { messages: { ID: string; To: { Address: string }[] }[] } =
          await inbox.json();
        const mail = messages.find(({ To }) => To.some(({ Address }) => Address === email));
        if (!mail) return false;
        const detail = await request.get(
          `${mailpit}/api/v1/message/${encodeURIComponent(mail.ID)}`,
        );
        expect(detail.ok()).toBe(true);
        const { Text }: { Text: string } = await detail.json();
        code = Text.match(/Your verification code:\s*(\d{6})/)?.[1] ?? "";
        return code.length === 6;
      },
      { timeout: 25_000 },
    )
    .toBe(true);
  return code;
}

async function setupMember(page: Page, login: string) {
  await expect(page).toHaveURL(/\/account\/setup$/);
  const name = page.getByTestId("profile-real-name");
  await expect(name).toHaveValue("");
  await expect(page.getByTestId("profile-bio")).toHaveCount(0);
  await expect(page.getByTestId("profile-avatar-style")).toHaveCount(0);
  await name.fill("Lin Chen");
  const username = `${login}-chosen`;
  await page.getByTestId("profile-login-name").fill(username);
  const save = page.getByRole("button", { name: "Save and continue to my account" });
  for (const [field, option] of [
    ["college", "信息学院"],
    ["major", "软件工程"],
    ["class-year", "2015"],
    ["class-number", "Class 1"],
  ] as const) {
    await expect(save).toBeDisabled();
    await page.getByTestId(`profile-${field}`).click();
    await page.getByRole("option", { name: option, exact: true }).click();
  }
  await save.click();
  await expect(page).toHaveURL(/\/account$/);
  await expect(page.getByTestId("account-identity").getByRole("heading")).toHaveText("Lin Chen");
  const session = await page.request.get("/api/v1/auth/session");
  const { identity }: components["schemas"]["AuthenticatedSession"] = await session.json();
  expect(identity.user).toBe(username);
  expect(identity.label).toBe(username);
  expect(identity.profile_setup_required).toBeFalsy();
}

async function activate(
  page: Page,
  request: APIRequestContext,
  { link, email, login, preapproved }: Recipient,
) {
  const url = new URL(link);
  const token = url.hash.slice("#invite=".length);
  const submissions: string[] = [];
  const code = "/api/v1/auth/email/code";
  const verify = "/api/v1/auth/email/verify";
  page.on("request", (req) => {
    const path = new URL(req.url()).pathname;
    if (path === code || path === verify) submissions.push(path);
  });
  await useBriefEntry(page);
  // Keep the fragment out of Playwright's navigation diagnostics.
  // 通过浏览器打开链接，避免 Playwright 导航诊断记录片段。
  await page.evaluate((href) => location.assign(href), link);
  const command = page.locator("#xca-command-input");
  await expect(command).toHaveValue("login");
  expect(page.url() === `${url.origin}/`).toBe(true);
  await expectSecretGone(page, token);
  await command.press("Enter");
  const methods = page.locator(".xca-terminal-menu [data-menu-item]");
  await methods.first().press("End");
  await expect(methods.filter({ hasText: "Activate with invitation link" })).toBeFocused();
  await page.keyboard.press("Enter");
  const field = page.locator("#xca-interaction-input");
  await field.fill(email);
  expect(submissions).toEqual([]);
  const sent = page.waitForResponse((res) => res.url().endsWith(code));
  await field.press("Enter");
  const response = await sent;
  expect(response.status()).toBe(202);
  const body: components["schemas"]["EmailCodeRequest"] = response.request().postDataJSON();
  expect(body.email === email && body.invitation === token).toBe(true);
  await expect(field).toHaveAttribute("inputmode", "numeric");
  expect((await (await page.request.get("/api/v1/auth/session")).json()).identity).toBeNull();
  await field.focus();
  await page.keyboard.insertText(await verificationCode(request, email));
  expect(submissions).toEqual([code]);
  const verified = page.waitForResponse((res) => res.url().endsWith(verify));
  await field.press("Enter");
  const result = await verified;
  expect(result.status()).toBe(200);
  const { identity }: components["schemas"]["AuthenticatedSession"] = await result.json();
  expect(identity.user).toBe(login);
  expect(submissions).toEqual([code, verify]);
  if (preapproved) {
    expect(identity.profile_setup_required).toBe(true);
    await setupMember(page, login);
  } else {
    expect(identity.profile_setup_required).toBeFalsy();
    await expect(page.locator(".xca-terminal-prompt").last()).toContainText(login);
    await expect(command).toBeEnabled();
    await command.press("ArrowUp");
    expect((await command.inputValue()) === "login").toBe(true);
  }
  expect(submissions).toEqual([code, verify]);
  await expectSecretGone(page, token);
  return identity.user_id;
}

async function admit(page: Page, id: string, login: string) {
  await page.bringToFront();
  await page.reload();
  await expect(page.getByTestId("invitation-current-status")).toHaveText("Used");
  await expect(page.getByTestId("invitation-revoke")).toHaveCount(0);
  await page.locator(`a[href="/admin/members/${id}"]`).click();
  await expect(page.getByTestId("member-summary")).toContainText(login);
  const status = page.getByTestId("member-current-status");
  await expect(status).toHaveText("No membership record");
  for (const [next, confirmation] of [
    ["Pending", "passkey"],
    ["Active member", "otp"],
  ]) {
    await expect(page.getByTestId("member-edit-departments")).toHaveCount(0);
    await page.getByTestId("member-edit-status").click();
    await page.getByRole("radio", { name: next, exact: true }).press("Space");
    await page.getByLabel("Reason for change").fill(`Review membership for ${next}`);
    await page.getByTestId("member-open-review").click();
    await page.getByTestId(`member-confirm-${confirmation}`).click();
    await expect(status).toHaveText(next);
  }
  await page.getByTestId("member-edit-departments").click();
  for (const name of ["AI", "Hardware"]) {
    await page.getByRole("checkbox", { name, exact: true }).press("Space");
  }
  await page.getByLabel("Reason for change").fill("Confirm team assignments");
  await page.getByTestId("member-open-review").click();
  await page.getByTestId("member-confirm-departments").click();
  await expect(page.getByTestId("member-current-departments")).toHaveText("AI, Hardware");
}

export async function activateAndAdmit(
  browser: Browser,
  admin: Page,
  request: APIRequestContext,
  recipient: Recipient,
) {
  const baseURL = new URL(admin.url()).origin;
  const context = await browser.newContext({ baseURL, reducedMotion: "reduce" });
  try {
    await context.addCookies([{ name: "xca-locale", value: "en", url: baseURL }]);
    const guest = await context.newPage();
    const user = await activate(guest, request, recipient);
    await guest.goto("/account");
    const overview = guest.getByTestId("account-overview");
    const permissions = guest.getByTestId("account-permissions");
    await expect(overview).toContainText(
      recipient.preapproved ? `${recipient.login}-chosen` : recipient.login,
    );
    if (!recipient.preapproved) {
      await expect(overview).toContainText("No membership record");
      await expect(permissions).toContainText("No management roles");
      await admit(admin, user, recipient.login);
      await guest.reload();
    }
    await expect(overview.getByText("Active", { exact: true })).toBeVisible();
    await expect(overview.getByRole("listitem")).toContainText(["AI", "Hardware"]);
    if (recipient.full) {
      const reply = await context.request.get("/api/v1/account/permissions");
      expect(reply.status()).toBe(200);
      const { roles } = await reply.json();
      expect(roles.map((entry: { role: string }) => entry.role).sort()).toEqual([
        "access_admin",
        "activity_admin",
        "membership_admin",
      ]);
      for (const name of ["Content administrator", "Activity administrator", "Role administrator"])
        await expect(permissions).toContainText(name);
      await expect(guest.getByTestId("account-admin-entry")).toBeVisible();
    } else {
      await expect(permissions).toContainText("No management roles");
      await expect(guest.getByTestId("account-admin-entry")).toHaveCount(0);
    }
    for (const route of ["admin/invitations", "rbac/roles"])
      expect((await context.request.get(`/api/v1/${route}`)).status()).toBe(
        recipient.full ? 200 : 403,
      );
    if (recipient.preapproved) {
      await admin.bringToFront();
      await admin.reload();
      await expect(admin.getByTestId("invitation-current-status")).toHaveText("Used");
      await expect(admin.getByTestId("invitation-revoke")).toHaveCount(0);
      await admin.locator(`a[href="/admin/members/${user}"]`).click();
      await expect(admin.getByTestId("member-current-status")).toHaveText("Active member");
      await expect(admin.getByTestId("member-current-departments")).toHaveText("AI, Hardware");
      const statuses = admin.getByRole("table", { name: "Membership status history" });
      await expect(statuses.locator("tbody tr")).toHaveCount(2);
      await expect(statuses).toContainText("Pending");
      await expect(statuses).toContainText("Active member");
      const assignments = admin.getByRole("table", { name: "Department assignment history" });
      await expect(assignments.locator("tbody tr")).toHaveCount(2);
      await expect(assignments).toContainText("AI");
      await expect(assignments).toContainText("Hardware");
    }
  } finally {
    await context.close();
  }
}
