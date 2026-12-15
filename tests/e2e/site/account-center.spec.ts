import { expect, test } from "@playwright/test";
import {
  accountNavigation,
  alternate,
  bio,
  center,
  installAccountFixture,
  loginName,
  member,
  name,
  openAccount,
  openTwoEditors,
  organizationLink,
  profileLink,
  returnFocus,
  save,
  sectionsButton,
  securityLink,
} from "../support/account-center";

test("account center renders member departments in a narrow dark viewport and protects the draft", async ({
  page,
  context,
}) => {
  await installAccountFixture(context);
  await page.setViewportSize({ width: 375, height: 812 });
  await page.emulateMedia({ colorScheme: "dark" });
  await openAccount(page);
  await expect(page.getByTestId("account-identity")).toContainText("Portal Member");
  await sectionsButton(page).click();
  await organizationLink(page).focus();
  await page.keyboard.press("Enter");
  const panel = page.getByTestId("account-membership");
  await expect(panel).toContainText(/硬件组|Hardware/);
  await expect(panel).toContainText(/网络组|Networks/);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(
    true,
  );

  await sectionsButton(page).click();
  await profileLink(page).click();
  await bio(page).fill("Unsaved draft");
  await sectionsButton(page).click();
  await organizationLink(page).click();
  const dialog = page.getByRole("alertdialog");
  await expect(dialog).toBeVisible();
  await dialog.getByRole("button", { name: /继续编辑|Keep editing/ }).click();
  await expect(bio(page)).toHaveValue("Unsaved draft");
});

test("the floating sidebar stays in place while the page and footer scroll beside it", async ({
  page,
  context,
}) => {
  await installAccountFixture(context);
  await page.setViewportSize({ width: 1280, height: 640 });
  await openAccount(page);
  const sidebar = page.locator(".workspace-sidebar");
  const profile = profileLink(page);
  const initialLink = await profile.boundingBox();
  const initialPanel = await sidebar.boundingBox();
  if (!initialLink || !initialPanel)
    throw new Error("The sidebar and profile link must be visible");
  for (const top of [90, "bottom"] as const) {
    await page.evaluate((y) => {
      const { promise, resolve } = Promise.withResolvers<void>();
      window.scrollTo({
        top: y === "bottom" ? document.documentElement.scrollHeight : y,
        behavior: "instant",
      });
      requestAnimationFrame(() => requestAnimationFrame(() => resolve()));
      return promise;
    }, top);
    const header = await page.locator(".site-header").boundingBox();
    const panel = await sidebar.boundingBox();
    const link = await profile.boundingBox();
    if (!header || !panel || !link) throw new Error("The workspace frame must be visible");
    expect(header.x).toBeGreaterThan(0);
    expect(panel.x).toBeGreaterThan(0);
    expect(panel.y).toBeGreaterThan(header.y + header.height);
    expect(panel.y + panel.height).toBeLessThan(640);
    expect(panel).toEqual(initialPanel);
    expect(link).toEqual(initialLink);
  }
  const footer = page.getByRole("contentinfo");
  await expect(footer).toBeInViewport();
  const bounds = await footer.boundingBox();
  if (!bounds) throw new Error("The footer must be visible");
  expect(bounds.x).toBeGreaterThanOrEqual(initialPanel.x + initialPanel.width);
  await profile.click();
  await expect(bio(page)).toBeInViewport();
});

test("account center keeps sections reachable with a collapsed sidebar and browser history", async ({
  page,
  context,
}) => {
  await installAccountFixture(context);
  await page.emulateMedia({ colorScheme: "light" });
  await openAccount(page);
  const overview = page.getByTestId("account-overview");
  await expect(overview).toContainText(/硬件组|Hardware/);
  await expect(page.getByTestId("account-passkey-status")).toContainText("1");
  await expect(overview).not.toContainText("Private credential label");
  await page.getByRole("button", { name: /收起侧栏|Collapse sidebar/ }).click();
  await securityLink(page).click();
  await expect(page.getByTestId("account-security")).toBeVisible();
  await page.goBack();
  await expect(overview).toBeVisible();
  await expect(
    accountNavigation(page).getByRole("link", { name: /概览|Overview/ }),
  ).toHaveAttribute("aria-current", "page");
  await profileLink(page).click();
  await expect(bio(page)).toBeVisible();
  await page.reload();
  await expect(bio(page)).toBeVisible();
});

test("overview updates when a Passkey is revoked in another tab", async ({ page, context }) => {
  await installAccountFixture(context);
  await openAccount(page);
  const status = page.getByTestId("account-passkey-status");
  await expect(status).toContainText("1");
  const peer = await context.newPage();
  await openAccount(peer);
  await securityLink(peer).click();
  const revoke = peer.getByTestId("qa-revoke");
  await expect(revoke).toBeEnabled();
  await revoke.click();
  await expect(peer.getByTestId("qa-empty")).toBeVisible();
  await expect(status).toHaveAttribute("data-state", "ready");
  await expect(status).toContainText("0");
});

test("overview refreshes the Passkey count when the tab returns to the foreground", async ({
  page,
  context,
}) => {
  const fixture = await installAccountFixture(context);
  await openAccount(page);
  const status = page.getByTestId("account-passkey-status");
  await expect(status).toContainText("1");
  fixture.credentialPresent = false;
  await returnFocus(page);
  await expect(status).toContainText("0");
});

test("security explains disabled Passkey management and keeps session controls available", async ({
  page,
  context,
}) => {
  const fixture = await installAccountFixture(context);
  if (fixture.account) fixture.account.account.authentication_method = "email_otp";
  await context.route("**/api/v1/auth/passkeys/capabilities", (route) =>
    route.fulfill({ json: { authentication: false, management: false } }),
  );
  await openAccount(page);
  const disabled = /本站未启用通行密钥管理|Passkey management is disabled/;
  await expect(page.getByTestId("account-passkey-status")).toContainText(disabled);
  await securityLink(page).click();
  await expect(page.getByRole("heading", { name: /^(账号安全|Security)$/ })).toHaveCount(1);
  const panel = page.getByTestId("account-security");
  await expect(panel).toContainText(disabled);
  await expect(panel.getByTestId("qa-status")).toContainText(/邮件验证码|Email verification code/);
  await expect(panel.getByTestId("qa-logout")).toBeEnabled();
  await expect(panel.getByTestId("qa-register")).toHaveCount(0);
  await expect(panel.getByTestId("qa-empty")).toHaveCount(0);
});

test("security retries a failed capability check before showing an empty inventory", async ({
  page,
  context,
}) => {
  await installAccountFixture(context);
  await context.route(
    "**/api/v1/auth/passkeys/capabilities",
    (route) => route.fulfill({ status: 503, json: { error: { code: "service_unavailable" } } }),
    { times: 1 },
  );
  await context.route("**/api/v1/auth/passkeys", (route) =>
    route.fulfill({ json: { credentials: [] } }),
  );
  await page.goto("/account?section=security");
  const panel = page.getByTestId("account-security");
  await expect(panel).toContainText(/暂时无法确认|Could not check/);
  await expect(panel.getByTestId("qa-register")).toHaveCount(0);
  await panel.getByRole("button", { name: /重试|Try again/ }).click();
  await expect(panel.getByTestId("qa-empty")).toBeVisible();
  await expect(panel.getByTestId("qa-register")).toBeEnabled();
});

test("unavailable credential inventory stays distinct from an empty list", async ({
  page,
  context,
}) => {
  const fixture = await installAccountFixture(context);
  fixture.credentialDown = true;
  await openAccount(page);
  const status = page.getByTestId("account-passkey-status");
  await expect(status).toHaveAttribute("data-state", "unavailable");
  await expect(status).not.toContainText("0");
});

test("leaving a section cancels its pending Passkey inventory safely", async ({
  page,
  context,
}) => {
  await installAccountFixture(context);
  const started = Promise.withResolvers<void>();
  const release = Promise.withResolvers<void>();
  const errors: string[] = [];
  let cancelled = false;
  page.on("pageerror", (error) => errors.push(error.message));
  page.on("requestfailed", (request) => {
    if (new URL(request.url()).pathname === "/api/v1/auth/passkeys") cancelled = true;
  });
  await page.route("**/api/v1/auth/passkeys", async (route) => {
    started.resolve();
    await release.promise;
    await route.fulfill({ json: { credentials: [] } }).catch(() => undefined);
  });
  try {
    await openAccount(page);
    await started.promise;
    await profileLink(page).click();
    await expect(bio(page)).toBeVisible();
    await expect.poll(() => cancelled).toBe(true);
    expect(errors).toEqual([]);
  } finally {
    release.resolve();
  }
});

test("account center keeps an authentication outage distinct from a signed-out account", async ({
  page,
  context,
}) => {
  const fixture = await installAccountFixture(context);
  fixture.sessionDown = true;
  await page.goto("/account");
  await expect(center(page)).toHaveAttribute("data-status", "unavailable");
  await expect(page).toHaveURL(/\/account$/);
  await expect(page.getByTestId("account-overview")).toHaveCount(0);
  expect(fixture.reads).toBe(0);
});

for (const field of ["bio", "avatar"] as const) {
  test(`peer tab refreshes after a ${field}-only save without refocusing`, async ({
    page,
    context,
  }) => {
    const fixture = await installAccountFixture(context);
    const peer = await openTwoEditors(context, page);
    if (field === "bio") {
      await bio(page).fill("Updated biography across tabs");
    } else {
      await page
        .getByTestId("profile-avatar-style")
        .getByRole("radio", { name: /松绿|Forest/ })
        .click();
    }
    await save(page).click();
    await expect(page.getByTestId("profile-notice")).toHaveAttribute("data-code", "saved");
    if (field === "bio") {
      await expect(bio(peer)).toHaveValue("Updated biography across tabs");
    } else {
      await expect(
        peer.getByTestId("account-profile").locator("[data-avatar-style]"),
      ).toHaveAttribute("data-avatar-style", "forest");
    }
    expect(fixture.writes).toHaveLength(1);
    expect(fixture.writes[0]?.version).toBe(1);
    expect(fixture.account?.profile.display_name).toBe(member.profile.display_name);
  });
}

test("tabs editing different fields cannot silently overwrite either draft", async ({
  page,
  context,
}) => {
  const fixture = await installAccountFixture(context);
  const peer = await openTwoEditors(context, page);
  await bio(page).fill("Shared server update");
  await name(peer).fill("Different local display name");
  await save(page).click();
  await expect(page.getByTestId("profile-notice")).toHaveAttribute("data-code", "saved");
  await expect(peer.getByTestId("profile-conflict")).toBeVisible();
  await expect(name(peer)).toHaveValue("Different local display name");
  await expect(save(peer)).toBeDisabled();
  expect(fixture.writes).toHaveLength(1);
  expect(fixture.account?.profile.bio).toBe("Shared server update");

  await peer.getByTestId("profile-conflict-keep").click();
  await expect(name(peer)).toHaveValue("Different local display name");
  await expect(bio(peer)).toHaveValue("Shared server update");
  await expect(peer.getByTestId("profile-conflict")).toHaveCount(0);
  expect(fixture.writes).toHaveLength(1);
  await save(peer).click();
  await expect(peer.getByTestId("profile-notice")).toHaveAttribute("data-code", "saved");
  expect(fixture.account?.profile.display_name).toBe("Different local display name");
  expect(fixture.account?.profile.bio).toBe("Shared server update");
});

test("tabs editing the same field keep the second draft until the user resolves it", async ({
  page,
  context,
}) => {
  const fixture = await installAccountFixture(context);
  const peer = await openTwoEditors(context, page);
  await bio(page).fill("First response");
  await bio(peer).fill("Second draft");
  await save(page).click();
  await expect(peer.getByTestId("profile-conflict")).toBeVisible();
  await expect(bio(peer)).toHaveValue("Second draft");
  expect(fixture.writes).toHaveLength(1);

  await peer.getByTestId("profile-conflict-keep").click();
  await expect(bio(peer)).toHaveValue("Second draft");
  expect(fixture.writes).toHaveLength(1);
  await save(peer).click();
  await expect(peer.getByTestId("profile-notice")).toHaveAttribute("data-code", "saved");
  expect(fixture.writes.map((input) => input.version)).toEqual([1, 2]);
  expect(fixture.account?.profile.bio).toBe("Second draft");
});

test("explicit retry reloads the latest profile after an account service failure", async ({
  page,
  context,
}) => {
  const fixture = await installAccountFixture(context);
  await openAccount(page);
  fixture.profileDown = true;
  await returnFocus(page);
  await expect(page.getByTestId("account-retry")).toBeVisible();
  const failedReads = fixture.reads;
  fixture.profileDown = false;
  fixture.account = {
    ...member,
    profile: { ...member.profile, bio: "Recovered biography", version: 2 },
  };
  await page.getByTestId("account-retry").click();
  await profileLink(page).click();
  await expect(bio(page)).toHaveValue("Recovered biography");
  expect(fixture.reads).toBeGreaterThan(failedReads);
});

test("refocus refreshes department assignment from the server", async ({ page, context }) => {
  const fixture = await installAccountFixture(context);
  await openAccount(page);
  await organizationLink(page).click();
  const panel = page.getByTestId("account-membership");
  await expect(panel).toContainText(/硬件组|Hardware/);
  if (!fixture.account?.membership) throw new Error("Fixture membership is required");
  fixture.account.membership.departments = [
    { slug: "ai", name_zh: "AI 组", name_en: "Artificial Intelligence" },
  ];
  await returnFocus(page);
  await expect(panel).toContainText(/AI 组|Artificial Intelligence/);
  await expect(panel).not.toContainText(/硬件组|Hardware/);
});

test("logout in another tab clears private account UI and editing draft", async ({
  page,
  context,
}) => {
  const fixture = await installAccountFixture(context);
  const peer = await openTwoEditors(context, page);
  await bio(page).fill("Private unsaved draft");
  await securityLink(peer).click();
  await peer.getByTestId("qa-logout").click();

  await expect(center(page)).toHaveAttribute("data-status", "guest");
  await expect(bio(page)).toHaveCount(0);
  expect(fixture.account).toBeNull();
  fixture.account = structuredClone(member);
  await returnFocus(page);
  await expect(center(page)).toHaveAttribute("data-status", "ready");
  await profileLink(page).click();
  await expect(bio(page)).toHaveValue(member.profile.bio);
});

test("late profile data for a prior account cannot replace the new account", async ({
  page,
  context,
}) => {
  const fixture = await installAccountFixture(context);
  await openAccount(page);
  const started = Promise.withResolvers<void>();
  const release = Promise.withResolvers<void>();
  const sent = Promise.withResolvers<void>();
  fixture.holdNextRead = { started: started.resolve, release: release.promise, sent: sent.resolve };
  await returnFocus(page);
  await expect.poll(() => fixture.holdNextRead).toBeUndefined();
  await started.promise;
  fixture.account = structuredClone(alternate);
  try {
    await returnFocus(page);
    await expect(page.getByTestId("account-identity")).toContainText("Alternate Member");
  } finally {
    release.resolve();
  }
  await sent.promise;
  await expect(page.getByTestId("account-identity")).not.toContainText("Portal Member");
});

test("server-rendered account HTML never includes client profile data and is private", async ({
  page,
  context,
}) => {
  await installAccountFixture(context);
  await openAccount(page);
  const response = await context.request.get("/account");
  expect(response.ok()).toBe(true);
  expect(response.headers()["cache-control"]).toMatch(/private.*no-store/);
  const html = await response.text();
  expect(html).not.toContain(member.profile.bio);
  expect(html).not.toContain(member.profile.email);
  expect(html).not.toContain(loginName);
});

test("a stale backend response refreshes server data while preserving the draft", async ({
  page,
  context,
}) => {
  const fixture = await installAccountFixture(context);
  await openAccount(page);
  await profileLink(page).click();
  await bio(page).fill("Draft after stale response");
  fixture.account = {
    ...member,
    profile: { ...member.profile, bio: "Changed outside this browser", version: 2 },
  };
  const conflict = page.waitForResponse(
    (response) => response.url().endsWith("/api/v1/account/profile") && response.status() === 409,
  );
  await save(page).click();
  await conflict;
  await expect(page.getByTestId("profile-conflict")).toBeVisible();
  await expect(bio(page)).toHaveValue("Draft after stale response");
  expect(fixture.writes.map((input) => input.version)).toEqual([1]);
  await page.getByTestId("profile-conflict-discard").click();
  await expect(bio(page)).toHaveValue("Changed outside this browser");
});

test("a lost save response is reconciled without issuing a duplicate update", async ({
  page,
  context,
}) => {
  const fixture = await installAccountFixture(context);
  await openAccount(page);
  await profileLink(page).click();
  await bio(page).fill("Commit without response");
  fixture.loseSaveResponse = true;
  await save(page).click();
  await expect(page.getByTestId("profile-notice")).toHaveAttribute("data-code", "saved");
  await expect(bio(page)).toHaveValue("Commit without response");
  await expect(save(page)).toBeDisabled();
  expect(fixture.writes.map((input) => input.version)).toEqual([1]);
  expect(fixture.account?.profile.version).toBe(2);
});
