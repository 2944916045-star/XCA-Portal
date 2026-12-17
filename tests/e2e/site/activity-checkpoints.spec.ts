import { expect, test } from "@playwright/test";
import type { ActivityCheckpoint } from "../../../app/features/activity/types";
import { installAccountFixture, member } from "../support/account-center";

const id = "fcaa5388-329b-41eb-896f-e74a8e264781";
const path = `**/api/v1/admin/activities/${id}`;
const original: ActivityCheckpoint = {
  id: "4fe18efc-9765-4def-a9a9-ca6a6f016c85",
  activity_id: id,
  title: "入场",
  kind: "check_in",
  sort_order: 0,
  required_for_completion: true,
  require_passkey: false,
  allow_qr: true,
  allow_code: true,
  require_registration: true,
  rotation_seconds: 30,
  grace_seconds: 15,
  opens_at: null,
  closes_at: null,
  late_after: null,
  session_status: null,
};
const activity = {
  id,
  slug: "campus-workshop",
  title: "开源工作坊",
  status: "published",
  categories: ["workshop"],
  format: "offline",
  version: 2,
  starts_at: "2030-06-01T01:00:00Z",
  ends_at: "2030-06-01T03:00:00Z",
};

test.beforeEach(async ({ context, page }) => {
  await installAccountFixture(context);
  await context.route("**/api/v1/account/permissions", (route) =>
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
  await page.route("**/api/v1/activity-categories", (route) =>
    route.fulfill({
      json: { categories: [{ code: "workshop", name_zh: "工作坊", name_en: "Workshop" }] },
    }),
  );
  await page.route("**/api/v1/admin/activities", (route) =>
    route.fulfill({ json: { activities: [activity] } }),
  );
  await page.route("**/registrations", (route) => route.fulfill({ json: { registrations: [] } }));
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.goto("/admin/activities");
});

test("a checkpoint can be edited after creation and deleted only after confirmation", async ({
  page,
}) => {
  const newId = "46963852-812f-4136-9a68-98f73a7816f4";
  const endpoint = `${path}/checkpoints/${newId}`;
  const hidden = {
    allow_qr: false,
    allow_code: true,
    require_registration: false,
    sort_order: 7,
    grace_seconds: 0,
    opens_at: "2030-06-01T01:30:00Z",
    closes_at: "2030-06-01T02:30:00Z",
    late_after: "2030-06-01T02:00:00Z",
  };
  const checkpoints = [original];
  await page.route(path, (route) => route.fulfill({ json: { ...activity, checkpoints } }));
  await page.route(`${path}/checkpoints`, (route) => {
    const input = route.request().postDataJSON();
    const saved = { ...original, ...input, ...hidden, id: newId };
    checkpoints.push(saved);
    return route.fulfill({ status: 201, json: saved });
  });
  let deleted = false;
  await page.route(endpoint, (route) => {
    const request = route.request();
    expect(request.headers()["x-xca-expected-user"]).toBe(member.account.id);
    if (request.method() === "DELETE") {
      deleted = true;
      checkpoints.pop();
      return route.fulfill({ status: 204 });
    }
    expect(request.method()).toBe("PUT");
    checkpoints[1] = { ...checkpoints[1], ...request.postDataJSON() };
    return route.fulfill({ json: checkpoints[1] });
  });
  await page.getByTestId("admin-act-select").click();
  await page.getByRole("radio", { name: "签到节点" }).click();
  const remove = page.getByRole("button", { name: "删除签到节点" });
  await expect(remove).toBeDisabled();
  await page.locator("#cp-title").fill("实践验收");
  await page.getByRole("button", { name: "新增签到节点" }).click();
  await expect(page.getByText("实践验收", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "编辑签到节点" }).last().click();
  const dialog = page.getByRole("dialog");
  const title = dialog.getByLabel("节点名称");
  await expect(title).toHaveValue("实践验收");
  await title.fill("签退确认");
  await dialog.getByRole("combobox").click();
  await page.getByRole("option", { name: "离场签退" }).click();
  await dialog.getByRole("checkbox", { name: "需 Passkey 验证" }).check();
  await dialog.getByRole("checkbox", { name: "完成必需" }).uncheck();
  await dialog.getByTestId("pulse-rotation-seconds").fill("12");
  const update = page.waitForRequest(endpoint);
  await dialog.getByRole("button", { name: "保存" }).click();
  expect((await update).postDataJSON()).toEqual({
    ...hidden,
    title: "签退确认",
    kind: "check_out",
    required_for_completion: false,
    require_passkey: true,
    rotation_seconds: 12,
  });
  await expect(page.getByText("签退确认", { exact: true })).toBeVisible();
  await remove.last().click();
  await expect(dialog).toContainText("签退确认");
  await dialog.getByRole("button", { name: "取消" }).click();
  await expect(dialog).toHaveCount(0);
  expect(deleted).toBe(false);
  await remove.last().click();
  await dialog.getByRole("button", { name: "确认删除" }).click();
  await expect(page.getByText("签退确认", { exact: true })).toHaveCount(0);
  expect(deleted).toBe(true);
  await expect(remove).toBeDisabled();
});

test("a new session blocks stale deletion and leaves only rotation editable", async ({ page }) => {
  const second = { ...original, id: "66963852-812f-4136-9a68-98f73a7816f4", title: "验收" };
  let used = false;
  await page.route(path, (route) =>
    route.fulfill({
      json: {
        ...activity,
        checkpoints: [
          original,
          { ...second, has_history: used, session_status: used ? "open" : null },
        ],
      },
    }),
  );
  const endpoint = `${path}/checkpoints/${second.id}`;
  await page.route(endpoint, (route) => {
    if (route.request().method() === "PUT") {
      second.rotation_seconds = route.request().postDataJSON().rotation_seconds;
      return route.fulfill({ json: { ...second, has_history: used } });
    }
    used = true;
    return route.fulfill({ status: 409, json: { error: { code: "checkpoint_session_active" } } });
  });
  await page.getByTestId("admin-act-select").click();
  await page.getByRole("radio", { name: "签到节点" }).click();
  const remove = page.getByRole("button", { name: "删除签到节点" }).last();
  await remove.click();
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("button", { name: "确认删除" }).click();
  await expect(dialog.getByRole("alert")).toContainText("关闭签到");
  await dialog.getByRole("button", { name: "取消" }).click();
  await expect(remove).toBeDisabled();
  await page.getByRole("button", { name: "编辑签到节点" }).last().click();
  await expect(dialog.getByLabel("节点名称")).toBeDisabled();
  await expect(dialog).toContainText("只能调整换码间隔");
  await dialog.getByTestId("pulse-rotation-seconds").fill("20");
  const update = page.waitForRequest(endpoint);
  await dialog.getByRole("button", { name: "保存" }).click();
  const saved = (await update).postDataJSON();
  expect(saved).not.toHaveProperty("has_history");
  expect(saved).toMatchObject({ title: "验收", kind: "check_in", rotation_seconds: 20 });
  await expect(page.getByTestId("pulse-rotation-summary").last()).toContainText("每 20 秒");
});

test("a closed checkpoint can be deleted with an audit trail while a paused one cannot", async ({
  page,
}) => {
  const closed = { ...original, has_history: true };
  const paused = {
    ...original,
    id: "66963852-812f-4136-9a68-98f73a7816f4",
    title: "验收",
    has_history: true,
    session_status: "paused",
  };
  let deleted = false;
  await page.route(path, (route) =>
    route.fulfill({ json: { ...activity, checkpoints: deleted ? [paused] : [closed, paused] } }),
  );
  await page.route(`${path}/checkpoints/${closed.id}`, (route) => {
    expect(route.request().method()).toBe("DELETE");
    deleted = true;
    return route.fulfill({ status: 204 });
  });
  await page.route(`**/admin/activities/audit?activity_id=${id}`, (route) =>
    route.fulfill({
      json: {
        events: [
          {
            id: "f63de85b-d112-4978-b769-7383117f69bf",
            occurred_at: "2030-06-01T02:00:00Z",
            operation: "activity.checkpoint.deleted",
            actor_id: member.account.id,
            target_id: closed.id,
            before_state: closed.kind,
            after_state: "deleted",
          },
        ],
      },
    }),
  );
  await page.getByTestId("admin-act-select").click();
  await page.getByRole("radio", { name: "签到节点" }).click();
  const remove = page.getByRole("button", { name: "删除签到节点" });
  await expect(remove.last()).toBeDisabled();
  await expect(page.getByText(/请先在现场控制台关闭签到/)).toBeVisible();
  await remove.first().click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toContainText("签到记录会保留");
  await expect(dialog).toContainText("活动审计");
  await dialog.getByRole("button", { name: "确认删除" }).click();
  await expect(page.getByText(closed.title, { exact: true })).toHaveCount(0);
  expect(deleted).toBe(true);
  await page.getByRole("radio", { name: "活动审计" }).click();
  await page.getByText("删除签到节点", { exact: true }).click();
  await expect(page.getByText(`目标 ID: ${closed.id}`)).toBeVisible();
  await expect(page.getByText(`操作者账号 ID: ${member.account.id}`)).toBeVisible();
});
