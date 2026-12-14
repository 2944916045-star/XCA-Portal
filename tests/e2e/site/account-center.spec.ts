import { expect, test } from "@playwright/test";
import {
  alternate,
  bio,
  center,
  installAccountFixture,
  loginName,
  member,
  name,
  openAccount,
  openTwoEditors,
  organizationTab,
  profileTab,
  returnFocus,
  save,
} from "../support/account-center";

test("account center renders member departments in a narrow dark viewport and protects the draft", async ({
  page,
  context,
}) => {
  await installAccountFixture(context);
  await page.setViewportSize({ width: 375, height: 812 });
  await page.emulateMedia({ colorScheme: "dark" });
  await openAccount(page);
  await expect(page.getByTestId("account-overview")).toContainText("Portal Member");
  const shortcut = page.getByTestId("account-open-organization");
  await shortcut.focus();
  await page.keyboard.press("Enter");
  const panel = page.getByTestId("account-membership");
  await expect(panel).toContainText(/硬件组|Hardware/);
  await expect(panel).toContainText(/网络组|Networks/);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(
    true,
  );

  await profileTab(page).click();
  await bio(page).fill("Unsaved draft");
  await organizationTab(page).click();
  const dialog = page.getByRole("alertdialog");
  await expect(dialog).toBeVisible();
  await dialog.getByRole("button", { name: /继续编辑|Keep editing/ }).click();
  await expect(bio(page)).toHaveValue("Unsaved draft");
});

test("account center shows safety summary and provides shortcuts in the light theme", async ({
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
  await page.getByTestId("account-open-security").click();
  await expect(page.getByTestId("account-security")).toBeVisible();
  await page.getByRole("tab", { name: /概览|Overview/ }).click();
  await page.getByTestId("account-open-profile").click();
  await expect(bio(page)).toBeVisible();
});

test("overview updates when a Passkey is revoked in another tab", async ({ page, context }) => {
  await installAccountFixture(context);
  await openAccount(page);
  const status = page.getByTestId("account-passkey-status");
  await expect(status).toContainText("1");
  const peer = await context.newPage();
  await openAccount(peer);
  await peer.getByTestId("account-open-security").click();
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
    await page.getByTestId("account-open-profile").click();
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
  await profileTab(page).click();
  await expect(bio(page)).toHaveValue("Recovered biography");
  expect(fixture.reads).toBeGreaterThan(failedReads);
});

test("refocus refreshes department assignment from the server", async ({ page, context }) => {
  const fixture = await installAccountFixture(context);
  await openAccount(page);
  await organizationTab(page).click();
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
  await peer.getByRole("tab", { name: /账号安全|Security/ }).click();
  await peer.getByTestId("qa-logout").click();

  await expect(center(page)).toHaveAttribute("data-status", "guest");
  await expect(bio(page)).toHaveCount(0);
  expect(fixture.account).toBeNull();
  fixture.account = structuredClone(member);
  await returnFocus(page);
  await expect(center(page)).toHaveAttribute("data-status", "ready");
  await profileTab(page).click();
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
    await expect(page.getByTestId("account-overview")).toContainText("Alternate Member");
  } finally {
    release.resolve();
  }
  await sent.promise;
  await expect(page.getByTestId("account-overview")).not.toContainText("Portal Member");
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
  expect(await response.text()).not.toContain(member.profile.bio);
  expect(await response.text()).not.toContain(loginName);
});

test("a stale backend response refreshes server data while preserving the draft", async ({
  page,
  context,
}) => {
  const fixture = await installAccountFixture(context);
  await openAccount(page);
  await profileTab(page).click();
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
  await profileTab(page).click();
  await bio(page).fill("Commit without response");
  fixture.loseSaveResponse = true;
  await save(page).click();
  await expect(page.getByTestId("profile-notice")).toHaveAttribute("data-code", "saved");
  await expect(bio(page)).toHaveValue("Commit without response");
  await expect(save(page)).toBeDisabled();
  expect(fixture.writes.map((input) => input.version)).toEqual([1]);
  expect(fixture.account?.profile.version).toBe(2);
});
