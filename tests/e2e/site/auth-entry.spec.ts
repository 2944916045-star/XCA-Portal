import { expect, type PlaywrightTestArgs, test } from "@playwright/test";
import type { components } from "../../../backend/api/openapi.generated";
import { acknowledgePreview } from "../support/entry";

test.beforeEach(acknowledgePreview);

const auth = "/api/v1/auth";

test.beforeEach(async ({ page }) => {
  const preview = page.getByRole("dialog", { name: /^XCA Portal (上线说明|preview)$/i });
  await page.addLocatorHandler(preview, () =>
    preview.getByRole("button", { name: /^(OKK|Got it)$/i }).click(),
  );
});

test.use({ trace: "off", screenshot: "off", video: "off" });

test.describe("invitation links", () => {
  test.use({ reducedMotion: "reduce" });

  test(
    "the invitation opens at email, then accepts a corrected code without resending",
    acceptCorrectedCode,
  );
  test(
    "browser fills submit the displayed email and code even with change-only updates",
    submitAutofilledValues,
  );
  test(
    "first visit with motion and no Promise.withResolvers still submits the invitation",
    submitWithoutModernAPIs,
  );
  test(
    "a signed-in visitor gets instructions instead of an activation or silent logout",
    keepSignedInSession,
  );
  test(
    "a replacement link cancels the old prompt without executing the command draft",
    replaceInvitation,
  );
  test("a damaged link explains how to recover and never starts a login", rejectDamagedLink);
});

async function acceptCorrectedCode({ page }: PlaywrightTestArgs) {
  await page.setViewportSize({ width: 390, height: 664 });
  const token = "a".repeat(43);
  const email = "guest@example.invalid";
  const flow = "b".repeat(32);
  const writes: string[] = [];
  await page.route(`**${auth}/session`, (route) => route.fulfill({ json: { identity: null } }));
  await page.route(`**${auth}/email/code`, (route) => {
    const body = route.request().postDataJSON();
    expect(body.invitation === token && body.email === email).toBe(true);
    writes.push("request");
    return route.fulfill({
      status: 202,
      json: { flow_id: flow, expires_at: "2030-01-01T00:10:00Z" },
    });
  });
  await page.route(`**${auth}/email/verify`, (route) => {
    const body = route.request().postDataJSON();
    expect(body.flow_id === flow && !body.invitation).toBe(true);
    writes.push("verify");
    return body.code === "123456"
      ? route.fulfill({
          json: {
            identity: {
              user_id: "db150477-8c7d-41a7-b5e5-c13e6bbfe112",
              user: "member",
              label: "Member",
            },
          },
        })
      : route.fulfill({ status: 400, json: { error: { code: "invalid_or_expired_code" } } });
  });
  await page.goto(`/#invite=${token}`);
  const field = page.locator("#xca-interaction-input");
  await expect(field).toBeFocused();
  await expect(field).toBeInViewport();
  const cancel = page.locator(".xca-terminal-interaction__footer button");
  const dock = page.locator(".site-navigation--dock");
  await expect(dock).toBeVisible();
  const actions = await cancel.boundingBox();
  const navigation = await dock.boundingBox();
  if (!actions || !navigation) throw new Error("Missing activation actions or navigation");
  expect(actions.y + actions.height).toBeLessThan(navigation.y);
  await expect(field).toHaveAttribute("type", "email");
  await expect(page).toHaveURL(/\/$/);
  expect(await page.evaluate(() => localStorage.getItem("xca-preview-notice"))).toBeNull();
  await expect(page.getByRole("menuitem")).toHaveCount(0);
  const send = page.getByRole("button", { name: /发送验证码|Send code/i });
  await field.fill("not-an-email");
  await field.press("Enter");
  await expect(field).toHaveValue("not-an-email");
  await field.fill(email);
  expect(writes).toEqual([]);
  await send.click();
  await expect(field).toHaveAttribute("inputmode", "numeric");
  await field.fill("654321");
  await field.press("Enter");
  await expect(page.getByText(/验证码无效或已过期|code is invalid or expired/i)).toBeVisible();
  await expect(field).toBeFocused();
  await expect(field).toHaveValue("");
  await field.fill("123456");
  await field.press("Enter");
  await expect(page.locator(".xca-terminal-prompt").last()).toContainText("member");
  expect(writes).toEqual(["request", "verify", "verify"]);
  const exposed = await page.evaluate(
    (values) => {
      const data = JSON.stringify([
        history.state,
        localStorage,
        sessionStorage,
        document.body.textContent,
      ]);
      return values.some((value) => data.includes(value));
    },
    [token, email, flow],
  );
  expect(exposed).toBe(false);
}

async function submitAutofilledValues({ page }: PlaywrightTestArgs) {
  const address = "invited@example.invalid";
  const received: boolean[] = [];
  await page.route(`**${auth}/session`, (route) => route.fulfill({ json: { identity: null } }));
  await page.route(`**${auth}/email/code`, (route) => {
    received.push(route.request().postDataJSON().email === address);
    return route.fulfill({
      status: 202,
      json: { flow_id: "g".repeat(32), expires_at: "2030-01-01T00:10:00Z" },
    });
  });
  await page.route(`**${auth}/email/verify`, (route) => {
    received.push(route.request().postDataJSON().code === "012345");
    return route.fulfill({ status: 400, json: { error: { code: "invalid_or_expired_code" } } });
  });
  await page.goto(`/#invite=${"f".repeat(43)}`);
  const field = page.locator("#xca-interaction-input");
  for (const [previous, displayed] of [
    ["other@example.invalid", address],
    ["123456", "012345"],
  ] as const) {
    await field.fill(previous);
    // Model a fill that changes the native field without notifying the bound input handler.
    // 模拟浏览器更新原生输入框，但未通知绑定的输入事件处理程序。
    await field.evaluate((el) => {
      el.addEventListener("input", (event) => event.stopImmediatePropagation(), {
        capture: true,
      });
    });
    await field.fill(displayed);
    await field.blur();
    await expect(field).toHaveValue(displayed);
    await page.locator(".xca-terminal-interaction button[type=submit]").click();
    if (displayed === address) await expect(field).toHaveAttribute("inputmode", "numeric");
  }
  await expect.poll(() => received).toEqual([true, true]);
  await expect(field).toHaveValue("");
  // Some autofill providers notify the form only on change, before a blur or submit.
  // 部分自动填充工具在失焦或提交前只触发 change。
  await field.evaluate((el: HTMLInputElement) => {
    el.value = "012345";
    el.dispatchEvent(new Event("change", { bubbles: true }));
  });
  await field.blur();
  await expect(field).toHaveValue("012345");
  await field.press("Enter");
  await expect.poll(() => received).toEqual([true, true, true]);
}

async function submitWithoutModernAPIs({ page }: PlaywrightTestArgs) {
  await page.emulateMedia({ reducedMotion: "no-preference" });
  await page.addInitScript(() => {
    Reflect.deleteProperty(Promise, "withResolvers");
    Reflect.deleteProperty(AbortSignal, "any");
    Reflect.deleteProperty(AbortSignal, "timeout");
  });
  await page.route(`**${auth}/session`, (route) => route.fulfill({ json: { identity: null } }));
  await page.route(`**${auth}/passkeys/capabilities`, (route) =>
    route.fulfill({ json: { authentication: true, management: false } }),
  );
  const token = "c".repeat(43);
  await page.route(`**${auth}/email/code`, (route) => {
    expect(route.request().postDataJSON().invitation === token).toBe(true);
    return route.fulfill({
      status: 202,
      json: { flow_id: "d".repeat(32), expires_at: "2030-01-01T00:10:00Z" },
    });
  });
  await page.goto(`/#invite=${token}`);
  const field = page.locator("#xca-interaction-input");
  await expect(field).toBeFocused();
  await expect(page.locator(".xca-terminal-hero--intro")).toHaveCount(0);
  await field.fill("guest@example.invalid");
  await field.press("Enter");
  await expect(field).toHaveAttribute("inputmode", "numeric");
  await field.press("Escape");
  const command = page.locator("#xca-command-input");
  await command.fill("login");
  await command.press("Enter");
  const methods = page.getByRole("menuitem");
  await expect(methods.last()).toContainText(/使用邀请|Invitation/);
  await expect(methods.first()).toContainText(/通行密钥|Passkey/);
}

async function keepSignedInSession({ page }: PlaywrightTestArgs) {
  const writes: string[] = [];
  await page.route(`**${auth}/**`, (route) => {
    if (route.request().method() !== "GET") writes.push(route.request().url());
    return route.fulfill({
      json: {
        identity: {
          user_id: "db150477-8c7d-41a7-b5e5-c13e6bbfe112",
          user: "member",
          label: "Member",
        },
      },
    });
  });
  await page.goto(`/#invite=${"a".repeat(43)}`);
  await expect(
    page.getByText(/退出.*重新打开邀请链接|sign out.*reopen the invitation/i),
  ).toBeVisible();
  await expect(page.locator("#xca-interaction-input")).toHaveCount(0);
  await expect(page.locator(".xca-terminal-prompt").last()).toContainText("member");
  expect(writes).toEqual([]);
}

async function replaceInvitation({ page }: PlaywrightTestArgs) {
  const writes: boolean[] = [];
  const replacement = "b".repeat(43);
  await page.route(`**${auth}/session`, (route) => route.fulfill({ json: { identity: null } }));
  await page.route(`**${auth}/email/code`, (route) => {
    writes.push(route.request().postDataJSON().invitation === replacement);
    return route.fulfill({
      status: 202,
      json: { flow_id: "c".repeat(32), expires_at: "2030-01-01T00:10:00Z" },
    });
  });
  await page.goto("/");
  const command = page.locator("#xca-command-input");
  await command.fill("echo do-not-run");
  await page.evaluate(() => location.assign(`/#invite=${"a".repeat(43)}`));
  const field = page.locator("#xca-interaction-input");
  await field.fill("first@example.invalid");
  await page.evaluate((token) => location.assign(`/#invite=${token}`), replacement);
  await expect(field).toHaveValue("");
  await field.fill("second@example.invalid");
  await field.press("Enter");
  await expect(field).toHaveAttribute("inputmode", "numeric");
  expect(writes).toEqual([true]);
  await field.press("Escape");
  await expect(command).toHaveValue("echo do-not-run");
  await expect(page.locator(".xca-terminal-history")).not.toContainText("do-not-run");
}

async function rejectDamagedLink({ page }: PlaywrightTestArgs) {
  await page.route(`**${auth}/session`, (route) => route.fulfill({ json: { identity: null } }));
  await page.goto("/#invite=truncated");
  await expect(page.getByText(/邀请链接不完整|invitation link is incomplete/i)).toBeVisible();
  await expect(page).toHaveURL(/\/$/);
  await expect(page.locator("#xca-command-input")).toHaveValue("");
  await expect(page.locator("#xca-interaction-input")).toHaveCount(0);
}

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

for (const width of [1440, 390]) {
  test(`terminal login shows inline loading at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.emulateMedia({ reducedMotion: "reduce" });
    await page.route(`**${auth}/session`, (route) => route.fulfill({ json: { identity: null } }));
    await page.route(`**${auth}/passkeys/capabilities`, (route) =>
      route.fulfill({ json: { authentication: true, management: false } }),
    );
    const release = Promise.withResolvers<void>();
    await page.route(`**${auth}/passkeys/authentication/options`, async (route) => {
      await release.promise;
      await route.fulfill({ status: 503, json: { error: { code: "service_unavailable" } } });
    });
    await page.goto("/#xca-terminal");
    const command = page.locator("#xca-command-input");
    await expect(command).toHaveValue("login");
    await command.press("Enter");
    await page.getByRole("menuitem", { name: /通行密钥|Passkey/ }).click();
    const spinner = page.locator(".xca-terminal-prompt__busy");
    const glyph = spinner.locator("svg");
    try {
      await expect(spinner).toBeVisible();
      await expect(command).toHaveJSProperty("readOnly", true);
      const inputBox = await command.boundingBox();
      const spinnerBox = await glyph.boundingBox();
      if (!inputBox || !spinnerBox) throw new Error("Missing terminal prompt layout");
      expect(Math.abs(spinnerBox.x - inputBox.x)).toBeLessThan(4);
      expect(
        Math.abs(spinnerBox.y + spinnerBox.height / 2 - inputBox.y - inputBox.height / 2),
      ).toBeLessThan(2);
      await expect(glyph).toHaveCSS("animation-name", "none");
      await page.emulateMedia({ reducedMotion: "no-preference" });
      await expect(glyph).toHaveCSS("animation-iteration-count", "infinite");
    } finally {
      release.resolve();
    }
    await expect(spinner).toHaveCount(0);
    await expect(command).toHaveJSProperty("readOnly", false);
  });
}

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
      status: "active",
      authentication_method: "passkey",
      created_at: "2026-01-01T00:00:00Z",
    },
    profile: {
      login_name: "member",
      real_name: "Member",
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
