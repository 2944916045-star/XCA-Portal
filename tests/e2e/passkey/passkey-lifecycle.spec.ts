import { expect, test } from "@playwright/test";
import {
  account,
  dbScalar,
  expectSessionWithoutOTP,
  installVirtualAuthenticator,
  logout,
  openQa,
  origin,
  otpLogin,
  passkeyLogin,
  registerPasskey,
  resetPasskeyState,
  sessionCookie,
  sessionDigest,
} from "./support";

test.beforeEach(async ({ context }) => {
  resetPasskeyState();
  await installVirtualAuthenticator(context);
});

test("@live-passkey real browser registration and discoverable sign-in", async ({
  page,
  request,
  context,
}) => {
  const member = account("primary");
  await openQa(page);
  await otpLogin(page, request, member, true);
  await registerPasskey(page);

  expect(
    dbScalar(
      `SELECT count(*) FROM passkey_credentials c JOIN users u ON u.id = c.user_id
       WHERE u.login_name = '${member.login}' AND c.revoked_at IS NULL`,
    ),
  ).toBe("1");
  const first = await sessionCookie(context);
  expect(
    dbScalar(
      `SELECT otp_verified_at IS NOT NULL FROM sessions WHERE encode(session_digest, 'hex') = '${sessionDigest(first)}'`,
    ),
  ).toBe("t");
  expect(
    (await context.cookies()).find((cookie) => cookie.name === "xca_session_dev"),
  ).toMatchObject({
    httpOnly: true,
    sameSite: "Lax",
    secure: false,
  });

  await logout(page);
  expect(await sessionCookie(context)).toBe("");

  const emailed = { count: 0 };
  page.on("request", (request) => {
    if (request.url().includes("/api/v1/auth/email/")) emailed.count += 1;
  });
  await passkeyLogin(page);
  await expect(page.getByTestId("qa-identity")).toHaveText(member.login);
  expect(emailed.count).toBe(0);
  const second = await sessionCookie(context);
  await expectSessionWithoutOTP(second);
  const beforeOptions = dbScalar("SELECT count(*) FROM passkey_challenges");
  const repeat = await page.request.post("/api/v1/auth/passkeys/authentication/options", {
    headers: { Origin: origin },
    data: {},
  });
  expect(repeat.status()).toBe(409);
  expect((await repeat.json()).error.code).toBe("already_authenticated");
  expect(dbScalar("SELECT count(*) FROM passkey_challenges")).toBe(beforeOptions);
  expect(second).not.toBe(first);

  await page.reload({ waitUntil: "domcontentloaded" });
  await expect(page.getByTestId("qa-status")).toHaveAttribute("data-status", "authenticated");
  await expect(page.getByTestId("qa-identity")).toHaveText(member.login);
});

test("@live-passkey step-up registers another Passkey and last removal requires email recovery", async ({
  page,
  request,
  context,
}) => {
  const member = account("primary");
  await openQa(page);
  await otpLogin(page, request, member, true);
  await registerPasskey(page);
  await logout(page);
  await passkeyLogin(page);
  await expectSessionWithoutOTP(await sessionCookie(context));

  await page.getByTestId("qa-revoke").click();
  await expect(page.getByTestId("qa-message")).toHaveAttribute(
    "data-code",
    "recovery_otp_required",
  );
  expect(dbScalar("SELECT count(*) FROM passkey_credentials WHERE revoked_at IS NULL")).toBe("1");

  const current = (await context.credentials.get({ rpId: "localhost" }))[0];
  if (!current) throw new Error("Missing registered virtual credential");
  const verified = page.waitForResponse(
    (response) => response.url().endsWith("/step-up/verify") && response.status() === 204,
  );
  // Remove the credential only from the virtual device after step-up, simulating enrollment on a fresh authenticator.
  // 增强认证后仅从虚拟设备移除认证凭据，模拟使用新认证器注册。
  await page.route("**/passkeys/registration/options", async (route) => {
    const response = await route.fetch();
    if (response.status() === 200) await context.credentials.delete(current.id);
    await route.fulfill({ response });
  });
  await registerPasskey(page, 2);
  await verified;
  await page.unroute("**/passkeys/registration/options");
  await expectSessionWithoutOTP(await sessionCookie(context));
  expect(dbScalar("SELECT count(*) FROM passkey_credentials WHERE revoked_at IS NULL")).toBe("2");
});

test("@live-passkey revocation blocks sign-in and preserves OTP recovery", async ({
  page,
  request,
  context,
}) => {
  const member = account("primary");
  await openQa(page);
  await otpLogin(page, request, member, true);
  await registerPasskey(page);
  await logout(page);
  await passkeyLogin(page);
  await logout(page);

  await otpLogin(page, request, member);
  await page.getByTestId("qa-revoke").click();
  await expect(page.getByTestId("qa-message")).toHaveAttribute("data-tone", "success");
  await expect(page.getByTestId("qa-empty")).toBeVisible();
  expect(dbScalar("SELECT count(*) FROM passkey_credentials")).toBe("1");
  expect(dbScalar("SELECT revoked_at IS NOT NULL FROM passkey_credentials")).toBe("t");
  expect(dbScalar("SELECT octet_length(credential_id) > 0 FROM passkey_credentials")).toBe("t");

  await logout(page);
  expect(await sessionCookie(context)).toBe("");
  await page.getByTestId("qa-login").click();
  await expect(page.getByTestId("qa-message")).toHaveAttribute(
    "data-code",
    "invalid_or_expired_authentication",
  );
  await expect(page.getByTestId("qa-status")).toHaveAttribute("data-status", "guest");
  expect(await sessionCookie(context)).toBe("");

  await otpLogin(page, request, member);
  await expect(page.getByTestId("qa-status")).toHaveAttribute("data-status", "authenticated");
});
