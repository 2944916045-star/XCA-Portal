import { expect, test } from "@playwright/test";
import {
  alternate,
  installAccountFixture,
  member,
  openAccount,
  securityLink,
} from "../support/account-center";

const membershipPermissions = [
  "membership.read",
  "membership.status.manage",
  "department.assignment.manage",
  "invitation.read",
  "invitation.create",
  "invitation.revoke",
  "audit.membership.read",
];

const accessPermissions = [
  "rbac.catalog.read",
  "rbac.assignment.read",
  "rbac.assignment.grant",
  "rbac.assignment.revoke",
  "audit.rbac.read",
];
const activityPermissions = [
  "activity.manage",
  "activity.publish",
  "activity.registration.manage",
  "activity.attendance.manage",
  "activity.audit.read",
];

function roleSnapshot(complete: boolean) {
  const roles = complete
    ? ["access_admin", "membership_admin", "activity_admin"]
    : ["access_admin"];
  return {
    user_id: member.account.id,
    roles: roles.map((role) => ({ role, scope: { type: "global" } })),
    permissions: complete
      ? [...accessPermissions, ...membershipPermissions, ...activityPermissions]
      : accessPermissions,
  };
}

test("the account panel hides incomplete role-management grants and displays all three valid roles", async ({
  page,
  context,
}) => {
  await installAccountFixture(context);
  let complete = false;
  await context.route("**/api/v1/account/permissions", (route) =>
    route.fulfill({ json: roleSnapshot(complete) }),
  );
  await openAccount(page);
  const panel = page.getByTestId("account-permissions");
  await expect(panel.getByRole("status")).toHaveAttribute("data-state", "unavailable");
  await expect(page.getByTestId("account-admin-entry")).toHaveCount(0);
  complete = true;
  await panel.getByRole("button", { name: /重试|Try again/ }).click();
  await expect(panel.getByRole("listitem")).toHaveCount(3);
  await expect(panel).toContainText(/全局管理员|Global administrator/);
  await expect(panel).not.toContainText(/运营管理员|Operations administrator/);
  await expect(panel).toContainText(/角色管理员|Role administrator/);
  await expect(panel).toContainText(/内容管理员|Content administrator/);
  await expect(panel).toContainText(/活动管理员|Activity administrator/);
  await expect(page.getByTestId("account-admin-entry")).toHaveCount(1);
  await test.info().attach("global-permissions", {
    body: await panel.screenshot({ animations: "disabled" }),
    contentType: "image/png",
  });
  complete = false;
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await expect(panel.getByRole("status")).toHaveAttribute("data-state", "unavailable");
  await expect(page.getByTestId("account-admin-entry")).toHaveCount(0);
});

test("effective roles form one summary regardless of grant order, separate from membership", async ({
  page,
  context,
}) => {
  await installAccountFixture(context);
  await context.route("**/api/v1/account/permissions", (route) =>
    route.fulfill({
      json: {
        user_id: member.account.id,
        roles: ["membership_admin", "activity_admin"].map((role) => ({
          role,
          scope: { type: "global" },
        })),
        permissions: [...membershipPermissions, ...activityPermissions],
      },
    }),
  );
  await page.setViewportSize({ width: 375, height: 812 });
  await page.emulateMedia({ colorScheme: "dark" });
  await openAccount(page);
  const panel = page.getByTestId("account-permissions");
  await expect(page.getByTestId("account-identity")).toContainText("账号已启用");
  await expect(page.getByTestId("account-overview")).toContainText("在籍成员");
  await expect(panel).toContainText("运营管理员");
  await expect(panel).not.toContainText(/全局管理员|角色管理员/);
  await expect(panel.getByRole("listitem")).toHaveCount(2);
  expect(await panel.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
  await test.info().attach("operations-permissions", {
    body: await panel.screenshot({ animations: "disabled" }),
    contentType: "image/png",
  });
  await context.addCookies([{ name: "xca-locale", value: "en", url: page.url() }]);
  await page.reload();
  await expect(page.getByTestId("account-identity")).toContainText("Account enabled");
  await expect(panel).toContainText("Operations administrator");
  await expect(panel).toContainText("Includes 2 roles");
});

test("the role catalog explains grant bundles without treating them as extra assignments", async ({
  page,
  context,
}) => {
  await installAccountFixture(context);
  await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
  const permissions = roleSnapshot(true);
  await context.route("**/api/v1/account/permissions", (route) =>
    route.fulfill({ json: permissions }),
  );
  await context.route("**/api/v1/admin/overview", (route) =>
    route.fulfill({ json: { rbac: { total: 3, effective: 3, revoked: 0, recent: [] } } }),
  );
  const grants = {
    membership_admin: membershipPermissions,
    access_admin: accessPermissions,
    activity_admin: activityPermissions,
  };
  await context.route("**/api/v1/rbac/roles", (route) =>
    route.fulfill({
      json: {
        roles: Object.entries(grants).map(([role, permissions]) => ({
          role,
          permissions,
          scope: { type: "global" },
          web_delegable: role !== "access_admin",
          requires_active_member: true,
        })),
      },
    }),
  );
  await page.goto("/admin");
  const catalog = page.getByRole("region", { name: "角色目录" });
  await expect(catalog.getByRole("listitem")).toHaveCount(3);
  const combinations = catalog.getByRole("region", { name: "角色组合" });
  const operations = combinations.getByText("运营管理员", { exact: true }).locator("+ dd");
  await expect(operations).toContainText("活动管理员");
  await expect(operations).toContainText("内容管理员");
  await expect(operations).not.toContainText("角色管理员");
  await expect(combinations.getByText("全局管理员", { exact: true }).locator("+ dd")).toContainText(
    "角色管理员",
  );
  for (const width of [1440, 375]) {
    await page.setViewportSize({ width, height: 812 });
    expect(await catalog.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
    await test.info().attach(`role-catalog-${width}`, {
      body: await catalog.screenshot({ animations: "disabled" }),
      contentType: "image/png",
    });
  }
});

test("mobile role grants show only two individual roles and two bundles, with no OTP for global access", async ({
  page,
  context,
  baseURL,
}) => {
  if (!baseURL) throw new Error("Missing browser origin");
  await installAccountFixture(context);
  await context.addCookies([{ name: "xca-locale", value: "en", url: baseURL }]);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
  await context.route("**/api/v1/account/permissions", (route) =>
    route.fulfill({ json: roleSnapshot(true) }),
  );
  await context.route("**/api/v1/rbac/assignments?*", (route) =>
    route.fulfill({ json: { assignments: [], next_cursor: null } }),
  );
  await context.route("**/api/v1/rbac/candidates?*", (route) => {
    const query = new URL(route.request().url()).searchParams;
    expect(query.has("role")).not.toBe(query.has("bundle"));
    const login = query.get("bundle") ?? query.get("role");
    const candidate = {
      user_id: alternate.account.id,
      login_name: login,
      display_name: "Candidate",
    };
    return route.fulfill({ json: { candidates: [candidate], next_cursor: null } });
  });
  await page.goto("/admin/roles");
  const candidates = page.getByRole("region", { name: "Eligible members" });
  await expect(candidates).toContainText("membership_admin");
  await expect(page.getByRole("heading", { name: "Role catalog" })).toHaveCount(0);
  const selector = candidates.getByRole("combobox", { name: "Role or bundle" });
  for (const [label, preset] of [
    ["Operations administrator", "operations_admin"],
    ["Global administrator", "full_admin"],
  ] as const) {
    await selector.click();
    await expect(page.getByRole("option")).toHaveCount(4);
    await expect(page.getByRole("option", { name: "Content administrator" })).toBeVisible();
    await expect(page.getByRole("option", { name: "Activity administrator" })).toBeVisible();
    await expect(page.getByRole("option", { name: "Role administrator" })).toHaveCount(0);
    await page.getByRole("option", { name: label }).click();
    await expect(candidates).toContainText(preset);
    await candidates.getByRole("button", { name: "Grant role" }).click();
    const dialog = page.getByRole("dialog");
    await expect(dialog).toContainText(label);
    await expect(dialog).toContainText("Content administrator");
    await expect(dialog).toContainText("Activity administrator");
    if (preset === "full_admin") {
      await expect(dialog).toContainText("Role administrator");
      await expect(dialog).toContainText("requires a Passkey");
      await expect(dialog).not.toContainText("OTP");
      await expect(dialog.getByRole("radiogroup")).toHaveCount(0);
    } else {
      const otp = dialog.getByRole("radio", { name: "Use a recent email OTP" });
      await otp.press("Space");
      await expect(otp).toBeChecked();
    }
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
      true,
    );
    await dialog.getByRole("button", { name: "Cancel", exact: true }).click();
    await expect(dialog).toHaveCount(0);
  }
});

test("account center reloads effective roles after an invalidation event without showing private data in HTML", async ({
  page,
  context,
}) => {
  await installAccountFixture(context);
  let role = true;
  let status = 200;
  const data = () => ({
    user_id: member.account.id,
    roles: role ? [{ role: "membership_admin", scope: { type: "global" } }] : [],
    permissions: role ? membershipPermissions : [],
  });
  await context.route("**/api/v1/account/permissions", (route) =>
    route.fulfill({
      status,
      json:
        status === 200
          ? data()
          : { error: { code: status === 403 ? "permission_denied" : "service_unavailable" } },
    }),
  );
  const ssr = await page.request.get("/account");
  expect(ssr.headers()["cache-control"]).toContain("no-store");
  expect(await ssr.text()).not.toContain("membership_admin");
  await page.setViewportSize({ width: 390, height: 844 });
  await page.emulateMedia({ colorScheme: "dark" });
  await openAccount(page);
  const panel = page.getByTestId("account-permissions");
  await expect(panel).toContainText(/内容管理员|Content administrator/);
  await expect(panel).toContainText(/成员审计记录|membership audit records/);
  await expect(panel).not.toContainText(
    /运营管理员|全局管理员|Operations administrator|Global administrator/,
  );
  const admin = page.getByTestId("account-admin-entry");
  await expect(admin).toHaveCount(1);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(
    true,
  );

  const another = await context.newPage();
  await another.goto("/account");
  const signal = () =>
    another.evaluate(() => {
      const channel = new BroadcastChannel("xca-auth");
      channel.postMessage({ type: "permissions-invalidated" });
      channel.close();
    });
  role = false;
  await signal();
  await expect(panel).toContainText(/没有管理角色|No management roles/);
  await expect(admin).toHaveCount(0);
  status = 403;
  await signal();
  await expect(panel.getByRole("status")).toHaveAttribute("data-state", "denied");
  status = 503;
  await signal();
  await expect(panel).toContainText(/暂时无法获取权限|Permissions could not be loaded/);
  status = 200;
  const retry = panel.getByRole("button", { name: /重试|Try again/ });
  await retry.focus();
  await page.keyboard.press("Enter");
  await expect(panel).toContainText(/没有管理角色|No management roles/);
  role = true;
  await signal();
  await expect(panel).toContainText(/内容管理员|Content administrator/);
  await expect(admin).toHaveCount(1);
  await securityLink(another).click();
  await another.getByTestId("qa-logout").click();
  await expect(page.getByTestId("account-center")).toHaveAttribute("data-status", "guest");
  await expect(panel).toHaveCount(0);
});

test("permissions follow the HttpOnly cookie when it changes without an owner notification", async ({
  page,
  context,
  baseURL,
}) => {
  if (!baseURL) throw new Error("Missing browser origin");
  await installAccountFixture(context);
  const cookie = { name: "fixture-account", url: baseURL, httpOnly: true };
  const second = { ...alternate, membership: member.membership };
  const account = async () => {
    const cookies = await context.cookies(baseURL);
    const value = cookies.find((entry) => entry.name === cookie.name)?.value;
    if (value === "first") return member;
    if (value === "second") return second;
    throw new Error("Missing fixture session");
  };
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
  await context.addCookies([
    { ...cookie, value: "first" },
    { name: "xca-locale", url: baseURL, value: "en" },
  ]);
  await context.route("**/api/v1/auth/session", async (route) => {
    const { account: subject, profile } = await account();
    await route.fulfill({
      json: {
        identity: { user_id: subject.id, user: profile.login_name, label: profile.login_name },
      },
    });
  });
  const profileRead = Promise.withResolvers<void>();
  const release = Promise.withResolvers<void>();
  await context.route("**/api/v1/account/me", async (route) => {
    const current = await account();
    profileRead.resolve();
    await release.promise;
    await route.fulfill({ json: current });
  });
  await context.route("**/api/v1/account/permissions", async (route) => {
    const current = await account();
    const manages = current === second;
    await route.fulfill({
      json: {
        user_id: current.account.id,
        roles: manages ? [{ role: "membership_admin", scope: { type: "global" } }] : [],
        permissions: manages ? membershipPermissions : [],
      },
    });
  });
  try {
    await page.goto("/account", { waitUntil: "domcontentloaded" });
    await profileRead.promise;
    await context.addCookies([{ ...cookie, value: "second" }]);
  } finally {
    release.resolve();
  }
  const panel = page.getByTestId("account-permissions");
  const subjectName = page.getByTestId("account-identity").getByRole("heading");
  await expect(subjectName).toHaveText(member.profile.real_name);
  await expect(panel.getByRole("status")).toHaveAttribute("data-state", "unavailable");
  await expect(panel).not.toContainText(/内容管理员|Content administrator/);
  await panel.getByRole("button", { name: /重试|Try again/ }).click();
  await expect(subjectName).toHaveText(alternate.profile.real_name);
  await expect(panel).toContainText("Content administrator");

  const checking = Promise.withResolvers<void>();
  const resume = Promise.withResolvers<void>();
  let sessions = 0;
  await context.route("**/api/v1/auth/session", async (route) => {
    sessions++;
    checking.resolve();
    await resume.promise;
    await route.fallback();
  });
  try {
    await page.evaluate(() => {
      window.dispatchEvent(new Event("focus"));
      document.dispatchEvent(new Event("visibilitychange"));
    });
    await checking.promise;
    const status = panel.getByRole("status");
    await expect(status).toHaveAttribute("aria-busy", "false");
    await expect(status).toContainText("Content administrator");
    await page.evaluate(() => {
      const channel = new BroadcastChannel("xca-auth");
      channel.postMessage({ type: "permissions-invalidated" });
      channel.close();
    });
    await expect(status).toHaveAttribute("aria-busy", "true");
    await expect(status.locator(".account-reveal__skeleton")).toBeVisible();
    await expect(panel).not.toContainText("Content administrator");
  } finally {
    resume.resolve();
  }
  await expect(panel).toContainText("Content administrator");
  expect(sessions).toBe(1);
});
