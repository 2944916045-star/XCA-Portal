import { expect, type Page, test } from "@playwright/test";
import type { components } from "../../../backend/api/openapi.generated";
import {
  installAccountFixture,
  member,
  openAccount,
  profileLink,
  returnFocus,
  save,
  sectionsButton,
} from "../support/account-center";

type CodeRequest = components["schemas"]["AccountProfileCodeRequest"];
const currentFlow = "a".repeat(32);
const newFlow = "b".repeat(32);

async function interceptCodes(page: Page) {
  const requests: CodeRequest[] = [];
  await page.route("**/api/v1/account/profile/code", (route) => {
    const input: CodeRequest = route.request().postDataJSON();
    requests.push(input);
    return route.fulfill({
      status: 202,
      headers: { "Retry-After": "30" },
      json: {
        flow_id: input.target === "current" ? currentFlow : newFlow,
        expires_at: new Date(Date.now() + 300_000).toISOString(),
      },
    });
  });
  return requests;
}

async function select(
  page: Page,
  field: "college" | "major" | "class-year" | "class-number",
  name: string,
) {
  await page.getByTestId(`profile-${field}`).click();
  await page.getByRole("option", { name, exact: true }).click();
}

test("mobile profile links college and major, then verifies academic edits with the current email", async ({
  page,
  context,
}) => {
  const fixture = await installAccountFixture(context);
  const codes = await interceptCodes(page);
  await page.setViewportSize({ width: 375, height: 812 });
  await openAccount(page);
  await sectionsButton(page).click();
  await profileLink(page).click();
  const send = page.getByTestId("profile-current-send");
  const major = page.getByRole("combobox", { name: "专业" });
  await expect(page.getByTestId("profile-email")).toHaveValue(member.profile.email);
  await expect(major).toBeDisabled();
  await expect(send).toHaveCount(0);
  await select(page, "college", "信息学院");
  await select(page, "major", "软件工程");
  await select(page, "college", "法学院");
  await expect(send).toBeDisabled();
  await major.click();
  await expect(page.getByRole("option", { name: "软件工程" })).toHaveCount(0);
  await page.getByRole("option", { name: "法学", exact: true }).click();
  await expect(page.getByTestId("profile-class-number")).toBeDisabled();
  await select(page, "class-year", "2015 级");
  await expect(send).toBeDisabled();
  await expect(save(page)).toBeDisabled();
  await page.getByTestId("profile-class-number").click();
  await expect(page.getByRole("option")).toHaveText(["1 班", "2 班", "3 班", "4 班"]);
  await page.getByRole("option", { name: "1 班", exact: true }).click();
  await expect(page.getByTestId("profile-new-send")).toHaveCount(0);
  await expect(save(page)).toBeDisabled();
  await send.click();
  await page.getByTestId("profile-current-code").fill("012345");
  await expect(send).toBeDisabled();
  expect(codes).toEqual([{ version: 1, target: "current" }]);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(
    true,
  );
  await save(page).click();
  await expect(page.getByTestId("profile-notice")).toHaveAttribute("data-code", "saved");
  expect(fixture.writes).toEqual([
    {
      version: 1,
      display_name: member.profile.display_name,
      avatar_style: member.profile.avatar_style,
      bio: member.profile.bio,
      college: "法学院",
      major: "法学",
      class_name: "2015级1班",
      flow_id: currentFlow,
      code: "012345",
    },
  ]);
  await expect(send).toHaveCount(0);
  await expect(page.getByTestId("profile-class-year")).toContainText("2015 级");
  await expect(page.getByTestId("profile-class-number")).toContainText("1 班");
  await select(page, "class-year", "不填写");
  await expect(page.getByTestId("profile-class-number")).toBeDisabled();
  await select(page, "college", "不填写学院和专业");
  await expect(major).toBeDisabled();
  await expect(send).toBeEnabled();
  await expect(save(page)).toBeDisabled();
  await page.getByTestId("profile-reset").click();
  await expect(send).toHaveCount(0);
  await major.click();
  await expect(page.getByRole("option", { name: "法学", selected: true })).toBeVisible();
});

test("entry years start in 2015 and open on October 1 in Beijing even in an open editor", async ({
  page,
  context,
}) => {
  await installAccountFixture(context);
  await page.clock.install({ time: new Date("2028-09-30T15:59:00Z") });
  await openAccount(page);
  await profileLink(page).click();
  const year = page.getByTestId("profile-class-year");
  await year.click();
  await expect(page.getByRole("option")).toHaveText([
    "不填写",
    ...Array.from({ length: 13 }, (_, i) => `${2027 - i} 级`),
  ]);
  await page.keyboard.press("Escape");
  await page.clock.fastForward(60_000);
  await year.click();
  await expect(page.getByRole("option", { name: "2029 级" })).toHaveCount(0);
  await page.getByRole("option", { name: "2028 级" }).click();
  await select(page, "class-number", "4 班");
  await expect(page.getByTestId("profile-current-send")).toBeEnabled();
  await select(page, "class-year", "2015 级");
  await expect(page.getByTestId("profile-class-number")).toContainText("4 班");
});

test("editing a biography preserves a previous free-text class until explicitly cleared", async ({
  page,
  context,
}) => {
  const fixture = await installAccountFixture(context);
  if (!fixture.account) throw new Error("Missing signed-in profile");
  fixture.account.profile.class_name = "电商甲班";
  await openAccount(page);
  await profileLink(page).click();
  await expect(page.getByText("原班级：电商甲班")).toBeVisible();
  await page.getByTestId("profile-bio").fill("Changed");
  await save(page).click();
  await expect(page.getByTestId("profile-notice")).toHaveAttribute("data-code", "saved");
  expect(fixture.writes[0]?.class_name).toBe("电商甲班");
  await page.getByRole("button", { name: "清空班级" }).click();
  await expect(page.getByTestId("profile-current-send")).toBeEnabled();
  await expect(save(page)).toBeDisabled();
});

test("changing the sign-in email requires two codes and keeps the draft after rejection", async ({
  page,
  context,
  baseURL,
}) => {
  if (!baseURL) throw new Error("Missing browser origin");
  await context.addCookies([{ name: "xca-locale", value: "en", url: baseURL }]);
  const fixture = await installAccountFixture(context);
  const codes = await interceptCodes(page);
  await openAccount(page);
  await profileLink(page).click();
  await select(page, "college", "信息学院");
  await select(page, "major", "网络工程");
  const email = page.getByTestId("profile-email");
  await email.fill("New@Example.test");
  await expect(page.getByText(`Current sign-in email: ${member.profile.email}`)).toBeVisible();
  const current = page.getByTestId("profile-current-code");
  const next = page.getByTestId("profile-new-code");
  await page.getByTestId("profile-current-send").click();
  await current.fill("012345");
  await expect(save(page)).toBeDisabled();
  await page.getByTestId("profile-new-send").click();
  await next.fill("000000");
  expect(codes).toEqual([
    { version: 1, target: "current", new_email: "new@example.test" },
    { version: 1, target: "new", new_email: "new@example.test" },
  ]);
  await page.route(
    "**/api/v1/account/profile",
    (route) => route.fulfill({ status: 400, json: { error: { code: "invalid_or_expired_code" } } }),
    { times: 1 },
  );
  await save(page).click();
  await expect(page.getByTestId("profile-notice")).toHaveAttribute("data-code", "invalidCode");
  await expect(current).toHaveValue("");
  await expect(next).toHaveValue("");
  await expect(email).toHaveValue("New@Example.test");
  await expect(save(page)).toBeDisabled();
  await current.fill("012345");
  await next.fill("654321");
  await save(page).click();
  await expect(page.getByTestId("profile-notice")).toHaveAttribute("data-code", "saved");
  await expect(email).toHaveValue("new@example.test");
  await expect(current).toHaveCount(0);
  await expect(next).toHaveCount(0);
  expect(fixture.writes).toHaveLength(1);
  expect(fixture.writes[0]).toMatchObject({
    college: "信息学院",
    major: "网络工程",
    flow_id: currentFlow,
    code: "012345",
    new_email: "new@example.test",
    new_flow_id: newFlow,
    new_code: "654321",
  });
});

test("rate-limited profile requests can be retried, but retaining a draft requires fresh verification", async ({
  page,
  context,
}) => {
  const fixture = await installAccountFixture(context);
  await interceptCodes(page);
  await page.route(
    "**/api/v1/account/profile/code",
    (route) =>
      route.fulfill({
        status: 429,
        headers: { "Retry-After": "1" },
        json: { error: { code: "rate_limited" } },
      }),
    { times: 1 },
  );
  await openAccount(page);
  await profileLink(page).click();
  await select(page, "class-year", "2020 级");
  await select(page, "class-number", "2 班");
  const send = page.getByTestId("profile-current-send");
  await send.click();
  await expect(page.getByTestId("account-profile")).toContainText("请求过于频繁");
  await expect(send).toBeEnabled();
  await send.click();
  const code = page.getByTestId("profile-current-code");
  await code.fill("123456");
  await expect(save(page)).toBeEnabled();
  fixture.account = {
    ...member,
    profile: {
      ...member.profile,
      version: 2,
      college: "信息学院",
      major: "软件工程",
      email: "updated@example.test",
    },
  };
  await returnFocus(page);
  await expect(page.getByTestId("profile-conflict")).toBeVisible();
  await expect(page.getByTestId("account-profile")).toContainText("updated@example.test");
  await expect(code).toHaveCount(0);
  await page.getByTestId("profile-conflict-keep").click();
  await expect(page.getByTestId("profile-class-year")).toContainText("2020 级");
  await expect(page.getByTestId("profile-class-number")).toContainText("2 班");
  await expect(page.getByTestId("profile-email")).toHaveValue("updated@example.test");
  await expect(code).toHaveValue("");
  await expect(code).toBeDisabled();
  await expect(save(page)).toBeDisabled();
  expect(fixture.writes).toHaveLength(0);
  await page.getByTestId("profile-major").click();
  await expect(page.getByRole("option", { name: "软件工程", selected: true })).toBeVisible();
});
