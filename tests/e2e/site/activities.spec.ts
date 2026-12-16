import { writeFile } from "node:fs/promises";
import { chromium, expect, type Locator, type Page, test } from "@playwright/test";
import { encodeQRCode } from "../../../app/features/activity/qr";
import type { ActivityPass, CheckpointMark } from "../../../app/features/activity/types";
import { installAccountFixture, member } from "../support/account-center";

const slug = "campus-workshop";
const title = "开源工作坊";
const id = "fcaa5388-329b-41eb-896f-e74a8e264781";
const checkpoint = {
  id: "4fe18efc-9765-4def-a9a9-ca6a6f016c85",
  title: "入场",
  kind: "check_in",
  session_status: "open",
  rotation_seconds: 30,
  allow_qr: true,
  allow_code: true,
  require_registration: true,
};
const activity = {
  id,
  slug,
  title,
  status: "published",
  categories: ["workshop"],
  format: "offline",
  version: 2,
  starts_at: "2030-06-01T01:00:00Z",
  ends_at: "2030-06-01T03:00:00Z",
  location: "A201",
  summary: "从第一次贡献开始",
  organizer_label: "XCA",
  visibility: "public",
  eligibility: "active_member",
  capacity: 20,
  registered_count: 18,
  waitlisted_count: 0,
  registration_open: true,
  eligible_for_register: true,
  my_registration_status: "registered",
  pulse_open: true,
  featured: true,
  my_checkpoints: [],
  checkpoints: [checkpoint],
  speakers: [],
  agenda: [],
  resources: [],
};
const scan = {
  activity_id: id,
  activity_slug: slug,
  activity_title: title,
  activity_status: "published",
  categories: ["workshop"],
  checkpoint_id: checkpoint.id,
  checkpoint_title: checkpoint.title,
  session_status: "open",
  allow_qr: true,
  allow_code: true,
  authenticated: true,
  eligible: true,
  require_registration: true,
  my_registration_status: "registered",
  user_display_name: member.profile.login_name,
  user_login_name: member.profile.login_name,
  starts_at: activity.starts_at,
  ends_at: activity.ends_at,
  location: activity.location,
};

const entry: CheckpointMark = {
  checkpoint_id: checkpoint.id,
  title: "入场签到",
  kind: "check_in",
  required: true,
  status: "valid",
  verification_method: "qr",
  checked_in_at: activity.starts_at,
  is_late: false,
};
const pass: ActivityPass = {
  activity_id: id,
  activity_slug: slug,
  activity_title: title,
  activity_status: "published",
  starts_at: activity.starts_at,
  ends_at: activity.ends_at,
  categories: ["workshop"],
  location: activity.location,
  user_id: member.account.id,
  display_name: member.profile.login_name,
  login_name: member.profile.login_name,
  registration_status: "registered",
  first_checked_in_at: entry.checked_in_at,
  checkpoints: [entry],
  completed: true,
  required_count: 1,
  completed_count: 1,
};

async function capturePass(card: Locator) {
  await expect(card).toBeInViewport({ ratio: 1 });
  expect(await card.evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1);
  await test.info().attach("activity-pass", {
    body: await card.screenshot({ animations: "disabled" }),
    contentType: "image/png",
  });
}

async function aligned(field: Locator, button: Locator) {
  const [input, action] = await Promise.all([field.boundingBox(), button.boundingBox()]);
  if (!input || !action) throw new Error("Controls not visible");
  expect(Math.abs(input.y + input.height - action.y - action.height)).toBeLessThanOrEqual(2);
  expect(Math.abs(input.height - action.height)).toBeLessThanOrEqual(2);
}

async function fits(page: Page) {
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth - innerWidth),
  ).toBeLessThanOrEqual(1);
}

test.beforeEach(async ({ context, page }) => {
  await installAccountFixture(context);
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.route("**/api/v1/activity-categories", (route) =>
    route.fulfill({
      json: {
        categories: [
          { code: "tech_talk", name_zh: "技术分享", name_en: "Tech Talk" },
          { code: "workshop", name_zh: "工作坊", name_en: "Workshop" },
        ],
      },
    }),
  );
  await page.route("**/api/v1/activities?*", (route) =>
    route.fulfill({ json: { activities: [activity] } }),
  );
  await page.route(`**/api/v1/activities/${slug}`, (route) => route.fulfill({ json: activity }));
});

async function openAdminActivities(page: Page) {
  await page.context().route("**/api/v1/account/permissions", (route) =>
    route.fulfill({
      json: {
        user_id: member.account.id,
        roles: [{ role: "activity_admin", scope: { type: "global" } }],
        permissions: [
          "activity.manage",
          "activity.publish",
          "activity.registration.manage",
          "activity.attendance.manage",
          "activity.audit.read",
        ],
      },
    }),
  );
  await page.route("**/api/v1/admin/activities", (route) =>
    route.request().method() === "POST"
      ? route.fulfill({
          status: 201,
          json: { ...activity, ...route.request().postDataJSON(), status: "draft" },
        })
      : route.fulfill({ json: { activities: [activity] } }),
  );
  await page.route(`**/api/v1/admin/activities/${id}`, (route) =>
    route.fulfill({ json: activity }),
  );
  await page.route("**/registrations", (route) => route.fulfill({ json: { registrations: [] } }));
  await page.goto("/admin/activities");
}

async function openAdminActivity(page: Page) {
  await openAdminActivities(page);
  await page.getByTestId("admin-act-select").click();
}

test("a new activity survives foreground checks but not cancellation or loss of access", async ({
  page,
}) => {
  await openAdminActivities(page);
  const create = page.getByTestId("admin-act-create");
  const name = page.getByTestId("admin-act-title");
  await create.click();
  await name.fill("私有活动草稿");
  await page.locator("#act-cap").fill("12.5");
  await page.locator("#act-desc").fill("未提交的活动说明");
  const permissions = "**/api/v1/account/permissions";
  const check = page.waitForRequest(permissions);
  const release = Promise.withResolvers<void>();
  await page.route(
    permissions,
    async (route) => {
      await release.promise;
      await route.fallback();
    },
    { times: 1 },
  );
  try {
    await page.evaluate(() => window.dispatchEvent(new Event("focus")));
    await check;
    await expect(name).toHaveValue("私有活动草稿");
    await expect(page.locator("#act-desc")).toBeFocused();
  } finally {
    release.resolve();
  }
  await expect(name).toHaveValue("私有活动草稿");
  await expect(page.locator("#act-cap")).toHaveValue("12.5");
  await expect(page.locator("#act-desc")).toHaveValue("未提交的活动说明");
  await page.getByRole("dialog").getByRole("button", { name: "取消" }).click();
  await create.click();
  await expect(name).toHaveValue("");
  await name.fill("撤权前的草稿");
  await page.route(
    permissions,
    (route) => route.fulfill({ json: { user_id: member.account.id, roles: [], permissions: [] } }),
    { times: 1 },
  );
  await page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
  await expect(page.getByRole("main")).toContainText("访问被拒绝");
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await create.click();
  await expect(name).toHaveValue("");
});

test("returning to activity management restores the draft until creation succeeds", async ({
  page,
}) => {
  await openAdminActivities(page);
  await page.getByRole("link", { name: "概览", exact: true }).click();
  await expect(page.getByTestId("account-overview")).toBeVisible();
  await page.getByRole("link", { name: "活动管理", exact: true }).click();
  const create = page.getByTestId("admin-act-create");
  const name = page.getByTestId("admin-act-title");
  await create.click();
  await name.fill("新建工作坊");
  await page.getByTestId("admin-act-slug").fill("fresh-workshop");
  await page.goBack();
  await expect(page.getByTestId("account-overview")).toBeVisible();
  await page.goForward();
  await expect(name).toHaveValue("新建工作坊");
  await page.getByTestId("admin-act-save").click();
  await expect(page.getByTestId("admin-activity-detail")).toContainText("新建工作坊");
  await page.getByRole("button", { name: "返回活动列表" }).click();
  await create.click();
  await expect(name).toHaveValue("");
});

test("the activity date picker and clock preserve local times and reject invalid ranges", async ({
  page,
}) => {
  await openAdminActivities(page);
  await page.getByTestId("admin-act-create").click();
  await page.getByTestId("admin-act-title").fill("活动时间");
  await page.getByTestId("admin-act-slug").fill("calendar-choice");
  for (const name of ["开始时间", "结束时间"]) {
    await page.getByRole("button", { name, exact: true }).click();
    await page.getByRole("button", { name: "今天", exact: true }).click();
  }
  const start = page.getByRole("textbox", { name: "开始时间" });
  const end = page.getByRole("textbox", { name: "结束时间" });
  const save = page.getByTestId("admin-act-save");
  await start.fill("2400");
  await end.fill("1030");
  await save.click();
  await expect(page.getByRole("alert")).toContainText("23:59");
  await start.fill("1030");
  await save.click();
  await expect(page.getByRole("alert")).toContainText("结束时间须晚于开始时间");
  await page.getByRole("button", { name: "调整结束时间" }).click();
  await page.getByRole("listbox", { name: "分钟" }).press("ArrowDown");
  await page.getByRole("button", { name: "完成", exact: true }).click();
  await expect(end).toHaveValue("10:31");
  const request = page.waitForRequest(
    (req) => req.method() === "POST" && req.url().endsWith("/admin/activities"),
  );
  await save.click();
  const payload = (await request).postDataJSON();
  const expected = await page.evaluate(() => {
    const date = new Date();
    date.setHours(10, 30, 0, 0);
    return date.toISOString();
  });
  expect(payload.starts_at).toBe(expected);
  expect(Date.parse(payload.ends_at) - Date.parse(expected)).toBe(60_000);
});

test("checkpoint rotation accepts whole seconds and rejects invalid input without silently clamping it", async ({
  page,
}) => {
  await openAdminActivity(page);
  await page.getByRole("radio", { name: "签到节点" }).click();
  await page.getByTestId("pulse-rotation-edit").click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toContainText("本场间隔保持不变");
  const draft = dialog.getByTestId("pulse-rotation-seconds");
  const save = dialog.getByTestId("pulse-rotation-save");
  await draft.fill("7");
  await expect(save).toBeDisabled();
  await draft.fill("8");
  await expect(save).toBeEnabled();
  await dialog.getByRole("button", { name: "取消" }).click();
  await expect(page.getByTestId("pulse-rotation-summary")).toContainText("每 30 秒换码");
  await page.locator("#cp-title").fill("实践验收");
  const verified = page.waitForResponse("**/api/v1/account/permissions");
  await page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
  await verified;
  await expect(page.locator("#cp-title")).toHaveValue("实践验收");
  const interval = page.getByTestId("pulse-rotation-seconds");
  const create = page.getByRole("button", { name: "新增签到节点" });
  await expect(interval).toHaveValue("30");
  for (const value of ["", "0", "7", "8.5", "1e2", "121"]) {
    await interval.fill(value);
    await expect(create).toBeDisabled();
    await expect(page.getByText("请输入 8 至 120 之间的整数秒数。")).toBeVisible();
  }
  for (const value of ["8", "14", "15"]) {
    await interval.fill(value);
    await expect(create).toBeEnabled();
  }
  await interval.fill("120");
  await page.getByRole("radio", { name: "负责人配置" }).click();
  await expect(page.locator("#org-uid")).toBeVisible();
  await page.getByRole("radio", { name: "签到节点" }).click();
  await expect(page.locator("#cp-title")).toHaveValue("实践验收");
  await expect(interval).toHaveValue("120");
  const endpoint = `**/admin/activities/${id}/checkpoints`;
  await page.route(endpoint, (route) =>
    route.fulfill({ status: 201, json: { ...checkpoint, rotation_seconds: 120 } }),
  );
  const saved = page.waitForRequest(endpoint);
  await create.click();
  expect((await saved).postDataJSON()).toMatchObject({
    title: "实践验收",
    rotation_seconds: 120,
    grace_seconds: 15,
  });
});

test("in-person edits hide meeting controls, translate policy choices and drop stale URLs", async ({
  page,
}) => {
  await openAdminActivity(page);
  await page.getByRole("button", { name: "编辑活动" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.locator("#act-loc")).toHaveValue("A201");
  await expect(dialog.locator("#act-policy")).toHaveCount(0);
  await expect(dialog.locator("#act-online")).toHaveCount(0);
  await dialog.locator("#act-fmt").click();
  await page.getByRole("option", { name: "线上活动", exact: true }).click();
  await expect(dialog.locator("#act-loc")).toHaveCount(0);
  await dialog.locator("#act-online").fill("https://example.org/meeting");
  await dialog.locator("#act-policy").click();
  for (const name of ["仅已报名者", "所有已登录用户", "所有可查看活动的人"]) {
    await expect(page.getByRole("option", { name })).toBeVisible();
  }
  await page.getByRole("option", { name: "所有可查看活动的人" }).click();
  await dialog.locator("#act-fmt").click();
  await page.getByRole("option", { name: "线上线下混合" }).click();
  await expect(dialog.locator("#act-loc")).toHaveValue("A201");
  await expect(dialog.locator("#act-online")).toHaveValue("https://example.org/meeting");
  await dialog.locator("#act-fmt").click();
  await page.getByRole("option", { name: "线下活动", exact: true }).click();
  await dialog.locator("#act-cap").fill("12");
  await page.getByTestId("admin-act-save").click();
  await expect(dialog).toContainText("不能低于已报名人数");
  await dialog.locator("#act-cap").fill("20");
  const saved = page.waitForRequest(
    (req) => req.method() === "PUT" && req.url().endsWith(`/${id}`),
  );
  await page.getByTestId("admin-act-save").click();
  expect((await saved).postDataJSON()).toMatchObject({
    format: "offline",
    location: "A201",
    online_url: null,
    online_access_policy: "registered",
  });
});

test("phone filters and calendar controls fit without scrolling sideways", async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 640 });
  await page.goto("/activities");
  await expect(page.getByTestId("activity-list-row")).toBeVisible();
  await expect(page.locator(".xca-document-scrollbar")).toBeHidden();
  const past = page.getByRole("radio", { name: "历史活动" });
  await expect(past).toBeInViewport({ ratio: 1 });
  await past.click();
  await expect(past).toBeChecked();
  await page.getByRole("radio", { name: "日历" }).click();
  const calendar = page.getByTestId("activity-calendar");
  await calendar.scrollIntoViewIfNeeded();
  await expect(calendar.getByRole("button", { name: "下个月" })).toBeInViewport({ ratio: 1 });
  await fits(page);

  await page.setViewportSize({ width: 768, height: 900 });
  await expect(page.locator(".xca-document-scrollbar")).toHaveCSS("visibility", "visible");
  await expect(past).toBeChecked();
});

test("a projected QR is decoded locally, verified and only then explicitly submitted", async ({
  page,
  baseURL,
}) => {
  const token = "x".repeat(43);
  const now = new Date().toISOString();
  const expires = new Date(Date.now() + 60_000).toISOString();
  await page.route("**/pulse/display*", (route) =>
    route.fulfill({
      json: {
        ...scan,
        stats: { checked_in_count: 2, eligible_count: 18, attendance_rate: 11 },
        server_now: now,
        challenge: {
          qr_url: `${baseURL}/activities/${slug}/checkin#pulse=${token}`,
          manual_code: "2AB-3CD",
          expires_at: expires,
          rotation_seconds: 60,
        },
      },
    }),
  );
  await page.goto(`/activities/${slug}/pulse`);
  const qr = await page.getByTestId("pulse-qr-svg").screenshot();
  await page.route("**/pulse/context", (route) =>
    route.fulfill({
      json: {
        ...scan,
        challenge_valid: route.request().postDataJSON().qr_token === token,
        server_now: now,
        expires_at: expires,
      },
    }),
  );
  let submitted: unknown;
  await page.route("**/pulse/checkin", (route) => {
    submitted = route.request().postDataJSON();
    return route.fulfill({ json: pass });
  });
  await page.goto("/activities");
  await expect(page.getByRole("link", { name: title })).toHaveCount(1);
  await aligned(
    page.getByPlaceholder(/搜索活动/),
    page.getByRole("button", { name: "搜索", exact: true }),
  );
  await page.getByTestId("activity-scan").click();
  await page
    .getByTestId("pulse-image")
    .setInputFiles({ name: "qr.png", mimeType: "image/png", buffer: qr });
  await expect(page.getByTestId("pulse-confirm-btn")).toBeVisible();
  await expect(page.getByRole("tab", { name: "活动中心", selected: true })).toBeVisible();
  expect(new URL(page.url()).hash).toBe("");
  expect(submitted).toBeUndefined();
  await page.getByTestId("pulse-confirm-btn").click();
  await expect(page.getByTestId("pulse-checkin-success")).toBeVisible();
  await expect(page.getByTestId("activity-pass-card")).toContainText("已完成活动参与要求");
  await expect(page.getByTestId("activity-pass-checkpoint")).toContainText("动态二维码");
  expect(submitted).toEqual({ activity_id: id, checkpoint_id: checkpoint.id, qr_token: token });
  await capturePass(page.getByTestId("activity-pass-card"));
});

test("Activity Pass separates optional, revoked and pending marks from required progress", async ({
  page,
}) => {
  const marks: CheckpointMark[] = [
    entry,
    {
      ...entry,
      checkpoint_id: "talk",
      title: "项目交流",
      kind: "checkpoint",
      required: false,
      is_late: true,
      verification_method: "code_passkey",
    },
    {
      ...entry,
      checkpoint_id: "lab",
      title: "实践验收",
      kind: "checkpoint",
      status: "revoked",
      verification_method: "manual",
    },
    {
      ...entry,
      checkpoint_id: "exit",
      title: "离场签退",
      kind: "check_out",
      status: "pending",
      checked_in_at: null,
      verification_method: null,
    },
  ];
  await page.route(`**/account/activities/${id}/pass`, (route) =>
    route.fulfill({
      json: { ...pass, completed: false, required_count: 3, checkpoints: marks },
    }),
  );
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
  await page.goto(`/activities/${slug}`);
  const header = page.locator(".site-header");
  await expect(header).toHaveCSS("backdrop-filter", /blur\(/);
  const tabs = page.locator(".activity-tabs");
  const clearance = await tabs.evaluate((el) => {
    const control = el.firstElementChild;
    return control ? el.getBoundingClientRect().bottom - control.getBoundingClientRect().bottom : 0;
  });
  expect(clearance).toBeGreaterThanOrEqual(14);
  await page.getByTestId("activity-view-pass-btn").click();
  const card = page.getByTestId("activity-pass-card");
  await expect(page.getByRole("dialog")).toHaveCSS("backdrop-filter", /blur\(/);
  await expect(header).toHaveCSS("backdrop-filter", "none");
  await expect(card.getByRole("progressbar")).toHaveAttribute("aria-valuenow", "1");
  await expect(card.getByRole("progressbar")).toHaveAttribute("aria-valuemax", "3");
  const rows = card.getByTestId("activity-pass-checkpoint");
  await expect(rows.filter({ hasText: "项目交流" })).toContainText("可选");
  await expect(rows.filter({ hasText: "项目交流" })).toContainText("迟到");
  await expect(rows.filter({ hasText: "实践验收" })).toContainText("已撤销");
  await expect(rows.filter({ hasText: "离场签退" })).toContainText("未签到");
  await capturePass(card);
  await page.getByRole("button", { name: "关闭", exact: true }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(header).toHaveCSS("backdrop-filter", /blur\(/);
});

test("an optional-only Activity Pass fits a narrow dark dialog without zero progress or stale attendance", async ({
  page,
  baseURL,
}) => {
  await page.context().addCookies([{ name: "xca-locale", value: "en", url: baseURL }]);
  await page.setViewportSize({ width: 375, height: 812 });
  await page.emulateMedia({ colorScheme: "dark" });
  const record: ActivityPass = {
    ...pass,
    activity_title: "Open Source Workshop: From your first patch to a release",
    location: "",
    display_name: "Volunteer Contributor",
    login_name: "member-with-a-long-login-name",
    completed: false,
    completed_count: 0,
    required_count: 0,
    first_checked_in_at: null,
    checkpoints: [
      { ...entry, title: "Workshop orientation desk", status: "revoked", required: false },
    ],
  };
  await page.route(`**/account/activities/${id}/pass`, (route) => route.fulfill({ json: record }));
  await page.goto(`/activities/${slug}`);
  await page.getByTestId("activity-view-pass-btn").click();
  const card = page.getByTestId("activity-pass-card");
  await expect(card).toContainText("No valid check-in");
  await expect(card).toContainText("Revoked");
  await expect(card.getByRole("progressbar")).toHaveCount(0);
  await expect(card).not.toContainText("0 / 0");
  for (const text of ["@member-with-a-long-login-name", "Workshop orientation desk"]) {
    const lines = await card.getByText(text, { exact: true }).evaluate((el) => {
      const range = document.createRange();
      range.selectNodeContents(el);
      return range.getClientRects().length;
    });
    expect(lines).toBe(1);
  }
  await capturePass(card);
});

test("closed and waitlisted check-ins explain why; invalid QR still permits a fresh manual code", async ({
  page,
}) => {
  const url = `/activities/${slug}/checkin`;
  let state: Partial<typeof scan> = { session_status: "paused" };
  await page.route("**/pulse/context", (route) =>
    route.fulfill({
      json: {
        ...scan,
        ...state,
        challenge_valid: route.request().postDataJSON().code === "2AB-3CD",
      },
    }),
  );
  await page.goto(url);
  await expect(page.getByTestId("pulse-checkin-page")).toContainText("签到已暂停");
  await expect(page.getByTestId("pulse-code-input")).toHaveCount(0);
  state = { my_registration_status: "waitlisted", eligible: false };
  await page.reload();
  await expect(page.getByTestId("pulse-checkin-page")).toContainText("候补");
  state = {};
  await page.goto("about:blank");
  await page.goto(`${url}#pulse=${"z".repeat(43)}`);
  await expect(page.getByTestId("pulse-checkin-error")).toContainText("失效");
  const code = page.getByTestId("pulse-code-input");
  await aligned(code, page.getByTestId("pulse-verify-code-btn"));
  await page.setViewportSize({ width: 375, height: 812 });
  await fits(page);
  await expect(page.getByTestId("pulse-camera")).toBeVisible();
  await aligned(code, page.getByTestId("pulse-verify-code-btn"));
  await code.fill("2AB-3CD");
  await page.getByTestId("pulse-verify-code-btn").click();
  await expect(page.getByTestId("pulse-confirm-btn")).toBeVisible();
  await expect(page.getByTestId("pulse-checkin-error")).toHaveCount(0);
});

test("camera verifies the live QR and releases the preview before confirmation", async ({
  baseURL,
}, info) => {
  const token = "a".repeat(43);
  const matrix = encodeQRCode(`${baseURL}/activities/${slug}/checkin#pulse=${token}`);
  const file = info.outputPath("camera.y4m");
  const frame = Buffer.alloc(640 * 480 * 1.5, 128);
  frame.fill(235, 0, 640 * 480);
  const scale = 6;
  const inset = (480 - scale * matrix.size) / 2;
  for (const [row, modules] of matrix.modules.entries()) {
    for (const [col, dark] of modules.entries()) {
      if (!dark) continue;
      for (let y = 0; y < scale; y++) {
        const start = (inset + row * scale + y) * 640 + 80 + inset + col * scale;
        frame.fill(16, start, start + scale);
      }
    }
  }
  await writeFile(
    file,
    Buffer.concat([Buffer.from("YUV4MPEG2 W640 H480 F10:1 Ip A1:1 C420jpeg\nFRAME\n"), frame]),
  );
  const browser = await chromium.launch({
    args: [
      "--use-fake-device-for-media-stream",
      "--use-fake-ui-for-media-stream",
      `--use-file-for-fake-video-capture=${file}`,
    ],
  });
  try {
    const context = await browser.newContext({ baseURL });
    await installAccountFixture(context);
    const page = await context.newPage();
    await page.route("**/pulse/context", (route) =>
      route.fulfill({
        json: {
          ...scan,
          require_passkey: true,
          challenge_valid: route.request().postDataJSON().qr_token === token,
        },
      }),
    );
    await page.goto(`/activities/${slug}/checkin`);
    await page.getByTestId("pulse-camera").click();
    await expect(page.getByTestId("pulse-confirm-passkey-btn")).toBeVisible();
    await expect(page.getByTestId("pulse-confirm-btn")).toHaveCount(0);
    await expect(page.locator("video")).toHaveCount(0);
  } finally {
    await browser.close();
  }
});

test("activity detail explains closed registration and prevents an impossible cancellation", async ({
  page,
}) => {
  await page.route(`**/api/v1/activities/${slug}`, (route) =>
    route.fulfill({
      json: {
        ...activity,
        status: "completed",
        registration_open: false,
        pulse_open: false,
      },
    }),
  );
  await page.setViewportSize({ width: 375, height: 812 });
  await page.goto(`/activities/${slug}`);
  await expect(page.getByTestId("activity-detail")).toContainText("活动已结束");
  await expect(page.getByTestId("activity-cancel-reg-btn")).toHaveCount(0);
  await expect(page.getByTestId("activity-enter-pulse")).toHaveCount(0);
  await page.getByRole("combobox", { name: "展示方式" }).click();
  await page.getByRole("option", { name: "活动议程" }).click();
  await expect(page.getByText("暂未配置议程安排。")).toBeVisible();
  await fits(page);
  await page.getByRole("tab", { name: "活动中心", selected: true }).click();
  await expect(page.getByRole("link", { name: title })).toBeVisible();
  await aligned(
    page.getByPlaceholder(/搜索活动/),
    page.getByRole("button", { name: "搜索", exact: true }),
  );
  await fits(page);
});
