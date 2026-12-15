import { type APIRequestContext, expect, type Page, test } from "@playwright/test";
import type { components } from "../../../backend/api/openapi.generated";
import { acknowledgePreview } from "../support/entry";
import { account, dbExec, dbScalar, openQa, origin, otpLogin, resetPasskeyState } from "./support";

export const rp = "http://127.0.0.1:4114";
export const profile = { client: "qa-client", name: "QA Client", scope: "openid profile" };
export const alternate = { client: "qa-alt", name: "QA Alternate", scope: "openid" };
export type Subject = { sub: string; login: string; name: string; email: string };
type Options = { prompt?: "login" | "consent" | "login consent" | "none"; maxAge?: number };

export function configureOidc() {
  test.use({ trace: "off", video: "off", screenshot: "off", reducedMotion: "reduce" });
  test.beforeEach(acknowledgePreview);
  test.beforeEach(() => {
    resetPasskeyState();
    // Consent outlives the Portal session, including across runs in this isolated database.
    // 授权记录独立于门户会话，在隔离库内也会跨用例保留。
    dbExec(`UPDATE oidc_grants SET revoked_at = clock_timestamp()
      WHERE client_id IN ('qa-client', 'qa-alt') AND revoked_at IS NULL;
      DELETE FROM oidc_requests WHERE client_id IN ('qa-client', 'qa-alt');
      DELETE FROM oidc_logouts WHERE client_id IN ('qa-client', 'qa-alt');`);
  });
}

export async function identity(
  page: Page,
  method: "email_otp" | "passkey",
  user = account("primary"),
): Promise<Subject> {
  const response = await page.request.get("/api/v1/account/me");
  expect(response.status()).toBe(200);
  const me: components["schemas"]["AccountCenter"] = await response.json();
  expect(me.account.authentication_method).toBe(method);
  expect(me.account.login_name).toBe(user.login);
  expect(me.account.id).toMatch(/^[a-f0-9-]{36}$/);
  return {
    sub: me.account.id,
    login: user.login,
    name: me.profile.display_name,
    email: user.email,
  };
}

export async function signIn(page: Page, request: APIRequestContext, user = account("primary")) {
  await openQa(page);
  await otpLogin(page, request, user, true);
  return identity(page, "email_otp", user);
}

export async function start(page: Page, app = profile, { prompt, maxAge }: Options = {}) {
  const query = new URLSearchParams({ client: app.client, scope: app.scope });
  if (prompt) query.set("prompt", prompt);
  if (maxAge !== undefined) query.set("max_age", String(maxAge));
  await page.goto(`${rp}/login?${query}`, { waitUntil: "domcontentloaded" });
}

export async function panel(
  page: Page,
  user: Subject,
  app = profile,
  status: "consent" | "logout" | "reauth" = "consent",
) {
  const card = page.getByTestId("oidc-panel");
  await expect(card).toHaveAttribute("data-status", status);
  const path = status === "logout" ? "/auth/logout" : "/auth/consent";
  const url = new URL(page.url());
  expect(url.origin + url.pathname).toBe(origin + path);
  expect(!url.search && /^#[\w-]{43}$/.test(url.hash)).toBe(true);
  for (const text of [app.name, app.client, `@${user.login}`, user.name]) {
    await expect(card.getByText(text, { exact: true })).toBeVisible();
  }
  const scopes = status === "logout" ? [] : app.scope.split(" ");
  await expect(card.getByRole("listitem")).toHaveCount(scopes.length);
  for (const scope of scopes) await expect(card.getByText(scope, { exact: true })).toBeVisible();
  await expect(card.getByTestId("oidc-deny")).toBeEnabled();
  await expect(card.getByTestId(status === "reauth" ? "oidc-reauth" : "oidc-allow")).toBeEnabled();
  if (status === "reauth") await expect(card.getByTestId("oidc-allow")).toHaveCount(0);
}

export async function invalid(page: Page) {
  await expect(page.getByTestId("oidc-panel")).toHaveAttribute("data-status", "invalid");
  await expect(page.getByTestId("oidc-allow")).toHaveCount(0);
  await expect.poll(() => page.url() === `${origin}/auth/consent`).toBe(true);
}

export function clientUrl(path: string, app = profile) {
  return `${rp}/${path}${app.client === profile.client ? "" : `?client=${app.client}`}`;
}

export async function clientSession(page: Page, user?: Subject, app = profile) {
  const response = await page.request.get(clientUrl("session", app));
  expect(response.status()).toBe(200);
  const session: Record<string, unknown> = await response.json();
  const expected = user
    ? {
        authenticated: true,
        client_id: app.client,
        sub: user.sub,
        ...(app.scope.includes("profile") && { name: user.name, preferred_username: user.login }),
        ...(app.scope.includes("email") && { email: user.email }),
      }
    : { authenticated: false };
  const keys = Object.keys(expected);
  if (user) {
    keys.push("auth_time", "amr");
    expect(Number.isSafeInteger(session.auth_time)).toBe(true);
    expect(session.amr).toEqual([expect.stringMatching(/^(otp|passkey)$/)]);
  }
  expect(Object.keys(session).sort()).toEqual(keys.sort());
  expect(session).toMatchObject(expected);
  return session;
}

export async function returned(page: Page, user: Subject, app = profile) {
  await expect.poll(() => page.url() === clientUrl("session", app)).toBe(true);
  return clientSession(page, user, app);
}

export async function approve(page: Page, user: Subject, app = profile) {
  await panel(page, user, app);
  await page.getByTestId("oidc-allow").click();
  return returned(page, user, app);
}

export async function denied(page: Page, user?: Subject, app = profile) {
  await expect.poll(() => page.url() === `${rp}/denied`).toBe(true);
  await clientSession(page, user, app);
}

export function watchLogin(page: Page) {
  const calls: string[] = [];
  page.on("request", (request) => {
    const path = new URL(request.url()).pathname;
    if (
      /^\/api\/v1\/(auth\/(logout$|email\/|passkeys\/authentication\/)|oidc\/reauth\/)/.test(path)
    ) {
      calls.push(path);
    }
  });
  return calls;
}

export async function notifications(page: Page): Promise<number> {
  const response = await page.request.get(`${rp}/stats`);
  expect(response.status()).toBe(200);
  return (await response.json()).notifications;
}

export async function beforeLogout(page: Page) {
  // Wait for notifications from the previous fixture reset before sampling the shared RP counter.
  // 等待上个用例清理产生的通知投递完成，再读取共享测试客户端的计数。
  await expect
    .poll(() =>
      dbScalar("SELECT count(*) FROM oidc_outbox WHERE delivered_at IS NULL AND failed_at IS NULL"),
    )
    .toBe("0");
  return notifications(page);
}
