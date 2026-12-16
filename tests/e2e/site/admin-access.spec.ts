import { type BrowserContext, expect, type Page, test } from "@playwright/test";
import {
  alternate,
  installAccountFixture,
  member,
  profileLink,
  sectionsButton,
} from "../support/account-center";
import { sampleRegionBrightness } from "../support/paint";
import { setThemePreference } from "../support/preferences";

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

async function invitationEditor(page: Page, url: string, full = false) {
  const context = page.context();
  await installMemberAdmin(context);
  if (full) {
    await page.route("**/api/v1/account/permissions", (route) =>
      route.fulfill({
        json: {
          user_id: member.account.id,
          roles: ["membership_admin", "activity_admin", "access_admin"].map((role) => ({
            role,
            scope: { type: "global" },
          })),
          permissions: [
            ...grants,
            "rbac.catalog.read",
            "rbac.assignment.read",
            "rbac.assignment.grant",
            "rbac.assignment.revoke",
            "audit.rbac.read",
            "activity.manage",
            "activity.publish",
            "activity.registration.manage",
            "activity.attendance.manage",
            "activity.audit.read",
          ],
        },
      }),
    );
  }
  await context.addCookies([{ url, name: "xca-locale", value: "en" }]);
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
  await setThemePreference(page, "system");
  await page.route("**/api/v1/admin/invitations**", (route) => {
    expect(route.request().method()).toBe("GET");
    return route.fulfill({ json: { invitations: [], next_cursor: null } });
  });
  await page.goto("/admin/invitations");
  await page.getByTestId("invitation-batch-create").press("Enter");
}

test("editable invitations localize duplicate errors, isolate defaults and discard a cancelled review", async ({
  page,
  baseURL,
}) => {
  if (!baseURL) throw new Error("Missing test origin");
  await invitationEditor(page, baseURL);
  const add = page.getByTestId("invitation-add");
  const rows = page.getByTestId("invitation-editable-row");
  const review = page.getByTestId("invitation-review");
  const preset = page.getByTestId("invitation-preset");
  await expect(preset.getByRole("radio")).toHaveCount(2);
  await add.press("Enter");
  await expect(page.getByTestId("invitation-row-1-email")).toBeFocused();
  await page.getByTestId("invitation-row-1-email").fill("first@example.invalid");
  await page.getByTestId("invitation-row-1-login").fill("first");
  await page.getByTestId("invitation-row-1-display").fill("First");
  await page.getByTestId("invitation-reason").fill("Welcome new members");
  await expect(review).toBeEnabled();
  await add.click();
  await page.getByTestId("invitation-row-2-email").fill("FIRST@example.invalid");
  await page.getByTestId("invitation-row-2-login").fill("First");
  await page.getByTestId("invitation-row-2-display").fill("Second");
  await expect(rows.nth(1)).toContainText("This email appears earlier");
  await expect(rows.nth(1)).toContainText("This login name appears earlier");
  await expect(review).toBeDisabled();
  await page.getByTestId("invitation-row-2-email").fill("second@example.invalid");
  await page.getByTestId("invitation-row-2-login").fill("second");
  await preset.getByRole("radio", { name: "Society member" }).press("Space");
  await preset.getByRole("checkbox", { name: "Events" }).press("Space");
  const custom = rows.nth(1).getByRole("checkbox", { name: "Customize this recipient" });
  await custom.press("Space");
  await expect(rows.nth(1).getByRole("radio")).toHaveCount(2);
  await rows.nth(1).getByRole("radio", { name: "Portal account" }).press("Space");
  await page.getByRole("radio", { name: "Single", exact: true }).click();
  await expect(preset.getByRole("radio", { name: "Portal account" })).toBeChecked();
  await expect(page.getByTestId("invitation-reason")).toHaveValue("");
  await preset.getByRole("radio", { name: "Society member" }).press("Space");
  await preset.getByRole("checkbox", { name: "AI", exact: true }).press("Space");
  await preset.getByRole("radio", { name: "Portal account" }).press("Space");
  await expect(preset.getByRole("checkbox")).toHaveCount(0);
  await preset.getByRole("radio", { name: "Society member" }).press("Space");
  await expect(preset.getByRole("checkbox", { name: "AI", exact: true })).not.toBeChecked();
  await page.getByRole("radio", { name: "Batch", exact: true }).click();
  await expect(custom).toBeChecked();
  await review.click();
  const preview = page.getByTestId("invitation-preview");
  await expect(preview.locator("tbody tr").first()).toContainText("Society member · Events");
  await expect(preview.locator("tbody tr").last()).toContainText("Portal account");
  await page.getByTestId("invitation-edit").press("Enter");
  await custom.press("Space");
  await rows.first().getByTestId("invitation-remove").press("Enter");
  await expect(page.getByTestId("invitation-row-1-login")).toHaveValue("second");
  await expect(rows).toHaveCount(1);
  await review.click();
  await expect(preview).not.toContainText("first@example.invalid");
  await expect(preview).toContainText("Society member · Events");
  await page.getByTestId("invitation-cancel").click();
  await page.getByTestId("invitation-batch-create").click();
  await expect(page.getByTestId("invitation-list")).toHaveValue("");
  await expect(preset.getByRole("radio", { name: "Portal account" })).toBeChecked();
});

test("a full administrator can isolate roles per recipient and review the effective batch", async ({
  page,
  baseURL,
}) => {
  if (!baseURL) throw new Error("Missing test origin");
  await invitationEditor(page, baseURL, true);
  const preset = page.getByTestId("invitation-preset");
  const rows = page.getByTestId("invitation-editable-row");
  await expect(preset.getByRole("radio")).toHaveCount(6);
  await expect(preset.getByRole("radio", { name: "Role administrator" })).toHaveCount(0);
  await preset.getByRole("radio", { name: "Global administrator" }).press("Space");
  await preset.getByRole("checkbox", { name: "Events" }).press("Space");
  await page
    .getByTestId("invitation-list")
    .fill("a@example.invalid,a,Alex\nb@example.invalid,b,Bo");
  await page.getByTestId("invitation-convert").press("Enter");
  await rows.last().getByRole("checkbox", { name: "Customize this recipient" }).press("Space");
  await preset.getByRole("radio", { name: "Operations administrator" }).press("Space");
  await expect(rows.last().getByRole("radio", { name: "Global administrator" })).toBeChecked();
  await page.getByTestId("invitation-reason").fill("Approve volunteers");
  await page.getByTestId("invitation-review").click();
  const preview = page.getByTestId("invitation-preview").locator("tbody tr");
  const ops = "Activity administrator, Content administrator";
  await expect(preview.first()).toContainText(`Events · Operations administrator (${ops})`);
  await expect(preview.last()).toContainText(`Global administrator (Role administrator, ${ops})`);
  await expect(page.getByTestId("invitation-full-scope")).toContainText("granting global");
  await expect(page.getByTestId("invitation-otp")).toHaveCount(0);
  await page.getByTestId("invitation-edit").click();
  await rows.last().getByRole("radio", { name: "Portal account" }).press("Space");
  await page.getByTestId("invitation-review").click();
  await expect(preview.last()).toContainText("Portal account");
  await expect(preview.last()).not.toContainText("administrator");
  await expect(page.getByTestId("invitation-full-scope")).toHaveCount(0);
  await expect(page.getByTestId("invitation-otp")).toBeVisible();
});

test("a stored global invitation is readable but only revocable by a full administrator using Passkey", async ({
  page,
  baseURL,
}) => {
  if (!baseURL) throw new Error("Missing test origin");
  await invitationEditor(page, baseURL, true);
  const id = alternate.account.id;
  const json = {
    id,
    login_name: "volunteer",
    masked_email: "v…@example.invalid",
    account_type: "member",
    department_slugs: ["ai"],
    roles: ["access_admin", "activity_admin", "membership_admin"],
    status: "active",
    created_at: "2026-01-01T00:00:00Z",
    expires_at: "2027-01-01T00:00:00Z",
    creator_id: member.account.id,
    reason: "Approved",
    used_at: null,
    revoked_at: null,
    user_id: null,
    operator: null,
  };
  await page.route(`**/api/v1/admin/invitations/${id}`, (route) => route.fulfill({ json }));
  await page.goto(`/admin/invitations?id=${id}`);
  const detail = page.getByTestId("invitation-detail-preset");
  await expect(detail).toContainText("Global administrator");
  await page.getByTestId("invitation-revoke").click();
  await page.getByTestId("invitation-reason").fill("Composition changed");
  await page.getByTestId("invitation-review").click();
  await expect(page.getByTestId("invitation-preview-preset")).toContainText("Role administrator");
  await expect(page.getByTestId("invitation-otp")).toHaveCount(0);
  await expect(page.getByTestId("invitation-confirm")).toBeVisible();
  await page.unroute("**/api/v1/account/permissions");
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await expect(detail).toContainText("Global administrator");
  await expect(page.getByTestId("invitation-revoke")).toHaveCount(0);
  await expect(page.getByTestId("invitation-confirm")).toHaveCount(0);
});

async function prepareLongBatch(page: Page) {
  const list = page.getByTestId("invitation-list");
  const convert = page.getByTestId("invitation-convert");
  await list.fill("one@example.invalid,one,One,extra");
  await expect(convert).toBeDisabled();
  await list.fill(
    Array.from({ length: 21 }, (_, i) => `p${i}@example.invalid,p${i},Name`).join("\n"),
  );
  await expect(convert).toBeDisabled();
  await expect(page.getByTestId("invitation-errors")).toContainText("up to 20 recipients");
  const long = "a".repeat(120);
  await list.fill(`${long}@example.invalid\t${long}\tGuest, One\n\nmissing,guest,Two`);
  await expect(page.getByTestId("invitation-errors")).toContainText("Line 3");
  await convert.click();
  const rows = page.getByTestId("invitation-editable-row");
  await expect(rows.nth(1)).toContainText("Enter a valid email address");
  await page.getByTestId("invitation-row-2-email").fill("two@example.invalid");
  await expect(rows.nth(1)).toContainText("Reserved names are not allowed");
  await page.getByTestId("invitation-row-2-login").fill("guest-two");
  const preset = page.getByTestId("invitation-preset");
  await preset.getByRole("radio", { name: "Global administrator" }).press("Space");
  for (const name of ["Networks", "Hardware", "AI", "Events"])
    await preset.getByRole("checkbox", { name, exact: true }).press("Space");
  await page.getByTestId("invitation-reason").fill("Welcome new members");
  return rows;
}

async function expectInvitationFit(page: Page) {
  expect(
    await page.evaluate(() => {
      const root = document.documentElement;
      return (
        root.scrollWidth <= innerWidth &&
        Array.from(
          document.querySelectorAll('[data-testid="admin-invitations"] :is(input,button,td)'),
        ).every((el) => {
          const bounds = el.getBoundingClientRect();
          return bounds.left >= -1 && bounds.right <= innerWidth + 1;
        })
      );
    }),
  ).toBe(true);
}

test("invitation editor and long previews fit mobile and desktop in both color schemes", async ({
  page,
  baseURL,
}) => {
  if (!baseURL) throw new Error("Missing test origin");
  await invitationEditor(page, baseURL, true);
  const rows = await prepareLongBatch(page);
  for (const width of [1280, 375]) {
    await page.setViewportSize({ width, height: 840 });
    for (const colorScheme of ["light", "dark"] as const) {
      await page.emulateMedia({ colorScheme, reducedMotion: "reduce" });
      await expectInvitationFit(page);
      const heading = rows.first().getByRole("heading").first();
      await heading.evaluate((el) => el.scrollIntoView({ block: "center", behavior: "instant" }));
      // Sample the blank space between the row label and its action, not anti-aliased glyphs.
      // 取行号与操作按钮之间的空白，避开文字抗锯齿像素。
      const clip = await rows
        .first()
        .locator("header")
        .evaluate((el) => {
          const { x, y, width, height } = el.getBoundingClientRect();
          return {
            x: Math.floor(x + width / 2),
            y: Math.floor(y + height / 2),
            width: 8,
            height: 4,
          };
        });
      const painted = expect.poll(() => sampleRegionBrightness(page, clip));
      if (colorScheme === "light") await painted.toBeGreaterThan(175);
      else await painted.toBeLessThan(100);
      await test.info().attach(`invitation-editor-${width}-${colorScheme}`, {
        body: await page.screenshot({ animations: "disabled" }),
        contentType: "image/png",
      });
      const review = page.getByTestId("invitation-review");
      await expect(review).toBeEnabled();
      await review.click();
      const preview = page.getByTestId("invitation-preview");
      await expect(preview).toContainText("Guest, One");
      await expect(preview).toContainText("AI, Events, Hardware, Networks");
      await expect(preview).toContainText("Global administrator");
      await expect(page.getByTestId("invitation-otp")).toHaveCount(0);
      await expectInvitationFit(page);
      if (width === 1280) {
        const line = preview.getByRole("columnheader", { name: "Line", exact: true });
        expect(
          await line.evaluate((el) => {
            const range = document.createRange();
            range.selectNodeContents(el);
            return range.getClientRects().length;
          }),
        ).toBe(1);
      }
      await preview.evaluate((el) => el.scrollIntoView({ block: "center", behavior: "instant" }));
      await test.info().attach(`invitation-preview-${width}-${colorScheme}`, {
        body: await page.screenshot({ animations: "disabled" }),
        contentType: "image/png",
      });
      await page.getByTestId("invitation-edit").click();
    }
  }
});

test("an invitation batch at capacity cannot add a row and loses its private preview on permission loss", async ({
  page,
  context,
  baseURL,
}) => {
  if (!baseURL) throw new Error("Missing test origin");
  await invitationEditor(page, baseURL);
  const recipients = Array.from(
    { length: 20 },
    (_, i) => `private${i}@example.invalid,p${i},Person ${i}`,
  );
  await page.getByTestId("invitation-list").fill(recipients.join("\n"));
  const checked = page.waitForResponse("**/api/v1/account/permissions");
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await checked;
  await expect(page.getByTestId("invitation-list")).toHaveValue(recipients.join("\n"));
  await page.getByTestId("invitation-convert").click();
  await expect(page.getByTestId("invitation-add")).toBeDisabled();
  await page.getByTestId("invitation-reason").fill("Approve intake");
  await page.getByTestId("invitation-review").click();
  await expect(page.getByTestId("invitation-preview").locator("tbody tr")).toHaveCount(20);
  await context.route("**/api/v1/account/permissions", (route) =>
    route.fulfill({ json: { user_id: member.account.id, roles: [], permissions: [] } }),
  );
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await expect(page.getByRole("main")).toContainText("Access denied");
  await expect(page.getByTestId("admin-invitations")).toHaveCount(0);
  expect(
    await page.evaluate(() =>
      JSON.stringify([location.href, history.state, localStorage, sessionStorage]).includes(
        "private19@example.invalid",
      ),
    ),
  ).toBe(false);
});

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
  const role = page.getByTestId("account-permissions").getByRole("listitem");
  await expect(role).toContainText(/内容管理员|Content administrator/);
  await expect(role).toHaveCSS("backdrop-filter", "none");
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
    await page.clock.install({ time: new Date("2026-04-05T12:00:00+08:00") });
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
  await page.goto("/admin/roles");
  await expect(page.getByRole("main")).toContainText(/访问被拒绝|Access denied/);
  await expect(page.getByRole("region", { name: /可授予角色的成员|Eligible members/ })).toHaveCount(
    0,
  );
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
