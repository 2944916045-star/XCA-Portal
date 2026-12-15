import {
  type APIRequestContext,
  type BrowserContext,
  expect,
  type Page,
  test,
} from "@playwright/test";
import type { components } from "../../../backend/api/openapi.generated";
import { organizationLink, profileLink, securityLink } from "../support/account-center";
import {
  account,
  dbExec,
  dbScalar,
  installVirtualAuthenticator,
  registerPasskey,
  resetPasskeyState,
  terminalInvitationLogin,
} from "./support";

async function terminalPasskeySignIn(page: Page, login: string) {
  const command = page.locator("#xca-command-input");
  await expect(command).toHaveValue("login");
  await command.press("Enter");
  const methods = page.locator(".xca-terminal-menu [data-menu-item]");
  await expect(methods.first()).toContainText(/通行密钥|Passkey/);
  const signedIn = page.waitForResponse((response) =>
    response.url().endsWith("/api/v1/auth/passkeys/authentication/verify"),
  );
  await methods.first().click();
  expect((await signedIn).status()).toBe(200);
  await expect(page.locator(".xca-terminal-prompt").last()).toContainText(login);
}

type AccountCenter = components["schemas"]["AccountCenter"];

async function getAccount(request: APIRequestContext): Promise<AccountCenter> {
  const response = await request.get("/api/v1/account/me");
  expect(response.ok()).toBe(true);
  expect(response.headers()["cache-control"]).toBe("no-store");
  return response.json();
}

async function openAccount(page: Page) {
  await page.goto("/account");
  await expect(page.getByTestId("account-center")).toHaveAttribute("data-status", "ready");
  await expect(page.getByTestId("account-overview")).toBeVisible();
}

async function editProfileAndVerifyPeer(
  page: Page,
  context: BrowserContext,
  marker: string,
  email: string,
) {
  await openAccount(page);
  const peer = await context.newPage();
  try {
    await openAccount(peer);
    const peerName = peer.getByTestId("account-identity").getByRole("heading");
    await expect(peerName).not.toHaveText(marker);
    await expect(peer.getByTestId("account-admin-entry")).toHaveCount(0);
    await profileLink(page).click();
    await expect(page.getByTestId("profile-email")).toHaveValue(email);
    await page.getByTestId("profile-display-name").fill(marker);
    await page.getByTestId("profile-bio").fill("Saved against the isolated Go service.");
    await expect(page.getByTestId("profile-current-send")).toHaveCount(0);
    const saved = page.waitForResponse(
      (response) =>
        response.url().endsWith("/api/v1/account/profile") &&
        response.request().method() === "PUT" &&
        response.ok(),
    );
    await page.getByTestId("profile-save").click();
    await saved;
    await expect(page.getByTestId("profile-notice")).toHaveAttribute("data-code", "saved");
    await expect(peerName).toHaveText(marker);
  } finally {
    await peer.close();
  }
}

async function verifyProfilePrivacy(page: Page, request: APIRequestContext, marker: string) {
  const ssr = await request.get("/account");
  expect(ssr.headers()["cache-control"]).toMatch(/no-store/);
  expect(await ssr.text()).not.toContain(marker);
  await page.reload();
  await expect(page.getByTestId("account-center")).toHaveAttribute("data-status", "ready");
  await expect(page.getByTestId("profile-display-name")).toHaveValue(marker);
  await organizationLink(page).click();
  await expect(page.getByTestId("account-membership")).toBeVisible();
}

test("@live-passkey account center edits a real profile and reuses Passkey enrollment", async ({
  page,
  context,
  request,
}) => {
  resetPasskeyState();
  await installVirtualAuthenticator(context);
  const target = account("third");
  const marker = "D2 browser profile 0463";
  const initial = await context.request.get("/api/v1/account/me");
  expect(initial.status()).toBe(401);
  expect(initial.headers()["cache-control"]).toBe("no-store");
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.goto("/account");
  await page.getByTestId("account-terminal-login").click();
  await expect(page).toHaveURL(/\/#xca-terminal$/);
  await terminalInvitationLogin(page, request, target);

  const before = await getAccount(context.request);
  expect(before.account.login_name).toBe(target.login);
  expect(before.account.authentication_method).toBe("email_otp");
  expect(before.membership).toBeNull();

  try {
    await editProfileAndVerifyPeer(page, context, marker, target.email);
    await verifyProfilePrivacy(page, context.request, marker);
    expect(
      dbScalar(`SELECT count(*) FROM memberships WHERE user_id = '${before.account.id}'`),
    ).toBe("0");

    await securityLink(page).click();
    await expect(page.getByTestId("account-security")).toBeVisible();
    await registerPasskey(page);
    await page.getByTestId("qa-logout").click();
    await expect(page.getByTestId("account-center")).toHaveAttribute("data-status", "guest");
    await page.getByTestId("account-terminal-login").click();
    await terminalPasskeySignIn(page, target.login);
    expect((await getAccount(context.request)).account.authentication_method).toBe("passkey");
  } finally {
    try {
      const current = await getAccount(context.request);
      const restored = await context.request.put("/api/v1/account/profile", {
        headers: { Origin: new URL(page.url()).origin },
        data: {
          display_name: before.profile.display_name,
          bio: before.profile.bio,
          avatar_style: before.profile.avatar_style,
          college: before.profile.college,
          major: before.profile.major,
          class_name: before.profile.class_name,
          version: current.profile.version,
        },
      });
      expect(restored.ok()).toBe(true);
      dbExec(`DELETE FROM account_profiles WHERE user_id = '${before.account.id}'`);
    } finally {
      resetPasskeyState();
    }
  }
});
