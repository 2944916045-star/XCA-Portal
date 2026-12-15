import { expect, test } from "@playwright/test";
import type { components } from "../../../backend/api/openapi.generated";
import { acknowledgePreview } from "../support/entry";

test.beforeEach(acknowledgePreview);

const auth = "/api/v1/auth";

test("guest uses the terminal to choose Passkey or explicitly request an email", async ({
  page,
}) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
  let emails = 0;
  let passkeyAttempts = 0;
  let accountReads = 0;
  await page.route("**/api/v1/account/me", (route) => {
    accountReads += 1;
    return route.abort();
  });
  await page.route(`**${auth}/session`, (route) => route.fulfill({ json: { identity: null } }));
  await page.route(`**${auth}/passkeys/capabilities`, (route) =>
    route.fulfill({ json: { authentication: true, management: false } }),
  );
  await page.route(`**${auth}/passkeys/authentication/options`, (route) => {
    passkeyAttempts += 1;
    return route.fulfill({ status: 503, json: { error: { code: "service_unavailable" } } });
  });
  await page.route(`**${auth}/email/code`, (route) => {
    emails += 1;
    return route.fulfill({
      status: 202,
      headers: { "Retry-After": "60" },
      json: { flow_id: "abcdefghijklmnopqrstuvwxyz012345", expires_at: "2030-01-01T00:10:00Z" },
    });
  });
  const removed = await page.request.get("/auth/login");
  expect(removed.status()).toBe(404);
  await page.goto("/account");
  await expect(page.getByTestId("account-center")).toHaveAttribute("data-status", "guest");
  await expect(page.getByTestId("account-overview")).toHaveCount(0);
  expect(accountReads).toBe(0);
  await page.getByTestId("account-terminal-login").click();
  await expect(page).toHaveURL(/\/#xca-terminal$/);
  const command = page.locator("#xca-command-input");
  const methods = page.locator(".xca-terminal-menu [data-menu-item]");
  await expect(command).toHaveValue("login");
  await expect(command).toBeFocused();
  await expect(methods).toHaveCount(0);
  expect(emails).toBe(0);
  await command.press("Enter");
  await expect(methods).toHaveCount(3);
  await expect(methods.first()).toContainText(/通行密钥|Passkey/);
  await methods.first().click();
  await expect(command).toBeEnabled();
  expect(passkeyAttempts).toBe(1);
  expect(emails).toBe(0);

  await command.fill("login");
  await command.press("Enter");
  await methods.filter({ hasText: /邮件验证码|email code/i }).click();
  expect(emails).toBe(0);
  const field = page.locator("#xca-interaction-input");
  await field.fill("guest@example.invalid");
  await field.press("Enter");
  await expect.poll(() => emails).toBe(1);
  await expect(field).toBeVisible();
});

test("unsupported WebAuthn offers only email and invitation inside the terminal", async ({
  page,
}) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.addInitScript(() => {
    Object.defineProperty(window, "PublicKeyCredential", { configurable: true, value: undefined });
  });
  await page.route(`**${auth}/session`, (route) => route.fulfill({ json: { identity: null } }));
  await page.route(`**${auth}/passkeys/capabilities`, (route) =>
    route.fulfill({ json: { authentication: true, management: false } }),
  );
  await page.goto("/#xca-terminal");
  const command = page.locator("#xca-command-input");
  await expect(command).toHaveValue("login");
  await command.press("Enter");
  const methods = page.locator(".xca-terminal-menu [data-menu-item]");
  await expect(methods).toHaveCount(2);
  await expect(methods.filter({ hasText: /通行密钥|Passkey/ })).toHaveCount(0);
});

test("without Web Locks a signed-in user keeps read-only access in account security", async ({
  page,
}) => {
  await page.addInitScript(() => {
    Object.defineProperty(navigator, "locks", { configurable: true, value: undefined });
  });
  const writes: string[] = [];
  await page.route("**/api/v1/auth/**", (route) => {
    const request = route.request();
    const path = new URL(request.url()).pathname;
    if (request.method() !== "GET") {
      writes.push(path);
      return route.abort();
    }
    if (path === `${auth}/session`) {
      return route.fulfill({
        json: { identity: { user_id: account.account.id, user: "member", label: "Member" } },
      });
    }
    if (path === `${auth}/passkeys/capabilities`) {
      return route.fulfill({ json: { authentication: true, management: true } });
    }
    return route.fulfill({ json: { credentials: [] } });
  });
  const account: components["schemas"]["AccountCenter"] = {
    account: {
      id: "db150477-8c7d-41a7-b5e5-c13e6bbfe112",
      login_name: "member",
      status: "active",
      authentication_method: "passkey",
      created_at: "2026-01-01T00:00:00Z",
    },
    profile: {
      display_name: "Member",
      bio: "",
      avatar_style: "default",
      college: "",
      major: "",
      class_name: "",
      email: "member@example.test",
      version: 1,
      updated_at: "2026-01-01T00:00:00Z",
    },
    membership: null,
  };
  await page.route("**/api/v1/account/me", (route) => route.fulfill({ json: account }));
  await page.goto("/account");
  await expect(page.getByTestId("account-center")).toHaveAttribute("data-status", "ready");
  await page.getByRole("link", { name: /账号安全|Security/ }).click();
  await expect(page.getByTestId("auth-read-only")).toBeVisible();
  await expect(page.getByTestId("qa-identity")).toHaveText("member");
  await expect(page.getByTestId("qa-logout")).toBeDisabled();
  await expect(page.getByTestId("qa-register")).toBeDisabled();
  await expect(page.getByTestId("qa-choose-email")).toHaveCount(0);
  expect(writes).toEqual([]);
});
