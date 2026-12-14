import { expect, test } from "@playwright/test";
import {
  account,
  dbScalar,
  installVirtualAuthenticator,
  logout,
  openQa,
  otpLogin,
  passkeyLogin,
  registerPasskey,
  resetPasskeyState,
} from "./support";

test.beforeEach(async ({ context }) => {
  resetPasskeyState();
  await installVirtualAuthenticator(context);
});

test("@live-passkey two tabs converge after OTP, Passkey sign-in and logout", async ({
  context,
  page,
  request,
}) => {
  const member = account("primary");
  const peer = await context.newPage();
  await openQa(page);
  await openQa(peer);

  await otpLogin(page, request, member, true);
  await expect(peer.getByTestId("qa-status")).toHaveAttribute("data-status", "authenticated");
  await expect(peer.getByTestId("qa-identity")).toHaveText(member.login);

  await registerPasskey(page);
  await logout(page);
  await expect(peer.getByTestId("qa-status")).toHaveAttribute("data-status", "guest");
  await expect(peer.getByTestId("qa-credential")).toHaveCount(0);

  await passkeyLogin(peer);
  await expect(page.getByTestId("qa-status")).toHaveAttribute("data-status", "authenticated");
  await expect(page.getByTestId("qa-identity")).toHaveText(member.login);

  await expect(page.getByTestId("qa-choose-email")).toHaveCount(0);
  await expect(peer.getByTestId("qa-login")).toHaveCount(0);
  await logout(page);
  await expect(peer.getByTestId("qa-status")).toHaveAttribute("data-status", "guest");
  await otpLogin(page, request, member);
  await page.getByTestId("qa-revoke").click();
  // The OTP step already set a success notice; wait for this revoke's own message so the
  // database assertions cannot run before its request commits.
  // OTP 步骤已经留下成功提示；等待本次撤销自己的消息，数据库断言才不会先于请求提交。
  await expect(page.getByTestId("qa-message")).toHaveText("凭据已撤销。");
  await expect(page.getByTestId("qa-empty")).toBeVisible();
  await expect(peer.getByTestId("qa-status")).toHaveAttribute("data-status", "authenticated");
  expect(dbScalar("SELECT count(*) FROM passkey_credentials WHERE revoked_at IS NOT NULL")).toBe(
    "1",
  );
  expect(dbScalar("SELECT count(*) FROM passkey_credentials WHERE revoked_at IS NULL")).toBe("0");
  await peer.getByTestId("qa-refresh").click();
  await expect(peer.getByTestId("qa-empty")).toBeVisible();

  await logout(peer);
  await expect(page.getByTestId("qa-status")).toHaveAttribute("data-status", "guest");
});
