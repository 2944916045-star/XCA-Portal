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
  await expect(panel).toContainText(/成员管理员|Membership administrator/);
  await expect(panel).toContainText(/成员审计记录|membership audit records/);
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
  await expect(panel).toContainText(/成员管理员|Membership administrator/);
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
  const account = async () => {
    const cookies = await context.cookies(baseURL);
    const value = cookies.find((entry) => entry.name === cookie.name)?.value;
    if (value === "first") return member;
    if (value === "second") return alternate;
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
        identity: { user_id: subject.id, user: subject.login_name, label: profile.display_name },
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
    const manages = current === alternate;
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
  await expect(subjectName).toHaveText(member.profile.display_name);
  await expect(panel.getByRole("status")).toHaveAttribute("data-state", "unavailable");
  await expect(panel).not.toContainText(/成员管理员|Membership administrator/);
  await panel.getByRole("button", { name: /重试|Try again/ }).click();
  await expect(subjectName).toHaveText(alternate.profile.display_name);
  await expect(panel).toContainText("Membership administrator");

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
    await expect(panel.getByRole("status")).toHaveAttribute("aria-busy", "true");
    await expect(panel).not.toContainText("Membership administrator");
  } finally {
    resume.resolve();
  }
  await expect(panel).toContainText("Membership administrator");
  expect(sessions).toBe(1);
});
