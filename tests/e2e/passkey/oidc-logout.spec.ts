import { expect, type Page, type Request, test } from "@playwright/test";
import {
  alternate,
  approve,
  beforeLogout,
  clientSession,
  clientUrl,
  configureOidc,
  identity,
  notifications,
  panel,
  profile,
  returned,
  rp,
  type Subject,
  signIn,
  start,
} from "./oidc-browser";
import { origin } from "./support";

configureOidc();

type Method = "GET" | "POST";
const endpoint = `${origin}/api/v1/oidc/logout`;
const sensitive = /id_token_hint|eyJ[\w-]+\.[\w-]+\.[\w-]+/;

// Only expose the result of checking the wire format to the test reporter.
// 只向测试报告提供传输格式的检查结果。
function validLogout(request: Request, method: Method, client: string) {
  const url = new URL(request.url());
  const body = request.postData();
  if (method === "GET" ? body !== null : url.search || !body) return false;
  const params = method === "GET" ? url.searchParams : new URLSearchParams(body ?? "");
  return (
    request.method() === method &&
    request.isNavigationRequest() &&
    !request.headers().referer &&
    (method === "GET" ||
      request.headers()["content-type"] === "application/x-www-form-urlencoded") &&
    params.size === (method === "GET" ? 3 : 4) &&
    params.get("client_id") === (method === "GET" ? null : client) &&
    params.get("post_logout_redirect_uri") === `${rp}/signed-out` &&
    /^[\w-]{43}$/.test(params.get("state") ?? "") &&
    /^[\w-]+\.[\w-]+\.[\w-]+$/.test(params.get("id_token_hint") ?? "")
  );
}

async function checkPrivacy(page: Page) {
  const cdp = await page.context().newCDPSession(page);
  try {
    const { entries } = await cdp.send("Page.getNavigationHistory");
    const leaked = entries.some((e) => sensitive.test(e.url) || sensitive.test(e.userTypedURL));
    expect(leaked).toBe(false);
  } finally {
    await cdp.detach();
  }
  const exposed = await page.evaluate((source) => {
    const marker = new RegExp(source);
    return (
      marker.test(document.referrer) ||
      [localStorage, sessionStorage].some((store) =>
        Object.keys(store).some((key) => marker.test(key) || marker.test(store.getItem(key) ?? "")),
      )
    );
  }, sensitive.source);
  expect(exposed).toBe(false);
  const cookies = await page.context().cookies();
  expect(cookies.some((cookie) => sensitive.test(cookie.value))).toBe(false);
}

async function beginLogout(page: Page, user: Subject, method: Method, app: typeof profile) {
  await page.goto(clientUrl("session", app));
  const arrival = page.waitForResponse(
    (r) => r.url() === endpoint || r.url().startsWith(`${endpoint}?`),
  );
  const path = clientUrl(`logout-hint-${method.toLowerCase()}`, app);
  await page.evaluate((url) => location.assign(url), path);
  if (method === "POST") await page.getByRole("button", { name: "Continue" }).click();
  const response = await arrival;
  expect(validLogout(response.request(), method, app.client)).toBe(true);
  expect([302, 303]).toContain(response.status());
  expect(response.headers()["cache-control"]).toContain("no-store");
  expect(response.headers()["referrer-policy"]).toBe("no-referrer");
  await panel(page, user, app, "logout");
  await checkPrivacy(page);
  return new URL(page.url()).hash.slice(1);
}

async function rejectReplay(page: Page, user: Subject, request: string) {
  const result = await page.request.post("/api/v1/oidc/decision", {
    headers: { Origin: origin, "X-XCA-Expected-User": user.sub },
    data: { kind: "logout", request, allow: true },
  });
  expect(result.status()).toBe(409);
}

async function confirmLogout(page: Page, app: typeof profile) {
  const arrival = page.waitForResponse((r) => r.url().startsWith(`${rp}/signed-out?`));
  await page.getByTestId("oidc-allow").click();
  const callback = await arrival;
  const params = new URL(callback.url()).searchParams;
  expect(params.size === 1 && /^[\w-]{43}$/.test(params.get("state") ?? "")).toBe(true);
  expect(callback.status()).toBe(303);
  await expect.poll(() => page.url() === clientUrl("session", app)).toBe(true);
  await checkPrivacy(page);
  await page.evaluate((url) => location.assign(url), callback.url());
  await expect.poll(() => page.url() === `${rp}/error`).toBe(true);
}

for (const method of ["GET", "POST"] as const) {
  test(`@live-passkey OIDC ${method} hint confirms logout only for this device's apps`, async ({
    browser,
    page,
    request,
  }) => {
    const user = await signIn(page, request);
    const apps = [profile, alternate];
    const initiator = method === "GET" ? profile : alternate;
    const device = await browser.newContext({ baseURL: origin, reducedMotion: "reduce" });
    try {
      const peer = await device.newPage();
      await signIn(peer, request);
      for (const app of apps) {
        await start(page, app);
        await approve(page, user, app);
        await start(peer, app);
        await returned(peer, user, app);
      }
      const before = await beforeLogout(page);
      const denied = await beginLogout(page, user, method, initiator);
      await page.getByTestId("oidc-deny").click();
      await expect.poll(() => page.url() === `${origin}/`).toBe(true);
      await rejectReplay(page, user, denied);
      expect(await identity(page, "email_otp")).toEqual(user);
      for (const app of apps) await clientSession(page, user, app);
      expect(await notifications(page)).toBe(before);

      const pending = await beginLogout(page, user, method, initiator);
      await page.reload();
      await panel(page, user, initiator, "logout");
      await confirmLogout(page, initiator);
      await rejectReplay(page, user, pending);
      expect((await page.request.get("/api/v1/account/me")).status()).toBe(401);
      await expect.poll(() => notifications(page)).toBe(before + 2);
      for (const app of apps) {
        await clientSession(page, undefined, app);
        await clientSession(peer, user, app);
        expect((await peer.request.get(clientUrl("userinfo", app))).status()).toBe(204);
      }
      expect(await identity(peer, "email_otp")).toEqual(user);
    } finally {
      await device.close();
    }
  });
}
