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
  securityLink,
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

test("an unfinished member profile resumes after reload and closes only after a successful save", async ({
  page,
  context,
}) => {
  const fixture = await installAccountFixture(context);
  if (!fixture.account) throw new Error("Missing member");
  fixture.setupPending = true;
  await page.addInitScript(() => {
    Reflect.deleteProperty(AbortSignal, "any");
    Reflect.deleteProperty(AbortSignal, "timeout");
  });
  fixture.account.profile.real_name = "";
  Object.assign(fixture.account.profile, { college: "", major: "", class_name: "" });
  const codes = await interceptCodes(page);
  await page.setViewportSize({ width: 375, height: 812 });
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.goto("/account");
  await expect(page).toHaveURL(/\/account\/setup$/);
  await expect(page.getByRole("heading", { name: "完善成员档案" })).toBeVisible();
  await expect(page.getByRole("tab", { name: "个人中心" })).toHaveAttribute(
    "aria-selected",
    "true",
  );
  const ssr = await page.request.get("/account/setup");
  expect(ssr.headers()["cache-control"]).toContain("no-store");
  expect(await ssr.text()).not.toContain(member.profile.email);
  await page.reload();
  const real = page.getByTestId("profile-real-name");
  const login = page.getByTestId("profile-login-name");
  await expect(real).toHaveValue("");
  await expect(login).toHaveValue(member.profile.login_name);
  await expect(page.getByTestId("profile-email")).toHaveCount(0);
  await expect(page.getByTestId("profile-avatar-style")).toHaveCount(0);
  await expect(page.getByTestId("profile-bio")).toHaveCount(0);
  await expect(
    page.getByTestId("account-profile").getByRole("button", { name: /头像|简介/ }),
  ).toHaveCount(0);
  await expect(save(page)).toBeDisabled();
  await real.fill("  林一  ");
  await login.fill("Root");
  await expect(page.getByText(/系统保留名/)).toBeVisible();
  await login.fill("Used");
  await select(page, "college", "信息学院");
  await select(page, "major", "软件工程");
  await expect(save(page)).toBeDisabled();
  await select(page, "class-year", "2015 级");
  await expect(save(page)).toBeDisabled();
  await select(page, "class-number", "2 班");
  await page.route(
    "**/api/v1/account/profile",
    (route) =>
      route.fulfill({
        status: 409,
        json: { error: { code: "login_name_unavailable" } },
      }),
    { times: 1 },
  );
  await save(page).click();
  await expect(page.getByText("该用户名已被占用，请换一个。")).toBeVisible();
  await expect(real).toHaveValue("  林一  ");
  await expect(page.getByTestId("profile-major")).toContainText("软件工程");
  await login.fill("Xca_User-05");
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await save(page).press("Enter");
  await expect(page).toHaveURL(/\/account$/);
  const identity = page.getByTestId("account-identity");
  await expect(identity.getByRole("heading")).toHaveText("林一");
  await expect(identity).toContainText("@xca_user-05");
  expect(fixture.writes).toEqual([
    {
      login_name: "xca_user-05",
      real_name: "林一",
      college: "信息学院",
      major: "软件工程",
      class_name: "2015级2班",
      bio: member.profile.bio,
      avatar_style: member.profile.avatar_style,
      version: 1,
    },
  ]);
  expect(codes).toEqual([]);
  await page.goto("/account/setup");
  await expect(page).toHaveURL(/\/account$/);
  await expect(identity).toContainText(member.profile.bio);
});

test("ordinary accounts bypass setup and can change their username without a real name or email verification", async ({
  page,
  context,
}) => {
  const fixture = await installAccountFixture(context);
  if (!fixture.account) throw new Error("Missing account");
  fixture.account.membership = null;
  fixture.account.profile.real_name = "";
  Object.assign(fixture.account.profile, { college: "", major: "" });
  const codes = await interceptCodes(page);
  await page.goto("/account/setup");
  await expect(page).toHaveURL(/\/account$/);
  await profileLink(page).click();
  await page.getByTestId("profile-login-name").fill("Public_Name");
  await expect(save(page)).toBeDisabled();
  await select(page, "college", "信息学院");
  await expect(save(page)).toBeDisabled();
  await select(page, "major", "软件工程");
  await save(page).click();
  await expect(page.getByTestId("profile-notice")).toHaveAttribute("data-code", "saved");
  await page.reload();
  await expect(page.getByTestId("profile-login-name")).toHaveValue("public_name");
  await expect(page.getByTestId("profile-real-name")).toHaveValue("");
  expect(codes).toEqual([]);
});

test("required markers and validation messages keep both rows of academic controls aligned", async ({
  page,
  context,
}) => {
  const fixture = await installAccountFixture(context);
  if (!fixture.account) throw new Error("Missing account");
  Object.assign(fixture.account.profile, { college: "", major: "", class_name: "" });
  await openAccount(page);
  await profileLink(page).click();
  const controls = page.getByTestId("account-profile").getByRole("combobox");
  await expect(controls).toHaveCount(4);
  const positions = () =>
    controls.evaluateAll((elements) =>
      elements.map((control) => {
        const { x, y, width } = control.getBoundingClientRect();
        return { x, y: y + window.scrollY, width };
      }),
    );
  const initial = await positions();
  await select(page, "college", "信息学院");
  await expect(page.getByText("请选择本学院的专业。")).toBeVisible();
  await expect(save(page)).toBeDisabled();
  await select(page, "class-year", "2015 级");
  await expect(page.getByText("请选择 1 至 4 班。")).toBeVisible();
  const [college, major, year, number] = await positions();
  if (!college || !major || !year || !number) throw new Error("Missing academic controls");
  expect(college.y).toBe(major.y);
  expect(year.y).toBe(number.y);
  expect(college.x).toBe(year.x);
  expect(major.x).toBe(number.x);
  expect(college.width).toBe(year.width);
  expect(major.width).toBe(number.width);
  expect(college.y).toBe(initial[0]?.y);
  await select(page, "major", "软件工程");
  await select(page, "class-number", "1 班");
  await expect(save(page)).toBeEnabled();
  expect(await positions()).toEqual(initial);
});

test("mobile profile requires all four academic fields and a new major after switching college without an email code", async ({
  page,
  context,
}) => {
  const fixture = await installAccountFixture(context);
  if (!fixture.account) throw new Error("Missing account");
  Object.assign(fixture.account.profile, { college: "", major: "", class_name: "" });
  const codes = await interceptCodes(page);
  await page.setViewportSize({ width: 375, height: 812 });
  await openAccount(page);
  await sectionsButton(page).click();
  await profileLink(page).click();
  const send = page.getByTestId("profile-current-send");
  const major = page.getByRole("combobox", { name: "专业" });
  await expect(page.getByTestId("profile-email")).toHaveCount(0);
  await expect(major).toBeDisabled();
  await expect(send).toHaveCount(0);
  await select(page, "college", "信息学院");
  await select(page, "major", "软件工程");
  await select(page, "college", "法学院");
  await expect(save(page)).toBeDisabled();
  await expect(send).toHaveCount(0);
  await major.click();
  await expect(page.getByRole("option", { name: "软件工程" })).toHaveCount(0);
  await page.getByRole("option", { name: "法学", exact: true }).click();
  await expect(page.getByTestId("profile-class-number")).toBeDisabled();
  await expect(save(page)).toBeDisabled();
  await select(page, "class-year", "2015 级");
  await expect(send).toHaveCount(0);
  await expect(save(page)).toBeDisabled();
  await page.getByTestId("profile-class-number").click();
  await expect(page.getByRole("option")).toHaveText(["1 班", "2 班", "3 班", "4 班"]);
  await page.getByRole("option", { name: "1 班", exact: true }).click();
  await expect(page.getByTestId("profile-new-send")).toHaveCount(0);
  await expect(send).toHaveCount(0);
  await expect(save(page)).toBeEnabled();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(
    true,
  );
  await save(page).click();
  await expect(page.getByTestId("profile-notice")).toHaveAttribute("data-code", "saved");
  expect(fixture.writes).toEqual([
    {
      version: 1,
      login_name: member.profile.login_name,
      real_name: member.profile.real_name,
      avatar_style: member.profile.avatar_style,
      bio: member.profile.bio,
      college: "法学院",
      major: "法学",
      class_name: "2015级1班",
    },
  ]);
  await expect(send).toHaveCount(0);
  await expect(page.getByTestId("profile-class-year")).toContainText("2015 级");
  await expect(page.getByTestId("profile-class-number")).toContainText("1 班");
  await page.getByTestId("profile-class-year").click();
  await expect(page.getByRole("option", { name: "不填写", exact: true })).toHaveCount(0);
  await page.keyboard.press("Escape");
  await page.getByTestId("profile-college").click();
  await expect(page.getByRole("option", { name: /不填写/ })).toHaveCount(0);
  await page.getByRole("option", { name: "信息学院", exact: true }).click();
  await expect(major).toContainText("请选择专业");
  await expect(send).toHaveCount(0);
  await expect(save(page)).toBeDisabled();
  await page.getByTestId("profile-reset").click();
  await expect(send).toHaveCount(0);
  await major.click();
  await expect(page.getByRole("option", { name: "法学", selected: true })).toBeVisible();
  await page.keyboard.press("Escape");
  await select(page, "college", "信息学院");
  await expect(save(page)).toBeDisabled();
  await select(page, "major", "网络工程");
  await save(page).click();
  await expect(page.getByTestId("profile-notice")).toHaveAttribute("data-code", "saved");
  expect(fixture.writes[1]).toEqual({
    ...fixture.writes[0],
    college: "信息学院",
    major: "网络工程",
    class_name: "2015级1班",
    version: 2,
  });
  expect(codes).toEqual([]);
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
  await expect(page.getByRole("option")).toHaveText(
    Array.from({ length: 13 }, (_, i) => `${2027 - i} 级`),
  );
  await page.keyboard.press("Escape");
  await page.clock.fastForward(60_000);
  await year.click();
  await expect(page.getByRole("option", { name: "2029 级" })).toHaveCount(0);
  await page.getByRole("option", { name: "2028 级" }).click();
  await select(page, "class-number", "4 班");
  await expect(save(page)).toBeEnabled();
  await expect(page.getByTestId("profile-current-send")).toHaveCount(0);
  await select(page, "class-year", "2015 级");
  await expect(page.getByTestId("profile-class-number")).toContainText("4 班");
});

test("a previous free-text class stays visible until a valid year and class are selected", async ({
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
  await expect(save(page)).toBeDisabled();
  await select(page, "class-year", "2015 级");
  await expect(save(page)).toBeDisabled();
  await select(page, "class-number", "4 班");
  await expect(page.getByTestId("profile-current-send")).toHaveCount(0);
  await save(page).click();
  await expect(page.getByTestId("profile-notice")).toHaveAttribute("data-code", "saved");
  expect(fixture.writes[0]).toMatchObject({ class_name: "2015级4班", bio: "Changed" });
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
  await select(page, "major", "网络工程");
  await save(page).click();
  await expect(page.getByTestId("profile-notice")).toHaveAttribute("data-code", "saved");
  expect(codes).toEqual([]);
  await securityLink(page).click();
  await expect(page.getByTestId("account-current-email")).toHaveText(member.profile.email);
  await expect(page.getByTestId("profile-notice")).toHaveCount(0);
  await expect(page.getByTestId("profile-college")).toHaveCount(0);
  const email = page.getByTestId("profile-email");
  const confirm = page.getByTestId("email-save");
  await expect(email).toHaveCount(0);
  await page.getByRole("button", { name: "Change email" }).click();
  await email.fill(member.profile.email.toUpperCase());
  await expect(page.getByTestId("profile-current-send")).toBeDisabled();
  await expect(page.getByTestId("profile-new-send")).toBeDisabled();
  await email.fill("New@Example.test");
  const current = page.getByTestId("profile-current-code");
  const next = page.getByTestId("profile-new-code");
  await page.getByTestId("profile-current-send").click();
  await current.fill("012345");
  await expect(confirm).toBeDisabled();
  await page.getByTestId("profile-new-send").click();
  await next.fill("000000");
  expect(codes).toEqual([
    { version: 2, target: "current", new_email: "new@example.test" },
    { version: 2, target: "new", new_email: "new@example.test" },
  ]);
  await page.route(
    "**/api/v1/account/profile",
    (route) => route.fulfill({ status: 400, json: { error: { code: "invalid_or_expired_code" } } }),
    { times: 1 },
  );
  await confirm.click();
  await expect(page.getByTestId("profile-notice")).toHaveAttribute("data-code", "invalidCode");
  await expect(current).toHaveValue("");
  await expect(next).toHaveValue("");
  await expect(email).toHaveValue("New@Example.test");
  await expect(confirm).toBeDisabled();
  await current.fill("012345");
  await next.fill("654321");
  await confirm.click();
  await expect(page.getByTestId("profile-notice")).toHaveAttribute("data-code", "saved");
  await expect(page.getByTestId("account-current-email")).toHaveText("new@example.test");
  await expect(email).toHaveCount(0);
  await expect(current).toHaveCount(0);
  await expect(next).toHaveCount(0);
  expect(fixture.writes).toHaveLength(2);
  expect(fixture.writes[1]).toEqual({
    ...fixture.writes[0],
    version: 2,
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
  await page.setViewportSize({ width: 375, height: 812 });
  await sectionsButton(page).click();
  await securityLink(page).click();
  await page.getByTestId("email-change").click();
  const email = page.getByTestId("profile-email");
  await email.fill("next@example.test");
  const send = page.getByTestId("profile-current-send");
  await send.click();
  await expect(page.getByTestId("account-email")).toContainText("请求过于频繁");
  await expect(send).toBeEnabled();
  await send.click();
  const code = page.getByTestId("profile-current-code");
  await code.fill("123456");
  await page.getByTestId("profile-new-send").click();
  await page.getByTestId("profile-new-code").fill("654321");
  await expect(page.getByTestId("email-save")).toBeEnabled();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(
    true,
  );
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
  await expect(page.getByTestId("account-current-email")).toHaveText("updated@example.test");
  await expect(code).toHaveCount(0);
  await page.getByTestId("profile-conflict-keep").click();
  await expect(email).toHaveValue("next@example.test");
  await expect(code).toHaveValue("");
  await expect(code).toBeDisabled();
  await expect(page.getByTestId("profile-new-code")).toHaveValue("");
  await expect(page.getByTestId("email-save")).toBeDisabled();
  expect(fixture.writes).toHaveLength(0);
  await page.getByRole("button", { name: "取消", exact: true }).click();
  await expect(email).toHaveCount(0);
  await sectionsButton(page).click();
  await profileLink(page).click();
  await expect(page.getByTestId("profile-major")).toContainText("软件工程");
  await expect(page.getByTestId("profile-current-send")).toHaveCount(0);
});
