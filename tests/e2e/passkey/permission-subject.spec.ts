import { expect, test } from "@playwright/test";
import { account, openQa, origin, otpLogin, resetPasskeyState } from "./support";

test("@live-passkey account permissions reject a silent cookie change between two verified reads", async ({
  browser,
  context,
  page,
  request,
}) => {
  resetPasskeyState();
  const other = await browser.newContext({ baseURL: origin });
  const accountRead = Promise.withResolvers<void>();
  try {
    const peer = await other.newPage();
    const a = account("primary");
    const b = account("alternate");
    await openQa(peer);
    await otpLogin(peer, request, b, true);
    const second = await (await other.request.get("/api/v1/auth/session")).json();
    const cookie = (await other.cookies(origin)).filter((item) => item.name === "xca_session_dev");
    expect(cookie.length).toBe(1);
    await openQa(page);
    await otpLogin(page, request, a, true);
    await page.goto("/account");
    const panel = page.getByTestId("account-permissions");
    await expect(panel.locator('[data-state="ready"]')).toBeVisible();
    await expect(page.getByTestId("account-overview")).toContainText(a.login);

    // Deliver A's real session response after the cookie has changed, without an identity broadcast.
    // 在 Cookie 切换后交付账户 A 的真实会话响应，不发送身份变更通知。
    await page.route(
      "**/api/v1/auth/session",
      async (route) => {
        const response = await route.fetch();
        expect((await response.json()).identity.user).toBe(a.login);
        await context.addCookies(cookie);
        await route.fulfill({ response });
      },
      { times: 1 },
    );
    await page.route("**/api/v1/account/me", async (route) => {
      await accountRead.promise;
      await route.continue();
    });
    const permissions = page.waitForResponse((r) =>
      r.url().endsWith("/api/v1/account/permissions"),
    );
    await page.evaluate(() => {
      const channel = new BroadcastChannel("xca-auth");
      channel.postMessage({ type: "permissions-invalidated" });
      channel.close();
    });
    const response = await permissions;
    expect(response.status()).toBe(200);
    expect((await response.json()).user_id).toBe(second.identity.user_id);
    await expect(panel.locator('[data-state="unavailable"]')).toBeVisible();
    await expect(page.getByTestId("account-overview")).toContainText(a.login);

    accountRead.resolve();
    await page.evaluate(() => window.dispatchEvent(new Event("focus")));
    await expect(page.getByTestId("account-overview")).toContainText(b.login);
    await expect(panel.locator('[data-state="ready"]')).toBeVisible();
  } finally {
    accountRead.resolve();
    await other.close();
  }
});
