import { type APIRequestContext, expect, type Page, test } from "@playwright/test";
import {
  alternate,
  approve,
  beforeLogout,
  clientSession,
  configureOidc,
  denied,
  identity,
  invalid,
  notifications,
  panel,
  profile,
  returned,
  rp,
  signIn,
  start,
  watchLogin,
} from "./oidc-browser";
import {
  account,
  dbExec,
  installVirtualAuthenticator,
  logout,
  openQa,
  origin,
  registerPasskey,
  resetPasskeyState,
  sessionCookie,
  submitTerminalEmail,
} from "./support";

const minimal = { ...profile, scope: "openid" };
const expanded = { ...profile, scope: "openid profile email" };
const applications = "/account?section=applications";

configureOidc();

async function authorize(page: Page, request: APIRequestContext, app = profile) {
  const user = await signIn(page, request);
  await start(page, app);
  await approve(page, user, app);
  return user;
}

async function methods(page: Page) {
  const command = page.locator("#xca-command-input");
  await expect(command).toHaveValue("login");
  await expect.poll(() => /\/#oidc=[\w-]{43}$/.test(page.url())).toBe(true);
  await command.press("Enter");
  const choices = page.locator(".xca-terminal-menu [data-menu-item]");
  await expect(choices.first()).toContainText(/Passkey/);
  return choices;
}

async function notified(page: Page, before: number) {
  await expect.poll(() => notifications(page)).toBe(before + 1);
  await clientSession(page);
}

test("@live-passkey OIDC guest cancels the terminal choice and declines without sending mail", async ({
  page,
}) => {
  const calls = watchLogin(page);
  await start(page);
  const choices = await methods(page);
  await choices.first().press("Escape");
  await expect(choices).toHaveCount(0);
  await page.getByTestId("oidc-cancel").click();
  await denied(page);
  expect(calls).toEqual([]);
  expect((await page.request.get("/api/v1/account/me")).status()).toBe(401);
});

test("@live-passkey OIDC resumes after terminal Passkey login and requires fresh login on request", async ({
  page,
  context,
  request,
}) => {
  await installVirtualAuthenticator(context);
  const user = await signIn(page, request);
  await registerPasskey(page);
  await logout(page);
  const calls = watchLogin(page);
  await start(page);
  const choices = await methods(page);
  expect(calls).toEqual([]);
  await choices.first().click();
  await approve(page, user);
  expect(await identity(page, "passkey")).toEqual(user);
  expect(calls).toEqual([
    "/api/v1/auth/passkeys/authentication/options",
    "/api/v1/auth/passkeys/authentication/verify",
  ]);
  calls.length = 0;
  const cookie = await sessionCookie(context);
  expect(Boolean(cookie)).toBe(true);
  const before = await beforeLogout(page);
  await start(page, profile, { prompt: "login" });
  await panel(page, user, profile, "reauth");
  expect(calls).toEqual([]);
  const consent = page.url();
  await page.getByTestId("oidc-reauth").click();
  await panel(page, user);
  expect(page.url() === consent).toBe(true);
  await page.reload();
  expect(await approve(page, user)).toMatchObject({ amr: ["passkey"] });
  expect((await sessionCookie(context)) === cookie).toBe(true);
  expect(await identity(page, "passkey")).toEqual(user);
  expect(await beforeLogout(page)).toBe(before);
  expect(calls).toEqual([
    "/api/v1/oidc/reauth/passkey/options",
    "/api/v1/oidc/reauth/passkey/verify",
  ]);
});

test("@live-passkey OIDC sends one OTP only after explicit terminal recovery and survives refresh", async ({
  page,
  request,
}) => {
  const user = await signIn(page, request);
  await logout(page);
  resetPasskeyState();
  await page.context().addCookies([{ name: "xca-locale", value: "en", url: origin }]);
  await page.setViewportSize({ width: 390, height: 844 });
  const calls = watchLogin(page);
  await start(page);
  await expect(page.locator("#xca-command-input")).toHaveValue("login");
  const arrival = page.url();
  await page.reload();
  const choices = await methods(page);
  expect(page.url() === arrival).toBe(true);
  await choices.filter({ hasText: /邮件验证码|email code/i }).click();
  await page.locator("#xca-interaction-input").fill(user.email);
  expect(calls).toEqual([]);
  await submitTerminalEmail(page, request, user.email);
  await panel(page, user);
  await expect(page.getByRole("heading", { name: "App authorization" })).toBeVisible();
  const consent = page.url();
  await page.reload();
  await approve(page, user);
  expect(await identity(page, "email_otp")).toEqual(user);
  expect(calls).toEqual(["/api/v1/auth/email/code", "/api/v1/auth/email/verify"]);
  await page.evaluate((url) => location.assign(url), consent);
  await invalid(page);
  await clientSession(page, user);
});

test("@live-passkey OIDC reuses the Portal session but isolates scopes across grants and clients", async ({
  page,
  request,
}) => {
  const user = await signIn(page, request);
  const calls = watchLogin(page);
  await start(page);
  await approve(page, user);
  await start(page, minimal);
  await returned(page, user, minimal);
  await start(page, expanded);
  await panel(page, user, expanded);
  await page.getByTestId("oidc-deny").click();
  await denied(page, user, minimal);
  await start(page, expanded);
  await approve(page, user, expanded);
  await start(page, alternate);
  await approve(page, user, alternate);
  await start(page);
  await returned(page, user);
  expect(calls).toEqual([]);
});

test("@live-passkey OIDC rejects stale browser history and an approval after provider expiry", async ({
  page,
  context,
  request,
}) => {
  const user = await signIn(page, request);
  const previous = await context.newPage();
  await start(previous, alternate);
  await panel(previous, user, alternate);
  await previous.goto("/account");
  await start(page);
  await panel(page, user);
  await previous.goBack();
  await invalid(previous);
  await previous.close();
  dbExec(`UPDATE oidc_requests SET expires_at = clock_timestamp() - interval '1 second'
    WHERE client_id = 'qa-client' AND user_id = '${user.sub}'`);
  const decision = page.waitForResponse((r) => r.url().endsWith("/api/v1/oidc/decision"));
  await page.getByTestId("oidc-allow").click();
  expect((await decision).status()).toBe(409);
  await invalid(page);
  await clientSession(page);
  await start(page);
  await approve(page, user);
});

test("@live-passkey OIDC clears a pending approval and hides the old account's grants on switch", async ({
  page,
  context,
  request,
}) => {
  const first = await authorize(page, request);
  await start(page, expanded);
  await panel(page, first, expanded);
  const stale = page.url();
  const peer = await context.newPage();
  await openQa(peer);
  const before = await beforeLogout(page);
  await logout(peer);
  await invalid(page);
  await expect(page.getByTestId("oidc-panel")).not.toContainText(first.login);
  const second = await signIn(peer, request, account("alternate"));
  await peer.close();
  await page.goto(applications);
  await expect(page.getByTestId("oidc-applications-empty")).toBeVisible();
  await page.evaluate((url) => location.assign(url), stale);
  await invalid(page);
  await notified(page, before);
  await start(page);
  await approve(page, second);
});

test("@live-passkey OIDC personal application details and revocation end only the app session", async ({
  page,
  request,
}) => {
  const user = await authorize(page, request, expanded);
  await page.goto(applications);
  const card = page.getByTestId("oidc-application");
  await expect(card.getByRole("heading", { level: 2 })).toHaveText(expanded.name);
  await expect(card.getByText(expanded.client, { exact: true })).toBeVisible();
  const scopes = card.getByTestId("oidc-scopes");
  await expect(scopes.getByRole("listitem")).toHaveCount(3);
  for (const scope of expanded.scope.split(" ")) {
    await expect(scopes.getByText(scope, { exact: true })).toBeVisible();
  }
  await expect(card.locator("time")).toHaveAttribute("datetime", /^\d{4}-\d{2}-\d{2}T/);
  await expect(card.getByTestId("oidc-sessions")).toHaveText("1");
  const before = await beforeLogout(page);
  await card.getByTestId("oidc-revoke").click();
  await clientSession(page, user, expanded);
  const saved = page.waitForResponse(
    (r) => r.url().endsWith("/api/v1/oidc/applications") && r.request().method() === "POST",
  );
  await page.getByTestId("oidc-confirm-revoke").click();
  expect((await saved).status()).toBe(204);
  await expect(page.getByTestId("oidc-applications-empty")).toBeVisible();
  await page.reload();
  await expect(page.getByTestId("oidc-applications-empty")).toBeVisible();
  await notified(page, before);
  expect(await identity(page, "email_otp")).toEqual(user);
  await start(page, minimal);
  await panel(page, user, minimal);
});

test("@live-passkey OIDC local sign-out and token revocation preserve Portal login and consent", async ({
  page,
  request,
}) => {
  const user = await authorize(page, request);
  await page.goto(`${rp}/local-logout`);
  await clientSession(page);
  await start(page);
  await returned(page, user);
  const revoked = await page.request.post(`${rp}/revoke`, { headers: { Origin: rp } });
  expect(revoked.status()).toBe(204);
  await clientSession(page);
  await start(page);
  await returned(page, user);
  await start(page, profile, { prompt: "consent" });
  await panel(page, user);
});

test("@live-passkey OIDC RP logout requires confirmation, validates the return and notifies the RP", async ({
  page,
  request,
}) => {
  const user = await authorize(page, request);
  await start(page, alternate);
  await approve(page, user, alternate);
  const before = await beforeLogout(page);
  await page.goto(`${rp}/logout`);
  await panel(page, user, profile, "logout");
  await page.getByTestId("oidc-deny").click();
  await expect(page).toHaveURL(`${origin}/`);
  await clientSession(page, user);
  await clientSession(page, user, alternate);
  expect(await identity(page, "email_otp")).toEqual(user);
  await page.goto(`${rp}/logout`);
  await panel(page, user, profile, "logout");
  const callback = page.waitForResponse((r) => r.url().startsWith(`${rp}/signed-out?`));
  await page.getByTestId("oidc-allow").click();
  expect((await callback).status()).toBe(303);
  await expect.poll(() => page.url() === `${rp}/session`).toBe(true);
  expect((await page.request.get("/api/v1/account/me")).status()).toBe(401);
  await expect.poll(() => notifications(page)).toBe(before + 2);
  await clientSession(page);
  await clientSession(page, undefined, alternate);
});

test("@live-passkey OIDC Portal logout ends the linked RP session but not another device", async ({
  page,
  request,
  browser,
}) => {
  const user = await authorize(page, request);
  const device = await browser.newContext({ baseURL: origin, reducedMotion: "reduce" });
  try {
    const other = await device.newPage();
    await signIn(other, request);
    await start(other);
    await returned(other, user);
    const before = await beforeLogout(page);
    await openQa(page);
    await logout(page);
    await notified(page, before);
    expect((await page.request.get("/api/v1/account/me")).status()).toBe(401);
    await clientSession(other, user);
    expect(await identity(other, "email_otp")).toEqual(user);
  } finally {
    await device.close();
  }
});

test("@live-passkey OIDC disabling an account revokes its grant and both live sessions", async ({
  page,
  request,
}) => {
  const user = await authorize(page, request);
  const before = await beforeLogout(page);
  dbExec(`UPDATE users SET status = 'disabled' WHERE id = '${user.sub}'`);
  try {
    await notified(page, before);
    expect((await page.request.get("/api/v1/account/me")).status()).toBe(401);
    await start(page);
    await expect(page.locator("#xca-command-input")).toHaveValue("login");
  } finally {
    dbExec(`UPDATE users SET status = 'active' WHERE id = '${user.sub}'`);
  }
  expect((await page.request.get("/api/v1/account/me")).status()).toBe(401);
  await signIn(page, request);
  await page.goto(applications);
  await expect(page.getByTestId("oidc-applications-empty")).toBeVisible();
});

test("@live-passkey OIDC recovers the same request after a temporary provider outage", async ({
  page,
  request,
}) => {
  const user = await signIn(page, request);
  const interaction = "**/api/v1/oidc/interaction";
  let writes = 0;
  page.on("request", (r) => {
    if (r.url().endsWith("/api/v1/oidc/decision")) writes++;
  });
  await page.route(interaction, (route) => route.abort("connectionrefused"));
  await start(page);
  await expect(page.getByTestId("oidc-panel")).toHaveAttribute("data-status", "unavailable");
  await expect(page.getByTestId("oidc-allow")).toHaveCount(0);
  await clientSession(page);
  const pending = page.url();
  await page.unroute(interaction);
  await page.getByTestId("oidc-retry").click();
  await panel(page, user);
  expect(page.url() === pending).toBe(true);
  expect(writes).toBe(0);
  await page.getByTestId("oidc-allow").click();
  await returned(page, user);
  expect(writes).toBe(1);
});
