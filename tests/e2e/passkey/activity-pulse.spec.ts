import { type APIRequestContext, type Browser, expect, type Page, test } from "@playwright/test";
import { startAdmin } from "./admin-session";
import {
  account,
  dbExec,
  dbScalar,
  installVirtualAuthenticator,
  openQa,
  otpLogin,
  registerPasskey,
} from "./support";

async function setRotation(page: Page, seconds: number) {
  await page.getByTestId("pulse-rotation-edit").click();
  const dialog = page.getByRole("dialog");
  await dialog.getByTestId("pulse-rotation-seconds").fill(String(seconds));
  await dialog.getByTestId("pulse-rotation-save").click();
  await expect(dialog).toBeHidden();
  await expect(page.getByTestId("pulse-rotation-summary")).toContainText(`every ${seconds}s`);
}

async function createAndOpenPulse(page: Page, slug: string, title: string) {
  await page.goto("/admin/activities");
  await expect(page.getByTestId("admin-activities-screen")).toBeVisible();
  await page.getByTestId("admin-act-create").click();
  await page.getByTestId("admin-act-slug").fill(slug);
  await page.getByTestId("admin-act-title").fill(title);
  await page.getByTestId("admin-act-save").click();
  await expect(page.getByTestId("admin-activity-detail")).toContainText(title);
  await page.getByTestId("admin-act-publish").click();
  await expect(page.getByTestId("admin-activity-detail")).toContainText("Published");

  await page.goto(`/activities/${slug}/console`);
  await expect(page.getByTestId("pulse-console")).toBeVisible();
  await setRotation(page, 8);
  await page.reload();
  await expect(page.getByTestId("pulse-rotation-summary")).toContainText("every 8s");
  await page.getByTestId("pulse-open-btn").click();
  await expect(page.getByTestId("console-manual-code")).toBeVisible();
  const manualCode = (await page.getByTestId("console-manual-code").textContent())?.trim() ?? "";
  expect(manualCode).toMatch(/^[2-9A-HJ-NP-Z]{3}-[2-9A-HJ-NP-Z]{3}$/);

  await page.getByRole("button", { name: "Generate Read-only Projection Link" }).click();
  const projLink = (await page.getByTestId("projection-share-link").textContent())?.trim() ?? "";
  expect(projLink).toContain(`/activities/${slug}/pulse#display=`);
  return { manualCode, projLink };
}

async function runMemberJourney(
  browser: Browser,
  request: APIRequestContext,
  origin: string,
  title: string,
  projPage: Page,
) {
  const memberCtx = await browser.newContext({ baseURL: origin });
  await memberCtx.addCookies([{ name: "xca-locale", value: "en", url: origin }]);
  await installVirtualAuthenticator(memberCtx);
  const memberPage = await memberCtx.newPage();
  await openQa(memberPage);
  await otpLogin(memberPage, request, account("primary"), true);
  await registerPasskey(memberPage);
  const memberId = dbScalar(`SELECT id FROM users WHERE login_name='${account("primary").login}'`);
  dbExec(
    `INSERT INTO memberships(user_id,status,joined_at) VALUES('${memberId}','active',now()) ON CONFLICT(user_id) DO UPDATE SET status='active'`,
  );

  await memberPage.goto("/activities");
  await expect(memberPage.getByTestId("activity-center")).toContainText(title);
  await memberPage.getByRole("link", { name: title }).first().click();
  await expect(memberPage.getByTestId("activity-detail")).toContainText(title);
  await memberPage.getByTestId("activity-register-btn").click();
  await expect(memberPage.getByTestId("activity-cancel-reg-btn")).toBeVisible();

  await memberPage.getByTestId("activity-enter-pulse").click();
  const freshCode =
    (await projPage.getByTestId("projection-manual-code").textContent())?.trim() ?? "";
  expect(freshCode).toMatch(/^[2-9A-HJ-NP-Z]{3}-[2-9A-HJ-NP-Z]{3}$/);
  await memberPage.getByTestId("pulse-code-input").fill(freshCode);
  await memberPage.getByTestId("pulse-verify-code-btn").click();
  await expect(memberPage.getByTestId("pulse-confirm-passkey-btn")).toBeVisible();
  await memberPage.getByTestId("pulse-confirm-passkey-btn").click();
  await expect(memberPage.getByTestId("pulse-checkin-success")).toBeVisible();
  await expect(memberPage.getByTestId("activity-pass-card")).toContainText("Code + Passkey");

  await memberPage.goto("/account?section=activities");
  await expect(memberPage.getByTestId("account-activity-passport")).toContainText(title);
  await memberPage.getByTestId("passport-open-pass-btn").first().click();
  await expect(memberPage.getByTestId("activity-pass-card")).toContainText(title);
  await memberCtx.close();
}

test("@live-passkey activity lifecycle, registration, XCA Pulse QR/code/Passkey check-in, projection, pass and export", async ({
  page,
  context,
  browser,
  request,
}) => {
  const { finish } = await startAdmin(page, context, request, "activity_admin");
  const slug = `pulse-e2e-${Date.now().toString(36)}`;
  const title = `Pulse E2E Workshop ${slug}`;

  try {
    const origin = new URL(page.url()).origin;
    await context.addCookies([{ name: "xca-locale", value: "en", url: origin }]);
    const { manualCode, projLink } = await createAndOpenPulse(page, slug, title);

    const projContext = await browser.newContext({ baseURL: origin });
    await projContext.addCookies([{ name: "xca-locale", value: "en", url: origin }]);
    const projPage = await projContext.newPage();
    await projPage.goto(projLink);
    await expect(projPage.getByTestId("pulse-projection")).toBeVisible();
    await expect(projPage.getByTestId("pulse-qr-svg")).toBeVisible();
    await expect(projPage.getByTestId("projection-manual-code")).toHaveText(manualCode);
    expect(new URL(projPage.url()).hash).toBe("");

    await setRotation(page, 37);
    const rotation = page.getByTestId("pulse-rotation-summary");
    await expect(rotation).toContainText("Current session: every 8s");
    await expect(rotation).toContainText("Next session: every 37s");
    await runMemberJourney(browser, request, origin, title, projPage);
    await expect(projPage.getByTestId("projection-checked-count")).toHaveText("1", {
      timeout: 15_000,
    });

    await expect(projPage.getByTestId("projection-manual-code")).not.toHaveText(manualCode, {
      timeout: 20_000,
    });
    const rotated = (await projPage.getByTestId("projection-manual-code").textContent())?.trim();
    expect(rotated).toMatch(/^[2-9A-HJ-NP-Z]{3}-[2-9A-HJ-NP-Z]{3}$/);
    await expect(page.getByTestId("console-manual-code")).toHaveText(rotated ?? "");
    await page.getByTestId("pulse-pause-btn").click();
    await page.getByTestId("pulse-resume-btn").click();
    await expect(page.getByTestId("pulse-pause-btn")).toBeVisible();
    await expect(rotation).toContainText("Current session: every 8s");
    await page.getByTestId("pulse-close-btn").click();
    await page.getByTestId("pulse-open-btn").click();
    await expect(rotation).toHaveText("Current session: every 37s");

    // Revoking projection token immediately stops the shared projector screen with a clear revoked notice.
    // 撤销投影令牌后，使用原投影链接再次访问必须收到已撤销提示。
    await page.getByRole("button", { name: "Revoke Projection Link" }).click();
    await projPage.goto("about:blank");
    await projPage.goto(projLink);
    await expect(projPage.getByTestId("projection-terminal-notice")).toContainText("revoked");

    const actId = dbScalar(`SELECT id FROM activities WHERE slug='${slug}'`);
    const csvResp = await page.request.get(
      `/api/v1/admin/activities/${actId}/export?kind=attendance`,
    );
    expect(csvResp.status()).toBe(200);
    expect(csvResp.headers()["content-disposition"]).toContain("attachment;");
    const csvText = await csvResp.text();
    expect(csvText).toContain("code_passkey");
    expect(csvText).not.toContain("@example.invalid");

    await projContext.close();
  } finally {
    finish();
  }
});
