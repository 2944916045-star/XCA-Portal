import { type BrowserContext, expect, test } from "@playwright/test";
import {
  alternate,
  installAccountFixture,
  member,
  profileLink,
  sectionsButton,
} from "../support/account-center";
import { sampleRegionBrightness } from "../support/paint";

const grants = [
  "membership.read",
  "membership.status.manage",
  "department.assignment.manage",
  "invitation.read",
  "invitation.create",
  "invitation.revoke",
  "audit.membership.read",
];
const overview = {
  membership: {
    active_invitations: 0,
    statuses: { none: 0, pending: 1, active: 1, suspended: 0, left: 0 },
    departments: { ai: 0, hardware: 0, networks: 0, events: 0 },
    pending: [
      {
        user_id: "77bff44f-62f4-4e4f-aa94-c36251208114",
        login_name: "private-pending",
        display_name: "Private Pending Applicant",
        account_status: "active",
        membership_status: "pending",
        joined_at: null,
        department_slugs: [],
        version: 1,
      },
    ],
    recent: [],
  },
  rbac: null,
};

test("administration deep links stay private on SSR, distinguish guests and deny ordinary accounts", async ({
  page,
  context,
}) => {
  const fixture = await installAccountFixture(context);
  for (const path of ["/admin/members", "/admin/invitations", "/admin/audit", "/admin/roles"]) {
    const ssr = await page.request.get(path);
    expect(ssr.status()).toBe(200);
    expect(ssr.headers()["cache-control"]).toContain("no-store");
    expect(ssr.headers()["x-robots-tag"]).toContain("noindex");
    expect(ssr.headers()["referrer-policy"]).toBe("no-referrer");
    expect(await ssr.text()).not.toContain(member.account.id);
  }
  let reads = 0;
  await context.route("**/api/v1/admin/**", (route) => {
    reads++;
    return route.fulfill({ status: 403, json: { error: { code: "permission_denied" } } });
  });
  fixture.account = null;
  await page.goto("/admin/members");
  await expect(page.getByRole("main").getByRole("link")).toHaveAttribute("href", /^\/#/);
  fixture.account = member;
  await page.reload();
  await expect(page.getByRole("main")).toContainText(/访问被拒绝|Access denied/);
  expect(reads).toBe(0);
  await page.goto("/account");
  await expect(page.getByTestId("account-permissions")).toContainText(
    /没有管理角色|No management roles/,
  );
  await expect(page.getByTestId("account-admin-entry")).toHaveCount(0);
});

async function installMemberAdmin(context: BrowserContext) {
  await installAccountFixture(context);
  await context.route("**/api/v1/account/permissions", (route) =>
    route.fulfill({
      json: {
        user_id: member.account.id,
        roles: [{ role: "membership_admin", scope: { type: "global" } }],
        permissions: grants,
      },
    }),
  );
}

test("account security keeps passkey and role details clear over a changing backdrop", async ({
  page,
  context,
}) => {
  await installMemberAdmin(context);
  await page.emulateMedia({ colorScheme: "light" });
  await page.route("**/api/v1/auth/passkeys/capabilities", (route) =>
    route.fulfill({ json: { authentication: false, management: false } }),
  );
  await page.goto("/account");

  const status = page.getByTestId("account-passkey-status");
  await expect(status).toContainText(/本站未启用通行密钥管理|Passkey management is disabled/);
  const badge = page.getByTestId("account-permissions").locator(".account-role-list__badge");
  await expect(badge).toBeVisible();
  await expect(badge).toHaveCSS("backdrop-filter", "none");
  await status.scrollIntoViewIfNeeded();
  const gap = await status.evaluate((el) => {
    const { x, y } = el.getBoundingClientRect();
    return { x: Math.floor(x + 14), y: Math.floor(y) - 6, width: 12, height: 4 };
  });
  const before = await sampleRegionBrightness(page, gap);
  await page.addStyleTag({ content: "main { background: black; }" });
  const after = await sampleRegionBrightness(page, gap);
  expect(Math.abs(after - before)).toBeLessThan(5);
});

test("audit headers keep a visible rim without sampling the backdrop", async ({
  page,
  context,
}) => {
  await installMemberAdmin(context);
  await page.emulateMedia({ colorScheme: "light" });
  const event = {
    id: "1103d37e-3b90-4b51-b279-29955df52d0b",
    domain: "membership",
    operation: "membership.created",
    target_type: "membership",
    target_user_id: member.account.id,
    actor_source: "web",
    occurred_at: "2026-04-05T04:00:00Z",
  };
  await page.route("**/api/v1/admin/audit*", (route) =>
    route.fulfill({ json: { events: [event], next_cursor: null } }),
  );
  await page.goto("/admin/audit");

  const panel = page.getByRole("region", { name: /^(审计记录|Audit records)$/ });
  const table = panel.getByRole("table");
  await expect(table.getByRole("link")).toBeVisible();
  await expect(panel).toHaveCSS("backdrop-filter", "none");
  await expect(table).toHaveCSS("backdrop-filter", "none");

  const header = table.getByRole("columnheader").first();
  await header.scrollIntoViewIfNeeded();
  const { padding, rim } = await header.evaluate((cell) => {
    const { x, y, width, height } = cell.getBoundingClientRect();
    return {
      padding: { x: Math.floor(x + width / 2), y: Math.ceil(y) + 2, width: 8, height: 6 },
      rim: { x: Math.round(x), y: Math.round(y + height / 2), width: 1, height: 4 },
    };
  });
  const before = await sampleRegionBrightness(page, padding);
  const edge = await sampleRegionBrightness(page, rim);
  expect(before - edge).toBeGreaterThan(10);
  await page.addStyleTag({ content: "main { background: black; }" });
  const after = await sampleRegionBrightness(page, padding);
  expect(Math.abs(after - before)).toBeLessThan(5);
});

test.describe("audit time filters", () => {
  test.use({ timezoneId: "Asia/Shanghai", reducedMotion: "reduce" });

  test("an open range crosses midnight in UTC and clearing its date removes the time", async ({
    page,
    context,
    baseURL,
  }) => {
    if (!baseURL) throw new Error("Missing test origin");
    await installMemberAdmin(context);
    await context.addCookies([{ url: baseURL, name: "xca-locale", value: "zh-CN" }]);
    await page.clock.setFixedTime(new Date("2026-04-05T12:00:00+08:00"));
    const audit = "**/api/v1/admin/audit*";
    await page.route(audit, (route) => route.fulfill({ json: { events: [], next_cursor: null } }));
    await page.goto("/admin/audit");
    await expect(page.getByText("没有符合条件的可见记录。")).toBeVisible();
    const from = page.getByRole("button", { name: "开始时间（本地时间）", exact: true });
    const time = page.getByRole("textbox", { name: "开始时间（本地时间）" });
    const apply = page.getByRole("button", { name: "应用筛选" });
    await from.click();
    await page.getByRole("button", { name: "今天", exact: true }).click();
    await time.fill("2400");
    await apply.click();
    await expect(page.getByRole("form").getByRole("alert")).toContainText("23:59");
    await time.fill("0129");
    const adjust = page.getByRole("button", { name: /调整开始时间/ });
    const hour = page.getByRole("listbox", { name: "小时" });
    const minute = page.getByRole("listbox", { name: "分钟" });
    await adjust.click();
    await hour.getByRole("option", { name: "02", exact: true }).click();
    await expect(hour.getByRole("option", { selected: true })).toHaveText("02");
    await page.getByRole("button", { name: "取消", exact: true }).click();
    await expect(time).toHaveValue("01:29");
    await adjust.click();
    await expect(hour.getByRole("option", { selected: true })).toHaveText("01");
    await minute.press("ArrowDown");
    await page.getByRole("button", { name: "完成", exact: true }).click();
    await expect(time).toHaveValue("01:30");
    const [filtered] = await Promise.all([page.waitForRequest(audit), apply.click()]);
    const params = new URL(filtered.url()).searchParams;
    expect(params.get("from")).toBe("2026-04-04T17:30:00.000Z");
    expect(params.has("to")).toBe(false);
    await from.click();
    await page.getByRole("button", { name: "清除日期" }).click();
    await expect(time).toBeDisabled();
    await expect(time).toHaveValue("");
    const [cleared] = await Promise.all([page.waitForRequest(audit), apply.click()]);
    expect(new URL(cleared.url()).searchParams.has("from")).toBe(false);
  });

  test("the floating year list scrolls without native scrollbar arrows", async ({
    context,
    page,
  }) => {
    await installMemberAdmin(context);
    await page.route("**/api/v1/admin/audit*", (route) =>
      route.fulfill({ json: { events: [], next_cursor: null } }),
    );
    await page.goto("/admin/audit");
    await page.getByRole("button", { name: /^(开始时间|From \(local time\))/ }).click();
    await page.getByRole("button", { name: /^(年份|Year)$/ }).click();
    const years = page.getByRole("region", { name: /^(年份|Year)$/ });
    await expect(years).toBeVisible();
    const before = await years.evaluate((el) => el.scrollTop);
    await years.hover();
    await page.mouse.wheel(0, before > 0 ? -160 : 160);
    await expect.poll(() => years.evaluate((el) => el.scrollTop)).not.toBe(before);
    const arrows = await years.evaluate(
      (el) => getComputedStyle(el, "::-webkit-scrollbar-button").display,
    );
    expect(arrows).toBe("none");
  });
});

test("the portal keeps administration inside the account sidebar and guards a draft on entry", async ({
  page,
  context,
}) => {
  await installMemberAdmin(context);
  await page.emulateMedia({ reducedMotion: "reduce" });
  await context.route("**/api/v1/admin/overview", (route) => route.fulfill({ json: overview }));
  await page.goto("/about");
  const account = page.getByRole("tab", { name: /个人中心|Account/ });
  await expect(account).toBeVisible();
  await expect(page.locator('a[href^="/admin"]')).toHaveCount(0);
  await account.click();
  await profileLink(page).click();
  await page.getByTestId("profile-bio").fill("Unsaved changes");
  await page.getByTestId("account-admin-entry").click();
  await page.getByRole("button", { name: /继续编辑|Keep editing/ }).click();
  await expect(page.getByTestId("profile-bio")).toHaveValue("Unsaved changes");
  await page.getByTestId("account-admin-entry").click();
  await page.getByRole("button", { name: /放弃改动|Discard changes/ }).click();
  await expect(page.getByRole("link", { name: "Private Pending Applicant" })).toBeVisible();
  await expect(account).toHaveAttribute("aria-selected", "true");
  await expect(page.locator(".site-header-wrap")).toHaveCount(1);
  await expect(page.locator(".site-controls")).toHaveCount(1);
  await expect(page.locator('.site-header-wrap a[href^="/admin"]')).toHaveCount(0);
  await expect(page.locator('a[href="/admin/roles"]')).toHaveCount(0);
  await profileLink(page).click();
  await expect(page.getByTestId("profile-bio")).toHaveValue(member.profile.bio);
});

test("switching account and admin sections keeps the live sidebar outside page transitions", async ({
  page,
  context,
}) => {
  await installMemberAdmin(context);
  await context.route("**/api/v1/admin/overview", (route) => route.fulfill({ json: overview }));
  await context.route("**/api/v1/admin/members?*", (route) =>
    route.fulfill({ json: { members: [], next_cursor: null } }),
  );
  await page.emulateMedia({ reducedMotion: "no-preference" });
  await page.goto("/account");
  const entry = page.getByTestId("account-admin-entry");
  const original = await entry.elementHandle();
  const captured = await page.evaluateHandle(() => {
    let occurred = false;
    const observer = new MutationObserver(() => {
      occurred = true;
    });
    observer.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ["data-xca-route-capture"],
    });
    return () => {
      observer.disconnect();
      return occurred;
    };
  });
  await entry.click();
  await expect(page.getByRole("link", { name: "Private Pending Applicant" })).toBeVisible();
  await page.getByRole("link", { name: /^(成员管理|Members)$/ }).click();
  await expect(page.getByTestId("admin-members")).toBeVisible();
  await profileLink(page).click();
  await expect(page.getByTestId("profile-bio")).toBeVisible();
  await page.goBack();
  await expect(page.getByTestId("admin-members")).toBeVisible();
  await page.goForward();
  await expect(page.getByTestId("profile-bio")).toBeVisible();
  expect(await original.evaluate((link) => link.isConnected)).toBe(true);
  expect(await captured.evaluate((read) => read())).toBe(false);
});

test("mobile admin navigation follows effective permissions and ignores a late response after an account switch", async ({
  page,
  context,
  baseURL,
}) => {
  if (!baseURL) throw new Error("Missing test origin");
  const f = await installAccountFixture(context);
  await context.addCookies([{ url: baseURL, name: "xca-locale", value: "en" }]);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
  await context.route("**/api/v1/account/permissions", (route) =>
    route.fulfill({
      json: {
        user_id: f.account?.account.id,
        roles:
          f.account === member ? [{ role: "membership_admin", scope: { type: "global" } }] : [],
        permissions: f.account === member ? grants : [],
      },
    }),
  );
  f.account = member;
  const entered = Promise.withResolvers<void>();
  const release = Promise.withResolvers<void>();
  const delivered = Promise.withResolvers<void>();
  await context.route("**/api/v1/admin/overview", async (route) => {
    expect(route.request().headers()["x-xca-expected-user"]).toBe(member.account.id);
    entered.resolve();
    await release.promise;
    try {
      await route.fulfill({ json: overview });
    } finally {
      delivered.resolve();
    }
  });
  await page.goto("/account");
  const button = sectionsButton(page);
  await button.click();
  await page.getByTestId("account-admin-entry").click();
  await entered.promise;
  try {
    await button.focus();
    await page.keyboard.press("Enter");
    const nav = page.getByRole("navigation", { name: "Administration navigation" });
    await expect(nav.getByRole("link", { name: "Members" })).toBeVisible();
    await expect(nav.getByRole("link", { name: "Invitations" })).toBeVisible();
    await expect(nav.getByRole("link", { name: "Roles" })).toHaveCount(0);
    await expect(page.getByRole("dialog").getByRole("radiogroup")).toHaveCount(0);
    await page.keyboard.press("Escape");
    await expect(button).toBeFocused();
    await expect(page.getByRole("tab", { name: "Account" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    await page.locator(".site-menu").getByRole("button").click();
    await expect(page.getByRole("radiogroup", { name: "Language" })).toHaveCount(1);
    await expect(page.getByRole("radiogroup", { name: "Theme" })).toHaveCount(1);
    await page.keyboard.press("Escape");
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
      true,
    );
    f.account = alternate;
    await page.evaluate(() => window.dispatchEvent(new Event("focus")));
    await expect(page.getByRole("main")).toContainText("Access denied");
  } finally {
    release.resolve();
  }
  await delivered.promise;
  await expect(page.getByRole("main")).not.toContainText("Private Pending Applicant");
  await expect(page.locator(".site-header-wrap")).toHaveCount(1);
  await expect(page.getByTestId("account-admin-entry")).toHaveCount(0);
});
