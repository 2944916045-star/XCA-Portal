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
  category: "workshop",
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
  category: "workshop",
  checkpoint_id: checkpoint.id,
  checkpoint_title: checkpoint.title,
  session_status: "open",
  allow_qr: true,
  allow_code: true,
  authenticated: true,
  eligible: true,
  require_registration: true,
  my_registration_status: "registered",
  user_display_name: member.profile.display_name,
  user_login_name: member.account.login_name,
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
  category: "workshop",
  location: activity.location,
  user_id: member.account.id,
  display_name: member.profile.display_name,
  login_name: member.account.login_name,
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
  await page.route("**/api/v1/activities?*", (route) =>
    route.fulfill({ json: { activities: [activity] } }),
  );
  await page.route(`**/api/v1/activities/${slug}`, (route) => route.fulfill({ json: activity }));
});

async function openAdminActivity(page: Page) {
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
    route.fulfill({ json: { activities: [activity] } }),
  );
  await page.route(`**/api/v1/admin/activities/${id}`, (route) =>
    route.fulfill({ json: activity }),
  );
  await page.route("**/registrations", (route) => route.fulfill({ json: { registrations: [] } }));
  await page.goto("/admin/activities");
  await page.getByTestId("admin-act-select").click();
}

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
    checkpoints: [{ ...entry, title: "Welcome desk", status: "revoked", required: false }],
  };
  await page.route(`**/account/activities/${id}/pass`, (route) => route.fulfill({ json: record }));
  await page.goto(`/activities/${slug}`);
  await page.getByTestId("activity-view-pass-btn").click();
  const card = page.getByTestId("activity-pass-card");
  await expect(card).toContainText("No valid check-in");
  await expect(card).toContainText("Revoked");
  await expect(card.getByRole("progressbar")).toHaveCount(0);
  await expect(card).not.toContainText("0 / 0");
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
  await fits(page);
  await page.getByRole("tab", { name: "活动中心", selected: true }).click();
  await expect(page.getByRole("link", { name: title })).toBeVisible();
  await aligned(
    page.getByPlaceholder(/搜索活动/),
    page.getByRole("button", { name: "搜索", exact: true }),
  );
  await fits(page);
});
