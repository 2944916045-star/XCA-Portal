import { randomUUID } from "node:crypto";
import { type APIRequestContext, expect, type Page, type Response, test } from "@playwright/test";
import {
  alternate,
  approve,
  beforeLogout,
  clientSession,
  clientUrl,
  configureOidc,
  denied,
  identity,
  invalid,
  panel,
  profile,
  returned,
  rp,
  type Subject,
  signIn,
  start,
  watchLogin,
} from "./oidc-browser";
import {
  account,
  dbExec,
  dbScalar,
  installVirtualAuthenticator,
  logout,
  mailpitCode,
  mailpitMessages,
  origin,
  passkeyLogin,
  registerPasskey,
  sessionCookie,
  sessionDigest,
} from "./support";

configureOidc();

const reauth = "/api/v1/oidc/reauth/";
const decision = "/api/v1/oidc/decision";
type Method = "passkey" | "otp";

function handle(page: Page) {
  return new URL(page.url()).hash.slice(1);
}

function post(page: Page, user: Subject, path: string, data: Record<string, unknown>) {
  return page.request.post(path, {
    headers: { Origin: origin, "X-XCA-Expected-User": user.sub },
    data,
  });
}

async function rejectApproval(page: Page, user: Subject, request: string) {
  const result = await post(page, user, decision, { request, kind: "authorize", allow: true });
  expect(result.status()).toBe(409);
}

async function portal(page: Page, user: Subject, method: "email_otp" | "passkey") {
  const cookie = await sessionCookie(page.context());
  expect(Boolean(cookie)).toBe(true);
  const match = `encode(session_digest, 'hex') = '${sessionDigest(cookie)}'`;
  // Separate the original login from any proof by more than a fresh max_age window.
  // 让原登录时间早于本次认证要求的时限，避免两个时间戳落在同一秒。
  dbExec(`UPDATE sessions SET created_at = created_at - interval '10 minutes',
    otp_verified_at = otp_verified_at - interval '10 minutes' WHERE ${match}`);
  const snapshot = () =>
    dbScalar(`SELECT json_build_object('id', id, 'created', created_at,
    'expires', expires_at, 'otp', otp_verified_at, 'method', authentication_method,
    'auth_time', floor(extract(epoch FROM created_at))) FROM sessions
    WHERE ${match} AND revoked_at IS NULL AND expires_at > clock_timestamp()`);
  const initial = snapshot();
  const { auth_time }: { auth_time: number } = JSON.parse(initial);
  return {
    claims: { auth_time, amr: [method === "email_otp" ? "otp" : method] },
    async unchanged() {
      expect((await sessionCookie(page.context())) === cookie).toBe(true);
      expect(await identity(page, method)).toEqual(user);
      expect(snapshot()).toBe(initial);
    },
  };
}

async function clientGuard(page: Page, user: Subject, app = alternate) {
  const session = await clientSession(page, user, app);
  const binding = async () =>
    (await page.context().cookies(rp)).find((c) => c.name === `oidc_test_browser_${app.client}`);
  const original = await binding();
  expect(original?.httpOnly).toBe(true);
  return async () => {
    expect((await binding())?.value === original?.value).toBe(true);
    expect(await clientSession(page, user, app)).toEqual(session);
    // A cached RP profile is insufficient if the provider already revoked the bearer.
    // 客户端缓存的资料不能证明提供方仍然接受原访问令牌。
    expect((await page.request.get(clientUrl("userinfo", app))).status()).toBe(204);
  };
}

async function connectDevice(page: Page, request: APIRequestContext, user: Subject) {
  expect(await signIn(page, request)).toEqual(user);
  const original = await portal(page, user, "email_otp");
  const guards: (() => Promise<void>)[] = [];
  for (const app of [profile, alternate]) {
    await start(page, app);
    expect(await returned(page, user, app)).toMatchObject(original.claims);
    guards.push(await clientGuard(page, user, app));
  }
  return async () => {
    await original.unchanged();
    for (const check of guards) await check();
  };
}

async function logoutGuard(page: Page) {
  const before = await beforeLogout(page);
  const queued = "SELECT count(*) FROM oidc_outbox";
  const count = dbScalar(queued);
  return async () => {
    expect(dbScalar(queued)).toBe(count);
    expect(await beforeLogout(page)).toBe(before);
  };
}

async function requestCode(page: Page, request: APIRequestContext, user: Subject) {
  // Release just the cooldown of the fixture's initial OTP login, not the delivery budgets.
  // 仅清除测试登录产生的验证码冷却记录，保留投递配额。
  dbExec(`UPDATE auth_rate_limits SET expires_at = clock_timestamp() - interval '1 second'
    WHERE scope = 'email_cooldown'`);
  const previous = new Set(await mailpitMessages(request, user.email));
  const requested = page.waitForResponse(origin + reauth + "otp/request");
  await page.getByTestId("oidc-reauth-otp").click();
  const response = await requested;
  expect(response.status()).toBe(200);
  const { flow_id, retry_after_seconds }: { flow_id: string; retry_after_seconds: number } =
    await response.json();
  expect(retry_after_seconds).toBeGreaterThan(0);
  await expect(page.getByTestId("oidc-reauth-otp")).toBeDisabled();
  const code = await mailpitCode(request, user.email, previous);
  return { flow_id, code };
}

async function enterCode(page: Page, code: string) {
  const input = page.getByTestId("oidc-reauth-code");
  await expect(input).toBeEnabled();
  await input.focus();
  await page.keyboard.insertText(code);
  const verified = page.waitForResponse(origin + reauth + "otp/verify");
  await page.getByTestId("oidc-reauth-verify").click();
  return verified;
}

async function passkey(page: Page) {
  const options = page.waitForResponse(origin + reauth + "passkey/options");
  const verified = page.waitForResponse(origin + reauth + "passkey/verify");
  await page.getByTestId("oidc-reauth").click();
  expect((await options).status()).toBe(200);
  return verified;
}

async function prove(page: Page, request: APIRequestContext, user: Subject, method: Method) {
  const current = page.url();
  const result =
    method === "passkey"
      ? await passkey(page)
      : await enterCode(page, (await requestCode(page, request, user)).code);
  expect(result.status()).toBe(204);
  expect((await result.headerValue("set-cookie")) === null).toBe(true);
  await panel(page, user);
  expect(page.url() === current).toBe(true);
  await expect(page.getByTestId("oidc-reauth-code")).toHaveCount(0);
  const methodName = method === "otp" ? "email_otp" : "passkey";
  const stamp = dbScalar(`SELECT floor(extract(epoch FROM reauthenticated_at)) FROM oidc_requests
    WHERE digest = decode('${sessionDigest(handle(page))}', 'hex') AND reauth_method = '${methodName}'`);
  expect(Number(stamp)).toBeGreaterThan(0);
  const replay = await post(
    page,
    user,
    reauth + method + "/verify",
    result.request().postDataJSON(),
  );
  expect(replay.status()).toBe(409);
  return Number(stamp);
}

async function replayCallback(page: Page, response: Response, destination: string) {
  expect(response.status()).toBe(303);
  const headers = response.headers();
  expect(headers.location === destination || headers.location === rp + destination).toBe(true);
  expect(headers["cache-control"]).toBe("no-store");
  expect(headers["referrer-policy"]).toBe("no-referrer");
  const callback = response.url();
  const params = new URL(callback).searchParams;
  expect(Boolean(params.get("state"))).toBe(true);
  expect([...params.keys()].sort()).toEqual([
    destination === "/session" ? "code" : "error",
    "state",
  ]);
  // Keep callback credentials out of navigation errors, traces and assertion messages.
  // 不让回调凭据出现在导航报错、跟踪文件或断言消息中。
  await page.evaluate((url) => location.assign(url), callback);
  await expect.poll(() => page.url() === `${rp}/error`).toBe(true);
}

for (const method of ["passkey", "otp"] as const) {
  test(`@live-passkey OIDC ${method} reauthentication keeps client B and the other device signed in`, async ({
    page,
    context,
    request,
    browser,
  }) => {
    await installVirtualAuthenticator(context);
    const user = await signIn(page, request);
    await registerPasskey(page);
    if (method === "otp") {
      await logout(page);
      await passkeyLogin(page);
      await context.addCookies([{ name: "xca-locale", value: "en", url: origin }]);
      await page.setViewportSize({ width: 390, height: 844 });
    }
    const original = await portal(page, user, method === "otp" ? "passkey" : "email_otp");
    await start(page);
    expect(await approve(page, user)).toMatchObject(original.claims);
    const tab = await context.newPage();
    await start(tab, alternate);
    expect(await approve(tab, user, alternate)).toMatchObject(original.claims);
    const checkB = await clientGuard(tab, user);
    const device = await browser.newContext({ baseURL: origin, reducedMotion: "reduce" });
    try {
      const checkRemote = await connectDevice(await device.newPage(), request, user);
      const noLogout = await logoutGuard(page);
      await page.bringToFront();
      const calls = watchLogin(page);
      await start(page, profile, method === "otp" ? { maxAge: 0 } : { prompt: "login consent" });
      await panel(page, user, profile, "reauth");
      expect(calls).toEqual([]);
      const originalRequest = handle(page);
      await rejectApproval(page, user, originalRequest);
      const verified = await prove(page, request, user, method);
      expect(verified).toBeGreaterThan(original.claims.auth_time);
      await checkB();
      await original.unchanged();
      // Issuance on a later second distinguishes the proof timestamp from token iat.
      // 在下一秒签发，区分验证时间和令牌签发时间。
      await expect.poll(() => Math.floor(Date.now() / 1000)).toBeGreaterThan(verified);
      const callback = page.waitForResponse((r) => r.url().startsWith(`${rp}/callback?`));
      expect(await approve(page, user)).toMatchObject({ auth_time: verified, amr: [method] });
      await replayCallback(page, await callback, "/session");
      expect((await page.request.get(clientUrl("userinfo"))).status()).toBe(204);
      await rejectApproval(page, user, originalRequest);
      await start(page);
      expect(await returned(page, user)).toMatchObject(original.claims);
      expect(calls).toEqual([
        reauth + (method === "otp" ? "otp/request" : "passkey/options"),
        reauth + method + "/verify",
      ]);
      await original.unchanged();
      await checkB();
      await checkRemote();
      await noLogout();
    } finally {
      await device.close();
    }
  });
}

test("@live-passkey OIDC honors positive max_age without turning prompt=none into an interaction", async ({
  page,
  context,
  request,
}) => {
  await installVirtualAuthenticator(context);
  const user = await signIn(page, request);
  await registerPasskey(page);
  const original = await portal(page, user, "email_otp");
  const calls = watchLogin(page);
  await start(page, profile, { prompt: "none", maxAge: 3600 });
  expect(page.url() === `${rp}/consent-required`).toBe(true);
  await start(page, profile, { maxAge: 3600 });
  expect(await approve(page, user)).toMatchObject(original.claims);
  await start(page, profile, { prompt: "none", maxAge: 3600 });
  expect(await returned(page, user)).toMatchObject(original.claims);
  for (const maxAge of [0, 60]) {
    await start(page, profile, { prompt: "none", maxAge });
    expect(page.url() === `${rp}/login-required`).toBe(true);
    expect(await clientSession(page, user)).toMatchObject(original.claims);
  }
  await start(page, profile, { maxAge: 60 });
  await panel(page, user, profile, "reauth");
  expect(calls).toEqual([]);
  const verified = await prove(page, request, user, "passkey");
  expect(await approve(page, user)).toMatchObject({ auth_time: verified, amr: ["passkey"] });
  await original.unchanged();
});

test("@live-passkey OIDC denial and expired proof leave existing grants and sessions intact", async ({
  page,
  context,
  request,
}) => {
  await installVirtualAuthenticator(context);
  const user = await signIn(page, request);
  await registerPasskey(page);
  const original = await portal(page, user, "email_otp");
  const guards: (() => Promise<void>)[] = [];
  for (const app of [profile, alternate]) {
    await start(page, app);
    await approve(page, user, app);
    guards.push(await clientGuard(page, user, app));
  }
  const noLogout = await logoutGuard(page);
  const calls = watchLogin(page);
  for (const verified of [false, true]) {
    await start(page, profile, { prompt: "login" });
    await panel(page, user, profile, "reauth");
    if (verified) await prove(page, request, user, "passkey");
    const pending = handle(page);
    const callback = page.waitForResponse((r) => r.url().startsWith(`${rp}/callback?`));
    await page.getByTestId("oidc-deny").click();
    await denied(page, user);
    await replayCallback(page, await callback, "/denied");
    await rejectApproval(page, user, pending);
  }
  await start(page, profile, { prompt: "login" });
  await panel(page, user, profile, "reauth");
  await prove(page, request, user, "passkey");
  dbExec(`UPDATE oidc_requests SET created_at = clock_timestamp() - interval '3 minutes',
    reauthenticated_at = clock_timestamp() - interval '121 seconds'
    WHERE digest = decode('${sessionDigest(handle(page))}', 'hex')`);
  const expired = page.waitForResponse(origin + decision);
  await page.getByTestId("oidc-allow").click();
  expect((await expired).status()).toBe(409);
  await invalid(page);
  expect(calls).toEqual([
    reauth + "passkey/options",
    reauth + "passkey/verify",
    reauth + "passkey/options",
    reauth + "passkey/verify",
  ]);
  for (const check of guards) await check();
  await original.unchanged();
  await noLogout();
});

test("@live-passkey OIDC OTP cannot cross accounts, sessions, purposes or a newer tab's request", async ({
  page,
  context,
  browser,
  request,
}) => {
  const user = await signIn(page, request);
  const original = await portal(page, user, "email_otp");
  await start(page, alternate);
  await approve(page, user, alternate);
  const checkB = await clientGuard(page, user);
  const noLogout = await logoutGuard(page);
  const same = await browser.newPage({ baseURL: origin, reducedMotion: "reduce" });
  const different = await browser.newPage({ baseURL: origin, reducedMotion: "reduce" });
  try {
    expect(await signIn(same, request)).toEqual(user);
    const someoneElse = await signIn(different, request, account("alternate"));
    await page.bringToFront();
    await start(page, profile, { prompt: "login" });
    await panel(page, user, profile, "reauth");
    const pending = handle(page);
    const proof = await requestCode(page, request, user);
    const limited = await post(page, user, reauth + "otp/request", { request: pending });
    expect(limited.status()).toBe(429);
    expect(Number(limited.headers()["retry-after"])).toBeGreaterThan(0);
    const guest = await request.post("/api/v1/auth/email/verify", {
      headers: { Origin: origin, "X-XCA-Auth-Operation": randomUUID() },
      data: proof,
    });
    expect(guest.status()).toBe(400);
    expect((await guest.json()).error.code).toBe("invalid_or_expired_code");
    const binding = (await context.cookies(origin)).filter((c) => c.name === "xca_oidc_dev");
    expect(binding.length).toBe(1);
    // Carry the flow cookie too, so a different session cannot fail merely for lacking it.
    // 同时携带请求 Cookie，排除仅因缺少该 Cookie 而导致的失败。
    await same.context().addCookies(binding);
    await different.context().addCookies(binding);
    const verify = (target: Page, owner: Subject, request: string) =>
      post(target, owner, reauth + "otp/verify", { ...proof, request });
    expect((await verify(same, user, pending)).status()).toBe(409);
    expect((await verify(different, someoneElse, pending)).status()).toBe(409);
    expect((await verify(page, someoneElse, pending)).status()).toBe(409);
    const wrong = (proof.code.startsWith("0") ? "1" : "0") + proof.code.slice(1);
    expect((await enterCode(page, wrong)).status()).toBe(400);
    await panel(page, user, profile, "reauth");
    await rejectApproval(page, user, pending);
    const newer = await context.newPage();
    await start(newer, profile, { maxAge: 0 });
    await panel(newer, user, profile, "reauth");
    expect((await verify(page, user, pending)).status()).toBe(409);
    expect((await verify(newer, user, handle(newer))).status()).toBe(400);
    await rejectApproval(newer, user, handle(newer));
    await page.reload();
    await invalid(page);
    await newer.getByTestId("oidc-deny").click();
    await denied(newer);
    await checkB();
    await original.unchanged();
    await noLogout();
  } finally {
    await same.close();
    await different.close();
  }
});
